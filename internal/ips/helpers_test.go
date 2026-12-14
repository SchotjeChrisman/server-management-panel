package ips

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

// fakeWebServer stands in for the root service: it writes down what it was asked and fails
// where a test says so.
type fakeWebServer struct {
	asked []string
	// failWrite and failReload are what the two operations answer; nil: done.
	failWrite, failReload error
	// output is what a failing operation says beside its error.
	output []string
}

func (fake *fakeWebServer) WriteDefaultSites(ctx context.Context, fields rootapi.DefaultSitesFields) ([]string, error) {
	fake.asked = append(fake.asked, "write "+strings.Join(fields.Addresses, " "))
	if fake.failWrite != nil {
		return fake.output, fake.failWrite
	}
	return []string{"wrote the default sites"}, nil
}

func (fake *fakeWebServer) ReloadWebServer(ctx context.Context) ([]string, error) {
	fake.asked = append(fake.asked, "reload")
	if fake.failReload != nil {
		return fake.output, fake.failReload
	}
	return nil, nil
}

// The addresses the server of the tests carries, each with the netmask 255.255.255.0.
const (
	serverAddress = "203.0.113.10"
	second        = "203.0.113.11"
	third         = "203.0.113.12"
	fourth        = "203.0.113.13"
	// ninth is lower than the others by its number and higher by its text.
	ninth   = "203.0.113.9"
	netmask = "255.255.255.0"
)

func carried() ([]net.Addr, error) {
	var addresses []net.Addr
	for _, address := range []string{"127.0.0.1/8", serverAddress + "/24", second + "/24", third + "/24", fourth + "/24", ninth + "/24", "2001:db8::1/64"} {
		ip, network, err := net.ParseCIDR(address)
		if err != nil {
			return nil, err
		}
		addresses = append(addresses, &net.IPNet{IP: ip, Mask: network.Mask})
	}
	return addresses, nil
}

// fixture is the address list on a database file of its own, with these accounts:
//
//	boss      admin
//	hostco    reseller, made by boss    3 IPs, its accounts may use the server's address; alice, its user
//	webhaus   reseller, made by boss    1 IP, without the server's address; bobby, its user
//	carol     user, made by boss at Reseller level
type fixture struct {
	t          *testing.T
	database   *sql.DB
	store      *accounts.Store
	webServer  *fakeWebServer
	hasDomains bool
	// nameServers is the name of the name server each address carries.
	nameServers map[string]string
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
	if err := accounts.UpgradeSchema(ctx, database); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, Schema); err != nil {
		t.Fatal(err)
	}
	fixture := &fixture{t: t, database: database, store: store, webServer: &fakeWebServer{}}
	hasDomains := func(context.Context) (bool, error) { return fixture.hasDomains, nil }
	nameServers := func(context.Context) (map[string]string, error) { return fixture.nameServers, nil }
	fixture.service = New(database, store, fixture.webServer, carried, hasDomains, nameServers)

	fixture.addAccount("boss", accounts.RoleAdmin, "boss", accounts.UnlimitedLimits())
	fixture.addAccount("hostco", accounts.RoleReseller, "boss", accounts.Limits{IPs: accounts.Limit{Value: 3}, ShareServerIP: true})
	fixture.addAccount("webhaus", accounts.RoleReseller, "boss", accounts.Limits{IPs: accounts.Limit{Value: 1}})
	fixture.addAccount("alice", accounts.RoleUser, "hostco", accounts.Limits{})
	fixture.addAccount("bobby", accounts.RoleUser, "webhaus", accounts.Limits{})
	fixture.addAccount("carol", accounts.RoleUser, "boss", accounts.Limits{})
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

// put writes addresses into the list as they stand, with the accounts that use them.
func (fixture *fixture) put(addresses ...Address) {
	fixture.t.Helper()
	for _, address := range addresses {
		fixture.exec("INSERT INTO ips (address, netmask, status, reseller) VALUES (?, ?, ?, NULLIF(?, ''))", address.Address, netmask, string(address.Status), address.Reseller)
		for _, username := range address.Accounts {
			fixture.exec("INSERT INTO account_ips (username, address) VALUES (?, ?)", username, address.Address)
		}
	}
}

// list is the whole list as a text to compare: "203.0.113.10 server; 203.0.113.11 shared of
// hostco used by alice hostco".
func (fixture *fixture) list() string {
	fixture.t.Helper()
	all, err := fixture.service.All(context.Background(), fixture.account("boss"))
	if err != nil {
		fixture.t.Fatal(err)
	}
	return describe(all)
}

func describe(addresses []Address) string {
	var lines []string
	for _, address := range addresses {
		line := address.Address + " " + string(address.Status)
		if address.Reseller != "" {
			line += " of " + address.Reseller
		}
		if len(address.Accounts) > 0 {
			line += " used by " + strings.Join(address.Accounts, " ")
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "; ")
}

func (fixture *fixture) wantList(want string) {
	fixture.t.Helper()
	if got := fixture.list(); got != want {
		fixture.t.Errorf("the list is\n%s, want\n%s", got, want)
	}
}

func (fixture *fixture) wantAsked(want ...string) {
	fixture.t.Helper()
	if got := strings.Join(fixture.webServer.asked, ", "); got != strings.Join(want, ", ") {
		fixture.t.Errorf("the root service was asked %q, want %q", got, strings.Join(want, ", "))
	}
}

// The three answers of the service, as a table names them.
const (
	done       = "done"
	notAllowed = "not allowed"
)

// answerOf names an error: done, not allowed, "refused at <field>: <message>" or "failed".
func answerOf(err error) string {
	var fieldError *accounts.FieldError
	switch {
	case err == nil:
		return done
	case errors.Is(err, accounts.ErrNotAllowed):
		return notAllowed
	case errors.As(err, &fieldError):
		return "refused at " + fieldError.Field + ": " + fieldError.Message
	}
	return "failed"
}

// wantRefused wants a refusal that belongs to this field and says this.
func wantRefused(t *testing.T, err error, field, says string) {
	t.Helper()
	answer := answerOf(err)
	if !strings.HasPrefix(answer, "refused at "+field+": ") || !strings.Contains(answer, says) {
		t.Errorf("the answer is %q (%v), want a refusal at %q that says %q", answer, err, field, says)
	}
}
