package certificates

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/pem"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/certrules"
	"serverpanel/internal/ips"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

var (
	ctx = context.Background()
	// now is the moment of every test, and the server's clock for the certificates they make.
	now = time.Date(2026, time.December, 12, 12, 0, 0, 0, time.UTC)

	noAnswer = errors.New("the socket closed")
)

const (
	sally       = "sally"
	sallyDomain = "sally.example.org"
	otherDomain = "other.example.org"
)

// sallyNames are the names sally's domain answers on.
var sallyNames = []string{sallyDomain, "www." + sallyDomain, "blog." + sallyDomain}

// rootStandIn is the root service: it writes down what it was asked, and answers each operation
// with what a test set, or fails it with failures.
type rootStandIn struct {
	asked     []string
	failures  map[rootapi.Operation]error
	facts     rootapi.CertificateFacts
	stored    rootapi.StoredCertificate
	request   string
	read      rootapi.SiteCertificate
	keptPairs rootapi.ServerCertificates
	// sentTexts are the texts of store_certificate and store_ca_certificates.
	sentTexts []string
	subjects  []rootapi.SubjectFields
	// requestedNames are the names of each request_certificate.
	requestedNames [][]string
	// serverFacts are what request_server_certificate answers for each pair.
	serverFacts map[string]rootapi.CertificateFacts
}

// failure answers an operation as the root service does when it is failed: a refusal carries its
// reason as the last line of the output.
func (fake *rootStandIn) failure(operation rootapi.Operation) ([]string, error) {
	fake.asked = append(fake.asked, string(operation))
	err := fake.failures[operation]
	var refused *rootapi.RefusedError
	if errors.As(err, &refused) {
		return []string{"checked the request", "the reason of " + string(operation)}, err
	}
	return nil, err
}

func (fake *rootStandIn) KeepServerCertificate(ctx context.Context, fields rootapi.ServerCertificateFields) (rootapi.ServerCertificates, []string, error) {
	output, err := fake.failure(rootapi.KeepServerCertificate)
	fake.asked[len(fake.asked)-1] += " " + fields.Hostname
	return fake.keptPairs, output, err
}

func (fake *rootStandIn) MakeSelfSignedCertificate(ctx context.Context, fields rootapi.SubjectFields) (rootapi.CertificateFacts, []string, error) {
	fake.subjects = append(fake.subjects, fields)
	output, err := fake.failure(rootapi.MakeSelfSignedCertificate)
	return fake.facts, output, err
}

func (fake *rootStandIn) MakeCertificateRequest(ctx context.Context, fields rootapi.SubjectFields) (rootapi.CertificateRequest, []string, error) {
	fake.subjects = append(fake.subjects, fields)
	output, err := fake.failure(rootapi.MakeCertificateRequest)
	return rootapi.CertificateRequest{Text: fake.request}, output, err
}

func (fake *rootStandIn) StoreCertificate(ctx context.Context, fields rootapi.CertificateTextFields) (rootapi.StoredCertificate, []string, error) {
	fake.sentTexts = append(fake.sentTexts, fields.Text)
	output, err := fake.failure(rootapi.StoreCertificate)
	return fake.stored, output, err
}

func (fake *rootStandIn) StoreCACertificates(ctx context.Context, fields rootapi.CertificateTextFields) (rootapi.CertificateFacts, []string, error) {
	fake.sentTexts = append(fake.sentTexts, fields.Text)
	output, err := fake.failure(rootapi.StoreCACertificates)
	return fake.facts, output, err
}

func (fake *rootStandIn) RemoveCertificate(ctx context.Context, fields rootapi.RemoveCertificateFields) ([]string, error) {
	output, err := fake.failure(rootapi.RemoveCertificate)
	fake.asked[len(fake.asked)-1] += fmt.Sprintf(" %s with request %t", fields.Domain, fields.WithRequest)
	return output, err
}

func (fake *rootStandIn) ReadCertificate(ctx context.Context, fields rootapi.DomainFields) (rootapi.SiteCertificate, error) {
	_, err := fake.failure(rootapi.ReadCertificate)
	fake.asked[len(fake.asked)-1] += " " + fields.Domain
	return fake.read, err
}

func (fake *rootStandIn) RequestCertificate(ctx context.Context, fields rootapi.RequestCertificateFields) (rootapi.CertificateFacts, []string, error) {
	fake.requestedNames = append(fake.requestedNames, fields.Names)
	output, err := fake.failure(rootapi.RequestCertificate)
	if err == nil {
		output = []string{"requesting certificate for " + strings.Join(fields.Names, ", ")}
	}
	return fake.facts, output, err
}

