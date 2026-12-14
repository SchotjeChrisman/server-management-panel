package lostpassword

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
)

var ctx = context.Background()

const panelAddress = "https://panel.example.com:2222"

var (
	client      = netip.MustParseAddr("198.51.100.7")
	otherClient = netip.MustParseAddr("198.51.100.8")
)

// sentMail is one message the stand-in mail server took.
type sentMail struct {
	to, subject, text string
}

// fixture is the service on a database file of its own, with these accounts:
//
//	boss     admin, anna@example.net
//	hostco   reseller of boss, hostco@example.net
//	alice    user of hostco, alice@example.net
//	odd      user of hostco, with an address the mail server does not take
type fixture struct {
	t        *testing.T
	now      time.Time
	database *sql.DB
	settings *settings.Store
	service  *Service

	lock sync.Mutex
	sent []sentMail
	// failSend is what the stand-in mail server answers; nil: taken.
	failSend error
	// passwordsSet are the accounts setPassword was called for, as "username:password".
	passwordsSet []string
	// whileSettingPassword, when set, is called as setPassword begins.
	whileSettingPassword func()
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
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, Schema); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	fixture := &fixture{t: t, now: time.Date(2026, time.December, 12, 9, 0, 0, 0, time.UTC), database: database, settings: settingsStore}
	fixture.service = New(database, store, settingsStore, fixture.setPassword, fixture.sendMail, fixture.clock)
	fixture.addAccount("boss", accounts.RoleAdmin, "boss", "anna@example.net")
	fixture.addAccount("hostco", accounts.RoleReseller, "boss", "hostco@example.net")
	fixture.addAccount("alice", accounts.RoleUser, "hostco", "alice@example.net")
	fixture.addAccount("odd", accounts.RoleUser, "hostco", "o|dd@example.net")
	return fixture
}

func (fixture *fixture) clock() time.Time {
	fixture.lock.Lock()
	defer fixture.lock.Unlock()
	return fixture.now
}

func (fixture *fixture) advance(duration time.Duration) {
	fixture.lock.Lock()
	defer fixture.lock.Unlock()
	fixture.now = fixture.now.Add(duration)
}

func (fixture *fixture) sendMail(ctx context.Context, to, subject, text string) error {
	fixture.lock.Lock()
	defer fixture.lock.Unlock()
	if fixture.failSend != nil {
		return fixture.failSend
	}
	fixture.sent = append(fixture.sent, sentMail{to: to, subject: subject, text: text})
	return nil
}

func (fixture *fixture) setPassword(ctx context.Context, username string, password accounts.NewPassword) error {
	if fixture.whileSettingPassword != nil {
		fixture.whileSettingPassword()
	}
	if password.Password != password.Repeat {
		return &accounts.FieldError{Field: accounts.FieldRepeatPassword, Message: "The two passwords are not the same."}
	}
	fixture.lock.Lock()
	defer fixture.lock.Unlock()
	fixture.passwordsSet = append(fixture.passwordsSet, username+":"+password.Password)
	return nil
}

func (fixture *fixture) addAccount(username string, role accounts.Role, creator, email string) {
	fixture.t.Helper()
	limits, err := json.Marshal(accounts.UnlimitedLimits())
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.exec(`INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
			package_name, suspended, not_finished, sessions_count_from)
		VALUES (?, ?, ?, ?, '', ?, '', '', 0, 0, 0)`, username, string(role), creator, email, string(limits))
}

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

// ask is a request of the form from a client, followed by its turn in Run.
func (fixture *fixture) ask(username string, from netip.Addr) {
	fixture.t.Helper()
	if err := fixture.service.Ask(ctx, username, from, panelAddress); err != nil {
		fixture.t.Fatal(err)
	}
	fixture.runQueue()
}

// runQueue does what Run does with every request that waits.
func (fixture *fixture) runQueue() {
	fixture.t.Helper()
	for {
		select {
		case waiting := <-fixture.service.queue:
			if err := fixture.service.mailLink(ctx, waiting); err != nil {
				fixture.t.Logf("not mailed: %v", err)
			}
		default:
			return
		}
	}
}

