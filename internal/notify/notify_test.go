package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/publicaddress"
	"serverpanel/internal/settings"
)

const panelHostname = "panel.example.com"

// received is one POST a test receiver got.
type received struct {
	path, title, line string
}

// testReceiver is a webhook receiver on a local listener, reached under any name over HTTPS.
type testReceiver struct {
	server *httptest.Server
	mutex  sync.Mutex
	got    []received
	// status is what the receiver answers with.
	status int
}

func newTestReceiver(t *testing.T) *testReceiver {
	t.Helper()
	receiver := &testReceiver{status: http.StatusOK}
	receiver.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		line, _ := io.ReadAll(r.Body)
		receiver.mutex.Lock()
		defer receiver.mutex.Unlock()
		receiver.got = append(receiver.got, received{path: r.URL.Path, title: r.Header.Get("Title"), line: string(line)})
		w.WriteHeader(receiver.status)
	}))
	t.Cleanup(receiver.server.Close)
	return receiver
}

// transport connects to the receiver whatever name an address has, and checks the receiver's
// certificate, which is one for example.com.
func (receiver *testReceiver) transport() http.RoundTripper {
	transport := receiver.server.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: transport.TLSClientConfig.RootCAs, ServerName: "example.com"}
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, receiver.server.Listener.Addr().String())
	}
	return transport
}

func (receiver *testReceiver) received() []received {
	receiver.mutex.Lock()
	defer receiver.mutex.Unlock()
	return append([]received(nil), receiver.got...)
}

