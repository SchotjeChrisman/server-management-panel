package dns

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
	"serverpanel/internal/dnsrules"
	"serverpanel/internal/ips"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
)

var ctx = context.Background()

// The operations of the stand-in root service, as a test names the one that fails.
const (
	writeZones       = "write"
	removeZones      = "remove"
	reloadNameServer = "reload"
)

// fakeRootService stands in for the root service: it writes down what it was asked and fails
// where a test says so.
type fakeRootService struct {
	lock  sync.Mutex
	asked []string
	// written is the last write_zones request of each domain.
	written map[string]rootapi.ZonesFields
	// failures holds what an operation answers instead of done.
	failures map[string]error
}

func (fake *fakeRootService) answer(operation string, details ...string) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, strings.Join(append([]string{operation}, details...), " "))
	return nil, fake.failures[operation]
}

func (fake *fakeRootService) WriteZones(ctx context.Context, fields rootapi.ZonesFields) ([]string, error) {
	fake.lock.Lock()
	fake.written[fields.Domain] = fields
	fake.lock.Unlock()
	return fake.answer(writeZones, fields.Domain, "of", fields.Username, "pointers="+strings.Join(fields.Pointers, "+"), fmt.Sprintf("records=%d", len(fields.Records)))
}

func (fake *fakeRootService) RemoveZones(ctx context.Context, fields rootapi.DomainFields) ([]string, error) {
	return fake.answer(removeZones, fields.Domain, "of", fields.Username)
}

func (fake *fakeRootService) ReloadNameServer(ctx context.Context) ([]string, error) {
	return fake.answer(reloadNameServer)
}

// The two ways the root service fails: it answers that it will not, or no answer comes.
var (
	refusal     = &rootapi.RefusedError{Reason: "the root service says no"}
	notAnswered = errors.New("the socket closed")
)

const (
	serverAddress = "203.0.113.10"
	sharedAddress = "203.0.113.11"
)

// The addresses hostco has beside them, which its name servers use.
var pairAddresses = []string{"203.0.113.12", "203.0.113.13", "203.0.113.14", "203.0.113.15"}

// fixture is the zones on a database file of its own, with these accounts:
//
//	boss     admin                   the server's address
//	hostco   reseller, made by boss  the server's address, and the four pairAddresses
//	alice    user of hostco          the shared address of hostco
//
// Its clock stands still until a test moves it.
type fixture struct {
	t           *testing.T
	database    *sql.DB
	store       *accounts.Store
	settings    *settings.Store
	rootService *fakeRootService
	service     *Service
	lock        sync.Mutex
	now         time.Time
}

func newFixture(t *testing.T) *fixture {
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
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, ips.Schema, sites.Schema, sites.CertificateSchema, Schema); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	fixture := &fixture{
		t: t, database: database, store: store, settings: settingsStore,
		rootService: &fakeRootService{written: map[string]rootapi.ZonesFields{}, failures: map[string]error{}},
		now:         time.Date(2026, time.December, 11, 12, 0, 0, 0, time.UTC),
	}
	noInterfaces := func() ([]net.Addr, error) { return nil, nil }
	hasDomains := func(ctx context.Context) (bool, error) { return sites.AnyExists(ctx, database) }
	nameServers := func(ctx context.Context) (map[string]string, error) { return NamesByAddress(ctx, database) }
	addresses := ips.New(database, store, nil, noInterfaces, hasDomains, nameServers)
	// The sites are only read here and lend their lock: no job of theirs runs.
	domains := sites.New(database, store, addresses, settingsStore, nil, nil, fixture.clock)
	fixture.service = New(database, store, addresses, settingsStore, domains, fixture.rootService, fixture.clock)

	fixture.addAccount("boss", accounts.RoleAdmin, "boss")
	fixture.addAccount("hostco", accounts.RoleReseller, "boss")
	fixture.addAccount("alice", accounts.RoleUser, "hostco")
	fixture.exec("INSERT INTO ips (address, netmask, status, reseller) VALUES (?, '255.255.255.0', 'server', NULL)", serverAddress)
	fixture.exec("INSERT INTO ips (address, netmask, status, reseller) VALUES (?, '255.255.255.0', 'shared', 'hostco')", sharedAddress)
	for _, address := range pairAddresses {
		fixture.exec("INSERT INTO ips (address, netmask, status, reseller) VALUES (?, '255.255.255.0', 'free', 'hostco')", address)
	}
	fixture.exec("INSERT INTO account_ips (username, address) VALUES ('hostco', ?)", serverAddress)
	fixture.exec("INSERT INTO account_ips (username, address) VALUES ('alice', ?)", sharedAddress)
	return fixture
}

func (fixture *fixture) clock() time.Time {
	fixture.lock.Lock()
	defer fixture.lock.Unlock()
	return fixture.now
}

