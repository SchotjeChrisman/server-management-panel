package web

import (
	"net/http"
	"net/url"
	"testing"
)

// The sessions every route is tried with: none, a user, a reseller, an admin, another reseller
// and another admin. See populated_test.go for who made whom.
var sessionKinds = []string{noSession, "alice", "hostco", "boss", "webhaus", "second"}

var (
	bothAdmins         = []string{"boss", "second"}
	everyoneAtReseller = []string{"boss", "second", "hostco", "webhaus"}
	onlyHostco         = []string{"hostco"}
	onlyWebhaus        = []string{"webhaus"}
	bothResellers      = []string{"hostco", "webhaus"}
	onlyAlice          = []string{"alice"}
	nobody             []string
)

const (
	statusOfLevelGuard  = http.StatusForbidden
	statusOfMissingPage = http.StatusNotFound
)

// Every page of Admin level and Reseller level and the Message system of User level, asked for
// by every kind of session.
func TestFeaturePagesBySession(t *testing.T) {
	t.Parallel()
	pages := []struct {
		path string
		// shownTo lists the sessions that get the page; every other session is refused.
		shownTo []string
	}{
		{"/admin/admins", bothAdmins},
		{"/admin/admins/create", bothAdmins},
		{"/admin/resellers", bothAdmins},
		{"/admin/resellers/create", bothAdmins},
		{"/admin/resellers/hostco", bothAdmins},
		{"/admin/resellers/hostco/modify", bothAdmins},
		{"/admin/reseller-packages", bothAdmins},
		{"/admin/reseller-packages/add", bothAdmins},
		// A package is edited by its owner alone, and not even by another admin.
		{"/admin/reseller-packages/edit/" + resellerPackage, []string{"boss"}},
		{"/admin/reseller-packages/edit/" + secondsPackage, []string{"second"}},
		{"/admin/reseller-packages/edit/" + bossUserPackage, nobody},
		{"/admin/reseller-packages/edit/nosuch", nobody},
		{"/admin/users", bothAdmins},
		{"/admin/passwords", bothAdmins},
		// Under /admin/resellers there is a page for resellers only.
		{"/admin/resellers/alice", nobody},
		{"/admin/resellers/alice/modify", nobody},
		{"/admin/resellers/boss", nobody},
		{"/admin/resellers/second/modify", nobody},
		{"/admin/resellers/nosuch", nobody},
		// These are the names of POST routes; as a GET they name a reseller that does not exist.
		{"/admin/resellers/suspend", nobody},
		{"/admin/resellers/delete", nobody},

		{"/reseller/users", everyoneAtReseller},
		{"/reseller/users/create", everyoneAtReseller},
		{"/reseller/user-packages", everyoneAtReseller},
		{"/reseller/user-packages/add", everyoneAtReseller},
		{"/reseller/user-packages/edit/" + userPackage, onlyHostco},
		{"/reseller/user-packages/edit/" + webhausPackage, onlyWebhaus},
		{"/reseller/user-packages/edit/" + bossUserPackage, []string{"boss"}},
		{"/reseller/user-packages/edit/" + resellerPackage, nobody},
		{"/reseller/user-packages/edit/nosuch", nobody},
		{"/reseller/passwords", everyoneAtReseller},
		// A user's pages are for the account that created it, and not even for an admin.
		{"/reseller/users/alice", onlyHostco},
		{"/reseller/users/alice/modify", onlyHostco},
		{"/reseller/users/bobby", onlyWebhaus},
		{"/reseller/users/bobby/modify", onlyWebhaus},
		{"/reseller/users/carol", []string{"boss"}},
		{"/reseller/users/hostco", nobody},
		{"/reseller/users/boss/modify", nobody},
		{"/reseller/users/nosuch", nobody},
		{"/reseller/users/suspend", nobody},

		{"/admin/ips", bothAdmins},
		{"/reseller/ips", everyoneAtReseller},
		{"/admin/settings", bothAdmins},
		{"/admin/php", bothAdmins},
		{"/admin/services", bothAdmins},
		{"/reseller/services", everyoneAtReseller},
		{"/user/services", []string{"alice", "hostco", "boss", "webhaus", "second"}},
		{"/admin/firewall", bothAdmins},
		{"/admin/firewall/rules/add", bothAdmins},
		{"/admin/firewall/blocked/add", bothAdmins},
		{"/admin/updates", bothAdmins},
		{"/admin/monitoring", bothAdmins},
		{"/admin/monitoring/resources", bothAdmins},
		{"/admin/monitoring/resources.csv", bothAdmins},
		{"/admin/monitoring/processes", bothAdmins},
		{"/admin/monitoring/accounts", bothAdmins},
		{"/admin/monitoring/web-server", bothAdmins},
		{"/admin/monitoring/database-server", bothAdmins},
		{"/admin/monitoring/disks", bothAdmins},
		{"/admin/monitoring/services", bothAdmins},
		{"/admin/monitoring/mail-queue", bothAdmins},
		{"/admin/monitoring/sign-ins", bothAdmins},
		{"/admin/monitoring/checks", bothAdmins},
		{"/admin/monitoring/checks/add", bothAdmins},
		{"/admin/monitoring/checks/add?kind=dns", bothAdmins},
		{"/admin/monitoring/alerts", bothAdmins},
		{"/admin/monitoring/alerts?state=open&severity=critical", bothAdmins},
		{"/admin/monitoring/rules", bothAdmins},
		{"/admin/monitoring/rules/add", bothAdmins},
		{"/admin/monitoring/rules/1/edit", bothAdmins},
		{"/admin/monitoring/certificates", bothAdmins},
		{"/admin/monitoring/certificates?state=renewal-failed&q=example", bothAdmins},
		{"/reseller/usage", everyoneAtReseller},
		{"/user/resources", []string{"alice", "hostco", "boss", "webhaus", "second"}},
		{"/admin/panel", bothAdmins},
		{"/admin/panel/licences", bothAdmins},
		{"/admin/ssh-keys", bothAdmins},
		{"/admin/ssh-keys/add", bothAdmins},
		{"/admin/activity", bothAdmins},
		{"/admin/api-tokens", bothAdmins},
		{"/admin/api-tokens/create", bothAdmins},
		{"/admin/notifications", bothAdmins},
		{"/admin/admins/welcome-message", bothAdmins},
		{"/admin/resellers/welcome-message", bothAdmins},
		{"/reseller/users/welcome-message", everyoneAtReseller},
		{"/reseller/message-all-users", everyoneAtReseller},
		// Rule: the Message system is at an account's highest level only, and Contact server
		// admin is for resellers only.
		{"/admin/messages", bothAdmins},
		{"/reseller/messages", bothResellers},
		{"/user/messages", onlyAlice},
		{"/reseller/messages?closed=1", bothResellers},
		{"/user/messages?closed=1", onlyAlice},
		{"/reseller/contact-admin", bothResellers},
		{"/user/messages/create", onlyAlice},
		// Rule: Support requests goes by level like every other page.
		{"/admin/support", bothAdmins},
		{"/admin/support?closed=1", bothAdmins},
		{"/reseller/support", everyoneAtReseller},
		// A number that names no message and no ticket of the session.
		{"/admin/messages/1", nobody},
		{"/reseller/messages/1", nobody},
		{"/user/messages/1", nobody},
		{"/admin/support/1", nobody},
		{"/reseller/support/1", nobody},
	}
	for _, session := range sessionKinds {
		t.Run("as "+session, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			visitor := panel.visitorAs(session)
			before := panel.state()
			for _, page := range pages {
				answer := visitor.get(page.path)
				switch {
				case session == noSession:
					if answer.Code != http.StatusSeeOther || answer.Header().Get("Location") != "/sign-in" {
						t.Errorf("%s: status %d, want a redirect to /sign-in", page.path, answer.Code)
					}
				case contains(page.shownTo, session):
					if answer.Code != http.StatusOK {
						t.Errorf("%s: status %d, want 200", page.path, answer.Code)
					}
				default:
					if answer.Code != statusOfLevelGuard {
						t.Errorf("%s: status %d, want 403", page.path, answer.Code)
					}
					wantNone(t, answer.Body.String(), "pf-v6-c-masthead", "@example.com", resellerPackage, userPackage)
				}
			}
			if panel.state() != before {
				t.Error("asking for pages changed what is stored")
			}
			if asked := panel.rootService.requests(); asked != "" {
				t.Errorf("asking for pages reached the root service: %s", asked)
			}
		})
	}
}

