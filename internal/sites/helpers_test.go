package sites

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/ips"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/steps"
)

// The operations of the stand-in root service, as a test names the one that fails.
const (
	makeFolders        = "folders"
	removeFolders      = "remove-folders"
	writePool          = "pool"
	reloadPHP          = "reload-php"
	writeSite          = "site"
	removeSite         = "remove-site"
	reloadWebServer    = "reload-web"
	defaultSites       = "default-sites"
	logRotation        = "log-rotation"
	makeSubdomain      = "subdomain-folder"
	removeSubdomain    = "remove-subdomain-folder"
	listFolders        = "list-folders"
	setUser            = "set-user"
	removeUsers        = "remove-users"
	readErrorPages     = "read-error-pages"
	readErrorPage      = "read-error-page"
	writeErrorPage     = "write-error-page"
	removeErrorPage    = "remove-error-page"
	removeCertificates = "remove-certificates"
	// The steps the stand-in zones give, which ask the stand-in root service.
	writeZones       = "zones"
	removeZones      = "remove-zones"
	reloadNameServer = "reload-names"
	// The steps the stand-in FTP accounts give.
	removeAllFTP   = "remove-all-ftp"
	writeFTPServer = "ftp-server"
	// The steps the stand-in mail gives.
	writeMail  = "mail"
	removeMail = "remove-mail"
)

// fakeRootService stands in for the root service: it writes down what it was asked and fails
// where a test says so.
type fakeRootService struct {
	lock  sync.Mutex
	asked []string
	// failures holds what an operation answers instead of done.
	failures map[string]error
	// output is what a failing operation says beside its error.
	output []string
	// entered and release are set by a test that holds a job inside its first operation: the
	// fake says on entered that it was asked and waits for release.
	entered, release chan struct{}
	// missingFolders are the paths list_folders says are no folders; every other is there.
	missingFolders []string
	// folders is what list_folders answers for a folder that is there.
	folders []rootapi.Folder
	// errorPage is what read_error_page answers, and ownErrorPages what read_error_pages does.
	errorPage     rootapi.ErrorPage
	ownErrorPages []int
}

// answer writes the request down and returns what the operation answers. request starts with
// the operation's name.
func (fake *fakeRootService) answer(operation string, details ...string) ([]string, error) {
	fake.lock.Lock()
	fake.asked = append(fake.asked, strings.Join(append([]string{operation}, details...), " "))
	err := fake.failures[operation]
	entered, release := fake.entered, fake.release
	fake.entered = nil
	fake.lock.Unlock()
	if entered != nil {
		close(entered)
		<-release
	}
	if err != nil {
		return fake.output, err
	}
	return nil, nil
}

func (fake *fakeRootService) MakeSiteFolders(ctx context.Context, fields rootapi.DomainFields) ([]string, error) {
	return fake.answer(makeFolders, fields.Domain, "of", fields.Username)
}

func (fake *fakeRootService) RemoveSiteFolders(ctx context.Context, fields rootapi.DomainFields) ([]string, error) {
	return fake.answer(removeFolders, fields.Domain, "of", fields.Username)
}

func (fake *fakeRootService) WritePHPPool(ctx context.Context, fields rootapi.PHPPoolFields) ([]string, error) {
	return fake.answer(writePool, fields.Domain, "of", fields.Username, settingsOfPool(fields))
}

// settingsOfPool names the settings of a write_php_pool request: "256/64/60 opcache=true
// errors=false", and behind it the extra lines of a pool that has them, in their order:
// "extra=max_input_vars:3000+short_open_tag:On".
func settingsOfPool(fields rootapi.PHPPoolFields) string {
	settings := fmt.Sprintf("%d/%d/%d opcache=%t errors=%t", fields.MemoryMB, fields.UploadMB, fields.RunSeconds, fields.OPcache, fields.ShowErrors)
	var extra []string
	for _, setting := range fields.Extra {
		extra = append(extra, setting.Name+":"+setting.Value)
	}
	if len(extra) > 0 {
		settings += " extra=" + strings.Join(extra, "+")
	}
	return settings
}

func (fake *fakeRootService) ReloadPHP(ctx context.Context) ([]string, error) {
	return fake.answer(reloadPHP)
}