// mailsTo returns the messages sent to an address so far.
func (fixture *fixture) mailsTo(address string) []sentMail {
	fixture.lock.Lock()
	defer fixture.lock.Unlock()
	var found []sentMail
	for _, mail := range fixture.sent {
		if mail.to == address {
			found = append(found, mail)
		}
	}
	return found
}

// lastToken returns the token of the last link mailed to an address.
func (fixture *fixture) lastToken(address string) string {
	fixture.t.Helper()
	mails := fixture.mailsTo(address)
	if len(mails) == 0 {
		fixture.t.Fatalf("no link was mailed to %s", address)
	}
	_, afterPath, found := strings.Cut(mails[len(mails)-1].text, panelAddress+ResetPath)
	if !found {
		fixture.t.Fatalf("the mail holds no link: %q", mails[len(mails)-1].text)
	}
	token, _, _ := strings.Cut(afterPath, "\n")
	return token
}

// rowsNamed counts the request rows under a name, of any kind.
func (fixture *fixture) rowsNamed(name string) int {
	fixture.t.Helper()
	var count int
	if err := fixture.database.QueryRow("SELECT COUNT(*) FROM password_reset_requests WHERE name = ?", name).Scan(&count); err != nil {
		fixture.t.Fatal(err)
	}
	return count
}

func (fixture *fixture) wantLinkWorks(token, username string) {
	fixture.t.Helper()
	if got, err := fixture.service.AccountOf(ctx, token); err != nil || got != username {
		fixture.t.Errorf("the link is for %q with error %v, want it to work for %s", got, err, username)
	}
}

func (fixture *fixture) wantLinkGone(token string) {
	fixture.t.Helper()
	if got, err := fixture.service.AccountOf(ctx, token); !errors.Is(err, ErrLinkGone) {
		fixture.t.Errorf("the link is for %q with error %v, want ErrLinkGone", got, err)
	}
}

func newPassword(password string) accounts.NewPassword {
	return accounts.NewPassword{Password: password, Repeat: password}
}

func TestALinkIsMailedToTheAccountsAddressAndWorksForAnHour(t *testing.T) {
	fixture := newFixture(t)

	fixture.ask("alice", client)

	mails := fixture.mailsTo("alice@example.net")
	if len(mails) != 1 || mails[0].subject != "Choose a new password" || !strings.Contains(mails[0].text, "alice") {
		t.Fatalf("mailed %+v, want one link for alice", mails)
	}
	token := fixture.lastToken("alice@example.net")
	if len(token) != 43 {
		t.Errorf("the token %q is %d characters, want 32 bytes in base64 without padding", token, len(token))
	}
	fixture.wantLinkWorks(token, "alice")
	fixture.advance(LinkWorks - time.Second)
	fixture.wantLinkWorks(token, "alice")
	fixture.advance(time.Second)
	fixture.wantLinkGone(token)
}

func TestTheDatabaseKeepsTheHashOfTheTokenOnly(t *testing.T) {
	fixture := newFixture(t)
	fixture.ask("alice", client)
	token := fixture.lastToken("alice@example.net")

	var stored []byte
	if err := fixture.database.QueryRow("SELECT token_hash FROM password_resets").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), token) || len(stored) != 32 {
		t.Errorf("stored %x, want the SHA-256 hash of the token", stored)
	}
}

func TestALinkWorksOnce(t *testing.T) {
	fixture := newFixture(t)
	fixture.ask("alice", client)
	token := fixture.lastToken("alice@example.net")

	username, err := fixture.service.Reset(ctx, token, newPassword("a new long password"))

	if err != nil || username != "alice" {
		t.Fatalf("reset %q with error %v, want alice", username, err)
	}
	if want := "alice:a new long password"; len(fixture.passwordsSet) != 1 || fixture.passwordsSet[0] != want {
		t.Errorf("set %q, want %q", fixture.passwordsSet, want)
	}
	if _, err := fixture.service.Reset(ctx, token, newPassword("another password")); !errors.Is(err, ErrLinkGone) {
		t.Errorf("the second reset got %v, want ErrLinkGone", err)
	}
}

