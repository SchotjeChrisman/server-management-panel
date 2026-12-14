package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// commentBox is how a page writes the box that holds the comment on an account. The line feed
// after the tag is the one a browser drops, so that a comment that begins with one keeps it.
func commentBox(comment string) string {
	return `<textarea id="field-comment" name="comment" rows="4" aria-describedby="field-comment-help">` + "\n" + comment + `</textarea>`
}

// Rule: one text per account, read and saved on the account's page by whoever may modify the
// account there, and shown to nobody else.
func TestCommentIsKeptOnTheAccountsPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asSecond, asHostco, asAlice := panel.visitorAs("boss"), panel.visitorAs("second"), panel.visitorAs("hostco"), panel.visitorAs("alice")
	const onHostco, onAlice = "Pays late.\n\nCalls on Mondays, never <b>before</b> ten.", "Moved here from the old server."

	page := asBoss.get("/admin/resellers/hostco").Body.String()
	wantAll(t, page, `<h2 class="pf-v6-c-card__title-text">Comments</h2>`, `method="post" action="/admin/resellers/hostco/comments"`,
		`for="field-comment"`, "Comments on hostco", commentBox(""), "Not required. The account&#39;s owner cannot read them.", "Save comments")

	// A browser sends CR LF for the end of a line.
	typed := strings.ReplaceAll(onHostco, "\n", "\r\n")
	wantRedirect(t, asBoss.post("/admin/resellers/hostco/comments", url.Values{"comment": {typed}}), "/admin/resellers/hostco?notice=comments-saved")
	wantRedirect(t, asHostco.post("/reseller/users/alice/comments", url.Values{"comment": {onAlice}}), "/reseller/users/alice?notice=comments-saved")

	const onHostcoEscaped = "Pays late.\n\nCalls on Mondays, never &lt;b&gt;before&lt;/b&gt; ten."
	saved := asBoss.get("/admin/resellers/hostco?notice=comments-saved").Body.String()
	wantAll(t, saved, commentBox(onHostcoEscaped), successMessageMark, "Comments saved")
	wantNone(t, saved, "<b>before</b>")
	// Every admin may modify a reseller, so every admin reads the one comment on it.
	wantAll(t, asSecond.get("/admin/resellers/hostco").Body.String(), commentBox(onHostcoEscaped))
	wantAll(t, asHostco.get("/reseller/users/alice").Body.String(), commentBox(onAlice))
	wantAll(t, asBoss.get("/admin/resellers/webhaus").Body.String(), commentBox(""))

	// Nobody else is shown it: not the account itself, and not who cannot modify it there.
	for _, path := range []string{"/reseller", "/reseller/users", "/reseller/users/alice", "/reseller/users/alice/modify", "/user", "/user/password"} {
		wantNone(t, asHostco.get(path).Body.String(), "Pays late", "Calls on Mondays")
	}
	for _, path := range []string{"/user", "/user/password"} {
		wantNone(t, asAlice.get(path).Body.String(), "Moved here")
	}
	for _, path := range []string{"/admin/users", "/admin/users?q=alice", "/admin/resellers", "/admin/resellers/hostco", "/admin/resellers/hostco/modify", "/reseller/users/alice"} {
		wantNone(t, asBoss.get(path).Body.String(), "Moved here")
	}

	// Saving again replaces the text, and an empty box takes it away.
	wantRedirect(t, asSecond.post("/admin/resellers/hostco/comments", url.Values{"comment": {"\nBegins with an empty line."}}), "/admin/resellers/hostco?notice=comments-saved")
	wantAll(t, asBoss.get("/admin/resellers/hostco").Body.String(), commentBox("\nBegins with an empty line."))
	wantRedirect(t, asBoss.post("/admin/resellers/hostco/comments", nil), "/admin/resellers/hostco?notice=comments-saved")
	wantAll(t, asBoss.get("/admin/resellers/hostco").Body.String(), commentBox(""))
	if rows := panel.rowsOf("account_comments"); strings.Contains(rows, "Pays late") || !strings.Contains(rows, onAlice) {
		t.Errorf("the stored comments are %q", rows)
	}
}

