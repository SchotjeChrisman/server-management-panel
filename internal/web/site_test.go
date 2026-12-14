package web

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/api"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/messages"
	"serverpanel/internal/notify"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/signin"
	"serverpanel/internal/welcome"
)

// fakeRootService stands in for the root service: it makes no system users, it refuses
// the one name the system is said to have already, and it writes down what it was asked.
type fakeRootService struct {
	nameTheSystemHas string

	lock  sync.Mutex
	asked []string // "create alice", "delete alice", in the order they came
}

func (fake *fakeRootService) CreateUser(ctx context.Context, username string) error {
	fake.noteDown("create " + username)
	if username == fake.nameTheSystemHas {
		return &rootapi.RefusedError{Reason: "the system already has a user of that name"}
	}
	return nil
}

func (fake *fakeRootService) DeleteUser(ctx context.Context, username string) error {
	fake.noteDown("delete " + username)
	return nil
}

func (fake *fakeRootService) noteDown(request string) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, request)
}

// requests returns what the root service was asked since the panel started, as one text.
func (fake *fakeRootService) requests() string {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return strings.Join(fake.asked, ", ")
}

// testPanel is the whole panel on a database file of its own, as panel-web wires it.
type testPanel struct {
	t             *testing.T
	database      *sql.DB
	handler       http.Handler
	store         *accounts.Store
	service       *accounts.Service
	messages      *messages.Service
	sessions      *signin.Sessions
	settings      *settings.Store
	activity      *activity.Log
	tokens        *apitokens.Service
	notifications *notify.Service
	// webhooks is where the panel's webhooks go: nowhere, until a test gives it a receiver.
	webhooks      *testWebhooks
	certificates  *fakeCertificates
	rootService   *fakeRootService
	setupCodePath string
}

func newTestPanel(t *testing.T) *testPanel {
	t.Helper()
	return newTestPanelIn(t, t.TempDir())
}

const databaseFile = "panel.db"

// panelHostname is the hostname of every test panel: the name httptest.NewRequest asks for.
const panelHostname = "example.com"

// newTestPanelIn starts a panel in a folder, on the database file that is there or on a new one.
func newTestPanelIn(t *testing.T, folder string) *testPanel {
	t.Helper()
	return newTestPanelNamed(t, folder, panelHostname)
}

// newTestPanelNamed starts a panel whose hostname was set on the server, or one without a
// hostname when the name is empty.
func newTestPanelNamed(t *testing.T, folder, hostname string) *testPanel {
	t.Helper()
	return startTestPanel(t, folder, hostname, time.Now)
}

