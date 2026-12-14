package mail

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/dns"
	"serverpanel/internal/ips"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
)

var ctx = context.Background()

// The operations of the stand-in root service, as a test names the one that fails.
const (
	writeDomain   = "write"
	setText       = "text"
	setPassword   = "password"
	removeFolders = "remove-folders"
	readUsage     = "usage"
	writeServer   = "server"
	removeDomain  = "remove-domain"
	lockMailbox   = "lock"
	sendMail      = "send"
)

const (
	aliceDomain   = "alice.example.org"
	unfinished    = "alice.example.net"
	alanDomain    = "alan.example.org"
	aliceAddress  = "203.0.113.10"
	alanAddress   = "203.0.113.11"
	hostname      = "panel.example.com"
	goodPassword  = "correct-horse-battery"
	otherPassword = "another-password-1"
	// outputOfRoot is what the stand-in answers beside every operation that changes something.
	outputOfRoot = "wrote /etc/exim4/server-panel/domains/other.example/mailboxes"
)

// standIn stands in for the root service: it writes down what it was asked, fails where a test
// says so, and answers read_mail_usage with the bytes a test gives it.
type standIn struct {
	lock     sync.Mutex
	asked    []string
	failures map[string]error
	written  []rootapi.MailDomainFields
	usage    map[string]int64
	// holdUsage, when set, keeps read_mail_usage waiting until its context ends.
	holdUsage bool
}

func (fake *standIn) answer(operation string, details ...string) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, strings.Join(append([]string{operation}, details...), " "))
	return []string{outputOfRoot}, fake.failures[operation]
}

// WriteMailDomain notes the domain with its mailboxes as "name:size", a not finished one among
// them, and keeps the whole description.
func (fake *standIn) WriteMailDomain(ctx context.Context, fields rootapi.MailDomainFields) ([]string, error) {
	var mailboxes []string
	for _, mailbox := range fields.Mailboxes {
		mailboxes = append(mailboxes, fmt.Sprintf("%s:%d", mailbox.Name, mailbox.SizeMB))
	}
	fake.lock.Lock()
	fake.written = append(fake.written, fields)
	fake.lock.Unlock()
	return fake.answer(writeDomain, fields.Username, fields.Domain, "["+strings.Join(mailboxes, " ")+"]")
}

func (fake *standIn) WriteMailServer(ctx context.Context, fields rootapi.MailServerFields) ([]string, error) {
	return fake.answer(writeServer, fields.Hostname)
}

func (fake *standIn) RemoveMailDomain(ctx context.Context, fields rootapi.DomainFields) ([]string, error) {
	return fake.answer(removeDomain, fields.Username, fields.Domain)
}

func (fake *standIn) LockMainMailbox(ctx context.Context, fields rootapi.LockMainMailboxFields) ([]string, error) {
	return fake.answer(lockMailbox, fields.Username, fmt.Sprintf("locked=%t", fields.Locked))
}

func (fake *standIn) SetMailText(ctx context.Context, fields rootapi.MailTextFields) ([]string, error) {
	return fake.answer(setText, fields.Username, fields.Domain, fields.Kind, fields.Name, "text="+fields.Text)
}

func (fake *standIn) SetMailPassword(ctx context.Context, fields rootapi.MailPasswordFields) ([]string, error) {
	return fake.answer(setPassword, fields.Username, fields.Mailbox, "password="+fields.Password)
}

func (fake *standIn) RemoveMailFolders(ctx context.Context, fields rootapi.MailFoldersFields) ([]string, error) {
	return fake.answer(removeFolders, fields.Username, fields.Domain, strings.Join(fields.Names, "+"))
}

func (fake *standIn) SendMail(ctx context.Context, fields rootapi.MailMessageFields) ([]string, error) {
	return fake.answer(sendMail, fields.To, "subject="+fields.Subject, "text="+fields.Text)
}

// ReadMailUsage is not written down: it changes nothing.
func (fake *standIn) ReadMailUsage(ctx context.Context, fields rootapi.DomainFields) (rootapi.MailUsage, error) {
	fake.lock.Lock()
	isHeld, err, usage := fake.holdUsage, fake.failures[readUsage], fake.usage
	fake.lock.Unlock()
	if isHeld {
		<-ctx.Done()
		return rootapi.MailUsage{}, ctx.Err()
	}
	return rootapi.MailUsage{Bytes: usage}, err
}

// lastWritten is the description write_mail_domain was last sent.
func (fake *standIn) lastWritten(t *testing.T) rootapi.MailDomainFields {
	t.Helper()
	fake.lock.Lock()
	defer fake.lock.Unlock()
	if len(fake.written) == 0 {
		t.Fatal("write_mail_domain was not asked")
	}
	return fake.written[len(fake.written)-1]
}

// refusedWith is the root service's answer that it did not do this, with a code.
func refusedWith(code string) error {
	return &rootapi.RefusedError{Reason: code}
}

// notAnswered is a root service that gave no answer.
var notAnswered = errors.New("the socket closed")