// Addresses that look like pages of these levels but are none, and POST routes asked for with GET.
func TestAddressesThatAreNoPages(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss := panel.visitorAs("boss")
	before := panel.state()
	tests := []struct {
		path string
		want int
	}{
		{"/admin/admins/boss", statusOfMissingPage},
		{"/admin/admins/second/modify", statusOfMissingPage},
		{"/admin/users/alice", statusOfMissingPage},
		{"/admin/users/alice/modify", statusOfMissingPage},
		{"/admin/users/create", statusOfMissingPage},
		{"/admin/reseller-packages/Reseller_500", statusOfMissingPage},
		{"/reseller/user-packages/Standard", statusOfMissingPage},
		{"/admin/resellers/hostco/delete", statusOfMissingPage},
		{"/admin/reseller-packages/edit", statusOfMissingPage},
		{"/admin/monitoring/checks/add?kind=other", statusOfMissingPage},
		{"/admin/monitoring/checks/add?kind=web&kind=dns", statusOfMissingPage},
		{"/admin/monitoring/checks/1", statusOfMissingPage},
		{"/admin/monitoring/checks/1/edit", statusOfMissingPage},
		{"/admin/monitoring/checks/01", statusOfMissingPage},
		{"/admin/monitoring/checks/pause", statusOfMissingPage},
		{"/admin/monitoring/alerts?state=gone", statusOfMissingPage},
		{"/admin/monitoring/alerts/1", statusOfMissingPage},
		{"/admin/monitoring/alerts/acknowledge", statusOfMissingPage},
		{"/admin/monitoring/rules/99/edit", statusOfMissingPage},
		{"/admin/monitoring/rules/01/edit", statusOfMissingPage},
		{"/admin/monitoring/certificates?state=gone", statusOfMissingPage},
		{"/admin/resellers/hostco/comments", http.StatusMethodNotAllowed},
		{"/reseller/users/carol/comments", http.StatusMethodNotAllowed},
		{"/appearance", http.StatusMethodNotAllowed},
		{"/admin/monitoring/certificates/renew", http.StatusMethodNotAllowed},
		{"/admin/admins/suspend?ticked=second", http.StatusMethodNotAllowed},
		{"/admin/admins/delete?ticked=second", http.StatusMethodNotAllowed},
		{"/admin/users/suspend?ticked=alice", http.StatusMethodNotAllowed},
		{"/admin/users/delete?ticked=alice", http.StatusMethodNotAllowed},
		{"/admin/reseller-packages/delete?ticked=" + spareResellerPackage, http.StatusMethodNotAllowed},
		{"/reseller/user-packages/delete?ticked=" + bossUserPackage, http.StatusMethodNotAllowed},
		{"/admin/ips/add?address=" + fourthIP + "&netmask=" + netmaskOfIPs, http.StatusMethodNotAllowed},
		{"/admin/ips/delete?ticked=" + secondIP, http.StatusMethodNotAllowed},
		{"/reseller/ips/share?ticked=" + thirdIP, http.StatusMethodNotAllowed},
		// These fall to the page of one account, for a name that no reseller or user of boss has.
		{"/admin/resellers/suspend?ticked=hostco", statusOfLevelGuard},
		{"/admin/resellers/delete?ticked=hostco", statusOfLevelGuard},
		{"/reseller/users/delete?ticked=carol", statusOfLevelGuard},
		{"/admin/resellers/message?ticked=hostco", statusOfLevelGuard},
		{"/admin/resellers/welcome-message/reset", http.StatusMethodNotAllowed},
		{"/admin/resellers/message/send?ticked=hostco&subject=Hello&message=Hello", http.StatusMethodNotAllowed},
		{"/admin/support/1/reply?message=Hello&status=open", http.StatusMethodNotAllowed},
		{"/admin/support/1/status?status=closed", http.StatusMethodNotAllowed},
		// These are read as the number of a message or ticket, which they are not.
		{"/admin/messages/delete?ticked=1", statusOfMissingPage},
		{"/admin/messages/copy-address?copy_address=a@example.com", statusOfMissingPage},
		{"/admin/support/options?text_when_off=Hello", statusOfMissingPage},
	}
	for _, test := range tests {
		if answer := asBoss.get(test.path); answer.Code != test.want {
			t.Errorf("GET %s: status %d, want %d", test.path, answer.Code, test.want)
		}
	}
	// Fields in the address of a POST are not form fields: the request is refused whole.
	wantStatus(t, asBoss.post("/admin/users/delete?ticked=alice", nil), http.StatusBadRequest)
	wantStatus(t, asBoss.post("/admin/resellers/suspend?ticked=hostco", nil), http.StatusBadRequest)
	// Admins and the rows of "Show all users" have no page, and so no comment.
	wantStatus(t, asBoss.post("/admin/admins/second/comments", url.Values{"comment": {"A comment."}}), statusOfMissingPage)
	wantStatus(t, asBoss.post("/admin/users/alice/comments", url.Values{"comment": {"A comment."}}), statusOfMissingPage)
	if panel.state() != before {
		t.Error("a GET, or a field in the address of a POST, changed what is stored")
	}
}