// waitFor waits until the receiver got so many POSTs.
func (receiver *testReceiver) waitFor(t *testing.T, count int) []received {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if got := receiver.received(); len(got) >= count {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the receiver got %d notifications, want %d", len(receiver.received()), count)
	return nil
}

// fixture is the notifications on a database file of its own, with the admins boss, second and
// third and the reseller hostco.
type fixture struct {
	t        *testing.T
	database *sql.DB
	store    *accounts.Store
	service  *Service
}

func newFixture(t *testing.T, transport http.RoundTripper) *fixture {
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
	if err := accounts.UpgradeSchema(ctx, database, Schema, settings.Schema); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	if err := settingsStore.SetHostname(ctx, panelHostname); err != nil {
		t.Fatal(err)
	}
	fixture := &fixture{t: t, database: database, store: store, service: New(database, settingsStore, NewSender(transport))}
	for _, admin := range []string{"boss", "second", "third"} {
		fixture.addAccount(admin, accounts.RoleAdmin)
	}
	fixture.addAccount("hostco", accounts.RoleReseller)
	return fixture
}

func (fixture *fixture) addAccount(username string, role accounts.Role) {
	fixture.t.Helper()
	const statement = `INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
			package_name, suspended, not_finished, sessions_count_from)
		VALUES (?, ?, 'boss', ?, '', '{}', '', '', 0, 0, 0)`
	if _, err := fixture.database.Exec(statement, username, string(role), username+"@example.com"); err != nil {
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

func (fixture *fixture) save(username string, typed Settings) {
	fixture.t.Helper()
	if err := fixture.service.Save(context.Background(), fixture.account(username), typed); err != nil {
		fixture.t.Fatalf("%s saves %+v: %v", username, typed, err)
	}
}

func (fixture *fixture) settingsOf(username string) Settings {
	fixture.t.Helper()
	stored, err := fixture.service.Settings(context.Background(), fixture.account(username))
	if err != nil {
		fixture.t.Fatal(err)
	}
	return stored
}

// run starts the goroutine that sends, until the test ends.
func (fixture *fixture) run() {
	ctx, stop := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		fixture.service.Run(ctx)
	}()
	fixture.t.Cleanup(func() {
		stop()
		<-finished
	})
}

// testMailbox stands in for the mail server: it notes every message as "to: subject: text".
type testMailbox struct {
	mutex sync.Mutex
	got   []string
	// refusal is what the mail server answers; nil: taken.
	refusal error
}

// mailTo gives the service the stand-in mail server.
func (fixture *fixture) mailTo() *testMailbox {
	mailbox := &testMailbox{}
	fixture.service.CallToMail(func(ctx context.Context, to, subject, text string) error {
		mailbox.mutex.Lock()
		defer mailbox.mutex.Unlock()
		if mailbox.refusal != nil {
			return mailbox.refusal
		}
		mailbox.got = append(mailbox.got, to+": "+subject+": "+text)
		return nil
	})
	return mailbox
}

func (mailbox *testMailbox) received() []string {
	mailbox.mutex.Lock()
	defer mailbox.mutex.Unlock()
	return append([]string(nil), mailbox.got...)
}

func webhookTo(address string) Settings {
	return Settings{WebhookOn: true, WebhookAddress: address, NewDeviceSignIns: true}
}

func TestSettingsOfAnAdminThatNeverSaved(t *testing.T) {
	fixture := newFixture(t, PublicTransport())
	want := Settings{EmailOn: true, CriticalAlerts: true, WarningAlerts: true, AlertOver: true, NewDeviceSignIns: true}
	if got := fixture.settingsOf("boss"); got != want {
		t.Errorf("before saving the settings are %+v, want %+v", got, want)
	}
}

func TestEachAdminHasItsOwnSettings(t *testing.T) {
	fixture := newFixture(t, PublicTransport())
	ofBoss := Settings{WebhookOn: true, WebhookAddress: "https://ntfy.example.net/boss", SecurityUpdates: true}
	ofSecond := Settings{EmailOn: true, WebhookAddress: "https://ntfy.example.net/kept-while-off", CriticalAlerts: true, WarningAlerts: true, AlertOver: true, NewDeviceSignIns: true}
	fixture.save("boss", ofBoss)
	fixture.save("second", ofSecond)
	if got := fixture.settingsOf("boss"); got != ofBoss {
		t.Errorf("boss has %+v, want %+v", got, ofBoss)
	}
	if got := fixture.settingsOf("second"); got != ofSecond {
		t.Errorf("second has %+v, want %+v", got, ofSecond)
	}

	// A second save replaces the first, and the address may go while the webhook is off.
	fixture.save("boss", Settings{})
	if got := fixture.settingsOf("boss"); got != (Settings{}) {
		t.Errorf("after saving everything off boss has %+v", got)
	}
}

func TestSaveRefusesAWebhookAddressOutsideTheRule(t *testing.T) {
	fixture := newFixture(t, PublicTransport())
	before := fixture.settingsOf("boss")
	for why, typed := range map[string]Settings{
		"the webhook on without an address":     {WebhookOn: true},
		"an address over plain HTTP":            webhookTo("http://ntfy.example.net/x"),
		"an IP address":                         webhookTo("https://127.0.0.1/x"),
		"the panel's own name":                  webhookTo("https://" + panelHostname + "/x"),
		"a wrong address while the webhook off": {WebhookAddress: "ntfy"},
	} {
		err := fixture.service.Save(context.Background(), fixture.account("boss"), typed)
		var fieldError *accounts.FieldError
		if !errors.As(err, &fieldError) || fieldError.Field != FieldWebhookAddress {
			t.Errorf("%s: %v, want an error under the webhook address", why, err)
		}
	}
	if got := fixture.settingsOf("boss"); got != before {
		t.Errorf("refused forms left the settings %+v", got)
	}
}

func TestOnlyAdminsHaveNotificationSettings(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t, PublicTransport())
	hostco := fixture.account("hostco")
	if _, err := fixture.service.Settings(ctx, hostco); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a reseller reads notification settings: %v", err)
	}
	if err := fixture.service.Save(ctx, hostco, webhookTo("https://ntfy.example.net/x")); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a reseller saves notification settings: %v", err)
	}
	if _, err := fixture.service.SendTest(ctx, hostco); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a reseller sends a test: %v", err)
	}
}

