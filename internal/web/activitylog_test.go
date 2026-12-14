package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/settings"
	"serverpanel/internal/signin"
	"serverpanel/internal/sites"
)

// logged is an entry of the Activity log without its moments.
type logged struct {
	What      string
	For       string
	StartedBy string
	Result    activity.Result
}

// did is an entry of something that was done.
func did(what, forWhom, startedBy string) logged {
	return logged{What: what, For: forWhom, StartedBy: startedBy, Result: activity.Done}
}

// logged returns the Activity log in the order it was written.
func (panel *testPanel) logged() []logged {
	panel.t.Helper()
	entries, err := panel.activity.Entries(context.Background())
	if err != nil {
		panel.t.Fatal(err)
	}
	var written []logged
	for _, entry := range slices.Backward(entries) {
		written = append(written, logged{What: entry.What, For: entry.For, StartedBy: entry.StartedBy, Result: entry.Result})
	}
	return written
}

// wantLogged wants the Activity log to hold these entries and no other, in this order.
func wantLogged(t *testing.T, panel *testPanel, why string, want ...logged) {
	t.Helper()
	if got := panel.logged(); !reflect.DeepEqual(got, want) {
		t.Errorf("%s: Activity holds\n%+v, want\n%+v", why, got, want)
	}
}

// wantLoggedNext wants the log to have grown by exactly these entries since it had so many,
// and returns how many it has now.
func wantLoggedNext(t *testing.T, panel *testPanel, soFar int, why string, want ...logged) int {
	t.Helper()
	all := panel.logged()
	if got := all[min(soFar, len(all)):]; !reflect.DeepEqual(got, want) && (len(got) != 0 || len(want) != 0) {
		t.Errorf("%s: Activity got\n%+v, want\n%+v", why, got, want)
	}
	return len(all)
}

// serverCardFields is the Server settings card as a fresh install shows it, with this hostname.
func serverCardFields(hostname string) url.Values {
	return url.Values{
		"hostname":                     {hostname},
		"ns1":                          {""},
		"ns2":                          {""},
		"timeout_seconds":              {"20"},
		"session_timeout_minutes":      {"60"},
		"max_upload_bytes":             {"10485760"},
		"apache_log_backups":           {"3"},
		"lost_password_recovery":       {"on"},
		"failed_sign_ins_before_block": {"10"},
		"partition_warning_percent":    {"90"},
		"partition_check_every":        {"day"},
	}
}

// administratorCardFields is the first card of Administrator settings as a fresh install shows it.
func administratorCardFields() url.Values {
	return url.Values{
		"notify_admins_of_down_service": {"on"},
		"resellers_back_up_users":       {"on"},
		"backup_max_disk_usage_percent": {"60"},
		"release_channel":               {"stable"},
	}
}

func tokenFields(name, can, password string) url.Values {
	return url.Values{"name": {name}, "can": {can}, "lasts": {"90"}, "current_password": {password}}
}

// routerNotFound is what the router answers an address no route has.
const routerNotFound = "404 page not found\n"

// A phrase that names no route would be one nobody keeps up; a route without a phrase answers
// with a failure, which the tests of the routes themselves would meet.
func TestEveryActivityPhraseBelongsToARoute(t *testing.T) {
	t.Parallel()
	inAddress := strings.NewReplacer("{username}", "nosuch", "{name}", "nosuch", "{number}", "1")
	for pattern, phrase := range activityPhrases {
		method, path, _ := strings.Cut(pattern, " ")
		if method != http.MethodPost {
			t.Errorf("%q is no POST route", pattern)
			continue
		}
		if (phrase.when == never) != (phrase.what == "") || phrase.when < fromActingSession || phrase.when > never {
			t.Errorf("%q has the phrase %q and is written %d", pattern, phrase.what, phrase.when)
		}
		// Each route gets a panel and a session of its own: several of them end the session.
		panel := newPopulatedPanel(t)
		answer := panel.visitorAs("boss").post(inAddress.Replace(path), nil)
		// A route may answer 404 itself, as the file manager does for a file that is not there;
		// the router's own answer is its plain text.
		isNoRoute := answer.Code == http.StatusNotFound && answer.Body.String() == routerNotFound
		if isNoRoute || answer.Code == http.StatusMethodNotAllowed || answer.Code >= http.StatusInternalServerError {
			t.Errorf("%q: status %d, want the answer of a route", pattern, answer.Code)
		}
	}
}