// change is one request that changes something, tried with every kind of session.
type change struct {
	name   string
	path   string
	fields url.Values
	// answers holds the status for each session that is not simply refused with 403. A status
	// under 400 means the request is carried out; from 400 on it changes nothing.
	answers map[string]int
}

const (
	done     = http.StatusSeeOther // carried out, and sent on to another page
	doneHere = http.StatusOK       // carried out, and answered with a page
	// sentHere is answered with a page, as doneHere is, but stores nothing: the test notification
	// sends and keeps no trace. It is no status, so that no answer can be mistaken for it.
	sentHere = -http.StatusOK
)

func byBothAdmins(status int) map[string]int {
	return map[string]int{"boss": status, "second": status}
}

// Every route that changes something, by every kind of session, with what is stored afterwards.
func TestChangesBySession(t *testing.T) {
	t.Parallel()
	limits := limitValues()
	newPassword := "a new long password"
	comment := url.Values{"comment": {"Pays late."}}
	everySession := map[string]int{"alice": done, "hostco": done, "boss": done, "webhaus": done, "second": done}
	atReseller := map[string]int{"hostco": done, "webhaus": done, "boss": done, "second": done}
	byBothResellers := map[string]int{"hostco": done, "webhaus": done}
	const subject = "Maintenance on 14 December"
	message := draftFields(subject, "The server restarts at 02:00.")
	messageTo := func(usernames ...string) url.Values { return messageTo(subject, usernames...) }
	welcomeText := url.Values{"subject": {"Welcome"}, "message": {"Hello |username|."}}
	ticketOptions := url.Values{"text_when_off": {"Call us."}}
	copyAddress := url.Values{"copy_enabled": {"on"}, "copy_address": {"copies@example.com"}}
	changes := []change{
		{"create an admin", "/admin/admins/create", accountFields("newadmin", ""), byBothAdmins(done)},
		{"suspend the admin second", "/admin/admins/suspend", url.Values{"ticked": {"second"}}, map[string]int{"boss": done}},
		{"suspend the admin boss", "/admin/admins/suspend", url.Values{"ticked": {"boss"}}, map[string]int{"second": done}},
		{"delete the admin second", "/admin/admins/delete", confirmedDelete("second"), map[string]int{"boss": done}},
		// boss still has accounts under it, which second is told; boss may not name itself at all.
		{"delete the admin boss", "/admin/admins/delete", confirmedDelete("boss"), map[string]int{"second": statusRefusedForm}},
		// The package is one of boss's own, so second has none of that name.
		{"create a reseller", "/admin/resellers/create", accountFields("newres", resellerPackage), map[string]int{"boss": doneHere, "second": statusRefusedForm}},
		{"suspend a reseller", "/admin/resellers/suspend", url.Values{"ticked": {"hostco"}}, byBothAdmins(done)},
		{"delete a reseller", "/admin/resellers/delete", confirmedDelete("hostco"), byBothAdmins(done)},
		{"give a reseller a package", "/admin/resellers/hostco/modify", url.Values{"package": {spareResellerPackage}}, map[string]int{"boss": done, "second": statusRefusedForm}},
		{"set a reseller's limits", "/admin/resellers/hostco/modify", limits, byBothAdmins(done)},
		{"set a user's limits as if it were a reseller", "/admin/resellers/alice/modify", limits, nil},
		{"give an admin a package", "/admin/resellers/second/modify", url.Values{"package": {resellerPackage}}, nil},
		{"add a reseller package", "/admin/reseller-packages/add", packageFields("Extra"), byBothAdmins(done)},
		{"delete a reseller package", "/admin/reseller-packages/delete", url.Values{"ticked": {spareResellerPackage}}, map[string]int{"boss": done}},
		{"suspend a user at Admin level", "/admin/users/suspend", url.Values{"ticked": {"alice"}}, byBothAdmins(done)},
		{"delete a user at Admin level", "/admin/users/delete", confirmedDelete("alice"), byBothAdmins(done)},
		{"comment on a reseller", "/admin/resellers/hostco/comments", comment, byBothAdmins(done)},
		{"comment on a user as if it were a reseller", "/admin/resellers/alice/comments", comment, nil},
		{"comment on an admin", "/admin/resellers/second/comments", comment, nil},
		{"edit a reseller package", "/admin/reseller-packages/edit/" + resellerPackage, limits, map[string]int{"boss": done}},
		{"edit a user package as if it were a reseller package", "/admin/reseller-packages/edit/" + bossUserPackage, limits, nil},
		{"set a reseller's password", "/admin/passwords", setPasswordFields("hostco", newPassword), byBothAdmins(doneHere)},
		{"set the password of boss", "/admin/passwords", setPasswordFields("boss", newPassword), map[string]int{"second": doneHere, "boss": statusRefusedForm}},

		// The package is one of hostco's own; the others at Reseller level have none of that name.
		{"create a user", "/reseller/users/create", accountFields("newuser", userPackage), map[string]int{
			"hostco": doneHere, "webhaus": statusRefusedForm, "boss": statusRefusedForm, "second": statusRefusedForm,
		}},
		{"suspend the user of hostco", "/reseller/users/suspend", url.Values{"ticked": {"alice"}}, map[string]int{"hostco": done}},
		{"delete the user of hostco", "/reseller/users/delete", confirmedDelete("alice"), map[string]int{"hostco": done}},
		{"suspend the user of boss", "/reseller/users/suspend", url.Values{"ticked": {"carol"}}, map[string]int{"boss": done}},
		{"delete the user of boss", "/reseller/users/delete", confirmedDelete("carol"), map[string]int{"boss": done}},
		{"suspend a reseller at Reseller level", "/reseller/users/suspend", url.Values{"ticked": {"hostco"}}, nil},
		{"delete an admin at Reseller level", "/reseller/users/delete", confirmedDelete("second"), nil},
		{"give the user of hostco a package", "/reseller/users/alice/modify", url.Values{"package": {spareUserPackage}}, map[string]int{"hostco": done}},
		{"set the limits of the user of hostco", "/reseller/users/alice/modify", limits, map[string]int{"hostco": done}},
		{"set the limits of a reseller at Reseller level", "/reseller/users/webhaus/modify", limits, nil},
		{"add a user package", "/reseller/user-packages/add", packageFields("Extra"), map[string]int{
			"hostco": done, "webhaus": done, "boss": done, "second": done,
		}},
		{"comment on the user of hostco", "/reseller/users/alice/comments", comment, map[string]int{"hostco": done}},
		{"comment on the user of boss", "/reseller/users/carol/comments", comment, map[string]int{"boss": done}},
		{"comment on a reseller at Reseller level", "/reseller/users/webhaus/comments", comment, nil},
		{"edit a user package of hostco", "/reseller/user-packages/edit/" + userPackage, limits, map[string]int{"hostco": done}},
		{"edit a user package of boss", "/reseller/user-packages/edit/" + bossUserPackage, limits, map[string]int{"boss": done}},
		{"delete a user package of hostco", "/reseller/user-packages/delete", url.Values{"ticked": {spareUserPackage}}, map[string]int{"hostco": done}},
		// The username of this form is typed, so a name out of reach is an error next to it.
		{"set the password of the user of hostco", "/reseller/passwords", setPasswordFields("alice", newPassword), map[string]int{
			"hostco": doneHere, "webhaus": statusRefusedForm, "boss": statusRefusedForm, "second": statusRefusedForm,
		}},
		{"set a reseller's password at Reseller level", "/reseller/passwords", setPasswordFields("hostco", newPassword), map[string]int{
			"hostco": statusRefusedForm, "webhaus": statusRefusedForm, "boss": statusRefusedForm, "second": statusRefusedForm,
		}},

		{"add an IP address", "/admin/ips/add", url.Values{"address": {fourthIP}, "netmask": {netmaskOfIPs}}, byBothAdmins(done)},
		{"add an IP address the server does not carry", "/admin/ips/add", url.Values{"address": {"203.0.113.200"}, "netmask": {netmaskOfIPs}}, byBothAdmins(statusRefusedForm)},
		{"assign an IP address to a reseller", "/admin/ips/assign", url.Values{"reseller": {"webhaus"}, "ticked": {secondIP}}, byBothAdmins(done)},
		{"assign an IP address to a user", "/admin/ips/assign", url.Values{"reseller": {"alice"}, "ticked": {secondIP}}, byBothAdmins(statusRefusedForm)},
		{"take an IP address back from a reseller", "/admin/ips/unassign", url.Values{"ticked": {thirdIP}}, byBothAdmins(done)},
		{"delete an IP address", "/admin/ips/delete", url.Values{"ticked": {secondIP}}, byBothAdmins(done)},
		{"delete the server's address before the others", "/admin/ips/delete", url.Values{"ticked": {serverIP}}, byBothAdmins(statusRefusedForm)},
		{"delete an IP address nobody listed", "/admin/ips/delete", url.Values{"ticked": {secondIP, fourthIP}}, nil},
		// An address is on the page of the reseller that has it, and on no other.
		{"share an IP address of hostco", "/reseller/ips/share", url.Values{"ticked": {thirdIP}}, map[string]int{"hostco": done}},
		{"free an IP address of hostco that is free", "/reseller/ips/free", url.Values{"ticked": {thirdIP}}, map[string]int{"hostco": statusRefusedForm}},
		// The server's address is on the page of an admin, and on that of a reseller that may share
		// it, which both resellers of the populated panel may.
		{"share the server's address", "/reseller/ips/share", url.Values{"ticked": {serverIP}}, map[string]int{
			"boss": statusRefusedForm, "second": statusRefusedForm, "hostco": statusRefusedForm, "webhaus": statusRefusedForm,
		}},

		{"turn the appearance around", "/appearance", url.Values{"return_to": {"/user"}}, everySession},

		// Rule: at Admin level an admin writes to any account but itself.
		{"send a message to the admin second", "/admin/admins/message/send", messageTo("second"), map[string]int{"boss": done}},
		{"send a message to resellers", "/admin/resellers/message/send", messageTo("hostco", "webhaus"), byBothAdmins(done)},
		{"send a message to users at Admin level", "/admin/users/message/send", messageTo("alice", "bobby", "carol"), byBothAdmins(done)},
		// Rule: the list of one role writes to accounts of that role only.
		{"send a message to a reseller and to boss", "/admin/resellers/message/send", messageTo("hostco", "boss"), nil},
		{"send a message to a name nobody has", "/admin/resellers/message/send", messageTo("hostco", "nosuch"), nil},
		// Rule: at Reseller level an admin or reseller writes to users it created.
		{"send a message to the user of hostco", "/reseller/users/message/send", messageTo("alice"), map[string]int{"hostco": done}},
		{"send a message to the user of boss", "/reseller/users/message/send", messageTo("carol"), map[string]int{"boss": done}},
		{"send a message to the users of two resellers", "/reseller/users/message/send", messageTo("alice", "bobby"), nil},
		{"send a message to a reseller at Reseller level", "/reseller/users/message/send", messageTo("webhaus"), nil},
		// second has no users, which it is told.
		{"message all users", "/reseller/message-all-users", message, map[string]int{
			"hostco": done, "webhaus": done, "boss": done, "second": statusRefusedForm,
		}},
		{"send a ticket to the admins", "/reseller/contact-admin", message, byBothResellers},
		{"send a ticket to the account above", "/user/messages/create", message, map[string]int{"alice": done}},
		{"save the ticket options of the admins", "/admin/support/options", ticketOptions, byBothAdmins(done)},
		{"save the ticket options at Reseller level", "/reseller/support/options", ticketOptions, atReseller},
		{"save the copy address of an admin", "/admin/messages/copy-address", copyAddress, byBothAdmins(done)},
		{"save the copy address of a reseller", "/reseller/messages/copy-address", copyAddress, byBothResellers},
		{"save the copy address of a user", "/user/messages/copy-address", copyAddress, map[string]int{"alice": done}},
		{"save the welcome message for admins", "/admin/admins/welcome-message", welcomeText, byBothAdmins(done)},
		{"save the welcome message for resellers", "/admin/resellers/welcome-message", welcomeText, byBothAdmins(done)},
		{"save the welcome message for users", "/reseller/users/welcome-message", welcomeText, atReseller},
		{"save the first card of the settings", "/admin/settings/administrator", administratorCardFields(), byBothAdmins(done)},
		{"save the second card of the settings", "/admin/settings/server", serverCardFields(panelHostname), byBothAdmins(done)},
		{"save the PHP defaults", "/admin/php/defaults", phpDefaultFields("512M", "128M", "120"), byBothAdmins(done)},
		// The form asks for the password of the session's own account.
		{"create an API token", "/admin/api-tokens/create", tokenFields("Deploy", "read", passwordOf("boss")), map[string]int{"boss": doneHere, "second": statusRefusedForm}},
		{"revoke a token nobody has", "/admin/api-tokens/revoke", url.Values{"token": {"1"}}, nil},
		{"save the notification settings", "/admin/notifications", webhookFields(bossWebhook), byBothAdmins(done)},
		// An admin that never saved the page has the e-mail on, so the test goes by mail.
		{"send a test notification", "/admin/notifications/test", nil, byBothAdmins(sentHere)},
		// No ticket has these numbers, and no session a message.
		{"reply to a ticket nobody sent", "/user/messages/1/reply", url.Values{"message": {"A reply."}}, nil},
		{"reply to a ticket nobody sent, as a reseller", "/reseller/messages/1/reply", url.Values{"message": {"A reply."}}, nil},
		{"answer a ticket nobody sent", "/admin/support/1/reply", url.Values{"message": {"An answer."}, "status": {"open"}}, nil},
		{"close a ticket nobody sent", "/reseller/support/1/status", url.Values{"status": {"closed"}}, nil},
	}
	for _, session := range sessionKinds {
		t.Run("as "+session, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			visitor := panel.visitorAs(session)
			before := panel.state()
			for _, change := range changes {
				want, isListed := change.answers[session]
				switch {
				case session == noSession:
					wantRedirect(t, visitor.post(change.path, change.fields), "/sign-in")
				case isListed && want == sentHere:
					wantStatus(t, visitor.post(change.path, change.fields), http.StatusOK)
				case isListed && want < http.StatusBadRequest:
					change.wantCarriedOut(t, session, want, before)
					continue
				case isListed:
					wantStatus(t, visitor.post(change.path, change.fields), want)
				default:
					wantStatus(t, visitor.post(change.path, change.fields), statusOfLevelGuard)
				}
				if panel.state() != before {
					t.Fatalf("%s as %q was refused, but changed what is stored", change.name, session)
				}
				if asked := panel.rootService.requests(); asked != "" {
					t.Fatalf("%s as %q was refused, but reached the root service: %s", change.name, session, asked)
				}
			}
		})
	}
}

// wantCarriedOut sends the request to a populated panel of its own, because it changes it.
// before is what a populated panel has stored at the start.
func (change change) wantCarriedOut(t *testing.T, session string, want int, before string) {
	t.Helper()
	panel := newPopulatedPanel(t)
	answer := panel.visitorAs(session).post(change.path, change.fields)
	if answer.Code != want {
		t.Errorf("%s as %s: status %d, want %d; the answer was:\n%s", change.name, session, answer.Code, want, answer.Body)
	}
	if panel.state() == before {
		t.Errorf("%s as %s was answered as done, but what is stored is the same", change.name, session)
	}
}