func (fake *rootStandIn) RequestServerCertificate(ctx context.Context, fields rootapi.RequestServerCertificateFields) (rootapi.CertificateFacts, []string, error) {
	output, err := fake.failure(rootapi.RequestServerCertificate)
	fake.asked[len(fake.asked)-1] += " " + fields.Hostname + " " + fields.Pair
	if err == nil {
		output = []string{"requesting certificate for " + fields.Hostname}
	}
	return fake.serverFacts[fields.Pair], output, err
}

func (fake *rootStandIn) ReloadWebServer(ctx context.Context) ([]string, error) {
	return fake.failure(rootapi.ReloadWebServer)
}

// domainsStandIn is package sites: its domains, the names of each, and a change of pair that
// writes the site when the domain is to name another pair and reloads, as sites does.
type domainsStandIn struct {
	rootService  *rootStandIn
	domains      map[string]sites.Domain
	names        map[string][]string
	reloadFailed bool
	forgotten    []string
	// pointingHere are the names that point at the account's address, accountAddress, or, for the
	// hostname, at an address of the server.
	pointingHere []string
	// withoutSSL are the accounts without the SSL limit, whose sites are not served on port 443,
	// and keptOut those whose sites are served as suspended.
	withoutSSL []string
	keptOut    []string
}

const accountAddress = "203.0.113.11"

func (fake *domainsStandIn) Finished(ctx context.Context, owner accounts.Account, name string) (sites.Domain, error) {
	domain, isThere := fake.domains[name]
	if !isThere || domain.Username != owner.Username {
		return sites.Domain{}, accounts.ErrNotAllowed
	}
	if domain.NotFinished {
		return sites.Domain{}, &accounts.FieldError{Message: name + " is not finished: it can only be deleted."}
	}
	return domain, nil
}

func (fake *domainsStandIn) NamesOf(ctx context.Context, domain sites.Domain) ([]string, error) {
	return fake.names[domain.Name], nil
}

func (fake *domainsStandIn) RunAlone(ctx context.Context, job func(ctx context.Context) error) error {
	return job(ctx)
}

func (fake *domainsStandIn) ChangePair(ctx context.Context, watcher steps.Watcher, domain sites.Domain, certificate string, before, after []steps.Step) error {
	list := slices.Clone(before)
	if certificate != domain.Certificate {
		list = append(list, steps.Step{Phrase: "Write web server configuration", Run: func(ctx context.Context) ([]string, error) {
			fake.rootService.asked = append(fake.rootService.asked, "write-site "+certificate)
			return nil, nil
		}})
	}
	list = append(list, steps.Step{Phrase: "Reload web server", Run: func(ctx context.Context) ([]string, error) {
		fake.rootService.asked = append(fake.rootService.asked, "reload-web")
		if fake.reloadFailed {
			return nil, &rootapi.RefusedError{Reason: "the web server did not accept its configuration"}
		}
		domain.Certificate = certificate
		fake.domains[domain.Name] = domain
		return nil, nil
	}})
	return sites.RunSteps(ctx, watcher, domain.Name, append(list, after...)...)
}

func (fake *domainsStandIn) NamesPointingHere(ctx context.Context, owner accounts.Account, names []string) ([]string, string, error) {
	var here []string
	for _, name := range names {
		if slices.Contains(fake.pointingHere, name) {
			here = append(here, name)
		}
	}
	return here, accountAddress, nil
}

func (fake *domainsStandIn) PointsAtServer(ctx context.Context, name string) (bool, error) {
	return slices.Contains(fake.pointingHere, name), nil
}

func (fake *domainsStandIn) HTTPSOwner(ctx context.Context, username string) (accounts.Account, bool, error) {
	if slices.Contains(fake.withoutSSL, username) {
		return accounts.Account{}, false, nil
	}
	return accounts.Account{Username: username, Limits: accounts.Limits{SSL: true}}, !slices.Contains(fake.keptOut, username), nil
}

func (fake *domainsStandIn) ServeOwnPairAfter(ctx context.Context, watcher steps.Watcher, owner accounts.Account, name string, before []steps.Step) error {
	domain, err := fake.Finished(ctx, owner, name)
	if err != nil {
		return err
	}
	domain.Certificate = rootapi.CertificateServer
	return fake.ChangePair(ctx, watcher, domain, rootapi.CertificateOwn, before, nil)
}

func (fake *domainsStandIn) ForgetOwnPair(ctx context.Context, name string) error {
	fake.forgotten = append(fake.forgotten, name)
	domain := fake.domains[name]
	domain.Certificate = rootapi.CertificateServer
	fake.domains[name] = domain
	return nil
}