// Rule: a link that ran out is gone for Reset too: it sets no password.
func TestAnExpiredLinkSetsNoPassword(t *testing.T) {
	fixture := newFixture(t)
	fixture.ask("alice", client)
	token := fixture.lastToken("alice@example.net")
	fixture.advance(LinkWorks)

	username, err := fixture.service.Reset(ctx, token, newPassword("a new long password"))

	if !errors.Is(err, ErrLinkGone) || username != "" {
		t.Errorf("reset %q with error %v, want no account and ErrLinkGone", username, err)
	}
	if len(fixture.passwordsSet) != 0 {
		t.Errorf("set %q with an expired link, want no password", fixture.passwordsSet)
	}
}

// Rule: a link works once also for two requests at the same moment: the second finds it used
// while the first is still setting the password.
func TestALinkWorksOnceForTwoRequestsAtOnce(t *testing.T) {
	fixture := newFixture(t)
	fixture.ask("alice", client)
	token := fixture.lastToken("alice@example.net")
	firstIsSetting, letFirstGoOn := make(chan struct{}), make(chan struct{})
	fixture.whileSettingPassword = func() {
		fixture.whileSettingPassword = nil
		close(firstIsSetting)
		<-letFirstGoOn
	}
	firstDone := make(chan error)
	go func() {
		_, err := fixture.service.Reset(ctx, token, newPassword("the first password"))
		firstDone <- err
	}()
	<-firstIsSetting

	_, secondErr := fixture.service.Reset(ctx, token, newPassword("the second password"))
	close(letFirstGoOn)

	if err := <-firstDone; err != nil {
		t.Errorf("the first reset got %v, want it done", err)
	}
	if !errors.Is(secondErr, ErrLinkGone) {
		t.Errorf("the second reset got %v, want ErrLinkGone", secondErr)
	}
	if want := "alice:the first password"; len(fixture.passwordsSet) != 1 || fixture.passwordsSet[0] != want {
		t.Errorf("set %q, want %q alone", fixture.passwordsSet, want)
	}
}

// Rule: only the newest link works, so a link put back after a refused password does not come
// back beside a newer one mailed meanwhile.
func TestARefusedPasswordDoesNotBringBackALinkANewerOneReplaced(t *testing.T) {
	fixture := newFixture(t)
	fixture.ask("alice", client)
	first := fixture.lastToken("alice@example.net")
	fixture.whileSettingPassword = func() {
		fixture.whileSettingPassword = nil
		fixture.ask("alice", client)
	}

	_, err := fixture.service.Reset(ctx, first, accounts.NewPassword{Password: "a new long password", Repeat: "something else"})

	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) {
		t.Fatalf("got %v, want the refusal of the form", err)
	}
	fixture.wantLinkGone(first)
	fixture.wantLinkWorks(fixture.lastToken("alice@example.net"), "alice")
}

func TestARefusedPasswordLeavesTheLinkWorking(t *testing.T) {
	fixture := newFixture(t)
	fixture.ask("alice", client)
	token := fixture.lastToken("alice@example.net")

	_, err := fixture.service.Reset(ctx, token, accounts.NewPassword{Password: "a new long password", Repeat: "something else"})

	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) {
		t.Fatalf("got %v, want the refusal of the form", err)
	}
	fixture.wantLinkWorks(token, "alice")
}

func TestASecondLinkEndsTheFirst(t *testing.T) {
	fixture := newFixture(t)
	fixture.ask("alice", client)
	first := fixture.lastToken("alice@example.net")

	fixture.ask("alice", client)

	second := fixture.lastToken("alice@example.net")
	fixture.wantLinkGone(first)
	fixture.wantLinkWorks(second, "alice")
}

func TestAMailThatIsNotSentLeavesTheOlderLinkAndCountsForNoAccount(t *testing.T) {
	fixture := newFixture(t)
	fixture.ask("alice", client)
	first := fixture.lastToken("alice@example.net")
	fixture.failSend = errors.New("the mail server did not take it")

	fixture.ask("alice", client)

	fixture.wantLinkWorks(first, "alice")
	if rows := fixture.rowsNamed("alice"); rows != 1 {
		t.Errorf("alice has %d request rows, want the one of the mail that was sent", rows)
	}
}