func TestDeletingAnAdminTakesItsSettings(t *testing.T) {
	fixture := newFixture(t, PublicTransport())
	fixture.save("boss", webhookTo("https://ntfy.example.net/boss"))
	fixture.save("second", webhookTo("https://ntfy.example.net/second"))
	if _, err := fixture.database.Exec("DELETE FROM accounts WHERE username = 'second'"); err != nil {
		t.Fatal(err)
	}
	var owners string
	if err := fixture.database.QueryRow("SELECT group_concat(username) FROM notification_settings").Scan(&owners); err != nil {
		t.Fatal(err)
	}
	if owners != "boss" {
		t.Errorf("after second was deleted the settings belong to %q, want boss alone", owners)
	}
}

func TestSendTestGoesToTheSavedWebhook(t *testing.T) {
	ctx := context.Background()
	receiver := newTestReceiver(t)
	fixture := newFixture(t, receiver.transport())
	boss := fixture.account("boss")

	_, err := fixture.service.SendTest(ctx, boss)
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || len(receiver.received()) != 0 {
		t.Fatalf("a test without a saved webhook: %v, want a refusal and nothing sent", err)
	}
	fixture.save("boss", Settings{WebhookAddress: "https://hooks.example.net/kept-while-off"})
	if _, err := fixture.service.SendTest(ctx, boss); !errors.As(err, &fieldError) || len(receiver.received()) != 0 {
		t.Fatalf("a test while the webhook is off: %v, want a refusal and nothing sent", err)
	}

	fixture.save("boss", Settings{WebhookOn: true, WebhookAddress: "https://hooks.example.net/server-panel"})
	outcome, err := fixture.service.SendTest(ctx, boss)
	if err != nil || !outcome.WentToWebhook || outcome.WebhookErr != nil || outcome.Status != http.StatusOK || outcome.WentByMail {
		t.Fatalf("the test: %+v, %v", outcome, err)
	}
	got := receiver.received()
	if len(got) != 1 || got[0].path != "/server-panel" || got[0].title != "Test from the panel" || !strings.Contains(got[0].line, "boss") {
		t.Errorf("the receiver got %+v", got)
	}

	receiver.mutex.Lock()
	receiver.status = http.StatusForbidden
	receiver.mutex.Unlock()
	if outcome, err := fixture.service.SendTest(ctx, boss); err != nil || outcome.Status != http.StatusForbidden {
		t.Errorf("a receiver that refuses: %+v, %v, want 403 and no error", outcome, err)
	}
}

func TestSendTestToAReceiverThatIsNotReached(t *testing.T) {
	fixture := newFixture(t, PublicTransport())
	// The name is one the reserved top-level domain "invalid" never resolves.
	fixture.save("boss", Settings{WebhookOn: true, WebhookAddress: "https://hooks.invalid/server-panel"})
	outcome, err := fixture.service.SendTest(context.Background(), fixture.account("boss"))
	if err != nil || !errors.Is(outcome.WebhookErr, ErrNotReached) {
		t.Errorf("a receiver that cannot be reached: %+v, %v, want ErrNotReached", outcome, err)
	}
}

func TestSendTestGoesByMailToTheAdminsOwnAddress(t *testing.T) {
	receiver := newTestReceiver(t)
	fixture := newFixture(t, receiver.transport())
	mailbox := fixture.mailTo()
	fixture.save("boss", Settings{EmailOn: true, WebhookOn: true, WebhookAddress: "https://hooks.example.net/server-panel"})

	outcome, err := fixture.service.SendTest(context.Background(), fixture.account("boss"))

	if err != nil || !outcome.WentByMail || outcome.MailErr != nil || !outcome.WentToWebhook {
		t.Fatalf("the test: %+v, %v, want it mailed and sent to the webhook", outcome, err)
	}
	if got := mailbox.received(); len(got) != 1 || got[0] != "boss@example.com: Test from the panel: This is a test of the notifications of boss.\n" {
		t.Errorf("mailed %q", got)
	}
}

