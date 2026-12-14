package web

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// actingStep is one POST route as an acting session uses it.
type actingStep struct {
	// pattern is the route as it is registered; in is what its address names in this request.
	pattern string
	in      string
	fields  url.Values
	// what and doneFor are the entry the request leaves; no what: the route leaves none.
	what    string
	doneFor string
}

func (step actingStep) path() string {
	_, path, _ := strings.Cut(step.pattern, " ")
	return strings.NewReplacer("{username}", step.in, "{name}", step.in, "{number}", step.in).Replace(path)
}

// Rule: every POST route done from an acting session leaves an Activity entry started by
// "boss as hostco", so the log tells what hostco's users see as coming from hostco apart from
// what hostco did. The routes tried here and the ones an acting session is refused are together
// every POST route below Admin level.
func TestEveryPostOfAnActingSessionIsWrittenToActivity(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	// alice's ticket is number 1, for hostco to answer. Written from its own session, it is not logged.
	wantRedirect(t, panel.visitorAs("alice").post("/user/messages/create", draftFields("Mail is broken", "Nothing arrives.")), "/user/messages?notice=ticket-created")

	message := draftFields("Maintenance", "The server restarts at 02:00.")
	welcomeText := url.Values{"subject": {"Welcome"}, "message": {"Hello |username|."}}
	copyAddress := url.Values{"copy_enabled": {"on"}, "copy_address": {"copies@example.com"}}
	asHostco := []actingStep{
		{pattern: "POST /appearance", fields: url.Values{"return_to": {"/reseller"}}, what: "Change the appearance", doneFor: "hostco"},
		// The ticket hostco sends to the admins is number 2.
		{pattern: "POST /reseller/contact-admin", fields: message, what: "Create a ticket", doneFor: "hostco"},
		{pattern: "POST /reseller/messages/{number}/reply", in: "2", fields: replyFields("Any news?"), what: "Reply to ticket 2", doneFor: "hostco"},
		{pattern: "POST /reseller/messages/copy-address", fields: copyAddress, what: "Save the copy address", doneFor: "hostco"},
		{pattern: "POST /reseller/messages/delete", fields: url.Values{"ticked": {"1"}}, what: "Delete messages", doneFor: "hostco"},
		{pattern: "POST /reseller/support/{number}/status", in: "1", fields: url.Values{"status": {"closed"}}, what: "Set the status of ticket 1", doneFor: "hostco"},
		// The answer opens the ticket again, for alice's reply further down.
		{pattern: "POST /reseller/support/{number}/reply", in: "1", fields: answerFields("Try again now.", "open"), what: "Answer ticket 1", doneFor: "hostco"},
		{pattern: "POST /reseller/support/options", fields: url.Values{"tickets_enabled": {"on"}, "text_when_off": {"Call us."}}, what: "Save the ticket options", doneFor: "hostco"},
		{pattern: "POST /reseller/message-all-users", fields: message, what: "Send a message to all users", doneFor: "hostco"},
		{pattern: "POST /reseller/users/message", fields: url.Values{"ticked": {"alice"}}},
		{pattern: "POST /reseller/users/message/send", fields: messageTo("Maintenance", "alice"), what: "Send a message to users", doneFor: "hostco"},
		{pattern: "POST /reseller/users/welcome-message", fields: welcomeText, what: "Save the welcome message of users", doneFor: "hostco"},
		{pattern: "POST /reseller/users/welcome-message/reset", what: "Reset the welcome message of users", doneFor: "hostco"},
		{pattern: "POST /reseller/users/create", fields: accountFields("newuser", userPackage), what: "Create user newuser", doneFor: "newuser"},
		{pattern: "POST /reseller/users/suspend", fields: url.Values{"ticked": {"newuser"}}, what: "Suspend user newuser", doneFor: "newuser"},
		{pattern: "POST /reseller/users/suspend", fields: url.Values{"ticked": {"newuser"}}, what: "Unsuspend user newuser", doneFor: "newuser"},
		{pattern: "POST /reseller/users/{username}/modify", in: "newuser", fields: limitValues(), what: "Modify user newuser", doneFor: "newuser"},
		{pattern: "POST /reseller/users/{username}/comments", in: "newuser", fields: url.Values{"comment": {"Pays late."}}, what: "Save the comments on user newuser", doneFor: "newuser"},
		{pattern: "POST /reseller/passwords", fields: setPasswordFields("newuser", "a new long password"), what: "Set the password of newuser", doneFor: "newuser"},
		{pattern: "POST /reseller/users/delete", fields: url.Values{"ticked": {"newuser"}}, what: "Delete user newuser", doneFor: "newuser"},
		{pattern: "POST /reseller/user-packages/add", fields: packageFields("Extra"), what: "Add user package Extra", doneFor: "hostco"},
		{pattern: "POST /reseller/user-packages/edit/{name}", in: "Extra", fields: limitValues(), what: "Edit user package Extra", doneFor: "hostco"},
		{pattern: "POST /reseller/user-packages/delete", fields: url.Values{"ticked": {"Extra"}}, what: "Delete user package Extra", doneFor: "hostco"},
		{pattern: "POST /sign-out", what: "Sign out", doneFor: "hostco"},
	}
	asAlice := []actingStep{
		{pattern: "POST /user/messages/create", fields: message, what: "Create a ticket", doneFor: "alice"},
		{pattern: "POST /user/messages/{number}/reply", in: "1", fields: replyFields("Works."), what: "Reply to ticket 1", doneFor: "alice"},
		{pattern: "POST /user/messages/copy-address", fields: copyAddress, what: "Save the copy address", doneFor: "alice"},
		{pattern: "POST /user/messages/delete", fields: url.Values{"ticked": {"1"}}, what: "Delete messages", doneFor: "alice"},
	}
	// Somebody who works as another account does not go on to a third, and the routes about
	// the account's own way in are for its owner.
	refused := []actingStep{
		{pattern: "POST /reseller/users/{username}/sign-in-as", in: "alice"},
		{pattern: "POST /user/password", fields: url.Values{"current_password": {passwordOf("hostco")}, "password": {"a new long password"}, "repeat_password": {"a new long password"}}},
		{pattern: "POST /user/devices/sign-out"},
		{pattern: "POST /user/devices/sign-out-others"},
		{pattern: "POST /user/two-step/start"},
		{pattern: "POST /user/two-step"},
		{pattern: "POST /user/two-step/off"},
		{pattern: "POST /user/two-step/recovery-codes"},
	}

	covered := map[string]bool{}
	run := func(visitor *visitor, startedBy string, steps []actingStep) {
		t.Helper()
		count := len(panel.logged())
		for _, step := range steps {
			covered[step.pattern] = true
			if answer := visitor.post(step.path(), step.fields); answer.Code >= http.StatusBadRequest {
				t.Fatalf("%s as %s: status %d: %s", step.path(), startedBy, answer.Code, answer.Body)
			}
			var want []logged
			if step.what != "" {
				want = []logged{did(step.what, step.doneFor, startedBy)}
			}
			count = wantLoggedNext(t, panel, count, step.path()+" as "+startedBy, want...)
		}
	}

	inHostco := panel.visitorAs("boss")
	wantRedirect(t, inHostco.post("/admin/resellers/hostco/sign-in-as", nil), "/")
	wantLogged(t, panel, "signing in as hostco", did("Sign in as hostco", "hostco", "boss"))
	before := panel.state()
	for _, step := range refused {
		covered[step.pattern] = true
		wantStatus(t, inHostco.post(step.path(), step.fields), http.StatusForbidden)
	}
	if panel.state() != before {
		t.Error("a route an acting session is refused changed what is stored")
	}
	run(inHostco, "boss as hostco", asHostco)

	inAlice := panel.visitorAs("hostco")
	wantRedirect(t, inAlice.post("/reseller/users/alice/sign-in-as", nil), "/")
	run(inAlice, "hostco as alice", asAlice)

	var belowAdminLevel []string
	for pattern := range activityPhrases {
		if !strings.HasPrefix(pattern, "POST /admin/") {
			belowAdminLevel = append(belowAdminLevel, pattern)
		}
	}
	slices.Sort(belowAdminLevel)
	if tried := slices.Sorted(maps.Keys(covered)); !slices.Equal(tried, belowAdminLevel) {
		t.Errorf("the test tries the routes\n%v, the POST routes below Admin level are\n%v", tried, belowAdminLevel)
	}
}