func TestNoLinkGoesWhereTheRulesSayNone(t *testing.T) {
	tests := map[string]func(fixture *fixture) (username string){
		"an unknown name":                          func(*fixture) string { return "nobody" },
		"a name that breaks its rule":              func(*fixture) string { return "Alice'--" },
		"an address the mail server does not take": func(*fixture) string { return "odd" },
		"a suspended account": func(fixture *fixture) string {
			fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'alice'")
			return "alice"
		},
		"a user whose reseller is suspended": func(fixture *fixture) string {
			fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'hostco'")
			return "alice"
		},
		"an account that is not finished": func(fixture *fixture) string {
			fixture.exec("UPDATE accounts SET not_finished = 1 WHERE username = 'alice'")
			return "alice"
		},
	}
	for name, prepare := range tests {
		t.Run(name, func(t *testing.T) {
			fixture := newFixture(t)
			username := prepare(fixture)

			fixture.ask(username, client)

			if len(fixture.sent) != 0 {
				t.Errorf("mailed %+v, want nothing", fixture.sent)
			}
			if rows := fixture.rowsNamed(username); rows != 0 {
				t.Errorf("stored %d rows under %q, want none", rows, username)
			}
			if rows := fixture.rowsNamed(client.String()); rows != 1 {
				t.Errorf("stored %d rows under the client, want one", rows)
			}
		})
	}
}

func TestNoLinkGoesWithoutAHostname(t *testing.T) {
	fixture := newFixture(t)

	if err := fixture.service.Ask(ctx, "alice", client, ""); err != nil {
		t.Fatal(err)
	}
	fixture.runQueue()

	if len(fixture.sent) != 0 {
		t.Errorf("mailed %+v, want nothing", fixture.sent)
	}
}

func TestAskDoesTheSameWorkWhateverTheUsername(t *testing.T) {
	for _, username := range []string{"alice", "nobody", "Alice'--", ""} {
		// Quoted, so that the empty name does not become "#00": the "#" would end the path of the
		// test's database file.
		t.Run(strconv.Quote(username), func(t *testing.T) {
			fixture := newFixture(t)

			if err := fixture.service.Ask(ctx, username, client, panelAddress); err != nil {
				t.Fatal(err)
			}

			if len(fixture.service.queue) != 1 || fixture.rowsNamed(client.String()) != 1 || len(fixture.sent) != 0 {
				t.Errorf("queued %d, stored %d client rows and mailed %d, want one, one and nothing until Run",
					len(fixture.service.queue), fixture.rowsNamed(client.String()), len(fixture.sent))
			}
		})
	}
}

func TestAClientAsksFiveTimesAnHour(t *testing.T) {
	fixture := newFixture(t)
	for range maxClientRequests {
		fixture.ask("nobody", client)
	}

	fixture.ask("alice", client)
	if mails := fixture.mailsTo("alice@example.net"); len(mails) != 0 {
		t.Errorf("the sixth request mailed %+v, want nothing", mails)
	}
	fixture.ask("alice", otherClient)
	if mails := fixture.mailsTo("alice@example.net"); len(mails) != 1 {
		t.Errorf("another client's request mailed %d links, want one", len(mails))
	}
	fixture.advance(countedOver)
	fixture.ask("alice", client)
	if mails := fixture.mailsTo("alice@example.net"); len(mails) != 2 {
		t.Errorf("an hour later the client's request mailed %d links in all, want two", len(mails))
	}
}

func TestTwoAddressesOfOneIPv6SlashSixtyFourAreOneClient(t *testing.T) {
	fixture := newFixture(t)
	for range maxClientRequests {
		fixture.ask("nobody", netip.MustParseAddr("2001:db8:1:2::1"))
	}

	fixture.ask("alice", netip.MustParseAddr("2001:db8:1:2:ffff::9"))
	if mails := fixture.mailsTo("alice@example.net"); len(mails) != 0 {
		t.Errorf("mailed %d links, want none: the /64 has asked five times", len(mails))
	}
	fixture.ask("alice", netip.MustParseAddr("2001:db8:1:3::1"))
	if mails := fixture.mailsTo("alice@example.net"); len(mails) != 1 {
		t.Errorf("another /64 got %d links mailed, want one", len(mails))
	}
}

