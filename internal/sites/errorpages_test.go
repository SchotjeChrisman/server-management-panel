package sites

import (
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// Rule: Save writes the page as the account through the root service, with the browser's CR LF
// stored as a line feed. Nothing of the web server is written or reloaded.
func TestSaveErrorPage(t *testing.T) {
	fixture := rowsFixture(t)
	watcher := &follower{}

	err := fixture.service.SaveErrorPage(ctx, fixture.account("alice"), domainOne, 404, "<h1>Not here</h1>\r\n<p>\tTry \"home\".</p>\r\n", watcher)
	if err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(`write-error-page 404 of one.example.org of alice "<h1>Not here</h1>\n<p>\tTry \"home\".</p>\n"`)
	watcher.want(t,
		"begin one.example.org: Write error page 404 of one.example.org",
		"step 0 ended, failed false: ",
		"end one.example.org, failed false",
	)
}

// Rule: the text is 1 to 16384 bytes of valid UTF-8 without control characters other than line
// feed and tab, and the code is 401, 403, 404 or 500. Anything else is refused before the root
// service is asked.
func TestSaveErrorPageRefused(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	for name, text := range map[string]string{
		"empty":          "",
		"too long":       strings.Repeat("a", siterules.MaxErrorPageBytes+1),
		"a lone CR":      "one\rtwo",
		"a NUL":          "one\x00two",
		"not UTF-8":      "one\xfftwo",
		"an escape code": "one\x1b[2Jtwo",
	} {
		t.Run(name, func(t *testing.T) {
			wantRefusedAtField(t, fixture.service.SaveErrorPage(ctx, alice, domainOne, 404, text, nil), FieldErrorPageText)
		})
	}
	if err := fixture.service.SaveErrorPage(ctx, alice, domainOne, 404, strings.Repeat("a", siterules.MaxErrorPageBytes), nil); err != nil {
		t.Errorf("a text of the most bytes: %v", err)
	}
	fixture.forgetAsked()

	for _, code := range []int{0, 200, 400, 402, 503, -404} {
		wantRefusedAt(t, fixture.service.SaveErrorPage(ctx, alice, domainOne, code, "Not here.", nil), "", "An error page is for 401, 403, 404 or 500.")
		wantRefusedAt(t, fixture.service.ResetErrorPage(ctx, alice, domainOne, code, nil), "", "An error page is for 401, 403, 404 or 500.")
	}
	fixture.wantAsked()
}

// Rule: "Use the server's page again" removes the file, for each of the four codes.
func TestResetErrorPage(t *testing.T) {
	fixture := rowsFixture(t)
	for _, code := range siterules.ErrorPageCodes() {
		if err := fixture.service.ResetErrorPage(ctx, fixture.account("alice"), domainOne, code, nil); err != nil {
			t.Fatal(err)
		}
	}
	fixture.wantAsked(
		"remove-error-page 401 of one.example.org of alice", "remove-error-page 403 of one.example.org of alice",
		"remove-error-page 404 of one.example.org of alice", "remove-error-page 500 of one.example.org of alice",
	)
}

// Rule: a failure of the root service is a failed job with the panel's sentence; the root
// service's own words about this request are shown, its silence is named.
func TestErrorPageTheServerDoesNotTake(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	fixture.rootService.failures[writeErrorPage] = refusal
	wantFailed(t, fixture.service.SaveErrorPage(ctx, alice, domainOne, 500, "Broken.", nil), "The server refused: the root service says no.")
	fixture.rootService.failures[removeErrorPage] = notAnswered
	wantFailed(t, fixture.service.ResetErrorPage(ctx, alice, domainOne, 500, nil), "The server gave no answer.")
}

// Rule: which page a site shows, and its text, is read as the account by the root service.
func TestErrorPagesAreRead(t *testing.T) {
	fixture := rowsFixture(t)
	one, err := domainsWhere(ctx, fixture.database, "name = ?", domainOne)
	if err != nil {
		t.Fatal(err)
	}
	fixture.rootService.ownErrorPages = []int{403, 404}
	fixture.rootService.errorPage = rootapi.ErrorPage{Exists: true, IsEditable: true, Text: "Not here."}

	codes, err := fixture.service.OwnErrorPages(ctx, one[0])
	if err != nil || !slices.Equal(codes, []int{403, 404}) {
		t.Errorf("the pages of alice's own are %v (%v), want 403 and 404", codes, err)
	}
	page, err := fixture.service.ErrorPage(ctx, one[0], 404)
	if err != nil || page != fixture.rootService.errorPage {
		t.Errorf("the page for 404 is %+v (%v), want what the root service answered", page, err)
	}
	fixture.wantAsked("read-error-pages one.example.org of alice", "read-error-page 404 of one.example.org of alice")

	fixture.rootService.failures[readErrorPages] = refusal
	_, err = fixture.service.OwnErrorPages(ctx, one[0])
	wantFailed(t, err, "The server refused: the root service says no.")
	fixture.rootService.failures[readErrorPage] = notAnswered
	_, err = fixture.service.ErrorPage(ctx, one[0], 404)
	wantFailed(t, err, "The server gave no answer.")
}