func (fake *fakeRootService) WriteSite(ctx context.Context, fields rootapi.SiteFields) ([]string, error) {
	details := []string{fields.Domain, "of", fields.Username, "on", fields.Address}
	if fields.Suspended {
		details = append(details, "suspended")
	}
	if fields.CGI {
		details = append(details, "cgi")
	}
	if fields.SSL {
		details = append(details, "ssl:"+fields.Certificate)
	}
	if fields.HTTPSRedirect != 0 {
		details = append(details, fmt.Sprintf("https:%d", fields.HTTPSRedirect))
	}
	return fake.answer(writeSite, append(details, rowsOfSite(fields)...)...)
}

// rowsOfSite names what hangs on the domain of a write_site request, each kind that has rows
// as one word: "subdomains=blog+shop", "pointers=alias.example.net(alias)+other.example.net",
// "redirects=/old>https://example.net/(301)", "mime=text/x-one:abc,xyz", "handlers=cgi-script:cgi,pl",
// "protected=1:members(Members_only)+2:(Whole_site)".
func rowsOfSite(fields rootapi.SiteFields) []string {
	var pointers, redirects, mimeTypes, handlers, protected []string
	for _, folder := range fields.Protected {
		protected = append(protected, fmt.Sprintf("%d:%s(%s)", folder.Number, folder.Path, strings.ReplaceAll(folder.Prompt, " ", "_")))
	}
	for _, pointer := range fields.Pointers {
		if pointer.Alias {
			pointer.Name += "(alias)"
		}
		pointers = append(pointers, pointer.Name)
	}
	for _, redirect := range fields.Redirects {
		redirects = append(redirects, fmt.Sprintf("%s>%s(%d)", redirect.Path, redirect.Destination, redirect.Code))
	}
	for _, mimeType := range fields.MimeTypes {
		mimeTypes = append(mimeTypes, mimeType.Type+":"+strings.Join(mimeType.Extensions, ","))
	}
	for _, handler := range fields.Handlers {
		handlers = append(handlers, handler.Handler+":"+strings.Join(handler.Extensions, ","))
	}
	var words []string
	for _, kind := range []struct {
		name string
		rows []string
	}{{"subdomains", fields.Subdomains}, {"pointers", pointers}, {"redirects", redirects}, {"mime", mimeTypes}, {"handlers", handlers}, {"protected", protected}} {
		if len(kind.rows) > 0 {
			words = append(words, kind.name+"="+strings.Join(kind.rows, "+"))
		}
	}
	return words
}

func (fake *fakeRootService) MakeSubdomainFolder(ctx context.Context, fields rootapi.SubdomainFields) ([]string, error) {
	return fake.answer(makeSubdomain, fields.Label, "of", fields.Domain, "of", fields.Username)
}

func (fake *fakeRootService) RemoveSubdomainFolder(ctx context.Context, fields rootapi.SubdomainFields) ([]string, error) {
	return fake.answer(removeSubdomain, fields.Label, "of", fields.Domain, "of", fields.Username)
}

func (fake *fakeRootService) RemoveSite(ctx context.Context, fields rootapi.DomainFields) ([]string, error) {
	return fake.answer(removeSite, fields.Domain, "of", fields.Username)
}

func (fake *fakeRootService) RemoveCertificate(ctx context.Context, fields rootapi.RemoveCertificateFields) ([]string, error) {
	return fake.answer(removeCertificates, fields.Domain, "of", fields.Username, fmt.Sprintf("with request %t", fields.WithRequest))
}

func (fake *fakeRootService) ReloadWebServer(ctx context.Context) ([]string, error) {
	return fake.answer(reloadWebServer)
}

func (fake *fakeRootService) WriteDefaultSites(ctx context.Context, fields rootapi.DefaultSitesFields) ([]string, error) {
	return fake.answer(defaultSites, fields.Addresses...)
}

func (fake *fakeRootService) WriteLogRotation(ctx context.Context, fields rootapi.LogRotationFields) ([]string, error) {
	return fake.answer(logRotation, fmt.Sprint(fields.Keep))
}

