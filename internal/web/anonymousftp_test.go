package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/activity"
	"serverpanel/internal/rootapi"
)

const (
	anonymousFTPRoute = ftpList + "/anonymous"
	alicesPublicFTP   = "domains/alice.example.org/public_ftp"
	alicesWelcome     = alicesPublicFTP + "/welcome.msg"
)

// allowAnonymousFTP ticks Anonymous FTP in alice's limits.
func (panel *testPanel) allowAnonymousFTP() {
	panel.t.Helper()
	if _, err := panel.database.Exec(`UPDATE accounts SET limits = json_set(limits, '$.AnonymousFTP', json('true')) WHERE username = 'alice'`); err != nil {
		panel.t.Fatal(err)
	}
}

// aliceWithAnonymousFTP is alice with the domain alice.example.org on her own address, a package
// that allows anonymous FTP, and the domain's public_ftp in her home.
func (panel *testPanel) aliceWithAnonymousFTP() *visitor {
	panel.t.Helper()
	alice := panel.aliceWithDomains("alice.example.org")
	panel.allowAnonymousFTP()
	panel.home.put("alice", alicesPublicFTP)
	return alice
}

func anonymousFields(welcome string, ticks ...string) url.Values {
	fields := url.Values{"welcome": {welcome}}
	for _, tick := range ticks {
		fields.Set(tick, "on")
	}
	return fields
}

func checkboxOf(name string) string {
	return `<input class="pf-v6-c-check__input" type="checkbox" id="field-` + name + `" name="` + name + `"`
}