func TestSendTestByMailAloneAndAMailServerThatDoesNotTakeIt(t *testing.T) {
	fixture := newFixture(t, PublicTransport())
	mailbox := fixture.mailTo()
	mailbox.refusal = errors.New("the mail server is not installed")

	outcome, err := fixture.service.SendTest(context.Background(), fixture.account("boss"))

	if err != nil || outcome.WentToWebhook || !outcome.WentByMail || outcome.MailErr == nil {
		t.Errorf("the test: %+v, %v, want only a mail, not taken", outcome, err)
	}
}

func TestSignInFromANewDeviceIsMailedToEveryAdminThatAskedForIt(t *testing.T) {
	fixture := newFixture(t, PublicTransport())
	mailbox := fixture.mailTo()
	fixture.save("second", Settings{EmailOn: true})
	fixture.save("third", Settings{NewDeviceSignIns: true})
	fixture.addAccount("fourth", accounts.RoleAdmin)
	if _, err := fixture.database.Exec("UPDATE accounts SET suspended = 1 WHERE username = 'fourth'"); err != nil {
		t.Fatal(err)
	}

	fixture.service.SignedInFromNewDevice("second", "203.0.113.9:51234")
	fixture.service.tellAdmins(context.Background(), <-fixture.service.queue, tickNewDeviceSignIns)

	// boss never saved the page and has the drawn ticks; second turned the tick off, third the
	// e-mail; fourth is suspended; hostco is no admin.
	got := mailbox.received()
	if len(got) != 1 || !strings.HasPrefix(got[0], "boss@example.com: Sign-in from a new device: The admin second signed in") {
		t.Errorf("mailed %q, want boss alone", got)
	}
}

// Rule: the security updates that wait go to each admin with the tick "Security updates are
// waiting", by webhook and by e-mail as it switched them on, and to nobody without the tick:
// an admin who never saved the page has it off.
func TestSecurityUpdatesGoToTheAdminsWithTheTick(t *testing.T) {
	receiver := newTestReceiver(t)
	fixture := newFixture(t, receiver.transport())
	mailbox := fixture.mailTo()
	fixture.save("second", Settings{EmailOn: true, WebhookOn: true, WebhookAddress: "https://hooks.example.net/second", SecurityUpdates: true})
	fixture.save("third", Settings{WebhookOn: true, WebhookAddress: "https://hooks.example.net/third", NewDeviceSignIns: true})

	fixture.service.TellOfSecurityUpdates(context.Background(), 3)

	if got := mailbox.received(); len(got) != 1 || got[0] != "second@example.com: Security updates are waiting: 3 security updates are waiting on "+panelHostname+".\n" {
		t.Errorf("mailed %q, want second alone", got)
	}
	got := receiver.waitFor(t, 1)
	if len(got) != 1 || got[0].path != "/second" || got[0].title != "Security updates are waiting" {
		t.Errorf("the webhooks got %+v, want second's alone", got)
	}
}

func TestSignInFromANewDeviceGoesToEveryAdminThatAskedForIt(t *testing.T) {
	receiver := newTestReceiver(t)
	fixture := newFixture(t, receiver.transport())
	fixture.save("boss", webhookTo("https://hooks.example.net/boss"))
	fixture.save("second", Settings{WebhookOn: true, WebhookAddress: "https://hooks.example.net/tick-off"})
	fixture.save("third", Settings{WebhookAddress: "https://hooks.example.net/webhook-off", NewDeviceSignIns: true})
	fixture.run()

	fixture.service.SignedInFromNewDevice("second", "203.0.113.9:51234")
	got := receiver.waitFor(t, 1)
	if got[0].path != "/boss" || got[0].title != "Sign-in from a new device" {
		t.Errorf("the receiver got %+v", got[0])
	}
	if !strings.Contains(got[0].line, "second") || !strings.Contains(got[0].line, "203.0.113.9") || strings.Contains(got[0].line, "51234") {
		t.Errorf("the line is %q, want the username and the address without its port", got[0].line)
	}

	// The admin that turns the webhook on is told of the next sign-in, the others still are not.
	fixture.save("third", webhookTo("https://hooks.example.net/third"))
	fixture.service.SignedInFromNewDevice("boss", "not an address")
	got = receiver.waitFor(t, 3)
	paths := []string{got[1].path, got[2].path}
	if len(got) != 3 || paths[0] != "/boss" || paths[1] != "/third" {
		t.Errorf("the second sign-in went to %v, want /boss and /third", paths)
	}
	if !strings.Contains(got[1].line, "an unknown address") {
		t.Errorf("the line for an address that cannot be read is %q", got[1].line)
	}
}