// Rule: a comment is 0 to 2000 characters of plain text on several lines.
func TestCommentFollowsTheTextRule(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss := panel.visitorAs("boss")
	const path = "/admin/resellers/hostco/comments"

	longest := strings.Repeat("é", 2000)
	wantRedirect(t, asBoss.post(path, url.Values{"comment": {longest}}), "/admin/resellers/hostco?notice=comments-saved")
	wantAll(t, asBoss.get("/admin/resellers/hostco").Body.String(), commentBox(longest))

	before := panel.state()
	for why, typed := range map[string]string{
		"2001 characters":     longest + "x",
		"a tab":               "one\ttwo",
		"a control character": "one\x00two",
		"a lone CR":           "one\rtwo",
		"not UTF-8":           "one\xfftwo",
		"spaces alone":        "  \r\n ",
	} {
		answer := asBoss.post(path, url.Values{"comment": {typed}})
		html := answer.Body.String()
		if answer.Code != statusRefusedForm || !strings.Contains(html, fieldErrorMark("comment")) {
			t.Errorf("%s: status %d, want %d with the error under the box", why, answer.Code, statusRefusedForm)
		}
		// The account's page is shown again, with the other card as it was.
		wantAll(t, html, `action="`+path+`"`, `<h2 class="pf-v6-c-card__title-text">Account</h2>`, "hostco@example.com")
		if panel.state() != before {
			t.Fatalf("%s: the refused comment was stored", why)
		}
	}
	refused := asBoss.post(path, url.Values{"comment": {markup + "\ttab"}}).Body.String()
	wantAll(t, refused, markupEscaped)
	wantNone(t, refused, markup, "<script>alert")
}

// The page that says an account was created has the form for a first comment on it.
func TestCreatedPageTakesAComment(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	tests := []struct{ session, createPath, username, packageName, commentsPath string }{
		{"boss", "/admin/resellers/create", "newres", resellerPackage, "/admin/resellers/newres/comments"},
		{"hostco", "/reseller/users/create", "newuser", userPackage, "/reseller/users/newuser/comments"},
	}
	for _, test := range tests {
		visitor := panel.visitorAs(test.session)
		created := visitor.post(test.createPath, accountFields(test.username, test.packageName))
		wantStatus(t, created, http.StatusOK)
		wantAll(t, created.Body.String(),
			`<h2 class="pf-v6-c-card__title-text">Details</h2>`, "System user "+test.username+" created",
			`<h2 class="pf-v6-c-card__title-text">Comments</h2>`, `method="post" action="`+test.commentsPath+`"`, commentBox(""),
			"Not required. The account&#39;s owner cannot read them.", "Save comments",
		)
		wantRedirect(t, visitor.post(test.commentsPath, url.Values{"comment": {"Came by phone."}}), strings.TrimSuffix(test.commentsPath, "/comments")+"?notice=comments-saved")
		wantAll(t, visitor.get(strings.TrimSuffix(test.commentsPath, "/comments")).Body.String(), commentBox("Came by phone."))
	}
}

func TestTextareaField(t *testing.T) {
	html := renderPart(t, "field", Field{Kind: Textarea, Name: "comment", Label: "Comments", Value: "\nline <one>\nline two"})
	wantAll(t, html,
		`<span class="pf-v6-c-form-control pf-m-textarea pf-m-resize-vertical">`,
		`<textarea id="field-comment" name="comment" rows="4">`+"\n\nline &lt;one&gt;\nline two</textarea>",
	)
	wantNone(t, html, "<one>", "<input")

	typed := renderPart(t, "field", Field{Kind: Textarea, Name: "comment", Label: "Comments", Value: "</textarea>" + markup, Error: markup})
	wantAll(t, typed, markupEscaped, "&lt;/textarea&gt;", `aria-invalid="true"`)
	wantNone(t, typed, markup, "</textarea><")
}

func TestDisabledField(t *testing.T) {
	html := renderPart(t, "field", Field{Kind: Text, Name: "package_name", Label: "Package name", Value: "Standard", Disabled: true})
	wantAll(t, html, `<span class="pf-v6-c-form-control pf-m-disabled">`, `name="package_name" value="Standard" disabled>`)
	wantNone(t, renderPart(t, "field", Field{Kind: Text, Name: "package_name", Label: "Package name"}), "disabled")
}