// watcher writes down the steps of each job and how the job ended.
type watcher struct {
	steps     []string
	hasFailed bool
}

func (watcher *watcher) Begin(ctx context.Context, subject string, steps []string) {
	watcher.steps = append(watcher.steps, steps...)
}
func (watcher *watcher) StepStarts(ctx context.Context, position int) bool { return true }
func (watcher *watcher) StepEnded(ctx context.Context, position int, output []string, hasFailed bool) {
}
func (watcher *watcher) End(ctx context.Context, hasFailed bool) { watcher.hasFailed = hasFailed }

// fixture is the service on a database of its own, with the account sally and her finished
// domain, which serves the server's pair.
type fixture struct {
	t           *testing.T
	database    *sql.DB
	rootService *rootStandIn
	domains     *domainsStandIn
	service     *Service
	panelReads  int
}

func newFixture(t *testing.T, hostname string) *fixture {
	t.Helper()
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := accounts.NewStore(ctx, database); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchema(ctx, database, settings.Schema); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, ips.Schema, sites.Schema, sites.CertificateSchema, Schema); err != nil {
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
	fixture := &fixture{t: t, database: database, rootService: &rootStandIn{failures: map[rootapi.Operation]error{}}}
	fixture.domains = &domainsStandIn{
		rootService: fixture.rootService,
		domains:     map[string]sites.Domain{sallyDomain: {Name: sallyDomain, Username: sally, Certificate: rootapi.CertificateServer}},
		names:       map[string][]string{sallyDomain: sallyNames},
	}
	fixture.service = New(database, fixture.rootService, settingsStore, fixture.domains, func() time.Time { return now },
		func() error { fixture.panelReads++; return nil })
	fixture.exec(`INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
			package_name, suspended, not_finished, sessions_count_from)
		VALUES (?, 'user', ?, 'sally@example.com', '', '{}', '', '', 0, 0, 0)`, sally, sally)
	fixture.exec(`INSERT INTO domains (name, username, suspended, not_finished, memory_mb, upload_mb, run_seconds, opcache, show_errors)
		VALUES (?, ?, 0, 0, 128, 10, 30, 1, 0)`, sallyDomain, sally)
	return fixture
}

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

func (fixture *fixture) row() Row {
	fixture.t.Helper()
	row, err := fixture.service.RowOf(ctx, sallyDomain)
	if err != nil {
		fixture.t.Fatal(err)
	}
	return row
}

func (fixture *fixture) served() string {
	return fixture.domains.domains[sallyDomain].Certificate
}

func (fixture *fixture) wantAsked(want ...string) {
	fixture.t.Helper()
	if !slices.Equal(fixture.rootService.asked, want) {
		fixture.t.Errorf("the root service was asked\n%q, want\n%q", fixture.rootService.asked, want)
	}
	fixture.rootService.asked = nil
}

func sallyAccount() accounts.Account {
	return accounts.Account{Username: sally}
}

func validSubject() certrules.Subject {
	return certrules.Subject{
		Country: "nl", State: "Noord-Holland", City: "Amsterdam", Company: "Example BV",
		CommonName: "www." + sallyDomain, Email: "sally@example.net",
	}
}

func factsWith(fingerprint string, authorityCount int) rootapi.CertificateFacts {
	return rootapi.CertificateFacts{
		Fingerprint: fingerprint, IssuedBy: "Some Authority", Names: []string{sallyDomain, "www." + sallyDomain},
		ValidFromUnix: now.Add(-time.Hour).Unix(), ValidUntilUnix: now.Add(90 * 24 * time.Hour).Unix(), AuthorityCount: authorityCount,
	}
}

func wantFieldError(t *testing.T, err error, field, message string) {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != field || (message != "" && fieldError.Message != message) {
		t.Errorf("got %v, want the field %q refused with %q", err, field, message)
	}
}