// fixture is the mail on a database file of its own, with these accounts, each without limits
// until a test sets some, and the hostname set:
//
//	boss     admin
//	hostco   reseller, made by boss
//	alice    user of hostco at aliceAddress, with aliceDomain finished and unfinished not
//	alan     user of hostco at alanAddress, with alanDomain
type fixture struct {
	t           *testing.T
	database    *sql.DB
	store       *accounts.Store
	settings    *settings.Store
	rootService *standIn
	service     *Service
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	return newFixtureWithHostname(t, hostname)
}

// newFixtureWithHostname is the fixture with this hostname set; "" sets none.
func newFixtureWithHostname(t *testing.T, hostname string) *fixture {
	t.Helper()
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
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, ips.Schema, sites.Schema, sites.CertificateSchema, dns.Schema, Schema, SignInSchema); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	if hostname != "" {
		if err := settingsStore.SetHostname(ctx, hostname); err != nil {
			t.Fatal(err)
		}
	}
	rootService := &standIn{failures: map[string]error{}}
	now := func() time.Time { return time.Date(2026, time.December, 12, 9, 0, 0, 0, time.UTC) }
	noInterfaces := func() ([]net.Addr, error) { return nil, nil }
	hasDomains := func(ctx context.Context) (bool, error) { return sites.AnyExists(ctx, database) }
	nameServers := func(ctx context.Context) (map[string]string, error) { return dns.NamesByAddress(ctx, database) }
	addresses := ips.New(database, store, nil, noInterfaces, hasDomains, nameServers)
	// The sites and the zones are only read here, and the sites lend their lock: no job of theirs
	// runs.
	domains := sites.New(database, store, addresses, settingsStore, nil, nil, now)
	zones := dns.New(database, store, addresses, settingsStore, domains, nil, now)
	fixture := &fixture{t: t, database: database, store: store, settings: settingsStore, rootService: rootService}
	fixture.service = New(database, store, domains, addresses, zones, settingsStore, rootService, now)

	fixture.addAccount("boss", accounts.RoleAdmin, "boss")
	fixture.addAccount("hostco", accounts.RoleReseller, "boss")
	fixture.addAccount("alice", accounts.RoleUser, "hostco")
	fixture.addAccount("alan", accounts.RoleUser, "hostco")
	fixture.exec("INSERT INTO ips (address, netmask, status, reseller) VALUES (?, '255.255.255.0', 'owned', 'hostco'), (?, '255.255.255.0', 'owned', 'hostco')", aliceAddress, alanAddress)
	fixture.exec("INSERT INTO account_ips (username, address) VALUES ('alice', ?), ('alan', ?)", aliceAddress, alanAddress)
	fixture.addDomain("alice", aliceDomain, false)
	fixture.addDomain("alice", unfinished, true)
	fixture.addDomain("alan", alanDomain, false)
	return fixture
}

// addAccount writes the row of an account as the account service would, without the password
// hash that costs seconds.
func (fixture *fixture) addAccount(username string, role accounts.Role, creator string) {
	fixture.t.Helper()
	limits, err := json.Marshal(accounts.UnlimitedLimits())
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.exec(`INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
			package_name, suspended, not_finished, sessions_count_from)
		VALUES (?, ?, ?, ?, '', ?, '', '', 0, 0, 0)`, username, string(role), creator, username+"@example.com", string(limits))
}

// setLimits gives an account limits of e-mail accounts, forwarders and autoresponders.
func (fixture *fixture) setLimits(username string, emailAccounts, forwarders, autoresponders int64) {
	fixture.t.Helper()
	limits := accounts.UnlimitedLimits()
	limits.EmailAccounts = accounts.Limit{Value: emailAccounts}
	limits.Forwarders = accounts.Limit{Value: forwarders}
	limits.Autoresponders = accounts.Limit{Value: autoresponders}
	encoded, err := json.Marshal(limits)
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.exec("UPDATE accounts SET limits = ? WHERE username = ?", string(encoded), username)
}

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

func (fixture *fixture) addDomain(username, name string, isNotFinished bool) {
	fixture.t.Helper()
	fixture.exec(`INSERT INTO domains (name, username, suspended, not_finished, memory_mb, upload_mb, run_seconds, opcache, show_errors)
		VALUES (?, ?, 0, ?, 256, 64, 60, 1, 0)`, name, username, isNotFinished)
}

// addMailbox writes the row of a mailbox as Create leaves it.
func (fixture *fixture) addMailbox(domain, name string, sizeMB int, isNotFinished bool) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO mailboxes (domain, name, size_mb, not_finished, created) VALUES (?, ?, ?, ?, 0)", domain, name, sizeMB, isNotFinished)
}

func (fixture *fixture) addForwarder(domain, name, destination string) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO mail_forwarders (domain, name, destination) VALUES (?, ?, ?)", domain, name, destination)
}

func (fixture *fixture) addAutoresponder(domain, name, cc string) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO mail_autoresponders (domain, name, text, cc) VALUES (?, ?, 'Thanks.', ?)", domain, name, cc)
}

func (fixture *fixture) addVacation(domain, name string) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO mail_vacations (domain, name, text, start, end) VALUES (?, ?, 'Away.', 100, 200)", domain, name)
}