func TestSignInDoesNotWaitAndAFullQueueDrops(t *testing.T) {
	release := make(chan struct{})
	never := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer never.Close()
	defer close(release)
	receiver := &testReceiver{server: never}
	fixture := newFixture(t, receiver.transport())
	fixture.save("boss", webhookTo("https://hooks.example.net/never-answers"))

	// Nothing sends yet, so the queue fills: 32 wait and every further one is dropped.
	started := time.Now()
	for range queueLength + 5 {
		fixture.service.SignedInFromNewDevice("boss", "203.0.113.9:51234")
	}
	if waited := time.Since(started); waited > time.Second {
		t.Errorf("37 sign-ins waited %v for the queue", waited)
	}
	if waiting := len(fixture.service.queue); waiting != queueLength {
		t.Errorf("%d notifications wait, want %d", waiting, queueLength)
	}

	// With the sender stuck on a receiver that never answers, a sign-in still goes on at once.
	fixture.run()
	started = time.Now()
	fixture.service.SignedInFromNewDevice("boss", "203.0.113.9:51234")
	if waited := time.Since(started); waited > time.Second {
		t.Errorf("a sign-in waited %v for a receiver that never answers", waited)
	}
}

// Rule: a sign-in from a new device waits in the queue, and when its webhook refuses it or is
// not reached, the server's log gets one line that names the admin and the reason, and not the
// address of the webhook.
func TestSignInNotificationThatIsNotDeliveredIsLoggedWithItsReason(t *testing.T) {
	receiver := newTestReceiver(t)
	receiver.status = http.StatusForbidden
	// A name that points inward: the real address check, on a connection to this machine.
	pointsInward := newTransport(publicaddress.IsPublicAddress)
	dial := pointsInward.DialContext
	pointsInward.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return dial(ctx, network, receiver.server.Listener.Addr().String())
	}
	tests := []struct {
		why       string
		transport http.RoundTripper
		reason    string
	}{
		{"a receiver that answers 403", receiver.transport(), "was not taken by the webhook of boss: it answered 403"},
		{"a name that points to 127.0.0.1", pointsInward, "did not reach the webhook of boss: " + ErrNotReached.Error() + ": dial tcp " +
			receiver.server.Listener.Addr().String() + ": " + ErrNotPublic.Error() + ": 127.0.0.1"},
	}
	var logged bytes.Buffer
	writerOfTheLog := log.Writer()
	log.SetOutput(&logged)
	defer log.SetOutput(writerOfTheLog)
	for _, test := range tests {
		fixture := newFixture(t, test.transport)
		fixture.save("boss", webhookTo("https://hooks.example.net/secret-topic"))
		logged.Reset()

		fixture.service.SignedInFromNewDevice("second", "203.0.113.9:51234")
		if waiting := len(fixture.service.queue); waiting != 1 {
			t.Fatalf("%s: %d notifications wait after the sign-in, want 1", test.why, waiting)
		}
		fixture.service.tellAdmins(context.Background(), <-fixture.service.queue, tickNewDeviceSignIns)

		lines := strings.Split(strings.TrimSuffix(logged.String(), "\n"), "\n")
		const what = `the notification "Sign-in from a new device" `
		if len(lines) != 1 || !strings.HasSuffix(lines[0], what+test.reason) || strings.Contains(lines[0], "secret-topic") {
			t.Errorf("%s: the log got %q, want one line that ends %q", test.why, lines, what+test.reason)
		}
	}
	if len(receiver.received()) != 1 {
		t.Errorf("the receiver got %d notifications, want the refused one alone", len(receiver.received()))
	}
}