// startTestPanel starts a panel that reads the time from the clock given.
func startTestPanel(t *testing.T, folder, hostname string, now func() time.Time) *testPanel {
	t.Helper()
	ctx := context.Background()
	database, err := accounts.OpenDatabase(filepath.Join(folder, databaseFile))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store, err := accounts.NewStore(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	rootService := &fakeRootService{}
	service := accounts.NewService(store, rootService, rootapi.ValidUsername, now)
	tableStatements := []string{
		accounts.Schema, signin.Schema, settings.Schema, messages.Schema, welcome.Schema,
		activity.Schema, apitokens.Schema, notify.Schema,
	}
	if err := accounts.UpgradeSchema(ctx, database, tableStatements...); err != nil {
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
	sessions := signin.NewSessions(database, store, settingsStore, now)
	setupCodePath := filepath.Join(folder, "setup-code")
	firstRun := signin.NewFirstRun(store, service, setupCodePath)
	if _, err := firstRun.Start(ctx); err != nil {
		t.Fatal(err)
	}
	messageSystem := messages.New(database, store, now)
	activityLog := activity.New(database, now)
	tokens := apitokens.New(database, store, now)
	webhooks := &testWebhooks{}
	notifications := notify.New(database, settingsStore, notify.NewSender(webhooks))
	sendUntilTheTestEnds(t, notifications)
	certificates := &fakeCertificates{}
	handler := NewHandler(Parts{
		Accounts:        service,
		Sessions:        sessions,
		FirstRun:        firstRun,
		Settings:        settingsStore,
		Messages:        messageSystem,
		Welcome:         welcome.NewStore(database),
		Activity:        activityLog,
		Tokens:          tokens,
		Notifications:   notifications,
		API:             api.NewHandler(service, tokens, sessions, activityLog, now),
		KeepCertificate: certificates.keepSelfSigned,
		Now:             now,
		SetupCodePath:   setupCodePath,
	})
	return &testPanel{
		t:             t,
		database:      database,
		handler:       handler,
		store:         store,
		service:       service,
		messages:      messageSystem,
		sessions:      sessions,
		settings:      settingsStore,
		activity:      activityLog,
		tokens:        tokens,
		notifications: notifications,
		webhooks:      webhooks,
		certificates:  certificates,
		rootService:   rootService,
		setupCodePath: setupCodePath,
	}
}

// fakeCertificates stands in for the panel's certificates: it writes down for which names the
// self-signed one was to be kept.
type fakeCertificates struct {
	lock     sync.Mutex
	keptFor  [][]string
	failWith error
}

func (fake *fakeCertificates) keepSelfSigned(hostnames []string) error {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.keptFor = append(fake.keptFor, hostnames)
	return fake.failWith
}

// testWebhooks is the way out of the panel's webhook sender in a test. It leads nowhere until
// a test sets the transport to a receiver of its own.
type testWebhooks struct {
	lock      sync.Mutex
	transport http.RoundTripper
}

func (webhooks *testWebhooks) RoundTrip(request *http.Request) (*http.Response, error) {
	webhooks.lock.Lock()
	transport := webhooks.transport
	webhooks.lock.Unlock()
	if transport == nil {
		return nil, errors.New("this test has no receiver for webhooks")
	}
	return transport.RoundTrip(request)
}

func (webhooks *testWebhooks) goTo(transport http.RoundTripper) {
	webhooks.lock.Lock()
	defer webhooks.lock.Unlock()
	webhooks.transport = transport
}

// sendUntilTheTestEnds runs the goroutine that sends the notifications of sign-ins, as
// panel-web does, and ends it with the test.
func sendUntilTheTestEnds(t *testing.T, notifications *notify.Service) {
	ctx, stop := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		notifications.Run(ctx)
	}()
	t.Cleanup(func() {
		stop()
		<-finished
	})
}

// passwordOf is the password every test account gets.
func passwordOf(username string) string {
	return "the password of " + username
}

func newAccount(username, packageName string) accounts.NewAccount {
	return accounts.NewAccount{
		Username:    username,
		Email:       username + "@example.com",
		Password:    passwordOf(username),
		PackageName: packageName,
	}
}

// The accounts most tests use: the admin boss, its reseller hostco and that reseller's user alice.
const (
	resellerPackage = "Reseller_500"
	userPackage     = "Standard"
)

func (panel *testPanel) addBoss() accounts.Account {
	panel.t.Helper()
	boss, err := panel.service.CreateFirstAdmin(context.Background(), newAccount("boss", ""))
	if err != nil {
		panel.t.Fatal(err)
	}
	return boss
}

func (panel *testPanel) addHostco(boss accounts.Account) accounts.Account {
	panel.t.Helper()
	ctx := context.Background()
	limits := accounts.LimitsForm{DiskSpaceMB: "100000", NameServers: string(accounts.NameServersNone)}
	if _, err := panel.service.AddPackage(ctx, boss, accounts.KindReseller, accounts.PackageForm{Name: resellerPackage, Limits: limits}); err != nil {
		panel.t.Fatal(err)
	}
	hostco, err := panel.service.CreateReseller(ctx, boss, newAccount("hostco", resellerPackage))
	if err != nil {
		panel.t.Fatal(err)
	}
	return hostco
}

func (panel *testPanel) addAlice(hostco accounts.Account) accounts.Account {
	panel.t.Helper()
	ctx := context.Background()
	limits := accounts.LimitsForm{DiskSpaceMB: "5000", EmailAccounts: "25"}
	if _, err := panel.service.AddPackage(ctx, hostco, accounts.KindUser, accounts.PackageForm{Name: userPackage, Limits: limits}); err != nil {
		panel.t.Fatal(err)
	}
	alice, err := panel.service.CreateUser(ctx, hostco, newAccount("alice", userPackage))
	if err != nil {
		panel.t.Fatal(err)
	}
	return alice
}

// visitor is a browser: it keeps the cookies it was given and sends them with every request.
type visitor struct {
	panel *testPanel
	// cookie is the session cookie, nil while the visitor has none.
	cookie *http.Cookie
	// otherCookies holds the cookie of a sign-in that waits for its second step and the one the
	// device is known by, each by its name.
	otherCookies map[string]*http.Cookie
	// userAgent is the User-Agent header the visitor sends; empty: none.
	userAgent string
}

func (panel *testPanel) newVisitor() *visitor {
	return &visitor{panel: panel}
}

// visitorWithToken is someone who got hold of a copy of a session cookie.
func (panel *testPanel) visitorWithToken(token string) *visitor {
	return &visitor{panel: panel, cookie: &http.Cookie{Name: sessionCookieName, Value: token}}
}

func (visitor *visitor) get(path string) *httptest.ResponseRecorder {
	return visitor.send(httptest.NewRequest(http.MethodGet, path, nil))
}

func (visitor *visitor) post(path string, fields url.Values) *httptest.ResponseRecorder {
	return visitor.send(formRequest(path, fields))
}

func formRequest(path string, fields url.Values) *http.Request {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(fields.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return request
}

// send sends a request with the visitor's cookies and keeps the cookies the answer sets or clears.
func (visitor *visitor) send(request *http.Request) *httptest.ResponseRecorder {
	if visitor.cookie != nil {
		request.AddCookie(visitor.cookie)
	}
	for _, cookie := range visitor.otherCookies {
		request.AddCookie(cookie)
	}
	if visitor.userAgent != "" {
		request.Header.Set("User-Agent", visitor.userAgent)
	}
	answer := httptest.NewRecorder()
	visitor.panel.handler.ServeHTTP(answer, request)
	for _, cookie := range answer.Result().Cookies() {
		visitor.keep(cookie)
	}
	return answer
}

// keep does with a cookie of an answer what a browser does: it replaces the one of that name,
// or drops it when the answer clears it.
func (visitor *visitor) keep(cookie *http.Cookie) {
	isCleared := cookie.MaxAge < 0
	if cookie.Name == sessionCookieName {
		visitor.cookie = cookie
		if isCleared {
			visitor.cookie = nil
		}
		return
	}
	if isCleared {
		delete(visitor.otherCookies, cookie.Name)
		return
	}
	if visitor.otherCookies == nil {
		visitor.otherCookies = map[string]*http.Cookie{}
	}
	visitor.otherCookies[cookie.Name] = cookie
}

// signIn signs the visitor in through the form and fails the test when that is refused.
func (visitor *visitor) signIn(username string) {
	visitor.panel.t.Helper()
	answer := visitor.post("/sign-in", url.Values{"username": {username}, "password": {passwordOf(username)}})
	wantRedirect(visitor.panel.t, answer, "/")
	if visitor.cookie == nil {
		visitor.panel.t.Fatalf("signing in as %s set no session cookie", username)
	}
}

// signedInAs returns the account of the visitor's session, or "" when it has none that counts.
func (visitor *visitor) signedInAs() string {
	visitor.panel.t.Helper()
	if visitor.cookie == nil {
		return ""
	}
	session, err := visitor.panel.sessions.Session(context.Background(), visitor.cookie.Value, "192.0.2.1:1234")
	if errors.Is(err, signin.ErrNotSignedIn) {
		return ""
	}
	if err != nil {
		visitor.panel.t.Fatal(err)
	}
	return session.Account.Username
}

func wantStatus(t *testing.T, answer *httptest.ResponseRecorder, status int) {
	t.Helper()
	if answer.Code != status {
		t.Fatalf("status %d, want %d; the answer was:\n%s", answer.Code, status, answer.Body)
	}
}

func wantRedirect(t *testing.T, answer *httptest.ResponseRecorder, path string) {
	t.Helper()
	if answer.Code != http.StatusSeeOther || answer.Header().Get("Location") != path {
		t.Fatalf("status %d to %q, want a redirect to %q; the answer was:\n%s", answer.Code, answer.Header().Get("Location"), path, answer.Body)
	}
}

func firstRunFields(setupCode string) url.Values {
	return url.Values{
		"username":        {"boss"},
		"email":           {"boss@example.com"},
		"password":        {passwordOf("boss")},
		"password_repeat": {passwordOf("boss")},
		"setup_code":      {setupCode},
	}
}

func (panel *testPanel) setupCode() string {
	panel.t.Helper()
	content, err := os.ReadFile(panel.setupCodePath)
	if err != nil {
		panel.t.Fatal(err)
	}
	return strings.TrimSpace(string(content))
}

// canSignIn says whether the account exists and still has the password the tests gave it.
// It asks from an address of its own, so its failures do not count against a visitor.
func (panel *testPanel) canSignIn(username string) bool {
	panel.t.Helper()
	_, _, err := panel.sessions.SignIn(context.Background(), username, passwordOf(username), false, signin.Browser{RemoteAddr: "198.51.100.1:1000"})
	if err != nil && !errors.Is(err, signin.ErrWrongNameOrPassword) {
		panel.t.Fatal(err)
	}
	return err == nil
}

func TestFirstRun(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	visitor := panel.newVisitor()

	wantRedirect(t, visitor.get("/"), "/first-run")
	wantRedirect(t, visitor.get("/admin"), "/first-run")
	form := visitor.get("/first-run")
	wantStatus(t, form, http.StatusOK)
	wantAll(t, form.Body.String(), `action="/first-run"`, panel.setupCodePath)

	wrongCode := visitor.post("/first-run", firstRunFields("not the code"))
	wantStatus(t, wrongCode, statusRefusedForm)
	wantAll(t, wrongCode.Body.String(), "This is not the setup code", `value="boss"`)
	wantNone(t, wrongCode.Body.String(), passwordOf("boss"))

	noCode := visitor.post("/first-run", firstRunFields(""))
	wantStatus(t, noCode, statusRefusedForm)

	otherRepeat := firstRunFields(panel.setupCode())
	otherRepeat.Set("password_repeat", "another long password")
	notTheSame := visitor.post("/first-run", otherRepeat)
	wantStatus(t, notTheSame, statusRefusedForm)
	wantAll(t, notTheSame.Body.String(), "The two passwords are not the same.")

	shortPassword := firstRunFields(panel.setupCode())
	shortPassword.Set("password", "short")
	shortPassword.Set("password_repeat", "short")
	wantStatus(t, visitor.post("/first-run", shortPassword), statusRefusedForm)

	if panel.canSignIn("boss") {
		t.Fatal("a refused first-run form created the account")
	}
	wantStatus(t, visitor.get("/first-run"), http.StatusOK)

	wantRedirect(t, visitor.post("/first-run", firstRunFields(panel.setupCode())), "/sign-in")
	if _, err := os.Stat(panel.setupCodePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the setup-code file is still there: %v", err)
	}

	wantStatus(t, visitor.get("/first-run"), http.StatusNotFound)
	wantStatus(t, visitor.post("/first-run", firstRunFields("anything")), http.StatusNotFound)
	wantRedirect(t, visitor.get("/"), "/sign-in")

	visitor.signIn("boss")
	wantRedirect(t, visitor.get("/"), "/admin")
	wantStatus(t, visitor.get("/first-run"), http.StatusNotFound)
}

// The panel's own checks cannot know every name the system has; the root service's refusal is
// shown next to the username field and leaves first run open.
func TestFirstRunWithANameTheSystemHas(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.rootService.nameTheSystemHas = "boss"
	visitor := panel.newVisitor()

	answer := visitor.post("/first-run", firstRunFields(panel.setupCode()))
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(),
		`id="field-username-help"`,
		"The server cannot take this username: the system already has a user of that name.")
	wantStatus(t, visitor.get("/first-run"), http.StatusOK)
}

func TestSignInAndSignOut(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()

	form := visitor.get("/sign-in")
	wantStatus(t, form, http.StatusOK)
	wantAll(t, form.Body.String(), `action="/sign-in"`, `name="username"`, `name="password"`)

	wrongPassword := visitor.post("/sign-in", url.Values{"username": {"boss"}, "password": {"not the password"}})
	wantStatus(t, wrongPassword, statusRefusedForm)
	wantAll(t, wrongPassword.Body.String(), "Wrong username or password.")
	unknownName := visitor.post("/sign-in", url.Values{"username": {"nobody"}, "password": {"not the password"}})
	wantStatus(t, unknownName, statusRefusedForm)
	sameButForTheName := strings.ReplaceAll(unknownName.Body.String(), "nobody", "boss")
	if sameButForTheName != wrongPassword.Body.String() {
		t.Error("a wrong password and an unknown name are answered differently")
	}
	if visitor.cookie != nil {
		t.Fatal("a refused sign-in set a session cookie")
	}

	visitor.signIn("boss")
	if visitor.signedInAs() != "boss" {
		t.Fatal("the cookie of the sign-in is not a session of boss")
	}
	wantRedirect(t, visitor.get("/"), "/admin")

	token := visitor.cookie.Value
	wantRedirect(t, visitor.post("/sign-out", nil), "/signed-out")
	if visitor.cookie != nil {
		t.Error("signing out left the cookie in the browser")
	}
	wantStatus(t, visitor.get("/signed-out"), http.StatusOK)

	// The cookie is gone from this browser, but a copy of it must be worthless as well.
	wantRedirect(t, panel.visitorWithToken(token).get("/admin"), "/sign-in")
	wantRedirect(t, visitor.post("/sign-out", nil), "/sign-in")
}

func TestSessionCookie(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()

	first := panel.newVisitor()
	first.signIn("boss")
	cookie := first.cookie
	if cookie.Name != "__Host-panel_session" {
		t.Errorf("the cookie is named %q, want __Host-panel_session", cookie.Name)
	}
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Errorf("the cookie is %q, want Secure, HttpOnly, SameSite=Lax and Path=/", cookie.String())
	}
	if cookie.Domain != "" || cookie.MaxAge != 0 || !cookie.Expires.IsZero() {
		t.Errorf("the cookie is %q, want one without a domain or an end date", cookie.String())
	}
	if len(cookie.Value) != 64 {
		t.Errorf("the token has %d characters, want the 64 of 32 random bytes", len(cookie.Value))
	}

	second := panel.newVisitor()
	second.signIn("boss")
	if second.cookie.Value == cookie.Value {
		t.Error("two sign-ins got the same token")
	}
	first.signIn("boss")
	if first.cookie.Value == cookie.Value {
		t.Error("signing in again kept the old token")
	}
}