func (fixture *fixture) setCatchAll(domain, kind, address string) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO mail_domains (domain, catch_all_kind, catch_all_address, adult) VALUES (?, ?, ?, 0)", domain, kind, address)
}

func (fixture *fixture) addPointer(domain, name string) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO pointers (name, domain, alias) VALUES (?, ?, 1)", name, domain)
}

// addMXRecords gives a domain a zone with MX records naming these mail servers.
func (fixture *fixture) addMXRecords(domain string, mailServers ...string) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO dns_zones (domain, serial) VALUES (?, 1)", domain)
	for _, mailServer := range mailServers {
		fixture.exec("INSERT INTO dns_records (domain, name, type, value, priority, subdomain) VALUES (?, '', 'MX', ?, 10, 0)", domain, mailServer)
	}
}

// account returns an account as it is stored, as the session hands it in.
func (fixture *fixture) account(username string) accounts.Account {
	fixture.t.Helper()
	account, found, err := fixture.store.Account(ctx, username)
	if err != nil || !found {
		fixture.t.Fatalf("the account %s: %v, %v", username, found, err)
	}
	return account
}

func (fixture *fixture) domain(name string) sites.Domain {
	fixture.t.Helper()
	all, err := sites.New(fixture.database, fixture.store, nil, nil, nil, nil, nil).All(ctx)
	if err != nil {
		fixture.t.Fatal(err)
	}
	for _, domain := range all {
		if domain.Name == name {
			return domain
		}
	}
	fixture.t.Fatalf("there is no domain %s", name)
	return sites.Domain{}
}

// rows is the mail rows of a domain as a text to compare: "info:0 shop:50*" for the mailboxes,
// where * marks one that is not finished, and " vacations:info" behind them when there are some.
func (fixture *fixture) rows(domain string) string {
	fixture.t.Helper()
	mailboxes, err := fixture.service.mailboxesOf(ctx, domain)
	if err != nil {
		fixture.t.Fatal(err)
	}
	var texts []string
	for _, mailbox := range mailboxes {
		mark := ""
		if mailbox.isNotFinished {
			mark = "*"
		}
		texts = append(texts, fmt.Sprintf("%s:%d%s", mailbox.name, mailbox.sizeMB, mark))
	}
	vacations, err := fixture.service.vacationsOf(ctx, domain)
	if err != nil {
		fixture.t.Fatal(err)
	}
	text := strings.Join(texts, " ")
	if len(vacations) > 0 {
		var names []string
		for _, vacation := range vacations {
			names = append(names, vacation.name)
		}
		text += " vacations:" + strings.Join(names, " ")
	}
	return text
}

func (fixture *fixture) wantRows(domain, want string) {
	fixture.t.Helper()
	if got := fixture.rows(domain); got != want {
		fixture.t.Errorf("the mail rows of %s are %q, want %q", domain, got, want)
	}
}

func (fixture *fixture) wantAsked(want ...string) {
	fixture.t.Helper()
	fixture.rootService.lock.Lock()
	got := strings.Join(fixture.rootService.asked, ", ")
	fixture.rootService.lock.Unlock()
	if got != strings.Join(want, ", ") {
		fixture.t.Errorf("the root service was asked\n%q, want\n%q", got, strings.Join(want, ", "))
	}
}

func (fixture *fixture) forgetAsked() {
	fixture.rootService.lock.Lock()
	defer fixture.rootService.lock.Unlock()
	fixture.rootService.asked = nil
}

// wantRefusedAt wants a refusal to show at this field, or above the form for "", that says this.
func wantRefusedAt(t *testing.T, err error, field, says string) {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != field || fieldError.Message != says {
		t.Errorf("the answer is %v, want a refusal at the field %q that says %q", err, field, says)
	}
}

// fieldErrorOf is the refusal an answer is, or nil.
func fieldErrorOf(err error) *accounts.FieldError {
	var fieldError *accounts.FieldError
	if errors.As(err, &fieldError) {
		return fieldError
	}
	return nil
}

// wantFailedWith wants a job that stopped at a step with this sentence for the page.
func wantFailedWith(t *testing.T, err error, reason string) {
	t.Helper()
	var failed *sites.FailedError
	if !errors.As(err, &failed) || failed.Reason != reason {
		t.Errorf("the answer is %v, want a failed job that says %q", err, reason)
	}
}

// watcher writes down what the jobs tell it, as Activity would show it: "subject: step; step".
// stopAt is the position of a step it does not let start; -1: none.
type watcher struct {
	told   []string
	stopAt int
}

func newWatcher() *watcher {
	return &watcher{stopAt: -1}
}

func (watcher *watcher) Begin(ctx context.Context, subject string, steps []string) {
	watcher.told = append(watcher.told, subject+": "+strings.Join(steps, "; "))
}

func (watcher *watcher) StepStarts(ctx context.Context, position int) bool {
	return position != watcher.stopAt
}

func (watcher *watcher) StepEnded(ctx context.Context, position int, output []string, hasFailed bool) {
}

func (watcher *watcher) End(ctx context.Context, hasFailed bool) {}

func (watcher *watcher) jobs() string {
	return strings.Join(watcher.told, " | ")
}