func (fake *fakeRootService) ListFolders(ctx context.Context, fields rootapi.FolderFields) (rootapi.FolderList, error) {
	if _, err := fake.answer(listFolders, "/"+fields.Path, "of", fields.Domain, "of", fields.Username); err != nil {
		return rootapi.FolderList{}, err
	}
	if slices.Contains(fake.missingFolders, fields.Path) {
		return rootapi.FolderList{Folders: []rootapi.Folder{}}, nil
	}
	return rootapi.FolderList{Exists: true, Folders: fake.folders}, nil
}

// SetDirectoryUser notes the password too: a test tells by it that the root service got it.
func (fake *fakeRootService) SetDirectoryUser(ctx context.Context, fields rootapi.DirectoryUserFields) ([]string, error) {
	return fake.answer(setUser, fields.Name, "with", fields.Password, "in", fmt.Sprint(fields.Number), "of", fields.Domain, "of", fields.Username)
}

func (fake *fakeRootService) RemoveDirectoryUsers(ctx context.Context, fields rootapi.DirectoryUsersFields) ([]string, error) {
	return fake.answer(removeUsers, strings.Join(fields.Names, "+"), "in", fmt.Sprint(fields.Number), "of", fields.Domain, "of", fields.Username)
}

func (fake *fakeRootService) ReadErrorPages(ctx context.Context, fields rootapi.DomainFields) (rootapi.ErrorPages, error) {
	_, err := fake.answer(readErrorPages, fields.Domain, "of", fields.Username)
	return rootapi.ErrorPages{Codes: fake.ownErrorPages}, err
}

func (fake *fakeRootService) ReadErrorPage(ctx context.Context, fields rootapi.ErrorPageFields) (rootapi.ErrorPage, error) {
	_, err := fake.answer(readErrorPage, fmt.Sprint(fields.Code), "of", fields.Domain, "of", fields.Username)
	return fake.errorPage, err
}

// WriteErrorPage notes the text as Go writes it, so a test sees its line ends.
func (fake *fakeRootService) WriteErrorPage(ctx context.Context, fields rootapi.ErrorPageTextFields) ([]string, error) {
	return fake.answer(writeErrorPage, fmt.Sprint(fields.Code), "of", fields.Domain, "of", fields.Username, fmt.Sprintf("%q", fields.Text))
}

func (fake *fakeRootService) RemoveErrorPage(ctx context.Context, fields rootapi.ErrorPageFields) ([]string, error) {
	return fake.answer(removeErrorPage, fmt.Sprint(fields.Code), "of", fields.Domain, "of", fields.Username)
}

// fakeZones stands in for package dns: every event gives the steps that a real one gives, which
// ask the stand-in root service, and it writes down the events and the rows it put back.
type fakeZones struct {
	rootService *fakeRootService
	lock        sync.Mutex
	told        []string
	// refusal is what an event that can refuse answers instead of its change; nil: none.
	refusal error
	// notice is what the change of an event says to the page.
	notice string
	// whileChanging runs while an event that changes rows is answered; nil: nothing.
	whileChanging func()
}

func (zones *fakeZones) tell(event string) {
	zones.lock.Lock()
	defer zones.lock.Unlock()
	zones.told = append(zones.told, event)
}

func (zones *fakeZones) events() string {
	zones.lock.Lock()
	defer zones.lock.Unlock()
	return strings.Join(zones.told, ", ")
}

func (zones *fakeZones) ask(phrase, operation string, details ...string) ZoneStep {
	return ZoneStep{Step: steps.Step{Phrase: phrase, Run: func(ctx context.Context) ([]string, error) {
		return zones.rootService.answer(operation, details...)
	}}}
}

func (zones *fakeZones) reload() ZoneStep {
	reload := zones.ask("Reload name server", reloadNameServer)
	reload.RefusalMeans = "The name server did not accept the change."
	return reload
}

// sent is the change of an event that sends the zones of the domain, with rows to put back.
func (zones *fakeZones) sent(event string, domain Domain) (ZoneChange, error) {
	zones.tell(event)
	if zones.refusal != nil {
		return ZoneChange{}, zones.refusal
	}
	if zones.whileChanging != nil {
		zones.whileChanging()
	}
	return ZoneChange{
		Steps:   []ZoneStep{zones.ask("Write DNS zones of "+domain.Name, writeZones, domain.Name), zones.reload()},
		PutBack: func(ctx context.Context) error { zones.tell("put back " + domain.Name); return nil },
		Notice:  zones.notice,
	}, nil
}