func TestCrossSitePostIsRefused(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	visitor.signIn("boss")

	fromAnotherSite := []http.Header{
		{"Sec-Fetch-Site": {"cross-site"}},
		{"Sec-Fetch-Site": {"same-site"}},
		{"Origin": {"https://evil.example"}},
		{"Origin": {"null"}},
		{"Origin": {""}},
		{"Origin": {"http://example.com"}},
		{"Origin": {"https://example.com:2222"}},
		{"Origin": {"https://example.com.evil.example"}},
		{"Origin": {"https://example.com/"}},
		{"Origin": {"https://EXAMPLE.com"}},
		{"Origin": {"https://example.com", "https://evil.example"}},
		{"Referer": {"http://evil.example/page"}},
		{"Referer": {"https://example.com.evil.example/"}},
		{"Referer": {"https://example.com@evil.example/"}},
		{"Referer": {"https://example.com:2222/admin"}},
		{"Referer": {"http://example.com/admin"}},
		{"Referer": {"https://example.com"}},
		{"Referer": {""}},
		{"Referer": {"::not an address"}},
		{"Origin": {"https://example.com"}, "Referer": {"https://evil.example/"}},
		// A browser cannot send this pair; the header that names another site decides.
		{"Sec-Fetch-Site": {"same-origin"}, "Origin": {"https://evil.example"}},
	}
	for _, headers := range fromAnotherSite {
		request := formRequest("/sign-out", nil)
		for name, values := range headers {
			request.Header[name] = values
		}
		wantStatus(t, visitor.send(request), http.StatusForbidden)
		if visitor.signedInAs() != "boss" {
			t.Fatalf("a POST with the headers %v signed boss out", headers)
		}
	}

	credentials := url.Values{"username": {"boss"}, "password": {passwordOf("boss")}}
	stranger := panel.newVisitor()
	request := formRequest("/sign-in", credentials)
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	wantStatus(t, stranger.send(request), http.StatusForbidden)
	if stranger.cookie != nil {
		t.Error("a cross-site sign-in got a session")
	}

	// What a browser sends with a form of the panel itself.
	request = formRequest("/sign-out", nil)
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	request.Header.Set("Origin", "https://"+request.Host)
	request.Header.Set("Referer", "https://"+request.Host+"/admin")
	wantRedirect(t, visitor.send(request), "/signed-out")
}

