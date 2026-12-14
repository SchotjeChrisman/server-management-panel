package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"testing"
)

const successMessageMark = `<div class="pf-v6-c-alert pf-m-success">`

// A key is written into an address as it is, so it is made of letters and "-" alone, and each
// one has words to show.
func TestEveryNoticeHasWordsAndAPlainKey(t *testing.T) {
	plainKey := regexp.MustCompile(`^[a-z]+(-[a-z]+)*$`)
	for key, notice := range notices {
		if !plainKey.MatchString(key) {
			t.Errorf("the key %q is not made of letters and - alone", key)
		}
		// A POST that worked may still have a warning to give, but never a failure.
		if notice.Title == "" || (notice.Kind != Success && notice.Kind != Warning) {
			t.Errorf("the notice %q is %+v, want a success or a warning with a title", key, notice)
		}
	}
}

// Rule: after a POST that worked the browser is sent on with ?notice=<key>, and the page shows
// the message of that key in its corner.
func TestNoticeIsShownAfterAPostThatWorked(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss := panel.visitorAs("boss")

	wantNone(t, asBoss.get("/admin/resellers").Body.String(), "pf-v6-c-alert")
	done := asBoss.post("/admin/resellers/suspend", url.Values{"ticked": {"hostco"}})
	wantRedirect(t, done, "/admin/resellers?notice=accounts-suspended")
	landed := asBoss.get(done.Header().Get("Location"))
	wantStatus(t, landed, http.StatusOK)
	wantAll(t, landed.Body.String(), "pf-v6-c-alert-group pf-m-toast", successMessageMark, "Suspension changed")

	// Nothing ticked: nothing happened, so there is nothing to tell.
	wantRedirect(t, asBoss.post("/admin/resellers/suspend", nil), "/admin/resellers")
	wantRedirect(t, asBoss.post("/admin/reseller-packages/delete", nil), "/admin/reseller-packages")
}

// Rule: the keys and their texts are a fixed table, and an unknown key shows nothing.
func TestNoticeKeys(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss := panel.visitorAs("boss")
	before := panel.state()

	for key, notice := range notices {
		html := asBoss.get("/admin/resellers?notice=" + key).Body.String()
		wantAll(t, html, `<div class="pf-v6-c-alert pf-m-`+notice.Kind+`">`, notice.Title)
	}
	for _, key := range []string{"", "nosuch", "Accounts-Suspended", "accounts-suspended ", "accounts-suspended,package-added", markup, "Your account was deleted"} {
		answer := asBoss.get("/admin/resellers?notice=" + url.QueryEscape(key))
		wantStatus(t, answer, http.StatusOK)
		wantNone(t, answer.Body.String(), "pf-v6-c-alert", markup, "<script>alert", "Your account was deleted")
	}
	// The key is read from every page with a frame, and changes nothing.
	for _, path := range []string{"/admin", "/reseller", "/user", "/user/password", "/admin/resellers/hostco"} {
		wantAll(t, asBoss.get(path+"?notice=comments-saved").Body.String(), successMessageMark, "Comments saved")
	}
	if panel.state() != before {
		t.Error("showing a notice changed what is stored")
	}
}

// A refusal is shown on the page with 422, and a notice never rides on a POST.
func TestRefusalIsShownOnThePage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asSecond := panel.visitorAs("second")

	refused := asSecond.post("/admin/admins/delete", url.Values{"ticked": {"boss"}})
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), failureMessageMark)
	wantNone(t, refused.Body.String(), successMessageMark)
	wantStatus(t, asSecond.post("/admin/admins/delete?notice=accounts-deleted", url.Values{"ticked": {"boss"}}), http.StatusBadRequest)

	posted := httptest.NewRequest(http.MethodPost, "/admin/admins/delete?notice=accounts-deleted", nil)
	if notice := noticeOf(posted); notice != (Alert{}) {
		t.Errorf("a POST asks for the notice %+v, want none", notice)
	}
}