func (zones *fakeZones) DomainAdded(ctx context.Context, domain Domain, nameServerAddresses []string) (ZoneChange, error) {
	event := "added " + domain.Name
	if nameServerAddresses != nil {
		event += " with name servers on " + strings.Join(nameServerAddresses, " ")
	}
	zones.tell(event)
	if zones.refusal != nil {
		return ZoneChange{}, zones.refusal
	}
	return ZoneChange{Steps: []ZoneStep{zones.ask("Create DNS zone "+domain.Name, writeZones, domain.Name), zones.reload()}}, nil
}

func (zones *fakeZones) DomainsRemoved(domains []Domain) ZoneChange {
	var change ZoneChange
	for _, domain := range domains {
		zones.tell("removed " + domain.Name)
		change.Steps = append(change.Steps, zones.ask("Remove DNS zones of "+domain.Name, removeZones, domain.Name))
	}
	change.Steps = append(change.Steps, zones.reload())
	return change
}

func (zones *fakeZones) PointerAdded(ctx context.Context, domain Domain, pointer string) (ZoneChange, error) {
	return zones.sent("pointer "+pointer+" added to "+domain.Name, domain)
}

func (zones *fakeZones) PointersRemoved(domain Domain) ZoneChange {
	change, _ := zones.sent("pointers removed from "+domain.Name, domain)
	return change
}

func (zones *fakeZones) SubdomainAdded(ctx context.Context, domain Domain, label string) (ZoneChange, error) {
	return zones.sent("subdomain "+label+" added to "+domain.Name, domain)
}

func (zones *fakeZones) SubdomainsRemoved(ctx context.Context, domain Domain, labels []string) (ZoneChange, error) {
	return zones.sent("subdomains "+strings.Join(labels, "+")+" removed from "+domain.Name, domain)
}

// The two ways the root service fails: it answers that it will not, or no answer comes.
var (
	refusal     = &rootapi.RefusedError{Reason: "the root service says no"}
	notAnswered = errors.New("the socket closed")
)

// outputOfTest is what a failed test of the web server says: it names a file of another account.
const outputOfTest = "AH00526: Syntax error on line 3 of /etc/apache2/panel/sites/webhaus/secret.example.net.conf"

const (
	serverAddress = "203.0.113.10"
	sharedAddress = "203.0.113.11"
	panelHostname = "panel.example.net"
)

// fakeFTP stands in for package ftp: a domain a test gave FTP accounts loses them first in its
// delete, and a domain with anonymous FTP has the FTP server written at its delete and when its
// suspended mark turns. Every step asks the stand-in root service.
type fakeFTP struct {
	rootService *fakeRootService
	// hasAnonymous holds the domains with FTP accounts, with whether they have anonymous FTP; a
	// domain that is not in it has neither.
	hasAnonymous map[string]bool
}

func (ftp *fakeFTP) ask(phrase, operation string, details ...string) steps.Step {
	return steps.Step{Phrase: phrase, Run: func(ctx context.Context) ([]string, error) {
		return ftp.rootService.answer(operation, details...)
	}}
}

func (ftp *fakeFTP) DomainRemoving(ctx context.Context, domain Domain) ([]steps.Step, error) {
	hasAnonymous, hasFTP := ftp.hasAnonymous[domain.Name]
	if !hasFTP {
		return nil, nil
	}
	list := []steps.Step{ftp.ask("Remove FTP accounts of "+domain.Name, removeAllFTP, domain.Name)}
	if hasAnonymous {
		list = append(list, ftp.ask("Write the FTP server configuration", writeFTPServer, "without", domain.Name))
	}
	return list, nil
}

func (ftp *fakeFTP) SuspensionTurned(ctx context.Context, domain Domain) ([]steps.Step, error) {
	if !ftp.hasAnonymous[domain.Name] {
		return nil, nil
	}
	return []steps.Step{ftp.ask("Write the FTP server configuration", writeFTPServer, domain.Name, fmt.Sprintf("suspended=%t", domain.Suspended))}, nil
}

