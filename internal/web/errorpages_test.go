package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/activity"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// The pages of the error pages of alice.example.org.
const (
	errorPagesList = "/user/domains/alice.example.org/error-pages"
	notFoundPage   = errorPagesList + "/404"
	notFoundText   = "<!doctype html>\n<title>Page not found</title>\n<h1>This page does not exist</h1>\n"
)

// errorPageRow is the row of one code on Error pages: its name, when it is shown, what the
// site shows now, and the links that edit the page and open it on the site.
func errorPageRow(name, shownWhen, colour, shows, code string) []string {
	return []string{
		cellOf("Page", name), cellOf("Shown when", shownWhen), statusLabel(colour, shows),
		`<a href="` + errorPagesList + `/` + code + `">Edit</a>`,
		`<a href="http://alice.example.org/` + code + `.shtml" target="_blank" rel="noopener noreferrer">View</a>`,
	}
}

// Error pages as drawn on 101 and one error page as drawn on 102. Save writes the file as the
// account through the root service, with the browser's line ends stored as line feeds; the
// web server is not written or reloaded. "Use the server's page again" removes the file.
// Both are written to Activity.
func TestErrorPages(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
	before, asked := panel.stateBesideActivity(), panel.rootService.requests()

	wantInOrder(t, alice.get(notFoundPage).Body.String(),
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<a href="`+errorPagesList+`" class="pf-v6-c-breadcrumb__link">Error pages</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">404.shtml</h1>`,
		"Saved as public_html/404.shtml. Uploading a file with that name does the same.",
		`<form class="pf-v6-l-stack__item pf-v6-c-form panel-code-form" method="post" action="`+notFoundPage+`">`,
		`<textarea id="field-text" name="text" rows="14" required>`+"\n</textarea>",
		`<button class="pf-v6-c-button pf-m-primary" type="submit">`, "Save",
		`<a class="pf-v6-c-button pf-m-secondary" href="http://alice.example.org/404.shtml" target="_blank" rel="noopener noreferrer">`, "View",
		`<button class="pf-v6-c-button pf-m-link" type="submit" formaction="`+notFoundPage+`/reset" formnovalidate>`, "Use the server's page again",
	)

	typed := url.Values{"text": {strings.ReplaceAll(notFoundText, "\n", "\r\n")}}
	wantRedirect(t, alice.post(notFoundPage, typed), notFoundPage+"?notice=error-page-saved")
	if since := panel.askedSince(asked); since != "error page 404 of alice.example.org for alice" {
		t.Errorf("the root service was asked %q, want the one page written and nothing loaded", since)
	}
	if stored := panel.rootService.errorPages["alice.example.org/404"]; stored != notFoundText {
		t.Errorf("the page was stored as %q, want its line ends as line feeds", stored)
	}
	wantInOrder(t, alice.get(notFoundPage+"?notice=error-page-saved").Body.String(),
		`<textarea id="field-text" name="text" rows="14" required>`+"\n&lt;!doctype html&gt;\n&lt;title&gt;Page not found&lt;/title&gt;\n&lt;h1&gt;This page does not exist&lt;/h1&gt;\n</textarea>",
		"Error page saved",
	)

	list := alice.get(errorPagesList).Body.String()
	wantInOrder(t, list, slices.Concat(
		[]string{
			`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
			`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Error pages</h1>`,
			`scope="col">Page</th>`, `scope="col">Shown when</th>`, `scope="col">Now shows</th>`, `scope="col">Action</th>`,
		},
		errorPageRow("401 Unauthorized", "A password was needed and was missing or wrong", "", "Server&#39;s page", "401"),
		errorPageRow("403 Forbidden", "The visitor may not see this address", "", "Server&#39;s page", "403"),
		errorPageRow("404 Not found", "The address does not exist", "pf-m-blue", "Your page", "404"),
		errorPageRow("500 Internal server error", "A script failed", "", "Server&#39;s page", "500"),
	)...)
	wantNone(t, alice.get("/user/domains/shop.example.org/error-pages").Body.String(), "Your page")

	asked = panel.rootService.requests()
	wantRedirect(t, alice.post(notFoundPage+"/reset", typed), errorPagesList+"?notice=error-page-reset")
	if since := panel.askedSince(asked); since != "remove error page 404 of alice.example.org for alice" {
		t.Errorf("the root service was asked %q, want the one page removed", since)
	}
	wantNone(t, alice.get(errorPagesList).Body.String(), "Your page")
	if panel.stateBesideActivity() != before {
		t.Error("an error page changed what the panel stores: it is a file of the site and nothing else")
	}
	wantLogged(t, panel, "saving and resetting an error page",
		did("Save error page 404 of alice.example.org", "alice", "alice"), did("Reset error page 404 of alice.example.org", "alice", "alice"))
}

// Rule: the pages are 401, 403, 404 and 500, the codes the root service takes; any other code
// in an address is no page.
func TestErrorPageCodes(t *testing.T) {
	t.Parallel()
	var codes []int
	for _, kind := range errorPageKinds {
		codes = append(codes, kind.code)
	}
	if !slices.Equal(codes, siterules.ErrorPageCodes()) {
		t.Errorf("the pages are for %v, the rule has %v", codes, siterules.ErrorPageCodes())
	}

	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	asked := panel.rootService.requests()
	for _, code := range []string{"402", "200", "0404", "+404", "404.shtml", "%3Cb%3E", "4040"} {
		wantStatus(t, alice.get(errorPagesList+"/"+code), http.StatusNotFound)
		wantStatus(t, alice.post(errorPagesList+"/"+code, url.Values{"text": {"Not here."}}), http.StatusNotFound)
		wantStatus(t, alice.post(errorPagesList+"/"+code+"/reset", nil), http.StatusNotFound)
	}
	if since := panel.askedSince(asked); since != "" {
		t.Errorf("the root service was asked %q for a code that is no page", since)
	}
	for _, code := range []string{"401", "403", "404", "500"} {
		wantAll(t, alice.get(errorPagesList+"/"+code).Body.String(), `id="page-title">`+code+`.shtml</h1>`)
	}
}

// Rule: a file that is there but was not made on the page is shown as such: the box is empty
// and saving replaces it.
func TestErrorPageNotMadeOnThePage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.rootService.errorPages = map[string]string{"alice.example.org/404": "a picture\x00\x01\x02"}

	wantAll(t, alice.get(errorPagesList).Body.String(), "Your page")
	page := alice.get(notFoundPage).Body.String()
	wantAll(t, page, `<div class="pf-v6-c-alert pf-m-warning pf-m-inline">`, "The file public_html/404.shtml was not made on this page",
		"The site shows it as it is. Saving a text here replaces it.", `<textarea id="field-text" name="text" rows="14" required>`+"\n</textarea>")
	wantNone(t, page, "a picture")

	wantStatus(t, alice.post(notFoundPage, url.Values{"text": {"Not here."}}), http.StatusSeeOther)
	wantNone(t, alice.get(notFoundPage).Body.String(), "was not made on this page")
}

// Rule: a text that breaks its rule is refused with nothing written, and one the server did
// not take fails in the panel's own words; either way the page comes back with what was
// typed, escaped. What the root service said goes to Activity and the server's log alone.
func TestErrorPageThatIsNotSaved(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	before, asked := panel.state(), panel.rootService.requests()

	for name, text := range map[string]string{"empty": "", "a control character": "<b>one</b>\x00two", "a lone carriage return": "<b>one</b>\rtwo"} {
		refused := alice.post(notFoundPage, url.Values{"text": {text}})
		if refused.Code != statusRefusedForm || !strings.Contains(refused.Body.String(), fieldErrorMark("text")) {
			t.Errorf("a text that is %s was answered %d, want it refused at the box", name, refused.Code)
		}
		wantNone(t, refused.Body.String(), "<b>one</b>")
	}
	wantAll(t, alice.post(notFoundPage, url.Values{"text": {"<b>one</b>\x00two"}}).Body.String(), "&lt;b&gt;one&lt;/b&gt;")
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused text changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}

	panel.rootService.failErrorPage = &rootapi.RefusedError{Reason: "the folder cannot be written"}
	notSaved := alice.post(notFoundPage, url.Values{"text": {"<h1>Not here</h1>"}})
	wantStatus(t, notSaved, http.StatusInternalServerError)
	wantAll(t, notSaved.Body.String(), failureMessageMark, "The server did not do this", "The server refused: the folder cannot be written.", "&lt;h1&gt;Not here&lt;/h1&gt;</textarea>")
	wantNone(t, notSaved.Body.String(), "panel-secret", "permission denied")
	if entries := panel.logged(); entries[len(entries)-1] != (logged{What: "Save error page 404 of alice.example.org", For: "alice", StartedBy: "alice", Result: activity.Failed}) {
		t.Errorf("the last Activity entry is %+v, want the failed save", entries[len(entries)-1])
	}
	wantAll(t, panel.visitorAs("boss").get(entryPath(panel.newestEntry())).Body.String(), "panel-secret.example/public_html: permission denied")

	notReset := alice.post(notFoundPage+"/reset", nil)
	wantStatus(t, notReset, http.StatusInternalServerError)
	wantAll(t, notReset.Body.String(), failureMessageMark, "The server refused: the folder cannot be written.", `id="page-title">Error pages</h1>`)
}

// Rule: {domain} must be a domain of the session's account: every route of the error pages
// refuses another account's domain, and one nobody has, and asks the root service nothing.
func TestErrorPagesOfAnotherAccountsDomainAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDomains("alice.example.org")
	before, asked := panel.state(), panel.rootService.requests()

	hostco := panel.visitorAs("hostco")
	signedOut := panel.newVisitor()
	for _, domain := range []string{"alice.example.org", "nobody.example.org", "%3Cb%3Emarkup%3C%2Fb%3E"} {
		pages := "/user/domains/" + domain + "/error-pages"
		wantStatus(t, hostco.get(pages), http.StatusForbidden)
		wantStatus(t, hostco.get(pages+"/404"), http.StatusForbidden)
		wantStatus(t, hostco.post(pages+"/404", url.Values{"text": {"Not yours."}}), http.StatusForbidden)
		wantStatus(t, hostco.post(pages+"/404/reset", nil), http.StatusForbidden)
	}
	wantRedirect(t, signedOut.get(errorPagesList), "/sign-in")
	wantRedirect(t, signedOut.post(notFoundPage, url.Values{"text": {"Not yours."}}), "/sign-in")
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused request changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}
}