func TestAPostRouteWithoutAPhraseFailsBeforeItsHandlerRuns(t *testing.T) {
	t.Parallel()
	site := &site{now: time.Now}
	request := httptest.NewRequest(http.MethodPost, "/admin/new-page", nil)
	request.Pattern = "POST /admin/new-page"
	answer := httptest.NewRecorder()
	hasRun := false
	site.recorded(answer, request, signin.Session{}, func(http.ResponseWriter, *http.Request, accounts.Account) { hasRun = true })
	if answer.Code != http.StatusInternalServerError || hasRun {
		t.Errorf("a POST route without a phrase: status %d, handler ran: %v; want 500 and no handler", answer.Code, hasRun)
	}
}

// Rule 12: a request that waited in vain for the running job did nothing, so no route writes an
// entry for it, not even from an acting session, which every written route is written for.
func TestABusyRequestIsNotWrittenToActivity(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	site := &site{activity: panel.activity, now: time.Now}
	acting := signin.Session{Account: accounts.Account{Username: "alice"}, ActingFor: "boss"}
	answerBusy := func(w http.ResponseWriter, _ *http.Request, _ accounts.Account) {
		fail(w, sites.ErrBusy)
	}
	for pattern := range activityPhrases {
		request := httptest.NewRequest(http.MethodPost, "/", nil)
		request.Pattern = pattern
		answer := httptest.NewRecorder()
		site.recorded(answer, request, acting, answerBusy)
		wantStatus(t, answer, http.StatusServiceUnavailable)
		wantLogged(t, panel, pattern+" answered busy")
	}
}