// fakeMail stands in for package mail: a domain a test gave mail has it written when the domain
// is added, its suspended mark turns or a pointer comes or goes, and removed in its delete. The
// write names the pointers as they stand when the step runs. Every step asks the stand-in root
// service.
type fakeMail struct {
	rootService *fakeRootService
	service     *Service
	// hasMail holds the domains with mail; one that is not in it gets no steps.
	hasMail map[string]bool
}

func (mail *fakeMail) DomainChanged(domain Domain) []steps.Step {
	if !mail.hasMail[domain.Name] {
		return nil
	}
	return []steps.Step{{Phrase: "Write mail of " + domain.Name, Run: func(ctx context.Context) ([]string, error) {
		pointers, err := mail.service.Pointers(ctx, domain.Name)
		if err != nil {
			return nil, err
		}
		var names []string
		for _, pointer := range pointers {
			names = append(names, pointer.Name)
		}
		return mail.rootService.answer(writeMail, domain.Name, fmt.Sprintf("suspended=%t", domain.Suspended), "pointers="+strings.Join(names, "+"))
	}}}
}

func (mail *fakeMail) DomainRemoving(domain Domain) []steps.Step {
	if !mail.hasMail[domain.Name] {
		return nil
	}
	return []steps.Step{{Phrase: "Remove mail of " + domain.Name, Run: func(ctx context.Context) ([]string, error) {
		return mail.rootService.answer(removeMail, domain.Name, "of", domain.Username)
	}}}
}

// fakeDNS stands in for DNS: it knows the addresses of some names, has none for every other,
// and counts what it was asked. Its clock stands still until a test moves it.
type fakeDNS struct {
	lock      sync.Mutex
	addresses map[string][]netip.Addr
	asked     []string
	now       time.Time
}

func (dns *fakeDNS) lookUp(ctx context.Context, name string) ([]netip.Addr, error) {
	dns.lock.Lock()
	defer dns.lock.Unlock()
	dns.asked = append(dns.asked, name)
	addresses, hasAddress := dns.addresses[name]
	if !hasAddress {
		return nil, errors.New("no such host")
	}
	return addresses, nil
}

func (dns *fakeDNS) clock() time.Time {
	dns.lock.Lock()
	defer dns.lock.Unlock()
	return dns.now
}

func (dns *fakeDNS) wait(duration time.Duration) {
	dns.lock.Lock()
	defer dns.lock.Unlock()
	dns.now = dns.now.Add(duration)
}

// askedSorted returns the names DNS was asked about so far, by name, and forgets them.
func (dns *fakeDNS) askedSorted() string {
	dns.lock.Lock()
	defer dns.lock.Unlock()
	slices.Sort(dns.asked)
	asked := strings.Join(dns.asked, " ")
	dns.asked = nil
	return asked
}

