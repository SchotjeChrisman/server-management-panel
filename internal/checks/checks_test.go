package checks

import (
	"context"
	"crypto/x509"
	"database/sql"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/sites"
)

var ctx = context.Background()

// panelName is the panel's own hostname in these tests.
const panelName = "panel.example.net"

// A public address that the fake network connects to the test's web server, and the address
// the panel holds for the test's site.
var (
	publicAddress = netip.MustParseAddr("93.184.216.34")
	siteAddress   = netip.MustParseAddr("10.1.2.3")
)

type clock struct {
	lock   sync.Mutex
	moment time.Time
}

func (clock *clock) now() time.Time {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	return clock.moment
}

func (clock *clock) advance(length time.Duration) {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	clock.moment = clock.moment.Add(length)
}

// network stands in for the resolver, the dialer and the ICMP socket. answers holds, by name,
// what each look-up answers in turn, the last one again after that; every address dialled or
// pinged is noted, and a dial goes to the test's server.
type network struct {
	lock     sync.Mutex
	answers  map[string][][]netip.Addr
	lookedUp []string
	dialled  []string
	pinged   []netip.Addr
	server   string
	dialErr  error
	// hold makes every dial wait until it is closed or the run's time ends.
	hold     chan struct{}
	mayPing  bool
	records  map[string][]string
	mxRecord []*net.MX
}

func (network *network) LookupNetIP(_ context.Context, kind, host string) ([]netip.Addr, error) {
	network.lock.Lock()
	defer network.lock.Unlock()
	network.lookedUp = append(network.lookedUp, host)
	turns := network.answers[host]
	if len(turns) == 0 {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	answer := turns[0]
	if len(turns) > 1 {
		network.answers[host] = turns[1:]
	}
	var ofKind []netip.Addr
	for _, address := range answer {
		if kind == "ip" || (kind == "ip4") == address.Unmap().Is4() {
			ofKind = append(ofKind, address)
		}
	}
	return ofKind, nil
}

func (network *network) LookupCNAME(_ context.Context, host string) (string, error) {
	return network.recordsOf("CNAME", host)[0], nil
}

func (network *network) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	return network.mxRecord, nil
}

func (network *network) LookupNS(_ context.Context, name string) ([]*net.NS, error) {
	return nil, nil
}

func (network *network) LookupTXT(_ context.Context, name string) ([]string, error) {
	return network.recordsOf("TXT", name), nil
}

func (network *network) recordsOf(recordType, name string) []string {
	return network.records[recordType+" "+name]
}

func (network *network) dial(ctx context.Context, kind, address string) (net.Conn, error) {
	network.lock.Lock()
	network.dialled = append(network.dialled, address)
	hold, dialErr, server := network.hold, network.dialErr, network.server
	network.lock.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if dialErr != nil {
		return nil, dialErr
	}
	return (&net.Dialer{}).DialContext(ctx, kind, server)
}

func (network *network) ping(_ context.Context, address netip.Addr) error {
	network.lock.Lock()
	defer network.lock.Unlock()
	if !network.mayPing {
		return ErrNoPing
	}
	network.pinged = append(network.pinged, address)
	return nil
}

func (network *network) dialledAddresses() []string {
	network.lock.Lock()
	defer network.lock.Unlock()
	return append([]string(nil), network.dialled...)
}

type sentMail struct {
	username, subject, text string
}

type fixture struct {
	t       *testing.T
	service *Service
	clock   *clock
	network *network
	sites   map[string]Site
	lock    sync.Mutex
	mails   []sentMail
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := accounts.NewStore(ctx, database); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, sites.Schema, Schema); err != nil {
		t.Fatal(err)
	}
	fixture := &fixture{
		t:       t,
		clock:   &clock{moment: time.Date(2026, 12, 14, 14, 2, 0, 0, time.Local)},
		network: &network{answers: map[string][][]netip.Addr{}, mayPing: true, records: map[string][]string{}},
		sites:   map[string]Site{},
	}
	fixture.service = New(database, Reach{
		OwnNames: func() []string { return []string{panelName} },
		Sites: func(context.Context) (map[string]Site, error) {
			return fixture.sites, nil
		},
		Resolver: fixture.network,
		Dial:     fixture.network.dial,
		Ping:     fixture.network.ping,
		MayPing:  func() bool { return fixture.network.mayPing },
		SendMail: func(_ context.Context, username, subject, text string) error {
			fixture.lock.Lock()
			defer fixture.lock.Unlock()
			fixture.mails = append(fixture.mails, sentMail{username, subject, text})
			return nil
		},
		After: time.After,
	}, fixture.clock.now)
	t.Cleanup(fixture.service.Wait)
	return fixture
}