func (fixture *fixture) setClock(now time.Time) {
	fixture.lock.Lock()
	defer fixture.lock.Unlock()
	fixture.now = now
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

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

// addDomainRow writes the row of a finished domain, as sites does, without a zone.
func (fixture *fixture) addDomainRow(username, name string) sites.Domain {
	fixture.t.Helper()
	fixture.exec(`INSERT INTO domains (name, username, suspended, not_finished, memory_mb, upload_mb, run_seconds, opcache, show_errors)
		VALUES (?, ?, 0, 0, 256, 64, 60, 1, 0)`, name, username)
	return sites.Domain{Name: name, Username: username}
}

// addDomain writes the row of a finished domain and gives it its zone, as adding it does.
func (fixture *fixture) addDomain(username, name string) sites.Domain {
	fixture.t.Helper()
	domain := fixture.addDomainRow(username, name)
	if _, err := fixture.service.DomainAdded(ctx, domain, nil); err != nil {
		fixture.t.Fatal(err)
	}
	return domain
}

func (fixture *fixture) addPointerRow(domain, pointer string) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO pointers (name, domain, alias) VALUES (?, ?, 1)", pointer, domain)
}

// addRecord writes a record into a zone as adding it on DNS records will.
func (fixture *fixture) addRecord(domain string, record dnsrules.Record) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO dns_records (domain, name, type, value, priority, subdomain) VALUES (?, ?, ?, ?, ?, 0)",
		domain, record.Name, string(record.Type), record.Value, record.Priority)
}

// addPair writes a pair of name servers for a domain on two addresses.
func (fixture *fixture) addPair(number int, domain, first, second string) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO name_server_pairs (number) VALUES (?)", number)
	fixture.exec("INSERT INTO name_servers (address, pair, domain, position) VALUES (?, ?, ?, 1), (?, ?, ?, 2)", first, number, domain, second, number, domain)
}

// saveNameServers saves NS1 and NS2 of Administrator settings with the other fields of their card.
func (fixture *fixture) saveNameServers(first, second string) {
	fixture.t.Helper()
	card := map[settings.Key]string{
		settings.NameServer1: first, settings.NameServer2: second, settings.TimeoutSeconds: "20", settings.SessionTimeoutMinutes: "60",
		settings.MaxUploadBytes: "10485760", settings.ApacheLogBackups: "3", settings.FailedSignInsBeforeBlock: "10",
		settings.PartitionWarningPercent: "90", settings.PartitionCheckEvery: settings.EveryDay,
	}
	if err := fixture.settings.Save(ctx, settings.CardServer, card); err != nil {
		fixture.t.Fatal(err)
	}
}

// records is the zone of a domain as a text to compare, its records in their order: "@ A
// 203.0.113.11; www CNAME alice.example.org; blog A 203.0.113.11 (subdomain)".
func (fixture *fixture) records(domain string) string {
	fixture.t.Helper()
	records, err := fixture.service.readRecords(ctx, domain)
	if err != nil {
		fixture.t.Fatal(err)
	}
	var lines []string
	for _, record := range records {
		lines = append(lines, recordText(record))
	}
	return strings.Join(lines, "; ")
}

func recordText(record storedRecord) string {
	name := record.Name
	if name == "" {
		name = "@"
	}
	line := name + " " + string(record.Type) + " " + dnsrules.ShownValue(record.Record)
	if record.isSubdomains {
		line += " (subdomain)"
	}
	return line
}

func (fixture *fixture) wantRecords(domain string, want ...string) {
	fixture.t.Helper()
	if got := fixture.records(domain); got != strings.Join(want, "; ") {
		fixture.t.Errorf("the zone of %s holds\n%q, want\n%q", domain, got, strings.Join(want, "; "))
	}
}

func (fixture *fixture) serial(domain string) int64 {
	fixture.t.Helper()
	rows, hasZone, err := fixture.service.readZone(ctx, domain)
	if err != nil || !hasZone {
		fixture.t.Fatalf("the zone of %s: %v, %v", domain, hasZone, err)
	}
	return rows.serial
}

func (fixture *fixture) asked() string {
	fixture.rootService.lock.Lock()
	defer fixture.rootService.lock.Unlock()
	return strings.Join(fixture.rootService.asked, ", ")
}

func (fixture *fixture) forgetAsked() {
	fixture.rootService.lock.Lock()
	defer fixture.rootService.lock.Unlock()
	fixture.rootService.asked = nil
}

func (fixture *fixture) wantAsked(want ...string) {
	fixture.t.Helper()
	if got := fixture.asked(); got != strings.Join(want, ", ") {
		fixture.t.Errorf("the root service was asked\n%q, want\n%q", got, strings.Join(want, ", "))
	}
}

// runSteps runs the steps of a change in order, as a job of sites does, and stops at the first
// that fails.
func runSteps(change sites.ZoneChange) error {
	for _, step := range change.Steps {
		if _, err := step.Run(ctx); err != nil {
			return err
		}
	}
	return nil
}

// phrases are the phrases of the steps of a change, as Activity shows them.
func phrases(change sites.ZoneChange) string {
	var phrases []string
	for _, step := range change.Steps {
		phrases = append(phrases, step.Phrase)
	}
	return strings.Join(phrases, ", ")
}

// wantRefusedAt wants a refusal to show under this field that says this.
func wantRefusedAt(t *testing.T, err error, field, says string) {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != field || fieldError.Message != says {
		t.Errorf("the answer is %v, want a refusal at the field %q that says %q", err, field, says)
	}
}