// Rule: what is always written, from the account's own session, with one entry for each
// ticked row.
func TestWhatIsAlwaysWrittenToActivity(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	count := 0
	step := func(why, path string, fields url.Values, want ...logged) {
		t.Helper()
		if answer := boss.post(path, fields); answer.Code >= http.StatusBadRequest {
			t.Fatalf("%s: status %d: %s", why, answer.Code, answer.Body)
		}
		count = wantLoggedNext(t, panel, count, why, want...)
	}
	byBoss := func(what, forWhom string) logged { return did(what, forWhom, "boss") }

	step("create an admin", "/admin/admins/create", accountFields("newadmin", ""), byBoss("Create admin newadmin", "newadmin"))
	// The first domain is a job of its own, with an entry of its own.
	step("create a reseller", "/admin/resellers/create", accountFields("newres", resellerPackage),
		byBoss("Create reseller newres", "newres"), byBoss("Add domain newres.example.org", "newres"))
	step("suspend two resellers", "/admin/resellers/suspend", url.Values{"ticked": {"webhaus", "hostco"}},
		byBoss("Suspend reseller hostco", "hostco"), byBoss("Suspend reseller webhaus", "webhaus"))
	step("turn one around and suspend another", "/admin/resellers/suspend", url.Values{"ticked": {"hostco", "newres", "hostco"}},
		byBoss("Unsuspend reseller hostco", "hostco"), byBoss("Suspend reseller newres", "newres"))
	step("suspend a user", "/admin/users/suspend", url.Values{"ticked": {"alice"}}, byBoss("Suspend user alice", "alice"))
	step("delete an admin and a reseller's user", "/admin/users/delete", confirmedDelete("bobby", "carol"),
		byBoss("Delete user bobby", "bobby"), byBoss("Delete user carol", "carol"))
	step("delete an admin", "/admin/admins/delete", confirmedDelete("newadmin"), byBoss("Delete admin newadmin", "newadmin"))
	step("set a password", "/admin/passwords", setPasswordFields("hostco", "a new long password"), byBoss("Set the password of hostco", "hostco"))
	step("set a password and turn two-step off", "/admin/passwords", with(setPasswordFields("alice", "a new long password"), "turn_off_two_step", "on"),
		byBoss("Set the password of alice", "alice"), byBoss("Turn off the two-step sign-in of alice", "alice"))
	step("modify a reseller", "/admin/resellers/hostco/modify", limitValues(), byBoss("Modify reseller hostco", "hostco"))
	step("add a package", "/admin/reseller-packages/add", packageFields("Extra"), byBoss("Add reseller package Extra", "boss"))
	step("edit a package", "/admin/reseller-packages/edit/Extra", limitValues(), byBoss("Edit reseller package Extra", "boss"))
	step("delete two packages", "/admin/reseller-packages/delete", url.Values{"ticked": {"Extra", spareResellerPackage}},
		byBoss("Delete reseller package Extra", "boss"), byBoss("Delete reseller package "+spareResellerPackage, "boss"))
	step("save the first card", "/admin/settings/administrator", administratorCardFields(), byBoss("Save Administrator settings", activity.ForServer))
	step("save the second card", "/admin/settings/server", serverCardFields(panelHostname), byBoss("Save Server settings", activity.ForServer))
	step("save the PHP defaults", "/admin/php/defaults", phpDefaultFields("512M", "128M", "120"), byBoss("Save the PHP defaults for new sites", activity.ForServer))
	step("create a token", "/admin/api-tokens/create", tokenFields("Deploy from CI", "everything", passwordOf("boss")),
		byBoss("Create API token Deploy from CI", "boss"))
	tokens, err := panel.tokens.Tokens(context.Background(), panel.account("boss"))
	if err != nil || len(tokens) != 1 {
		t.Fatalf("boss has the tokens %+v: %v", tokens, err)
	}
	step("revoke a token", "/admin/api-tokens/revoke", url.Values{"token": {addressNumber(tokens[0].ID)}}, byBoss("Revoke API token Deploy from CI", "boss"))
	step("add a git server", "/admin/source-control/add", url.Values{"host": {"github.com"}, "keys": {gitHubHostKey}}, byBoss("Add a git server", activity.ForServer))
	step("change its host keys", "/admin/source-control/1/edit", url.Values{"keys": {gitHubECDSAKey}}, byBoss("Change the host keys of git server 1", activity.ForServer))
	step("delete it", "/admin/source-control/delete", ticked("1"), byBoss("Delete git servers", activity.ForServer))
	step("add a backup storage", "/admin/backup-storage/add", storageFields("Storage Box"), byBoss("Add a backup storage", activity.ForServer))
	step("change it", "/admin/backup-storage/2/edit", storageFields("Moved box"), byBoss("Change backup storage 2", activity.ForServer))
	step("check it", "/admin/backup-storage/2/check", nil, byBoss("Check backup storage 2", activity.ForServer))
	step("delete the storage", "/admin/backup-storage/2/delete", nil, byBoss("Delete backup storage 2", activity.ForServer))

	// From its own session an account's other POSTs are not written.
	for why, post := range map[string]struct {
		path   string
		fields url.Values
	}{
		"a comment":            {"/admin/resellers/hostco/comments", url.Values{"comment": {"Pays late."}}},
		"a message":            {"/admin/resellers/message/send", messageTo("Maintenance", "hostco")},
		"the form of one":      {"/admin/resellers/message", url.Values{"ticked": {"hostco"}}},
		"the appearance":       {"/appearance", url.Values{"return_to": {"/admin"}}},
		"the ticket options":   {"/admin/support/options", url.Values{"text_when_off": {"Call us."}}},
		"nothing ticked":       {"/admin/resellers/suspend", nil},
		"no package ticked":    {"/admin/reseller-packages/delete", nil},
		"notification choices": {"/admin/notifications", url.Values{"critical_alerts": {"on"}}},
	} {
		step(why, post.path, post.fields)
	}

	step("sign in as a reseller", "/admin/resellers/hostco/sign-in-as", nil, byBoss("Sign in as hostco", "hostco"))
}

func TestFirstRunIsWrittenToActivity(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	visitor := panel.newVisitor()
	wantStatus(t, visitor.post("/first-run", firstRunFields("not the code")), statusRefusedForm)
	wantLogged(t, panel, "a refused first run")
	wantRedirect(t, visitor.post("/first-run", firstRunFields(panel.setupCode())), "/sign-in")
	wantLogged(t, panel, "first run", did("Create admin boss", "boss", "boss"))
}