// exec runs a statement on the fixture's database.
func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.service.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

// addSite stores an account with a finished domain whose site the panel holds at siteAddress.
func (fixture *fixture) addSite(username, domain string) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO accounts VALUES (?, 'user', ?, '', '', '{}', '', '', 0, 0, 0) ON CONFLICT DO NOTHING", username, username)
	fixture.exec("INSERT INTO domains VALUES (?, ?, 0, 0, 256, 64, 30, 1, 0)", domain, username)
	for _, name := range []string{domain, "www." + domain} {
		fixture.sites[name] = Site{Domain: domain, Username: username, Address: siteAddress}
	}
}

// serve makes the test's web server the one every dial reaches.
func (fixture *fixture) serve(handler http.HandlerFunc) *httptest.Server {
	fixture.t.Helper()
	server := httptest.NewServer(handler)
	fixture.t.Cleanup(server.Close)
	fixture.network.server = server.Listener.Addr().String()
	return server
}

// serveTLS is serve with TLS; the server's certificate is for example.com. With isTrusted the
// checks trust its authority.
func (fixture *fixture) serveTLS(handler http.HandlerFunc, isTrusted bool) {
	fixture.t.Helper()
	server := httptest.NewUnstartedServer(handler)
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	fixture.t.Cleanup(server.Close)
	fixture.network.server = server.Listener.Addr().String()
	if isTrusted {
		authorities := x509.NewCertPool()
		authorities.AddCert(server.Certificate())
		fixture.service.reach.Authorities = authorities
	}
}

// webForm is what a Web page check's form posts with the form's defaults.
func webForm(name, address string) url.Values {
	return url.Values{
		FieldName: {name}, FieldEvery: {"60"}, FieldSeconds: {"10"}, FieldFailures: {"2"},
		FieldAddress: {address}, FieldExpectedStatus: {"200"}, FieldPageText: {""},
	}
}

// add stores a check and fails the test when it is refused.
func (fixture *fixture) add(owner Owner, kind monitorrules.Kind, typed url.Values) Check {
	fixture.t.Helper()
	check, err := fixture.service.Add(ctx, owner, kind, typed)
	if err != nil {
		fixture.t.Fatalf("adding %v was refused: %v", typed, err)
	}
	return check
}

// reread reads a check again as stored.
func (fixture *fixture) reread(check Check) Check {
	fixture.t.Helper()
	stored, err := fixture.service.Numbered(ctx, check.Number)
	if err != nil {
		fixture.t.Fatal(err)
	}
	return stored
}

// run runs a check once as the runner does and writes it down, then lets a minute pass.
func (fixture *fixture) run(check Check) Result {
	fixture.t.Helper()
	result := fixture.service.ask(ctx, check, fixture.sites)
	if err := fixture.service.record(ctx, check.Number, fixture.clock.now(), result); err != nil {
		fixture.t.Fatal(err)
	}
	fixture.clock.advance(time.Minute)
	return result
}

func (fixture *fixture) sentMails() []sentMail {
	fixture.lock.Lock()
	defer fixture.lock.Unlock()
	return append([]sentMail(nil), fixture.mails...)
}

func isRefusedAt(err error, field string) bool {
	var fieldError *accounts.FieldError
	return errors.As(err, &fieldError) && fieldError.Field == field
}

func numbered(prefix string, number int) string {
	return prefix + strconv.Itoa(number)
}

// rowsOf reads a query's rows as text, one line per row with its columns joined by commas.
func (fixture *fixture) rowsOf(query string) []string {
	fixture.t.Helper()
	rows, err := fixture.service.database.Query(query)
	if err != nil {
		fixture.t.Fatal(err)
	}
	defer rows.Close()
	columns, _ := rows.Columns()
	var lines []string
	for rows.Next() {
		values := make([]sql.NullString, len(columns))
		targets := make([]any, len(columns))
		for position := range values {
			targets[position] = &values[position]
		}
		if err := rows.Scan(targets...); err != nil {
			fixture.t.Fatal(err)
		}
		texts := make([]string, len(values))
		for position, value := range values {
			texts[position] = value.String
		}
		lines = append(lines, strings.Join(texts, ","))
	}
	return lines
}