// fixture is the domains on a database file of its own, with these accounts and addresses:
//
//	boss      admin                                      the server's address
//	hostco    reseller, made by boss, 3 domains, CGI     the server's address
//	alice     user of hostco, 2 domains                  the shared address of hostco
//	alan      user of hostco, 2 domains, CGI             the shared address of hostco
//	webhaus   reseller, made by boss, no limit           the server's address
//	bobby     user of webhaus, no limit                  none
//
// The panel answers on panel.example.net.
type fixture struct {
	t           *testing.T
	database    *sql.DB
	store       *accounts.Store
	settings    *settings.Store
	rootService *fakeRootService
	zones       *fakeZones
	ftp         *fakeFTP
	mail        *fakeMail
	dns         *fakeDNS
	service     *Service
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store, err := accounts.NewStore(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchema(ctx, database, settings.Schema); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, ips.Schema, Schema, CertificateSchema); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	if err := settingsStore.SetHostname(ctx, panelHostname); err != nil {
		t.Fatal(err)
	}
	fixture := &fixture{t: t, database: database, store: store, settings: settingsStore, rootService: &fakeRootService{failures: map[string]error{}}}
	noInterfaces := func() ([]net.Addr, error) { return nil, nil }
	hasDomains := func(ctx context.Context) (bool, error) { return AnyExists(ctx, database) }
	noNameServers := func(context.Context) (map[string]string, error) { return nil, nil }
	addresses := ips.New(database, store, fixture.rootService, noInterfaces, hasDomains, noNameServers)
	fixture.dns = &fakeDNS{addresses: map[string][]netip.Addr{}, now: time.Date(2026, time.December, 11, 12, 0, 0, 0, time.UTC)}
	fixture.service = New(database, store, addresses, settingsStore, fixture.rootService, fixture.dns.lookUp, fixture.dns.clock)
	fixture.zones = &fakeZones{rootService: fixture.rootService}
	fixture.service.UseZones(fixture.zones)
	fixture.ftp = &fakeFTP{rootService: fixture.rootService, hasAnonymous: map[string]bool{}}
	fixture.service.UseFTP(fixture.ftp)
	fixture.mail = &fakeMail{rootService: fixture.rootService, service: fixture.service, hasMail: map[string]bool{}}
	fixture.service.UseMail(fixture.mail)

	unlimited := accounts.Limit{Unlimited: true}
	fixture.addAccount("boss", accounts.RoleAdmin, "boss", accounts.UnlimitedLimits())
	fixture.addAccount("hostco", accounts.RoleReseller, "boss", accounts.Limits{Domains: accounts.Limit{Value: 3}, CGI: true})
	fixture.addAccount("alice", accounts.RoleUser, "hostco", accounts.Limits{Domains: accounts.Limit{Value: 2}})
	fixture.addAccount("alan", accounts.RoleUser, "hostco", accounts.Limits{Domains: accounts.Limit{Value: 2}, CGI: true})
	fixture.addAccount("webhaus", accounts.RoleReseller, "boss", accounts.Limits{Domains: unlimited})
	fixture.addAccount("bobby", accounts.RoleUser, "webhaus", accounts.Limits{Domains: unlimited})

	fixture.exec("INSERT INTO ips (address, netmask, status, reseller) VALUES (?, '255.255.255.0', 'server', NULL)", serverAddress)
	fixture.exec("INSERT INTO ips (address, netmask, status, reseller) VALUES (?, '255.255.255.0', 'shared', 'hostco')", sharedAddress)
	for username, address := range map[string]string{"hostco": serverAddress, "webhaus": serverAddress, "alice": sharedAddress, "alan": sharedAddress} {
		fixture.exec("INSERT INTO account_ips (username, address) VALUES (?, ?)", username, address)
	}
	return fixture
}

// addAccount writes the row of an account as the account service would, without the password
// hash that costs seconds.
func (fixture *fixture) addAccount(username string, role accounts.Role, creator string, limits accounts.Limits) {
	fixture.t.Helper()
	limitsText, err := json.Marshal(limits)
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.exec(`INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
			package_name, suspended, not_finished, sessions_count_from)
		VALUES (?, ?, ?, ?, '', ?, '', '', 0, 0, 0)`, username, string(role), creator, username+"@example.com", string(limitsText))
}

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

func (fixture *fixture) account(username string) accounts.Account {
	fixture.t.Helper()
	account, found, err := fixture.store.Account(context.Background(), username)
	if err != nil || !found {
		fixture.t.Fatalf("there is no account %s: %v", username, err)
	}
	return account
}

// add gives an account a finished domain through the service and forgets what was asked for it.
func (fixture *fixture) add(username string, names ...string) {
	fixture.t.Helper()
	for _, name := range names {
		if err := fixture.service.Add(context.Background(), fixture.account(username), name, nil); err != nil {
			fixture.t.Fatalf("add %s to %s: %v", name, username, err)
		}
	}
	fixture.forgetAsked()
}

func (fixture *fixture) forgetAsked() {
	fixture.rootService.lock.Lock()
	defer fixture.rootService.lock.Unlock()
	fixture.rootService.asked = nil
}

// saveServerCard saves the second card of Administrator settings as the page would, with this
// hostname and this many rotated logs kept.
func (fixture *fixture) saveServerCard(hostname, logBackups string) {
	fixture.t.Helper()
	card := map[settings.Key]string{
		settings.Hostname: hostname, settings.TimeoutSeconds: "20", settings.SessionTimeoutMinutes: "60",
		settings.MaxUploadBytes: "10485760", settings.ApacheLogBackups: logBackups, settings.FailedSignInsBeforeBlock: "10",
		settings.PartitionWarningPercent: "90", settings.PartitionCheckEvery: settings.EveryDay,
	}
	if err := fixture.settings.Save(context.Background(), settings.CardServer, card); err != nil {
		fixture.t.Fatal(err)
	}
}