func TestTurningTwoStepOnAndOffIsWrittenToActivity(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	alice := panel.visitorAs("alice")
	wantRedirect(t, alice.post("/user/two-step/start", nil), "/user/two-step")
	state, err := panel.sessions.TwoStep(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	form := func(code string) url.Values {
		return url.Values{"current_password": {passwordOf("alice")}, "code": {code}}
	}
	wantStatus(t, alice.post("/user/two-step", form("000000")), statusRefusedForm)
	wantLogged(t, panel, "starting the setup and a wrong code")

	wantStatus(t, alice.post("/user/two-step", form(clock.nextCode(state.KeyBeingSetUp))), http.StatusOK)
	wantStatus(t, alice.post("/user/two-step/recovery-codes", form(clock.nextCode(state.KeyBeingSetUp))), http.StatusOK)
	wantRedirect(t, alice.post("/user/two-step/off", form(clock.nextCode(state.KeyBeingSetUp))), "/user/password?notice=two-step-off")
	wantLogged(t, panel, "two-step on and off",
		did("Turn on two-step sign-in", "alice", "alice"), did("Turn off two-step sign-in", "alice", "alice"))

	entries, err := panel.activity.Entries(context.Background())
	if err != nil || len(entries) != 2 {
		t.Fatal(err)
	}
	if !entries[0].Started.Equal(clock.Now()) || entries[0].Took != 0 {
		t.Errorf("the entry began %v and took %v, want the clock's %v and no time", entries[0].Started, entries[0].Took, clock.Now())
	}
}

// Rule: a request that is refused is not written, and one the panel fails at is written as
// failed, without the name its address or its form gave.
func TestRefusedAndFailedRequestsInActivity(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	for why, refused := range map[string]struct {
		path   string
		fields url.Values
		status int
	}{
		"a form with a wrong field":       {"/admin/resellers/create", accountFields("x", resellerPackage), statusRefusedForm},
		"an account that does not exist":  {"/admin/resellers/nosuch/modify", limitValues(), http.StatusForbidden},
		"a ticked name nobody has":        {"/admin/resellers/delete", url.Values{"ticked": {"hostco", "<b>nobody</b>"}}, http.StatusForbidden},
		"a package that does not exist":   {"/admin/reseller-packages/edit/<script>", limitValues(), http.StatusForbidden},
		"a setting outside its rule":      {"/admin/settings/administrator", with(administratorCardFields(), "backup_max_disk_usage_percent", "101"), statusRefusedForm},
		"a token with a wrong password":   {"/admin/api-tokens/create", tokenFields("Deploy", "read", "not the password"), statusRefusedForm},
		"a token that does not exist":     {"/admin/api-tokens/revoke", url.Values{"token": {"1"}}, http.StatusForbidden},
		"a password for a name not there": {"/admin/passwords", setPasswordFields("<b>nobody</b>", "a new long password"), statusRefusedForm},
	} {
		wantStatus(t, boss.post(refused.path, refused.fields), refused.status)
		wantLogged(t, panel, why)
	}

	panel.certificates.failWith = errors.New("the disk is full")
	wantStatus(t, boss.post("/admin/settings/server", serverCardFields("new.example.com")), http.StatusInternalServerError)
	wantLogged(t, panel, "a save the panel failed at", logged{What: "Save Server settings", For: activity.ForServer, StartedBy: "boss", Result: activity.Failed})

	if _, err := panel.database.Exec("DROP TABLE packages"); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, boss.post("/admin/reseller-packages/edit/"+resellerPackage, limitValues()), http.StatusInternalServerError)
	if got := panel.logged(); len(got) != 2 || got[1] != (logged{What: "Edit reseller package", For: "boss", StartedBy: "boss", Result: activity.Failed}) {
		t.Errorf("after an edit the panel failed at, Activity holds %+v", got)
	}
	if panel.settings.Current().Text(settings.Hostname) != "new.example.com" {
		t.Error("the hostname was not saved before the certificate failed")
	}
}