// newKeyAndCertificate is a key and a certificate it signed itself for the names, valid at now.
func newKeyAndCertificate(t *testing.T, names ...string) (*ecdsa.PrivateKey, string) {
	t.Helper()
	key, err := certrules.NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := certrules.NewSelfSigned(key, pkix.Name{CommonName: names[0]}, names, nil, now, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func pastedText(t *testing.T, names ...string) string {
	t.Helper()
	key, certificate := newKeyAndCertificate(t, names...)
	keyFile, err := certrules.KeyFile(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(keyFile) + certificate
}

// Rule: keep_server_certificate is sent with the saved hostname, or empty while there is none, as
// one job with one step; the facts of the server's pair are noted; and panel-web reads its pair
// again after it was done and not otherwise.
func TestKeepServerCertificateSendsTheHostnameAndReadsThePanelsPairAgain(t *testing.T) {
	for _, hostname := range []string{"web-01.example.net", ""} {
		fixture := newFixture(t, hostname)
		fixture.rootService.keptPairs.Server.Facts = factsWith("server", 0)
		told := &watcher{}

		if err := fixture.service.KeepServerCertificate(ctx, told); err != nil {
			t.Fatal(err)
		}

		fixture.wantAsked("keep_server_certificate " + hostname)
		if !slices.Equal(told.steps, []string{keepPhrase}) || told.hasFailed {
			t.Errorf("the job had the steps %q and failed %v", told.steps, told.hasFailed)
		}
		if fixture.panelReads != 1 {
			t.Errorf("the panel's pair was read %d times, want once", fixture.panelReads)
		}
		if facts, isKnown, err := fixture.service.serversPair(ctx); err != nil || !isKnown || facts.Fingerprint != "server" {
			t.Errorf("noted the server's pair as %+v, known %v: %v", facts, isKnown, err)
		}
	}

	fixture := newFixture(t, "web-01.example.net")
	fixture.rootService.failures[rootapi.KeepServerCertificate] = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	told := &watcher{}
	if err := fixture.service.KeepServerCertificate(ctx, told); err == nil || !told.hasFailed {
		t.Errorf("a refusal gave %v, failed %v", err, told.hasFailed)
	}
	if fixture.panelReads != 0 {
		t.Error("the panel's pair was read again after a refusal")
	}
	if _, isKnown, _ := fixture.service.serversPair(ctx); isKnown {
		t.Error("a refused keep noted the server's pair")
	}

	unreadable := errors.New("the panel's pair does not load")
	fixture.rootService.failures = map[rootapi.Operation]error{}
	fixture.service.readPanelPair = func() error { return unreadable }
	if err := fixture.service.KeepServerCertificate(ctx, nil); !errors.Is(err, unreadable) {
		t.Errorf("a pair that does not load gave %v, want the job failed with it", err)
	}
}

// Rule: each field of "Create a certificate" is held to its rule at its own field before the root
// service is asked, the country may be typed in small letters, and the common name must be one
// of the domain's names.
func TestCreateChecksEachFieldOfTheSubject(t *testing.T) {
	tests := []struct {
		field  string
		change func(*certrules.Subject)
	}{
		{FieldCountry, func(subject *certrules.Subject) { subject.Country = "NLD" }},
		{FieldState, func(subject *certrules.Subject) { subject.State = "" }},
		{FieldCity, func(subject *certrules.Subject) { subject.City = strings.Repeat("é", 33) }},
		{FieldCompany, func(subject *certrules.Subject) { subject.Company = "Example\nBV" }},
		{FieldDivision, func(subject *certrules.Subject) { subject.Division = strings.Repeat("a", 65) }},
		{FieldCommonName, func(subject *certrules.Subject) { subject.CommonName = "shop." + sallyDomain }},
		{FieldEmail, func(subject *certrules.Subject) { subject.Email = "sally" }},
	}
	for _, test := range tests {
		fixture := newFixture(t, "")
		subject := validSubject()
		test.change(&subject)
		wantFieldError(t, fixture.service.CreateSelfSigned(ctx, sallyAccount(), sallyDomain, subject, nil), test.field, "")
		wantFieldError(t, fixture.service.CreateRequest(ctx, sallyAccount(), sallyDomain, subject, nil), test.field, "")
		fixture.wantAsked()
	}

	fixture := newFixture(t, "")
	fixture.rootService.facts = factsWith("made", 0)
	if err := fixture.service.CreateSelfSigned(ctx, sallyAccount(), sallyDomain, validSubject(), nil); err != nil {
		t.Fatal(err)
	}
	if sent := fixture.rootService.subjects[0]; sent.Country != "NL" || sent.Domain != sallyDomain || sent.Username != sally {
		t.Errorf("sent %+v", sent)
	}
	if err := fixture.service.CreateSelfSigned(ctx, accounts.Account{Username: "bob12"}, sallyDomain, validSubject(), nil); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("another account's domain gave %v", err)
	}
}

// Rule: a self-signed certificate is stored, then the site is written for the domain's own pair
// and reloaded; the row notes the pair once it is stored, and the domain names it once the web
// server loaded it.
func TestCreateSelfSignedServesThePairAfterTheReload(t *testing.T) {
	fixture := newFixture(t, "")
	fixture.rootService.facts = factsWith("made", 0)
	fixture.domains.reloadFailed = true

	err := fixture.service.CreateSelfSigned(ctx, sallyAccount(), sallyDomain, validSubject(), nil)

	var failed *sites.FailedError
	if !errors.As(err, &failed) {
		t.Fatalf("a failed reload gave %v", err)
	}
	fixture.wantAsked("make_self_signed_certificate", "write-site own", "reload-web")
	if row := fixture.row(); row.Source != SourceSelfSigned || row.Facts.Fingerprint != "made" || fixture.served() != rootapi.CertificateServer {
		t.Errorf("after a failed reload the row is %+v and the domain serves %q", row, fixture.served())
	}

	fixture.domains.reloadFailed = false
	told := &watcher{}
	if err := fixture.service.CreateSelfSigned(ctx, sallyAccount(), sallyDomain, validSubject(), told); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("make_self_signed_certificate", "write-site own", "reload-web")
	if fixture.served() != rootapi.CertificateOwn {
		t.Errorf("the domain serves %q", fixture.served())
	}
	if want := []string{"Create a self-signed certificate", "Write web server configuration", "Reload web server"}; !slices.Equal(told.steps, want) {
		t.Errorf("the job had the steps %q", told.steps)
	}

	if err := fixture.service.CreateSelfSigned(ctx, sallyAccount(), sallyDomain, validSubject(), nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("make_self_signed_certificate", "reload-web")
}

// Rule: when the root service refuses to store, the form shows its reason, nothing is noted and
// the site is not written; a refusal that is no refusal of the request fails the job.
func TestARefusedStoreShowsTheRootServicesReason(t *testing.T) {
	fixture := newFixture(t, "")
	fixture.rootService.failures[rootapi.MakeSelfSignedCertificate] = &rootapi.RefusedError{Reason: rootapi.CodeInvalid}

	err := fixture.service.CreateSelfSigned(ctx, sallyAccount(), sallyDomain, validSubject(), nil)

	wantFieldError(t, err, "", "the reason of make_self_signed_certificate")
	fixture.wantAsked("make_self_signed_certificate")
	if row := fixture.row(); row.HasPair() || fixture.served() != rootapi.CertificateServer {
		t.Errorf("a refused store left the row %+v and the domain serving %q", row, fixture.served())
	}

	fixture.rootService.failures[rootapi.MakeSelfSignedCertificate] = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	var failed *sites.FailedError
	if err := fixture.service.CreateSelfSigned(ctx, sallyAccount(), sallyDomain, validSubject(), nil); !errors.As(err, &failed) {
		t.Errorf("a failure of the root service gave %v", err)
	}
}

// Rule: after a store that got no answer the store is read once; another pair than the noted one
// means it was stored and the job goes on, the same pair means it failed.
func TestAStoreWithoutAnAnswerGoesByTheFingerprint(t *testing.T) {
	fixture := newFixture(t, "")
	fixture.rootService.failures[rootapi.MakeSelfSignedCertificate] = noAnswer
	fixture.rootService.read = rootapi.SiteCertificate{HasPair: true, Facts: factsWith("read back", 0)}

	if err := fixture.service.CreateSelfSigned(ctx, sallyAccount(), sallyDomain, validSubject(), nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("make_self_signed_certificate", "read_certificate "+sallyDomain, "write-site own", "reload-web")
	if row := fixture.row(); row.Source != SourceSelfSigned || row.Facts.Fingerprint != "read back" {
		t.Errorf("the row is %+v", row)
	}

	var failed *sites.FailedError
	if err := fixture.service.CreateSelfSigned(ctx, sallyAccount(), sallyDomain, validSubject(), nil); !errors.As(err, &failed) {
		t.Errorf("the same pair read back gave %v", err)
	}
	fixture.wantAsked("make_self_signed_certificate", "read_certificate "+sallyDomain)
}

// Rule: a certificate request is noted with its text and day, in place of one that waited, and
// nothing the domain serves changes.
func TestCreateRequestNotesTheRequestAlone(t *testing.T) {
	fixture := newFixture(t, "")
	for _, text := range []string{"first request", "second request"} {
		fixture.rootService.request = text
		if err := fixture.service.CreateRequest(ctx, sallyAccount(), sallyDomain, validSubject(), nil); err != nil {
			t.Fatal(err)
		}
		fixture.wantAsked("make_certificate_request")
		if row := fixture.row(); row.RequestText != text || !row.RequestMade.Equal(now) || row.HasPair() {
			t.Errorf("the row is %+v", row)
		}
	}
	if fixture.served() != rootapi.CertificateServer {
		t.Errorf("a request has the domain serve %q", fixture.served())
	}
}

// Rule: a pasted text is checked by the rules of the paste before the root service is asked,
// and a refusal at the box quotes nothing of the text.
func TestStorePastedChecksTheTextFirst(t *testing.T) {
	fixture := newFixture(t, "")
	tests := map[string]string{
		"no key":          strings.SplitAfter(pastedText(t, sallyDomain), "-----END PRIVATE KEY-----\n")[1],
		"another name":    pastedText(t, "shop."+sallyDomain),
		"text in between": "hello\n" + pastedText(t, sallyDomain),
	}
	for about, text := range tests {
		_, err := fixture.service.StorePasted(ctx, sallyAccount(), sallyDomain, text, nil)
		wantFieldError(t, err, FieldText, "")
		var fieldError *accounts.FieldError
		if errors.As(err, &fieldError) && strings.Contains(text, fieldError.Message) {
			t.Errorf("%s: the refusal %q quotes the text", about, fieldError.Message)
		}
	}
	fixture.wantAsked()
}

// Rule: a pasted pair is stored and served; a certificate alone for the waiting request's key is
// taken and the request is gone from the row; CA certificates of the old pair that are dropped
// are said.
func TestStorePasted(t *testing.T) {
	fixture := newFixture(t, "")
	text := pastedText(t, sallyDomain)
	fixture.rootService.stored = rootapi.StoredCertificate{Facts: factsWith("pasted", 1)}

	if _, err := fixture.service.StorePasted(ctx, sallyAccount(), sallyDomain, text, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("store_certificate", "write-site own", "reload-web")
	if row := fixture.row(); row.Source != SourcePasted || row.Facts.Fingerprint != "pasted" || fixture.served() != rootapi.CertificateOwn {
		t.Errorf("the row is %+v and the domain serves %q", row, fixture.served())
	}
	if !slices.Equal(fixture.rootService.sentTexts, []string{text}) {
		t.Error("the text sent is not the one pasted")
	}

	key, certificate := newKeyAndCertificate(t, "www."+sallyDomain)
	request, err := certrules.NewRequest(key, pkix.Name{}, []string{"www." + sallyDomain}, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.noteRequest(ctx, sallyDomain, string(request), now); err != nil {
		t.Fatal(err)
	}
	fixture.rootService.stored = rootapi.StoredCertificate{Facts: factsWith("for the request", 0), IsForRequest: true}

	authoritiesDropped, err := fixture.service.StorePasted(ctx, sallyAccount(), sallyDomain, certificate, nil)

	if err != nil {
		t.Fatal(err)
	}
	if row := fixture.row(); row.HasRequest() || row.Facts.Fingerprint != "for the request" || !authoritiesDropped {
		t.Errorf("the row is %+v, the CA certificates dropped %v", row, authoritiesDropped)
	}
}

// Rule: a pair a restore stored is followed as a paste is: the row notes it as pasted, the site
// serves its own pair and the web server reloads; a request it stored is noted and nothing else
// is asked.
func TestKeepRestored(t *testing.T) {
	fixture := newFixture(t, "")
	restored := rootapi.RestoredCertificate{Domain: sallyDomain, HasPair: true, Facts: factsWith("restored", 0)}
	if err := fixture.service.KeepRestored(ctx, sallyAccount(), sallyDomain, restored, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("write-site own", "reload-web")
	if row := fixture.row(); row.Source != SourcePasted || row.Facts.Fingerprint != "restored" || fixture.served() != rootapi.CertificateOwn {
		t.Errorf("the row is %+v and the domain serves %q", row, fixture.served())
	}

	key, _ := newKeyAndCertificate(t, "www."+sallyDomain)
	request, err := certrules.NewRequest(key, pkix.Name{}, []string{"www." + sallyDomain}, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.KeepRestored(ctx, sallyAccount(), sallyDomain, rootapi.RestoredCertificate{Domain: sallyDomain, Request: string(request)}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked()
	if row := fixture.row(); !row.HasRequest() || row.Facts.Fingerprint != "restored" {
		t.Errorf("the row is %+v, want the request noted beside the pair", row)
	}
	if err := fixture.service.KeepRestored(ctx, accounts.Account{Username: "bob"}, sallyDomain, restored, nil); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("another account's domain answered %v", err)
	}
}

// Rule: "CA root certificate" is for a pasted pair alone; unticked it sends no text, ticked with
// an empty box it is refused, and the root service's missing pair is said as such.
func TestStoreAuthorities(t *testing.T) {
	fixture := newFixture(t, "")
	if err := fixture.service.StoreAuthorities(ctx, sallyAccount(), sallyDomain, true, "CA", nil); !errors.Is(err, ErrAuthoritiesWithoutPaste) {
		t.Errorf("a domain without a pasted pair gave %v", err)
	}
	if err := fixture.service.notePair(ctx, sallyDomain, SourcePasted, factsWith("pasted", 0)); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.StoreAuthorities(ctx, sallyAccount(), sallyDomain, true, " \n", nil); !errors.Is(err, errNoAuthoritiesPasted) {
		t.Errorf("an empty box gave %v", err)
	}
	fixture.wantAsked()

	fixture.rootService.facts = factsWith("pasted", 0)
	if err := fixture.service.StoreAuthorities(ctx, sallyAccount(), sallyDomain, false, "ignored", nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("store_ca_certificates", "reload-web")
	if !slices.Equal(fixture.rootService.sentTexts, []string{""}) {
		t.Errorf("unticked sent %q", fixture.rootService.sentTexts)
	}

	fixture.rootService.facts = factsWith("pasted", 2)
	if err := fixture.service.StoreAuthorities(ctx, sallyAccount(), sallyDomain, true, "CA", nil); err != nil {
		t.Fatal(err)
	}
	if row := fixture.row(); row.Facts.AuthorityCount != 2 {
		t.Errorf("the row notes %d CA certificates", row.Facts.AuthorityCount)
	}

	fixture.rootService.failures[rootapi.StoreCACertificates] = &rootapi.RefusedError{Reason: rootapi.CodeMissing}
	if err := fixture.service.StoreAuthorities(ctx, sallyAccount(), sallyDomain, true, "CA", nil); !errors.Is(err, ErrAuthoritiesWithoutPaste) {
		t.Errorf("a missing pair gave %v", err)
	}
	fixture.rootService.failures[rootapi.StoreCACertificates] = &rootapi.RefusedError{Reason: rootapi.CodeInvalid}
	err := fixture.service.StoreAuthorities(ctx, sallyAccount(), sallyDomain, true, "CA", nil)
	wantFieldError(t, err, FieldText, "the reason of store_ca_certificates")
}

// Rule: going back to the server's certificate writes the site for it and reloads, and only then
// removes the domain's pair; a waiting request stays.
func TestUseServersCertificate(t *testing.T) {
	fixture := newFixture(t, "")
	fixture.domains.domains[sallyDomain] = sites.Domain{Name: sallyDomain, Username: sally, Certificate: rootapi.CertificateOwn}
	if err := fixture.service.notePair(ctx, sallyDomain, SourcePasted, factsWith("pasted", 0)); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.noteRequest(ctx, sallyDomain, "waiting", now); err != nil {
		t.Fatal(err)
	}
	fixture.domains.reloadFailed = true
	if err := fixture.service.UseServersCertificate(ctx, sallyAccount(), sallyDomain, nil); err == nil {
		t.Fatal("a failed reload went through")
	}
	fixture.wantAsked("write-site server", "reload-web")
	if !fixture.row().HasPair() {
		t.Error("a failed reload removed the pair")
	}

	fixture.domains.reloadFailed = false
	if err := fixture.service.UseServersCertificate(ctx, sallyAccount(), sallyDomain, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("write-site server", "reload-web", "remove_certificate "+sallyDomain+" with request false")
	if row := fixture.row(); row.HasPair() || row.RequestText != "waiting" || fixture.served() != rootapi.CertificateServer {
		t.Errorf("the row is %+v and the domain serves %q", row, fixture.served())
	}
}

// Rule: the server's certificate is refused while the domain sends its site to https, and nothing
// is asked of the root service.
func TestUseServersCertificateRefusedWhileTheSiteGoesToHTTPS(t *testing.T) {
	fixture := newFixture(t, "")
	fixture.domains.domains[sallyDomain] = sites.Domain{Name: sallyDomain, Username: sally, Certificate: rootapi.CertificateOwn, HTTPSRedirect: 301}
	if err := fixture.service.notePair(ctx, sallyDomain, SourcePasted, factsWith("pasted", 0)); err != nil {
		t.Fatal(err)
	}

	err := fixture.service.UseServersCertificate(ctx, sallyAccount(), sallyDomain, nil)

	if err != ErrHTTPSRedirectFirst {
		t.Errorf("got %v, want %v", err, ErrHTTPSRedirectFirst)
	}
	fixture.wantAsked()
	if !fixture.row().HasPair() {
		t.Error("the refusal removed the pair")
	}
}

// Rule: the status is the first that holds of Expired, Wrong name, Self-signed and Valid.
func TestStatusOf(t *testing.T) {
	valid := factsWith("valid", 0)
	expired := valid
	expired.ValidUntilUnix = now.Unix()
	wrongName := valid
	wrongName.Names = []string{"www." + sallyDomain}
	wildcard := valid
	wildcard.Names = []string{"*.example.org"}
	selfSigned := valid
	selfSigned.IsSelfSigned = true
	selfSignedWrongName := wrongName
	selfSignedWrongName.IsSelfSigned = true
	expiredSelfSigned := expired
	expiredSelfSigned.IsSelfSigned = true
	tests := []struct {
		facts rootapi.CertificateFacts
		want  string
	}{
		{valid, StatusValid}, {expired, StatusExpired}, {wrongName, StatusWrongName}, {wildcard, StatusValid},
		{selfSigned, StatusSelfSigned}, {selfSignedWrongName, StatusWrongName}, {expiredSelfSigned, StatusExpired},
	}
	for _, test := range tests {
		if got := statusOf(sallyDomain, test.facts, false, now); got != test.want {
			t.Errorf("%+v has the status %q, want %q", test.facts, got, test.want)
		}
	}
}

// Rule: "SSL certificates" shows the pair the domain serves: the server's for a domain that
// serves it, by this server while it signed itself, and else the domain's own, with the choice by
// where it came from and the names it does not cover.
func TestCurrentOf(t *testing.T) {
	fixture := newFixture(t, "web-01.example.net")
	current, err := fixture.service.CurrentOf(ctx, fixture.domains.domains[sallyDomain])
	if err != nil {
		t.Fatal(err)
	}
	if current.IsKnown || current.Status != "" || current.Choice != ChoiceServers {
		t.Errorf("before the server's pair was kept: %+v", current)
	}

	serversPair := rootapi.CertificateFacts{Fingerprint: "server", Names: []string{"web-01.example.net"}, ValidUntilUnix: now.Add(time.Hour).Unix(), IsSelfSigned: true}
	fixture.rootService.keptPairs.Server.Facts = serversPair
	if err := fixture.service.KeepServerCertificate(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.notePair(ctx, sallyDomain, SourceSelfSigned, factsWith("own", 0)); err != nil {
		t.Fatal(err)
	}
	current, err = fixture.service.CurrentOf(ctx, fixture.domains.domains[sallyDomain])
	if err != nil {
		t.Fatal(err)
	}
	if current.Served.Fingerprint != "server" || current.Status != StatusWrongName || !current.IsByThisServer || current.Choice != ChoiceServers {
		t.Errorf("a domain that serves the server's pair shows %+v", current)
	}

	fixture.domains.domains[sallyDomain] = sites.Domain{Name: sallyDomain, Username: sally, Certificate: rootapi.CertificateOwn}
	for source, choice := range map[string]string{SourceSelfSigned: ChoiceSelfSigned, SourcePasted: ChoicePasted, SourceLetsEncrypt: ChoiceLetsEncrypt} {
		if err := fixture.service.notePair(ctx, sallyDomain, source, factsWith("own", 0)); err != nil {
			t.Fatal(err)
		}
		current, err = fixture.service.CurrentOf(ctx, fixture.domains.domains[sallyDomain])
		if err != nil {
			t.Fatal(err)
		}
		if current.Choice != choice || current.Served.Fingerprint != "own" || current.IsByThisServer != (source == SourceSelfSigned) {
			t.Errorf("a pair from %s shows %+v", source, current)
		}
		if !slices.Equal(current.NotCovered, []string{"blog." + sallyDomain}) || current.Status != StatusValid {
			t.Errorf("not covered %q, status %q", current.NotCovered, current.Status)
		}
	}
}

// Rule: when the panel starts, a row whose pair is gone loses its facts and the domain goes back
// to the server's certificate; a pair with another fingerprint is taken; the request is as the
// store holds it.
func TestBringInStep(t *testing.T) {
	fixture := newFixture(t, "")
	fixture.domains.domains[sallyDomain] = sites.Domain{Name: sallyDomain, Username: sally, Certificate: rootapi.CertificateOwn}
	if err := fixture.service.notePair(ctx, sallyDomain, SourcePasted, factsWith("noted", 0)); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.noteRequest(ctx, sallyDomain, "noted request", now); err != nil {
		t.Fatal(err)
	}
	fixture.rootService.read = rootapi.SiteCertificate{HasPair: true, Facts: factsWith("in the store", 0)}

	if err := fixture.service.BringInStep(ctx, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("keep_server_certificate ", "read_certificate "+sallyDomain)
	if row := fixture.row(); row.Facts.Fingerprint != "in the store" || row.Source != SourcePasted || row.HasRequest() {
		t.Errorf("the row is %+v", row)
	}

	fixture.rootService.read = rootapi.SiteCertificate{}
	if err := fixture.service.BringInStep(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if row := fixture.row(); row.HasPair() || !slices.Equal(fixture.domains.forgotten, []string{sallyDomain}) {
		t.Errorf("the row is %+v and the domains forgotten %q", row, fixture.domains.forgotten)
	}
}