// Anonymous FTP settings as drawn on 106, reached from 103: the two ticks, the second with its
// warning, the welcome message, Save and a Reset that sends nothing. An account whose package
// does not allow it sees the ticks greyed out and why.
func TestAnonymousFTPPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantAll(t, alice.get(ftpList).Body.String(), `<a class="pf-v6-c-button pf-m-link" href="/user/domains/alice.example.org/ftp/anonymous">`)
	page := alice.get(anonymousFTPRoute).Body.String()
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<a href="/user/domains/alice.example.org/ftp" class="pf-v6-c-breadcrumb__link">FTP accounts</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Anonymous FTP settings</h1>`,
		`action="/user/domains/alice.example.org/ftp/anonymous"`,
		checkboxOf("anonymous_access")+` aria-describedby="field-anonymous_access-help" disabled>`, "Allow anonymous access",
		"This account&#39;s package does not allow anonymous FTP.",
		checkboxOf("anonymous_upload")+` aria-describedby="field-anonymous_upload-help" disabled>`, "Allow anonymous upload",
		"Dangerous: anyone can then put files on the server.",
		"Welcome message", `<textarea id="field-welcome" name="welcome"`,
		`type="submit"`, "Save", `<button class="pf-v6-c-button pf-m-secondary" type="reset">`, "Reset",
	)
	wantNone(t, page, "Cancel")

	panel.allowAnonymousFTP()
	page = alice.get(anonymousFTPRoute).Body.String()
	wantAll(t, page, checkboxOf("anonymous_access")+`>`, checkboxOf("anonymous_upload")+` aria-describedby="field-anonymous_upload-help">`)
	wantNone(t, page, "disabled", "package does not allow")

	panel.home.putFile("alice", alicesWelcome, "tab\there")
	wantAll(t, alice.get(anonymousFTPRoute).Body.String(), "public_ftp/welcome.msg holds something not made on this page. Saving replaces it.")
}

// Rule: Save writes the row, makes the folders, writes the welcome message and sends the FTP
// server the domain on the account's own address, for the session's account, as one Activity
// entry; the page then shows what was saved, escaped.
func TestSaveAnonymousFTP(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithAnonymousFTP()
	asked := panel.rootService.requests()
	fields := anonymousFields("Hello <script>x</script>\r\nBye", "anonymous_access", "anonymous_upload")
	fields.Set("username", "hostco")
	wantRedirect(t, alice.post(anonymousFTPRoute, fields), anonymousFTPRoute+"?notice=anonymous-ftp-saved")
	want := "anonymous folders of alice.example.org of alice upload=true, ftp server stall=20 upload=10485760 alice.example.org@" + fourthIP + " of alice upload=true"
	if got := panel.askedSince(asked); got != want {
		t.Errorf("saving asked the root service\n%q, want\n%q", got, want)
	}
	if content, _ := panel.home.content("alice", alicesWelcome); content != "Hello <script>x</script>\nBye" {
		t.Errorf("the welcome message holds %q", content)
	}
	wantLoggedNext(t, panel, len(panel.logged())-1, "saving anonymous FTP", did("Save anonymous FTP settings of alice.example.org", "alice", "alice"))

	page := alice.get(anonymousFTPRoute + "?notice=anonymous-ftp-saved").Body.String()
	wantAll(t, page, "Anonymous FTP settings saved",
		checkboxOf("anonymous_access")+` checked>`, checkboxOf("anonymous_upload")+` checked aria-describedby`,
		"Hello &lt;script&gt;x&lt;/script&gt;\nBye</textarea>")
	wantNone(t, page, "<script>x")

	// No tick turns it off, and an empty welcome message removes the file.
	asked = panel.rootService.requests()
	wantRedirect(t, alice.post(anonymousFTPRoute, anonymousFields("")), anonymousFTPRoute+"?notice=anonymous-ftp-saved")
	if got, want := panel.askedSince(asked), "anonymous folders of alice.example.org of alice upload=false, ftp server stall=20 upload=10485760"; got != want {
		t.Errorf("turning it off asked the root service\n%q, want\n%q", got, want)
	}
	if !strings.Contains(panel.home.requests(), `delete alice "domains/alice.example.org/public_ftp" ["welcome.msg"]`) {
		t.Errorf("an empty welcome message did not remove the file: %s", panel.home.requests())
	}
}

// Rule: a welcome message over its rule shows the form again, as typed and escaped, with the
// reason at its field, and changes nothing; an FTP server that does not take the change puts the
// row back and shows the panel's words, never the test's output.
func TestSaveAnonymousFTPThatIsNotDone(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithAnonymousFTP()
	before, asked := panel.state(), panel.rootService.requests()
	refused := alice.post(anonymousFTPRoute, anonymousFields("<b>"+strings.Repeat("a", 1000), "anonymous_access"))
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), fieldErrorMark("welcome"), "Use at most 1000 characters.", "&lt;b&gt;aaa", checkboxOf("anonymous_access")+` checked>`)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused save changed what is stored or asked the root service %q", panel.askedSince(asked))
	}

	panel.rootService.failFTPServer = &rootapi.RefusedError{Reason: "the FTP server did not accept its configuration; nothing was changed"}
	before = panel.stateBesideActivity()
	answer := alice.post(anonymousFTPRoute, anonymousFields("Hello", "anonymous_access"))
	wantStatus(t, answer, http.StatusInternalServerError)
	page := answer.Body.String()
	wantAll(t, page, failureMessageMark, "The FTP server did not accept the change. Nothing was changed.", checkboxOf("anonymous_access")+` checked>`, "Hello</textarea>")
	wantNone(t, page, "another account", "did not accept its configuration")
	if panel.stateBesideActivity() != before {
		t.Error("a save the FTP server did not take is stored")
	}
	if entries := panel.logged(); entries[len(entries)-1] != (logged{What: "Save anonymous FTP settings of alice.example.org", For: "alice", StartedBy: "alice", Result: activity.Failed}) {
		t.Errorf("the last Activity entry is %+v, want the failed save", entries[len(entries)-1])
	}
}

// Rule: a domain that cannot have anonymous FTP keeps its row whatever the ticks say, and the
// server is sent without it; a domain of another account, one that is not finished, and no
// session are refused and change nothing.
func TestAnonymousFTPOfADomainThatCannotHaveItOrIsNotTheAccounts(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithAnonymousFTP()
	wantRedirect(t, alice.post(anonymousFTPRoute, anonymousFields("", "anonymous_access")), anonymousFTPRoute+"?notice=anonymous-ftp-saved")
	if _, err := panel.database.Exec("UPDATE domains SET suspended = 1 WHERE name = 'alice.example.org'"); err != nil {
		t.Fatal(err)
	}
	page := alice.get(anonymousFTPRoute).Body.String()
	wantAll(t, page, checkboxOf("anonymous_access")+` checked aria-describedby="field-anonymous_access-help" disabled>`,
		"This domain is suspended, and a suspended domain has no anonymous FTP.")
	before, asked := panel.stateBesideActivity(), panel.rootService.requests()
	wantRedirect(t, alice.post(anonymousFTPRoute, anonymousFields("")), anonymousFTPRoute+"?notice=anonymous-ftp-saved")
	if got, want := panel.askedSince(asked), "anonymous folders of alice.example.org of alice upload=false, ftp server stall=20 upload=10485760"; got != want || panel.stateBesideActivity() != before {
		t.Errorf("a save of a domain that cannot have anonymous FTP asked %q or changed what is stored", got)
	}

	before, asked = panel.state(), panel.rootService.requests()
	if _, err := panel.database.Exec("UPDATE domains SET suspended = 0, not_finished = 1 WHERE name = 'alice.example.org'"); err != nil {
		t.Fatal(err)
	}
	hostco, signedOut := panel.visitorAs("hostco"), panel.newVisitor()
	for _, visitor := range []*visitor{hostco, alice} {
		for _, domain := range []string{"alice.example.org", "nobody.example.org"} {
			route := "/user/domains/" + domain + "/ftp/anonymous"
			wantStatus(t, visitor.get(route), http.StatusForbidden)
			wantStatus(t, visitor.post(route, anonymousFields("", "anonymous_access")), http.StatusForbidden)
		}
	}
	wantRedirect(t, signedOut.get(anonymousFTPRoute), "/sign-in")
	wantRedirect(t, signedOut.post(anonymousFTPRoute, anonymousFields("")), "/sign-in")
	if _, err := panel.database.Exec("UPDATE domains SET suspended = 1, not_finished = 0 WHERE name = 'alice.example.org'"); err != nil {
		t.Fatal(err)
	}
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused request changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}
}