// saveServerNames saves the second card of Administrator settings with this hostname, NS1 and NS2.
func (fixture *fixture) saveServerNames(hostname, first, second string) {
	fixture.t.Helper()
	card := map[settings.Key]string{
		settings.Hostname: hostname, settings.NameServer1: first, settings.NameServer2: second, settings.TimeoutSeconds: "20",
		settings.SessionTimeoutMinutes: "60", settings.MaxUploadBytes: "10485760", settings.ApacheLogBackups: "3",
		settings.FailedSignInsBeforeBlock: "10", settings.PartitionWarningPercent: "90", settings.PartitionCheckEvery: settings.EveryDay,
	}
	if err := fixture.settings.Save(context.Background(), settings.CardServer, card); err != nil {
		fixture.t.Fatal(err)
	}
}

// rows is the whole table as a text to compare: "alice.example.org of alice; shop.example.org
// of alan suspended not finished".
func (fixture *fixture) rows() string {
	fixture.t.Helper()
	all, err := fixture.service.All(context.Background())
	if err != nil {
		fixture.t.Fatal(err)
	}
	var lines []string
	for _, domain := range all {
		line := domain.Name + " of " + domain.Username
		if domain.Suspended {
			line += " suspended"
		}
		if domain.NotFinished {
			line += " not finished"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "; ")
}

func (fixture *fixture) wantRows(want string) {
	fixture.t.Helper()
	if got := fixture.rows(); got != want {
		fixture.t.Errorf("the table holds\n%q, want\n%q", got, want)
	}
}

func (fixture *fixture) asked() string {
	fixture.rootService.lock.Lock()
	defer fixture.rootService.lock.Unlock()
	return strings.Join(fixture.rootService.asked, ", ")
}

func (fixture *fixture) wantAsked(want ...string) {
	fixture.t.Helper()
	if got := fixture.asked(); got != strings.Join(want, ", ") {
		fixture.t.Errorf("the root service was asked\n%q, want\n%q", got, strings.Join(want, ", "))
	}
}

// holdFirstOperation makes the root service wait inside the next operation it is asked. entered
// is closed once it waits there; closing release lets it go on.
func (fixture *fixture) holdFirstOperation() (entered, release chan struct{}) {
	entered, release = make(chan struct{}), make(chan struct{})
	fixture.rootService.lock.Lock()
	defer fixture.rootService.lock.Unlock()
	fixture.rootService.entered, fixture.rootService.release = entered, release
	return entered, release
}

// wantRefused wants a refusal to show under the domain field that says this.
func wantRefused(t *testing.T, err error, says string) {
	t.Helper()
	wantRefusedAt(t, err, FieldDomain, says)
}

// wantRefusedAt wants a refusal to show under this field that says this.
func wantRefusedAt(t *testing.T, err error, field, says string) {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != field || fieldError.Message != says {
		t.Errorf("the answer is %v, want a refusal at the field %q that says %q", err, field, says)
	}
}

// wantRefusedAtField wants a refusal to show under this field, whatever it says: the sentence
// is that of the rule, which has its own tests.
func wantRefusedAtField(t *testing.T, err error, field string) {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != field {
		t.Errorf("the answer is %v, want a refusal at the field %q", err, field)
	}
}

// wantFailed wants a job that stopped, with this sentence for the page.
func wantFailed(t *testing.T, err error, reason string) {
	t.Helper()
	var failed *FailedError
	if !errors.As(err, &failed) || failed.Reason != reason {
		t.Errorf("the answer is %v, want a failed job with the reason %q", err, reason)
	}
}

// shortWait is the wait for the running job in a test that wants to see it end.
const shortWait = 20 * time.Millisecond

// errorOf is the error of a change that also answers with a notice, for a test that does not
// look at the notice.
func errorOf(notice string, err error) error {
	return err
}
