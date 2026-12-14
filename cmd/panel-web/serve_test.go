package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

// testData is the database of a panel in a folder of its own, opened the way main opens it.
type testData struct {
	folder   string
	database *sql.DB
	store    *accounts.Store
	settings *settings.Store
}

func openTestData(t *testing.T, folder string) testData {
	t.Helper()
	ctx := context.Background()
	database, err := accounts.OpenDatabase(filepath.Join(folder, "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store, err := accounts.NewStore(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	if err := upgradeSchema(ctx, database); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	return testData{folder: folder, database: database, store: store, settings: settingsStore}
}

func TestMilestoneOneFileIsBroughtUpToDate(t *testing.T) {
	ctx := context.Background()
	folder := t.TempDir()

	// The sessions table as milestone 1 made it, with a session in it.
	const sessionsOfMilestoneOne = `
		CREATE TABLE sessions (token_hash TEXT PRIMARY KEY, username TEXT NOT NULL, began INTEGER NOT NULL, last_request INTEGER NOT NULL) STRICT;
		INSERT INTO sessions VALUES ('a hash', 'boss', 1, 1);`
	old, err := accounts.OpenDatabase(filepath.Join(folder, "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.NewStore(ctx, old); err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, sessionsOfMilestoneOne); err != nil {
		t.Fatal(err)
	}
	old.Close()

	data := openTestData(t, folder)
	var version, sessions int
	if err := data.database.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err := data.database.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if version != accounts.SchemaVersion || sessions != 0 {
		t.Errorf("the file reads version %d and holds %d sessions of milestone 1, want version %d and none", version, sessions, accounts.SchemaVersion)
	}
	if err := data.settings.SetHostname(ctx, "panel.example.com"); err != nil {
		t.Errorf("the settings cannot be saved in the file: %v", err)
	}

	// A second start finds the file up to date and leaves what is in it.
	data.database.Close()
	if hostname := openTestData(t, folder).settings.Current().Text(settings.Hostname); hostname != "panel.example.com" {
		t.Errorf("after a second start the hostname is %q", hostname)
	}
}

func TestSetHostname(t *testing.T) {
	ctx := context.Background()
	data := openTestData(t, t.TempDir())
	// No site and the panel answer on one name: the panel would hand its session cookie to that site.
	answeredBySite := func(ctx context.Context, name string) (bool, error) { return name == "shop.example.org", nil }
	// Nor a name in the domain of an account that is not an admin, whose zone would answer for it.
	liesInAccountsDomain := func(ctx context.Context, name string) (bool, error) { return name == "x.alice.example.org", nil }

	for _, name := range []string{"", "localhost", "Panel.example.com", "panel.example.com.", "203.0.113.5", "shop.example.org", "x.alice.example.org"} {
		if err := setHostname(ctx, data.settings, answeredBySite, liesInAccountsDomain, name); err == nil {
			t.Errorf("the hostname %q was taken", name)
		}
	}
	if names := openTestData(t, data.folder).settings.Current().Hostnames(); len(names) != 0 {
		t.Fatalf("refused names left the hostnames %v", names)
	}

	// A name saved on the page keeps the one before it; the command on the server does not.
	server := map[settings.Key]string{
		settings.TimeoutSeconds:           "20",
		settings.SessionTimeoutMinutes:    "60",
		settings.MaxUploadBytes:           "10485760",
		settings.ApacheLogBackups:         "3",
		settings.FailedSignInsBeforeBlock: "10",
		settings.PartitionWarningPercent:  "90",
		settings.PartitionCheckEvery:      settings.EveryDay,
	}
	for _, name := range []string{"first.example.com", "second.example.com"} {
		server[settings.Hostname] = name
		if err := data.settings.Save(ctx, settings.CardServer, server); err != nil {
			t.Fatal(err)
		}
	}
	if err := setHostname(ctx, data.settings, answeredBySite, liesInAccountsDomain, "panel.example.com"); err != nil {
		t.Fatal(err)
	}
	afterRestart := openTestData(t, data.folder).settings.Current()
	if names := afterRestart.Hostnames(); len(names) != 1 || names[0] != "panel.example.com" {
		t.Errorf("after set-hostname and a restart the panel answers under %v, want panel.example.com only", names)
	}
}

// startTestServer starts the panel as serve does, on a port of its own on 127.0.0.1, and returns
// its address and a client that trusts nothing but the panel's self-signed certificate.
func startTestServer(t *testing.T, data testData) (address string, client *http.Client) {
	t.Helper()
	where := places{
		listenAddress: "127.0.0.1:0",
		setupCodePath: filepath.Join(data.folder, "setup-code"),
		tlsFolder:     filepath.Join(data.folder, "tls"),
	}
	service := accounts.NewService(data.store, rootapi.Client{SocketPath: filepath.Join(data.folder, "no-socket")}, rootapi.ValidUsername, time.Now)
	panel, err := newServer(context.Background(), data.database, data.store, service, data.settings, where)
	if err != nil {
		t.Fatal(err)
	}
	server := panel.server
	listener, err := net.Listen("tcp", where.listenAddress)
	if err != nil {
		t.Fatal(err)
	}
	go server.ServeTLS(listener, "", "")
	t.Cleanup(func() { server.Close() })

	// The self-signed pair is in panel-web's memory alone: a connection that asks for no name gets it.
	selfSigned, err := panel.certificates.Choose(&tls.ClientHelloInfo{})
	if err != nil {
		t.Fatal(err)
	}
	trusted := x509.NewCertPool()
	trusted.AddCert(selfSigned.Leaf)
	dialPanel := func(ctx context.Context, network, _ string) (net.Conn, error) {
		// Whatever name is asked for, the connection goes to the test server.
		return (&net.Dialer{}).DialContext(ctx, network, listener.Addr().String())
	}
	client = &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: trusted}, DialContext: dialPanel},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	t.Cleanup(client.CloseIdleConnections)
	return listener.Addr().String(), client
}

func TestPanelAnswersOverHTTPSUnderItsOwnNames(t *testing.T) {
	data := openTestData(t, t.TempDir())
	if err := data.settings.SetHostname(context.Background(), "panel.example.com"); err != nil {
		t.Fatal(err)
	}
	address, client := startTestServer(t, data)
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}

	// The client checks the certificate for each of these names: the self-signed one covers them.
	for _, name := range []string{"panel.example.com", "localhost", "127.0.0.1"} {
		answer, err := client.Get("https://" + net.JoinHostPort(name, port) + "/first-run")
		if err != nil {
			t.Fatalf("under the name %s: %v", name, err)
		}
		answer.Body.Close()
		if answer.StatusCode != http.StatusOK || answer.TLS == nil {
			t.Errorf("under the name %s: status %d, want 200 over TLS", name, answer.StatusCode)
		}
		if answer.Header.Get("Content-Security-Policy") == "" || answer.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("under the name %s the answer lacks the headers: %v", name, answer.Header)
		}
	}

	// A certificate for another name is not what the host rule goes by: the Host header is.
	request, err := http.NewRequest(http.MethodGet, "https://"+address+"/first-run", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "evil.example:" + port
	answer, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	answer.Body.Close()
	if answer.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("under another name: status %d, want 421", answer.StatusCode)
	}
}

func TestPanelAnswersNoPageOverPlainHTTP(t *testing.T) {
	address, _ := startTestServer(t, openTestData(t, t.TempDir()))

	answer, err := http.Get("http://" + address + "/first-run")
	if err != nil {
		// A connection that is closed without an answer is no page either.
		return
	}
	defer answer.Body.Close()
	body, err := io.ReadAll(answer.Body)
	if err != nil {
		t.Fatal(err)
	}
	if answer.StatusCode != http.StatusBadRequest || strings.Contains(string(body), "<") || len(answer.Cookies()) != 0 {
		t.Errorf("plain HTTP got status %d, cookies %v and the body %q, want a refusal that is no page", answer.StatusCode, answer.Cookies(), body)
	}
}

// Rule: milestone 10's step of the database makes a stored 0 of "Apache log backups to keep" a 1;
// what the statement does is tried in the settings package.
func TestMilestoneTenStepHoldsTheLogBackupsStatement(t *testing.T) {
	if !slices.Contains(milestoneTenStatements, settings.LogBackupsAtLeastOneStep) {
		t.Error("milestone 10's step does not make a stored 0 of the log backups a 1")
	}
}