func TestGetToAPostOnlyRouteChangesNothing(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	visitor.signIn("boss")
	newPassword := "another long password"

	newPasswordFields := url.Values{"password": {newPassword}, "repeat_password": {newPassword}}
	currentPasswordField := url.Values{"current_password": {passwordOf("boss")}}
	everyField := url.Values{"password": {newPassword}, "repeat_password": {newPassword}, "current_password": {passwordOf("boss")}}

	wantStatus(t, visitor.get("/sign-out"), http.StatusMethodNotAllowed)
	wantStatus(t, visitor.get("/user/password?"+everyField.Encode()), http.StatusOK)
	if visitor.signedInAs() != "boss" {
		t.Fatal("a GET ended the session")
	}

	// A field in the address of a POST is not a form field either: the request is refused whole.
	wantStatus(t, visitor.post("/user/password?"+currentPasswordField.Encode(), newPasswordFields), http.StatusBadRequest)
	wantStatus(t, visitor.post("/user/password?"+newPasswordFields.Encode(), currentPasswordField), http.StatusBadRequest)
	if visitor.signedInAs() != "boss" {
		t.Fatal("a POST with fields in its address changed the password")
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete, http.MethodPatch} {
		wantStatus(t, visitor.send(httptest.NewRequest(method, "/sign-out", nil)), http.StatusMethodNotAllowed)
	}
	if visitor.signedInAs() != "boss" {
		t.Fatal("another method than POST ended the session")
	}
}

