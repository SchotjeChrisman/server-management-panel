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
	nobody             []string
)

const (
	statusOfLevelGuard  = http.StatusForbidden
	statusOfMissingPage = http.StatusNotFound
)

// Every page of Admin level and Reseller level, asked for by every kind of session.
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
		{"/admin/admins/suspend?ticked=second", http.StatusMethodNotAllowed},
		{"/admin/admins/delete?ticked=second", http.StatusMethodNotAllowed},
		{"/admin/users/suspend?ticked=alice", http.StatusMethodNotAllowed},
		{"/admin/users/delete?ticked=alice", http.StatusMethodNotAllowed},
		{"/admin/reseller-packages/delete?ticked=" + spareResellerPackage, http.StatusMethodNotAllowed},
		{"/reseller/user-packages/delete?ticked=" + bossUserPackage, http.StatusMethodNotAllowed},
		// These fall to the page of one account, for a name that no reseller or user of boss has.
		{"/admin/resellers/suspend?ticked=hostco", statusOfLevelGuard},
		{"/admin/resellers/delete?ticked=hostco", statusOfLevelGuard},
		{"/reseller/users/delete?ticked=carol", statusOfLevelGuard},
	}
	for _, test := range tests {
		if answer := asBoss.get(test.path); answer.Code != test.want {
			t.Errorf("GET %s: status %d, want %d", test.path, answer.Code, test.want)
		}
	}
	// Fields in the address of a POST are not form fields: the request is refused whole.
	wantStatus(t, asBoss.post("/admin/users/delete?ticked=alice", nil), http.StatusBadRequest)
	wantStatus(t, asBoss.post("/admin/resellers/suspend?ticked=hostco", nil), http.StatusBadRequest)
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
)

func byBothAdmins(status int) map[string]int {
	return map[string]int{"boss": status, "second": status}
}

// Every route that changes something, by every kind of session, with what is stored afterwards.
func TestChangesBySession(t *testing.T) {
	t.Parallel()
	limits := limitValues()
	newPassword := "a new long password"
	changes := []change{
		{"create an admin", "/admin/admins/create", accountFields("newadmin", ""), byBothAdmins(done)},
		{"suspend the admin second", "/admin/admins/suspend", url.Values{"ticked": {"second"}}, map[string]int{"boss": done}},
		{"suspend the admin boss", "/admin/admins/suspend", url.Values{"ticked": {"boss"}}, map[string]int{"second": done}},
		{"delete the admin second", "/admin/admins/delete", url.Values{"ticked": {"second"}}, map[string]int{"boss": done}},
		// boss still has accounts under it, which second is told; boss may not name itself at all.
		{"delete the admin boss", "/admin/admins/delete", url.Values{"ticked": {"boss"}}, map[string]int{"second": statusRefusedForm}},
		// The package is one of boss's own, so second has none of that name.
		{"create a reseller", "/admin/resellers/create", accountFields("newres", resellerPackage), map[string]int{"boss": doneHere, "second": statusRefusedForm}},
		{"suspend a reseller", "/admin/resellers/suspend", url.Values{"ticked": {"hostco"}}, byBothAdmins(done)},
		{"delete a reseller", "/admin/resellers/delete", url.Values{"ticked": {"hostco"}}, byBothAdmins(done)},
		{"give a reseller a package", "/admin/resellers/hostco/modify", url.Values{"package": {spareResellerPackage}}, map[string]int{"boss": done, "second": statusRefusedForm}},
		{"set a reseller's limits", "/admin/resellers/hostco/modify", limits, byBothAdmins(done)},
		{"set a user's limits as if it were a reseller", "/admin/resellers/alice/modify", limits, nil},
		{"give an admin a package", "/admin/resellers/second/modify", url.Values{"package": {resellerPackage}}, nil},
		{"add a reseller package", "/admin/reseller-packages/add", packageFields("Extra"), byBothAdmins(done)},
		{"delete a reseller package", "/admin/reseller-packages/delete", url.Values{"ticked": {spareResellerPackage}}, map[string]int{"boss": done}},
		{"suspend a user at Admin level", "/admin/users/suspend", url.Values{"ticked": {"alice"}}, byBothAdmins(done)},
		{"delete a user at Admin level", "/admin/users/delete", url.Values{"ticked": {"alice"}}, byBothAdmins(done)},
		{"set a reseller's password", "/admin/passwords", setPasswordFields("hostco", newPassword), byBothAdmins(doneHere)},
		{"set the password of boss", "/admin/passwords", setPasswordFields("boss", newPassword), map[string]int{"second": doneHere, "boss": statusRefusedForm}},

		// The package is one of hostco's own; the others at Reseller level have none of that name.
		{"create a user", "/reseller/users/create", accountFields("newuser", userPackage), map[string]int{
			"hostco": doneHere, "webhaus": statusRefusedForm, "boss": statusRefusedForm, "second": statusRefusedForm,
		}},
		{"suspend the user of hostco", "/reseller/users/suspend", url.Values{"ticked": {"alice"}}, map[string]int{"hostco": done}},
		{"delete the user of hostco", "/reseller/users/delete", url.Values{"ticked": {"alice"}}, map[string]int{"hostco": done}},
		{"suspend the user of boss", "/reseller/users/suspend", url.Values{"ticked": {"carol"}}, map[string]int{"boss": done}},
		{"delete the user of boss", "/reseller/users/delete", url.Values{"ticked": {"carol"}}, map[string]int{"boss": done}},
		{"suspend a reseller at Reseller level", "/reseller/users/suspend", url.Values{"ticked": {"hostco"}}, nil},
		{"delete an admin at Reseller level", "/reseller/users/delete", url.Values{"ticked": {"second"}}, nil},
		{"give the user of hostco a package", "/reseller/users/alice/modify", url.Values{"package": {spareUserPackage}}, map[string]int{"hostco": done}},
		{"set the limits of the user of hostco", "/reseller/users/alice/modify", limits, map[string]int{"hostco": done}},
		{"set the limits of a reseller at Reseller level", "/reseller/users/webhaus/modify", limits, nil},
		{"add a user package", "/reseller/user-packages/add", packageFields("Extra"), map[string]int{
			"hostco": done, "webhaus": done, "boss": done, "second": done,
		}},
		{"delete a user package of hostco", "/reseller/user-packages/delete", url.Values{"ticked": {spareUserPackage}}, map[string]int{"hostco": done}},
		// The username of this form is typed, so a name out of reach is an error next to it.
		{"set the password of the user of hostco", "/reseller/passwords", setPasswordFields("alice", newPassword), map[string]int{
			"hostco": doneHere, "webhaus": statusRefusedForm, "boss": statusRefusedForm, "second": statusRefusedForm,
		}},
		{"set a reseller's password at Reseller level", "/reseller/passwords", setPasswordFields("hostco", newPassword), map[string]int{
			"hostco": statusRefusedForm, "webhaus": statusRefusedForm, "boss": statusRefusedForm, "second": statusRefusedForm,
		}},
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