func TestAnAccountGetsThreeLinksAnHourAndTheThirdStillWorks(t *testing.T) {
	fixture := newFixture(t)
	clients := []netip.Addr{client, otherClient, netip.MustParseAddr("198.51.100.9"), netip.MustParseAddr("198.51.100.10")}
	for _, from := range clients[:maxAccountMails] {
		fixture.ask("alice", from)
	}
	third := fixture.lastToken("alice@example.net")

	fixture.ask("alice", clients[maxAccountMails])

	if mails := fixture.mailsTo("alice@example.net"); len(mails) != maxAccountMails {
		t.Errorf("mailed %d links, want %d", len(mails), maxAccountMails)
	}
	fixture.wantLinkWorks(third, "alice")
}

func TestTheServerMailsSixtyLinksAnHour(t *testing.T) {
	fixture := newFixture(t)
	for number := range maxServerMails {
		username := "user" + string(rune('a'+number/26)) + string(rune('a'+number%26))
		fixture.addAccount(username, accounts.RoleUser, "hostco", username+"@example.net")
		fixture.ask(username, netip.AddrFrom4([4]byte{198, 51, 100, byte(number)}))
	}

	fixture.ask("alice", client)

	if mails := fixture.mailsTo("alice@example.net"); len(mails) != 0 {
		t.Errorf("mailed %d links to alice, want none past the server's %d", len(mails), maxServerMails)
	}
	if len(fixture.sent) != maxServerMails {
		t.Errorf("mailed %d links in all, want %d", len(fixture.sent), maxServerMails)
	}
}

func TestAFullQueueDropsTheRequest(t *testing.T) {
	fixture := newFixture(t)
	for number := range queueLength {
		if err := fixture.service.Ask(ctx, "nobody", netip.AddrFrom4([4]byte{198, 51, 100, byte(number)}), panelAddress); err != nil {
			t.Fatal(err)
		}
	}

	if err := fixture.service.Ask(ctx, "alice", client, panelAddress); err != nil {
		t.Fatal(err)
	}
	fixture.runQueue()

	if mails := fixture.mailsTo("alice@example.net"); len(mails) != 0 {
		t.Errorf("mailed %+v, want the request dropped", mails)
	}
}

func TestOldRequestRowsGoWhenOneIsWritten(t *testing.T) {
	fixture := newFixture(t)
	fixture.ask("alice", client)
	fixture.advance(countedOver)

	fixture.ask("nobody", otherClient)

	if rows := fixture.rowsNamed("alice") + fixture.rowsNamed(client.String()); rows != 0 {
		t.Errorf("%d rows of an hour ago are left, want none", rows)
	}
}

func TestRunMailsWhatWaitsUntilItsContextEnds(t *testing.T) {
	fixture := newFixture(t)
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		fixture.service.Run(runCtx)
		close(done)
	}()

	if err := fixture.service.Ask(ctx, "alice", client, panelAddress); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(fixture.mailsTo("alice@example.net")) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	stop()
	<-done

	if len(fixture.mailsTo("alice@example.net")) != 1 {
		t.Error("Run mailed no link")
	}
}

func TestIsOnFollowsTheSetting(t *testing.T) {
	fixture := newFixture(t)
	if !fixture.service.IsOn() {
		t.Error("off before the setting was saved, want on as the setting starts")
	}
	// A tick is on when its key is sent; the server card without the tick turns it off.
	withoutTheTick := map[settings.Key]string{
		settings.TimeoutSeconds: "20", settings.SessionTimeoutMinutes: "60", settings.MaxUploadBytes: "10485760",
		settings.ApacheLogBackups: "3", settings.FailedSignInsBeforeBlock: "10", settings.PartitionWarningPercent: "90",
		settings.PartitionCheckEvery: settings.EveryDay,
	}
	if err := fixture.settings.Save(ctx, settings.CardServer, withoutTheTick); err != nil {
		t.Fatal(err)
	}
	if fixture.service.IsOn() {
		t.Error("on after the setting was turned off")
	}
}