func TestBodyOverTheCapIsRefused(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	// The 64 KiB of the rule, written out so that a change of the cap fails here.
	const largestBody = 64 << 10
	credentials := url.Values{"username": {"boss"}, "password": {passwordOf("boss")}}
	// padded returns the right credentials in a body of exactly this many bytes.
	padded := func(bytes int) url.Values {
		fields := url.Values{"username": credentials["username"], "password": credentials["password"], "padding": {""}}
		fields.Set("padding", strings.Repeat("x", bytes-len(fields.Encode())))
		return fields
	}

	tooLarge := panel.newVisitor()
	wantStatus(t, tooLarge.post("/sign-in", padded(largestBody+1)), http.StatusRequestEntityTooLarge)
	if tooLarge.cookie != nil {
		t.Error("a sign-in with a body over the cap got a session")
	}
	justFits := panel.newVisitor()
	wantRedirect(t, justFits.post("/sign-in", padded(largestBody)), "/")

	// A body that is not a form is not parsed, and is refused all the same.
	notAForm := httptest.NewRequest(http.MethodPost, "/sign-out", strings.NewReader(strings.Repeat("x", largestBody+1)))
	notAForm.Header.Set("Content-Type", "application/octet-stream")
	wantStatus(t, justFits.send(notAForm), http.StatusRequestEntityTooLarge)
	if justFits.signedInAs() != "boss" {
		t.Error("a sign-out with a body over the cap ended the session")
	}
}

func TestFormThatCannotBeReadIsRefused(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	visitor.signIn("boss")

	request := httptest.NewRequest(http.MethodPost, "/sign-out", strings.NewReader("ticked=alice&ticked=%zz"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wantStatus(t, visitor.send(request), http.StatusBadRequest)
	if visitor.signedInAs() != "boss" {
		t.Error("half a form was acted on")
	}
}

// A handler reads the first value of a field in the body, so a second username or one in the
// address would pass unchecked. Ticked rows are the one field that comes more than once.
func TestRequestThatSaysOneThingTwiceIsRefused(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	visitor.signIn("boss")

	tests := []struct {
		target string
		body   string
		want   int
	}{
		{"/sign-out", "username=boss&username=alice", http.StatusBadRequest},
		{"/sign-out?username=alice", "", http.StatusBadRequest},
		{"/admin/admins/suspend", "ticked=nobody1&ticked=nobody2", http.StatusForbidden},
	}
	for _, test := range tests {
		request := httptest.NewRequest(http.MethodPost, test.target, strings.NewReader(test.body))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		wantStatus(t, visitor.send(request), test.want)
	}
	if visitor.signedInAs() != "boss" {
		t.Error("a request that says one thing twice was acted on")
	}
}

// Every level's pages with every kind of session and with none.
func TestLevelPages(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	boss := panel.addBoss()
	hostco := panel.addHostco(boss)
	panel.addAlice(hostco)

	const noSession = ""
	tests := []struct {
		path  string
		allow []string
	}{
		{"/admin", []string{"boss"}},
		{"/reseller", []string{"boss", "hostco"}},
		{"/user", []string{"boss", "hostco", "alice"}},
		{"/user/password", []string{"boss", "hostco", "alice"}},
	}
	for _, username := range []string{noSession, "boss", "hostco", "alice"} {
		visitor := panel.newVisitor()
		if username != noSession {
			visitor.signIn(username)
		}
		for _, test := range tests {
			answer := visitor.get(test.path)
			switch {
			case username == noSession:
				wantRedirect(t, answer, "/sign-in")
			case contains(test.allow, username):
				wantStatus(t, answer, http.StatusOK)
			default:
				wantStatus(t, answer, http.StatusForbidden)
				wantNone(t, answer.Body.String(), "pf-v6-c-masthead", "/admin/", "/reseller/")
			}
		}
	}

	stranger := panel.newVisitor()
	wantRedirect(t, stranger.post("/user/password", nil), "/sign-in")
	wantRedirect(t, stranger.post("/sign-out", nil), "/sign-in")
	wantStatus(t, stranger.get("/no-such-page"), http.StatusNotFound)
	wantStatus(t, stranger.get("/admin/"), http.StatusNotFound)
	wantStatus(t, stranger.get("/sign-in"), http.StatusOK)
	wantStatus(t, stranger.get("/signed-out"), http.StatusOK)
	wantStatus(t, stranger.get("/static/panel.css"), http.StatusOK)
}

func contains(names []string, name string) bool {
	for _, candidate := range names {
		if candidate == name {
			return true
		}
	}
	return false
}

func TestHomePages(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	boss := panel.addBoss()
	hostco := panel.addHostco(boss)
	panel.addAlice(hostco)
	const adminLink, resellerLink, userLink = `href="/admin" class`, `href="/reseller" class`, `href="/user" class`

	asBoss := panel.newVisitor()
	asBoss.signIn("boss")
	wantRedirect(t, asBoss.get("/"), "/admin")
	adminHome := asBoss.get("/admin").Body.String()
	wantAll(t, adminHome, adminLink, resellerLink, userLink, "Signed in as boss",
		`href="/admin/admins"`, `href="/admin/resellers/create"`, `href="/admin/resellers"`,
		`href="/admin/reseller-packages"`, `href="/admin/users"`, `href="/admin/passwords"`,
		`<span class="pf-v6-c-description-list__text">Resellers</span>`,
		`<div class="pf-v6-c-description-list__text">1</div>`)
	wantAll(t, asBoss.get("/reseller").Body.String(), `<div class="pf-v6-c-description-list__text">0</div>`, "Unlimited")

	asHostco := panel.newVisitor()
	asHostco.signIn("hostco")
	wantRedirect(t, asHostco.get("/"), "/reseller")
	resellerHome := asHostco.get("/reseller").Body.String()
	wantAll(t, resellerHome, resellerLink, userLink, "Signed in as hostco · package "+resellerPackage,
		`href="/reseller/users/create"`, `href="/reseller/users"`, `href="/reseller/user-packages"`, `href="/reseller/passwords"`,
		`<div class="pf-v6-c-description-list__text">1</div>`, "100000 MB", "Unlimited")
	wantNone(t, resellerHome, adminLink)

	asAlice := panel.newVisitor()
	asAlice.signIn("alice")
	wantRedirect(t, asAlice.get("/"), "/user")
	userHome := asAlice.get("/user").Body.String()
	wantAll(t, userHome, userLink, "Signed in as alice · package "+userPackage, `href="/user/password"`,
		"5000 MB", `<div class="pf-v6-c-description-list__text">25</div>`, "Unlimited")
	wantNone(t, userHome, adminLink, resellerLink)
}

func TestChangeOwnPassword(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	boss := panel.addBoss()
	hostco := panel.addHostco(boss)
	panel.addAlice(hostco)
	const newPassword = "another long password"
	fields := func(current, password, repeat string) url.Values {
		return url.Values{"current_password": {current}, "password": {password}, "repeat_password": {repeat}}
	}

	visitor := panel.newVisitor()
	visitor.signIn("alice")
	elsewhere := panel.newVisitor()
	elsewhere.signIn("alice")
	form := visitor.get("/user/password")
	wantStatus(t, form, http.StatusOK)
	wantAll(t, form.Body.String(), `action="/user/password"`, `name="current_password"`, `name="password"`, `name="repeat_password"`)

	refused := []struct {
		name   string
		fields url.Values
		want   string
	}{
		{"a wrong current password", fields("not the password", newPassword, newPassword), "This is not your current password."},
		{"no current password", fields("", newPassword, newPassword), "This is not your current password."},
		{"a short new password", fields(passwordOf("alice"), "short", "short"), `id="field-password-help"`},
		{"another repeat", fields(passwordOf("alice"), newPassword, newPassword+"!"), "The two passwords are not the same."},
	}
	for _, test := range refused {
		answer := visitor.post("/user/password", test.fields)
		if answer.Code != statusRefusedForm || !strings.Contains(answer.Body.String(), test.want) {
			t.Errorf("%s: status %d, want %d with %q", test.name, answer.Code, statusRefusedForm, test.want)
		}
		wantNone(t, answer.Body.String(), newPassword)
	}
	if visitor.signedInAs() != "alice" || elsewhere.signedInAs() != "alice" {
		t.Fatal("a refused form ended a session")
	}
	if !panel.canSignIn("alice") {
		t.Fatal("a refused form changed the password")
	}

	oldToken := visitor.cookie.Value
	wantRedirect(t, visitor.post("/user/password", fields(passwordOf("alice"), newPassword, newPassword)), "/sign-in")
	if visitor.cookie != nil {
		t.Error("the cookie of the ended session was left in the browser")
	}
	wantRedirect(t, panel.visitorWithToken(oldToken).get("/user"), "/sign-in")
	wantRedirect(t, elsewhere.get("/user"), "/sign-in")

	wantStatus(t, visitor.post("/sign-in", url.Values{"username": {"alice"}, "password": {passwordOf("alice")}}), statusRefusedForm)
	wantRedirect(t, visitor.post("/sign-in", url.Values{"username": {"alice"}, "password": {newPassword}}), "/")
	wantStatus(t, visitor.get("/user"), http.StatusOK)
}

// A session stops working at the next request once its account, or the creator of a user, is suspended.
func TestSuspensionEndsTheSessionAtTheNextRequest(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	boss := panel.addBoss()
	hostco := panel.addHostco(boss)
	panel.addAlice(hostco)
	asHostco, asAlice := panel.newVisitor(), panel.newVisitor()
	asHostco.signIn("hostco")
	asAlice.signIn("alice")

	if err := panel.service.Suspend(context.Background(), boss, accounts.LevelAdmin, []string{"hostco"}); err != nil {
		t.Fatal(err)
	}
	wantRedirect(t, asHostco.get("/reseller"), "/sign-in")
	wantRedirect(t, asAlice.get("/user"), "/sign-in")
	for _, username := range []string{"hostco", "alice"} {
		refused := panel.newVisitor().post("/sign-in", url.Values{"username": {username}, "password": {passwordOf(username)}})
		wantStatus(t, refused, statusRefusedForm)
	}
}

func TestSignInBlockIgnoresForwardingHeaders(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	signIn := func(password, forwardedFor string) *httptest.ResponseRecorder {
		request := formRequest("/sign-in", url.Values{"username": {"boss"}, "password": {password}})
		request.Header.Set("X-Forwarded-For", forwardedFor)
		request.Header.Set("X-Real-IP", forwardedFor)
		request.Header.Set("Forwarded", "for="+forwardedFor)
		return visitor.send(request)
	}

	for attempt := range 10 {
		wantStatus(t, signIn("not the password", "203.0.113."+string(rune('0'+attempt))), statusRefusedForm)
	}
	blocked := signIn(passwordOf("boss"), "203.0.113.99")
	wantStatus(t, blocked, http.StatusTooManyRequests)
	wantAll(t, blocked.Body.String(), "Too many failed sign-ins")
	if visitor.cookie != nil {
		t.Error("a blocked address got a session")
	}

	// Another address is not held up by it.
	fromElsewhere := formRequest("/sign-in", url.Values{"username": {"boss"}, "password": {passwordOf("boss")}})
	fromElsewhere.RemoteAddr = "198.51.100.7:40000"
	wantRedirect(t, panel.newVisitor().send(fromElsewhere), "/")
}

// A failure of the panel itself is answered as one, without saying why, and never with the page.
func TestPagesFailWhenTheDatabaseIsGone(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	visitor.signIn("boss")
	panel.database.Close()

	credentials := url.Values{"username": {"boss"}, "password": {passwordOf("boss")}}
	answers := map[string]*httptest.ResponseRecorder{
		"GET /":           visitor.get("/"),
		"GET /admin":      visitor.get("/admin"),
		"GET /first-run":  visitor.get("/first-run"),
		"POST /first-run": visitor.post("/first-run", firstRunFields("anything")),
		"POST /sign-in":   visitor.post("/sign-in", credentials),
		"POST /sign-out":  visitor.post("/sign-out", nil),
	}
	for request, answer := range answers {
		if answer.Code != http.StatusInternalServerError {
			t.Errorf("%s: status %d, want 500", request, answer.Code)
		}
		wantAll(t, answer.Body.String(), "Something went wrong")
		wantNone(t, answer.Body.String(), "sql", "database is closed", "pf-v6-c-masthead")
	}
}
