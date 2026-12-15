package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/activity"
	"serverpanel/internal/rootapi"
)

// rowsPageTest is one of the five pages that list rows of the chosen domain, with a row to add.
type rowsPageTest struct {
	segment    string // of the page, behind /user/domains/{domain}/
	addSegment string
	row        url.Values // a form that adds a row
	key        string     // the name a delete request calls that row
	// site is what the stand-in root service notes behind the site once the row is there.
	site string
	// afterReload is what the stand-in notes once the web server has loaded the site: the mail
	// of the domain, which a pointer shares.
	afterReload  string
	noticeAdded  string
	noticeDelete string
	whatAdds     string // the Activity entries for alice.example.org
	whatDeletes  string
}

func (test rowsPageTest) path(domain string) string {
	return "/user/domains/" + domain + "/" + test.segment
}

func (test rowsPageTest) addPath(domain string) string {
	return test.path(domain) + "/" + test.addSegment
}

func (test rowsPageTest) deletePath(domain string) string {
	return test.path(domain) + "/delete"
}

var rowsPageTests = []rowsPageTest{
	{
		"subdomains", "create", url.Values{"subdomain": {"blog"}}, "blog", " with subdomains blog", "",
		"subdomain-created", "subdomains-deleted", "Create subdomain blog.alice.example.org", "Delete subdomains of alice.example.org",
	},
	{
		"pointers", "add", url.Values{"pointer": {"here.example.net"}, "alias": {"on"}}, "here.example.net", " with pointers here.example.net (alias)",
		", write mail of alice.example.org []",
		"pointer-added", "pointers-deleted", "Add pointer here.example.net to alice.example.org", "Delete pointers of alice.example.org",
	},
	{
		"redirects", "add", url.Values{"path": {"/old-shop"}, "destination": {"https://www.example.net/"}, "code": {"302"}}, "/old-shop",
		" with redirects /old-shop to https://www.example.net/ (302)", "",
		"redirect-added", "redirects-deleted", "Add redirect /old-shop to alice.example.org", "Delete redirects of alice.example.org",
	},
	{
		"mime-types", "add", url.Values{"mime_type": {"text/x-example"}, "extensions": {"abc xyz"}}, "text/x-example", " with mime types text/x-example for abc xyz", "",
		"mime-type-added", "mime-types-deleted", "Add mime type text/x-example to alice.example.org", "Delete mime types of alice.example.org",
	},
	{
		"handlers", "add", url.Values{"handler": {"server-parsed"}, "extensions": {"shtml"}}, "server-parsed", " with handlers server-parsed for shtml", "",
		"handler-added", "handlers-deleted", "Add handler server-parsed to alice.example.org", "Delete handlers of alice.example.org",
	},
}

// siteOfAlice is how the stand-in root service notes a write of the site of alice.example.org.
const siteOfAlice = "site of alice.example.org on " + fourthIP

// Rule: each page adds a row with its short form and deletes the ticked rows with "Delete
// selected". Both write the row, send the whole site to the root service and reload the web
// server, are written to Activity, and lead back to the page with a notice.
func TestRowsAreAddedAndDeleted(t *testing.T) {
	t.Parallel()
	for _, test := range rowsPageTests {
		t.Run(test.segment, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
			empty, asked := panel.stateBesideActivity(), panel.rootService.requests()
			page := test.path("alice.example.org")

			wantRedirect(t, alice.post(test.addPath("alice.example.org"), test.row), page+"?notice="+test.noticeAdded)
			if since := panel.askedSince(asked); !strings.HasSuffix(since, siteOfAlice+test.site+", reload the web server"+test.afterReload) {
				t.Errorf("the root service was asked %q, want the site with the row written and loaded", since)
			}
			wantAll(t, alice.get(page).Body.String(), rowOf(test.key))
			wantNone(t, alice.get(test.path("shop.example.org")).Body.String(), rowOf(test.key))

			// Nothing ticked asks nothing.
			asked = panel.rootService.requests()
			wantRedirect(t, alice.post(test.deletePath("alice.example.org"), nil), page)
			wantRedirect(t, alice.post(test.deletePath("alice.example.org"), ticked(test.key)), page+"?notice="+test.noticeDelete)
			if since := panel.askedSince(asked); since != siteOfAlice+", reload the web server"+test.afterReload {
				t.Errorf("the root service was asked %q, want the site without the row written and loaded", since)
			}
			if panel.stateBesideActivity() != empty {
				t.Error("after the row was deleted, what is stored is not as it was before it was added")
			}
			wantLogged(t, panel, "adding and deleting a row", did(test.whatAdds, "alice", "alice"), did(test.whatDeletes, "alice", "alice"))
		})
	}
}

// Rule: {domain} must be a domain of the session's account. Every route of the five pages
// refuses another account's domain, and one nobody has, as a page of another account is
// refused, and changes nothing. A ticked row must be a row of the domain in the address.
func TestRowsOfAnotherAccountsDomainAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
	for _, test := range rowsPageTests {
		wantStatus(t, alice.post(test.addPath("shop.example.org"), test.row), http.StatusSeeOther)
	}
	before, asked := panel.state(), panel.rootService.requests()

	hostco := panel.visitorAs("hostco")
	signedOut := panel.newVisitor()
	for _, test := range rowsPageTests {
		for _, domain := range []string{"shop.example.org", "nobody.example.org", "%3Cb%3Emarkup%3C%2Fb%3E"} {
			wantStatus(t, hostco.get(test.path(domain)), http.StatusForbidden)
			wantStatus(t, hostco.post(test.addPath(domain), test.row), http.StatusForbidden)
			wantStatus(t, hostco.post(test.deletePath(domain), ticked(test.key)), http.StatusForbidden)
		}
		wantStatus(t, alice.get(test.path("nobody.example.org")), http.StatusForbidden)
		wantRedirect(t, signedOut.get(test.path("shop.example.org")), "/sign-in")
		wantRedirect(t, signedOut.post(test.deletePath("shop.example.org"), ticked(test.key)), "/sign-in")

		// The row is one of shop.example.org, not of the domain in the address.
		wantStatus(t, alice.post(test.deletePath("alice.example.org"), ticked(test.key)), http.StatusForbidden)
		wantStatus(t, alice.post(test.deletePath("shop.example.org"), ticked(test.key, "no-such-row")), http.StatusForbidden)
	}
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused request changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}
}

// Rule: when the web server does not take a change, the row change is undone and the page
// says so in the panel's own words: the output of the web server's test, which can name files
// of another account, goes to Activity and the server's log, never to the page.
func TestRowsTheWebServerDoesNotTake(t *testing.T) {
	t.Parallel()
	for _, test := range rowsPageTests {
		t.Run(test.segment, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			alice := panel.aliceWithDomains("alice.example.org")
			wantStatus(t, alice.post(test.addPath("alice.example.org"), test.row), http.StatusSeeOther)
			before := panel.stateBesideActivity()
			panel.rootService.failReload = &rootapi.RefusedError{Reason: "apache2ctl configtest failed"}

			notDeleted := alice.post(test.deletePath("alice.example.org"), ticked(test.key))
			wantStatus(t, notDeleted, http.StatusInternalServerError)
			wantAll(t, notDeleted.Body.String(), failureMessageMark, "The server did not do this",
				"The web server did not accept the change. Nothing was changed.", rowOf(test.key)+` aria-label="Select `+test.key+`" checked>`)
			wantNone(t, notDeleted.Body.String(), "panel-secret", "AH00526", "configtest")

			wantStatus(t, alice.post(test.deletePath("alice.example.org"), ticked(test.key)), http.StatusInternalServerError)
			if panel.stateBesideActivity() != before {
				t.Error("a change the web server did not take changed what is stored")
			}
			if entries := panel.logged(); entries[len(entries)-1] != (logged{What: test.whatDeletes, For: "alice", StartedBy: "alice", Result: activity.Failed}) {
				t.Errorf("the last Activity entry is %+v, want the failed delete", entries[len(entries)-1])
			}
		})
	}
}

// Rule: a row that cannot be added is refused before anything is written: the page comes back
// with the reason under the field and what was typed, escaped, still in the form.
func TestRowsThatAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	for _, test := range rowsPageTests {
		wantStatus(t, alice.post(test.addPath("alice.example.org"), test.row), http.StatusSeeOther)
	}
	before, asked := panel.state(), panel.rootService.requests()

	tests := []struct {
		page   rowsPageTest
		fields url.Values
		field  string
		wanted []string
	}{
		{rowsPageTests[0], url.Values{"subdomain": {`"><script>alert(1)</script>`}}, "subdomain",
			[]string{"Give 1 to 63 lower-case letters, digits and hyphens", `value="&#34;&gt;&lt;script&gt;alert(1)&lt;/script&gt;"`}},
		{rowsPageTests[0], url.Values{"subdomain": {"blog"}}, "subdomain", []string{"A site answers on blog.alice.example.org already.", `value="blog"`}},
		{rowsPageTests[1], url.Values{"pointer": {"alice.example.org"}}, "pointer",
			[]string{"This domain is on the server already.", `value="alice.example.org"`, `<input class="pf-v6-c-check__input" type="checkbox" id="field-alias" name="alias">`}},
		{rowsPageTests[1], url.Values{"pointer": {"example.com"}, "alias": {"on"}}, "pointer",
			[]string{"The panel itself answers on this name.", `id="field-alias" name="alias" checked>`}},
		{rowsPageTests[2], url.Values{"path": {"/"}, "destination": {"https://www.alice.example.org/"}, "code": {"302"}}, "destination",
			[]string{"This redirect would send the whole site to itself and never end.", `name="path" value="/"`, `<option value="302" selected>Temporary (302)</option>`}},
		{rowsPageTests[2], url.Values{"path": {"/new"}, "destination": {"https://example.net/"}, "code": {"307"}}, "code", []string{`name="path" value="/new"`}},
		{rowsPageTests[2], url.Values{"path": {"/old-shop"}, "destination": {"https://example.net/"}, "code": {"301"}}, "path", []string{"This path has a redirect already."}},
		{rowsPageTests[3], url.Values{"mime_type": {"text/x-other"}, "extensions": {"xyz"}}, "extensions",
			[]string{"The extension xyz has a mime type already.", `name="mime_type" value="text/x-other"`}},
		{rowsPageTests[3], url.Values{"mime_type": {"application/x-httpd-php"}, "extensions": {"txt"}}, "mime_type", nil},
		{rowsPageTests[4], url.Values{"handler": {"server-parsed"}, "extensions": {"php"}}, "extensions", []string{"Leave out php: PHP files are run by PHP."}},
		{rowsPageTests[4], url.Values{"handler": {"cgi-script"}, "extensions": {"cgi"}}, "handler", []string{"CGI is switched off for this account.", `name="extensions" value="cgi"`}},
		{rowsPageTests[4], url.Values{"handler": {"proxy:unix:/run/php/x.sock|fcgi://localhost"}, "extensions": {"txt"}}, "handler", []string{"Choose one from the list."}},
	}
	for _, test := range tests {
		refused := alice.post(test.page.addPath("alice.example.org"), test.fields)
		wantStatus(t, refused, statusRefusedForm)
		wantAll(t, refused.Body.String(), append(test.wanted, fieldErrorMark(test.field), rowOf(test.page.key))...)
		wantNone(t, refused.Body.String(), "<script>alert")
	}
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused form changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}
}

// Subdomains as drawn on 084, without the column that leads to Webalizer's statistics: the
// label is typed in front of the domain, each subdomain leads to the two logs of its own site,
// and the folders go only with the tick.
func TestSubdomainsPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	for _, label := range []string{"shop", "docs"} {
		wantStatus(t, alice.post("/user/domains/alice.example.org/subdomains/create", url.Values{"subdomain": {label}}), http.StatusSeeOther)
	}
	wantAll(t, panel.rootService.requests(), "folder of shop.alice.example.org for alice, "+siteOfAlice+" with subdomains shop, reload the web server")

	page := alice.get("/user/domains/alice.example.org/subdomains?notice=subdomain-created").Body.String()
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Subdomains</h1>`,
		`<form class="pf-v6-c-form panel-inline-form panel-row-form" method="post" action="/user/domains/alice.example.org/subdomains/create">`,
		`<input type="text" id="field-subdomain" name="subdomain" value="" autocomplete="off" required>`,
		`<span class="panel-row-form__text">.alice.example.org</span>`,
		`<button class="pf-v6-c-button pf-m-primary" type="submit">`, "Create",
		`<th class="pf-v6-c-table__th" role="columnheader" scope="col">Subdomain</th>`, `scope="col">Usage log</th>`, `scope="col">Error log</th>`,
		rowOf("docs"), cellOf("Subdomain", "docs.alice.example.org"),
		cellOf("Usage log", `<a href="/user/domains/alice.example.org/logs?site=docs">Usage log</a>`),
		cellOf("Error log", `<a href="/user/domains/alice.example.org/logs?log=errors&amp;site=docs">Error log</a>`),
		rowOf("shop"), cellOf("Subdomain", "shop.alice.example.org"),
		cellOf("Usage log", `<a href="/user/domains/alice.example.org/logs?site=shop">Usage log</a>`),
		`<button class="pf-v6-c-button pf-m-danger pf-m-secondary" type="submit" form="ticked-rows" formaction="/user/domains/alice.example.org/subdomains/delete">`, "Delete selected",
		`<input class="pf-v6-c-check__input" type="checkbox" id="field-remove_contents" name="remove_contents" form="ticked-rows">`, "Remove directory contents",
		"Subdomain created",
	)
	wantNone(t, page, "Statistics</th>", "Stats</a>")

	asked := panel.rootService.requests()
	wantRedirect(t, alice.post("/user/domains/alice.example.org/subdomains/delete", ticked("docs")), "/user/domains/alice.example.org/subdomains?notice=subdomains-deleted")
	if since := panel.askedSince(asked); since != siteOfAlice+" with subdomains shop, reload the web server" {
		t.Errorf("the root service was asked %q, want no folder removed without the tick", since)
	}
	asked = panel.rootService.requests()
	withContents := url.Values{"ticked": {"shop"}, "remove_contents": {"on"}}
	wantStatus(t, alice.post("/user/domains/alice.example.org/subdomains/delete", withContents), http.StatusSeeOther)
	if since := panel.askedSince(asked); since != siteOfAlice+", reload the web server, remove the folder of shop.alice.example.org for alice" {
		t.Errorf("the root service was asked %q, want the folder removed after the reload", since)
	}
}

// Domain pointers as drawn on 139: an alias or a redirect, and what DNS says about the name.
func TestPointersPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	for _, pointer := range []url.Values{
		{"pointer": {"here.example.net"}, "alias": {"on"}}, {"pointer": {"elsewhere.example.net"}}, {"pointer": {"nowhere.example.net"}},
	} {
		wantStatus(t, alice.post("/user/domains/alice.example.org/pointers/add", pointer), http.StatusSeeOther)
	}
	wantAll(t, panel.rootService.requests(), siteOfAlice+" with pointers elsewhere.example.net here.example.net (alias) nowhere.example.net, reload the web server")

	wantInOrder(t, alice.get("/user/domains/alice.example.org/pointers").Body.String(),
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Domain pointers</h1>`,
		"An alias shows this site under the other name. Without it the other name redirects here.",
		`<input type="text" id="field-pointer" name="pointer" value="" placeholder="example.org" autocomplete="off" required>`,
		`<button class="pf-v6-c-button pf-m-primary" type="submit">`, "Add",
		`<input class="pf-v6-c-check__input" type="checkbox" id="field-alias" name="alias" checked>`, "Create as an alias",
		`scope="col">Pointer</th>`, `scope="col">Kind</th>`, `scope="col">Points at this server</th>`,
		rowOf("elsewhere.example.net"), statusLabel("pf-m-blue", "Redirect"), statusLabel("pf-m-red", "No, points at 192.0.2.8"),
		rowOf("here.example.net"), statusLabel("", "Alias"), statusLabel("pf-m-green", "Yes"),
		rowOf("nowhere.example.net"), statusLabel("pf-m-blue", "Redirect"), statusLabel("", "No address"),
		`<button class="pf-v6-c-button pf-m-secondary" type="submit" form="ticked-rows" formaction="/user/domains/alice.example.org/pointers/delete">`, "Delete selected",
	)
}

// Site redirection as drawn on 138.
func TestRedirectsPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	for _, redirect := range []url.Values{
		{"path": {"/blog/*"}, "destination": {"https://example.net/news/$1"}, "code": {"301"}},
		{"path": {"/shop"}, "destination": {"https://shop.example.net/"}, "code": {"302"}},
	} {
		wantStatus(t, alice.post("/user/domains/alice.example.org/redirects/add", redirect), http.StatusSeeOther)
	}

	wantInOrder(t, alice.get("/user/domains/alice.example.org/redirects?notice=redirect-added").Body.String(),
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Site redirection</h1>`,
		"A single / as the path sends every visitor of the domain to the destination.",
		`<span class="pf-v6-c-form__label-text">Local URL path</span>`, `<input type="text" id="field-path" name="path" value="" autocomplete="off" required>`,
		`<span class="pf-v6-c-form__label-text">Destination URL</span>`, `<input type="text" id="field-destination" name="destination" value="" autocomplete="off" required>`,
		`<span class="pf-v6-c-form__label-text">Kind</span>`, `<select id="field-code" name="code">`,
		`<option value="301">Permanent (301)</option>`, `<option value="302">Temporary (302)</option>`,
		`<button class="pf-v6-c-button pf-m-primary" type="submit">`, "Save",
		`scope="col">From</th>`, `scope="col">To</th>`, `scope="col">Kind</th>`,
		rowOf("/blog/*"), cellOf("From", "/blog/*"), cellOf("To", "https://example.net/news/$1"), cellOf("Kind", "Permanent (301)"),
		rowOf("/shop"), cellOf("From", "/shop"), cellOf("To", "https://shop.example.net/"), cellOf("Kind", "Temporary (302)"),
		"Delete selected", "Redirect saved",
	)
}

// Mime types (136) and Apache handlers (137) as drawn. The handler is a fixed choice, and
// cgi-script is offered only to an account whose limits have CGI.
func TestMimeTypesAndHandlersPages(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantStatus(t, alice.post("/user/domains/alice.example.org/mime-types/add", url.Values{"mime_type": {"text/calendar"}, "extensions": {"ics cal"}}), http.StatusSeeOther)
	wantStatus(t, alice.post("/user/domains/alice.example.org/handlers/add", url.Values{"handler": {"server-parsed"}, "extensions": {"shtml"}}), http.StatusSeeOther)

	wantInOrder(t, alice.get("/user/domains/alice.example.org/mime-types").Body.String(),
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Mime types</h1>`,
		"Tells browsers what kind of file an extension is. These are the ones added for this domain.",
		`<input type="text" id="field-mime_type" name="mime_type" value="" placeholder="text/x-example" autocomplete="off" required>`,
		`<input type="text" id="field-extensions" name="extensions" value="" placeholder="Extensions without the period, such as abc xyz" autocomplete="off" required>`,
		`<button class="pf-v6-c-button pf-m-primary" type="submit">`, "Add",
		`scope="col">Mime type</th>`, `scope="col">Extensions</th>`,
		rowOf("text/calendar"), cellOf("Mime type", "text/calendar"), cellOf("Extensions", "ics cal"),
		`formaction="/user/domains/alice.example.org/mime-types/delete">`, "Delete selected",
	)

	handlers := alice.get("/user/domains/alice.example.org/handlers").Body.String()
	wantInOrder(t, handlers,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Apache handlers</h1>`,
		"Tells the web server what to do with a file before sending it.",
		`<select id="field-handler" name="handler">`, `<option value="server-parsed">server-parsed</option>`,
		`<input type="text" id="field-extensions" name="extensions" value="" placeholder="Extensions without the period, such as abc xyz" autocomplete="off" required>`,
		`<button class="pf-v6-c-button pf-m-primary" type="submit">`, "Add",
		`scope="col">Handler</th>`, `scope="col">Extensions</th>`,
		rowOf("server-parsed"), cellOf("Handler", "server-parsed"), cellOf("Extensions", "shtml"),
		`formaction="/user/domains/alice.example.org/handlers/delete">`, "Delete selected",
	)
	wantNone(t, handlers, "cgi-script", `type="text" id="field-handler"`)

	if _, err := panel.database.Exec("UPDATE accounts SET limits = json_set(limits, '$.CGI', json('true')) WHERE username = 'alice'"); err != nil {
		t.Fatal(err)
	}
	wantInOrder(t, alice.get("/user/domains/alice.example.org/handlers").Body.String(),
		`<option value="cgi-script">cgi-script</option>`, `<option value="server-parsed">server-parsed</option>`)
	asked := panel.rootService.requests()
	wantStatus(t, alice.post("/user/domains/alice.example.org/handlers/add", url.Values{"handler": {"cgi-script"}, "extensions": {"cgi pl"}}), http.StatusSeeOther)
	if since := panel.askedSince(asked); since != siteOfAlice+" with CGI with mime types text/calendar for ics cal with handlers cgi-script for cgi pl server-parsed for shtml, reload the web server" {
		t.Errorf("the root service was asked %q, want the site with both handlers", since)
	}
}

// The home page of User level as drawn on 079, as far as its pages exist: the domain the
// pages work on is chosen beside the title, and the links of the pages lead to that domain.
// Domain setup counts the subdomains of each domain (080).
func TestUserHomeWorksOnTheChosenDomain(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	withoutDomain := panel.visitorAs("alice").get("/user").Body.String()
	wantNone(t, withoutDomain, "Subdomains</a>", "Statistics / logs", "PHP settings", `<select name="domain"`, "the pages below work on the chosen domain")
	// What is about the server and no domain is there for an account without one.
	wantInOrder(t, withoutDomain, "Signed in as alice", `<h2 class="pf-v6-c-card__title-text">Developer</h2>`,
		`<a href="/user/perl-modules">Installed Perl modules</a>`, `<div class="pf-v6-c-description-list__text">0 of Unlimited</div>`)

	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
	for _, label := range []string{"blog", "docs"} {
		wantStatus(t, alice.post("/user/domains/shop.example.org/subdomains/create", url.Values{"subdomain": {label}}), http.StatusSeeOther)
	}
	wantInOrder(t, alice.get("/user").Body.String(),
		`<form class="pf-v6-c-action-list__item panel-choice" method="get" action="/user">`,
		`<select name="domain" aria-label="Domain">`,
		`<option value="alice.example.org" selected>alice.example.org</option>`, `<option value="shop.example.org">shop.example.org</option>`,
		`<button class="pf-v6-c-button pf-m-secondary" type="submit">`, "Choose",
		"Signed in as alice · package Standard · the pages below work on the chosen domain",
		`<h2 class="pf-v6-c-card__title-text">Sites</h2>`,
		`<a href="/user/domains">Domain setup</a>`, `<a href="/user/domains/alice.example.org/subdomains">Subdomains</a>`,
		`<a href="/user/domains/alice.example.org/redirects">Site redirection</a>`, `<a href="/user/domains/alice.example.org/pointers">Domain pointers</a>`,
		`<h2 class="pf-v6-c-card__title-text">Developer</h2>`,
		`<a href="/user/domains/alice.example.org/php">PHP settings</a>`,
		`<a href="/user/domains/alice.example.org/mime-types">Mime types</a>`, `<a href="/user/domains/alice.example.org/handlers">Apache handlers</a>`,
		`<a href="/user/perl-modules">Installed Perl modules</a>`,
		`<h2 class="pf-v6-c-card__title-text">Account</h2>`,
		`<a href="/user/domains/alice.example.org/statistics">Statistics / logs</a>`, `<a href="/user/password">`,
		`<span class="pf-v6-c-description-list__text">Subdomains</span>`, `<div class="pf-v6-c-description-list__text">2 of Unlimited</div>`,
	)
	wantInOrder(t, alice.get("/user?domain=shop.example.org").Body.String(),
		`<option value="alice.example.org">alice.example.org</option>`, `<option value="shop.example.org" selected>shop.example.org</option>`,
		`<a href="/user/domains/shop.example.org/subdomains">Subdomains</a>`, `<a href="/user/domains/shop.example.org/pointers">Domain pointers</a>`,
		`<a href="/user/domains/shop.example.org/statistics">Statistics / logs</a>`,
	)

	wantInOrder(t, alice.get("/user/domains?sort=subdomains&desc=1").Body.String(),
		`<span class="pf-v6-c-table__text">Domain</span>`, `<span class="pf-v6-c-table__text">Subdomains</span>`, `<span class="pf-v6-c-table__text">Status</span>`,
		rowOf("shop.example.org"), cellOf("Subdomains", "2"), rowOf("alice.example.org"), cellOf("Subdomains", "0"),
	)
}

// Rule: a subdomain whose name the zone has a record for already is created, and the page says
// that the record was left as it is, naming the label, in place of its usual notice. The
// sentence is shown with the list and not sent on in the address.
func TestSubdomainOverARecordSaysSo(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")

	answer := alice.post("/user/domains/alice.example.org/subdomains/create", url.Values{"subdomain": {"ftp"}})
	wantStatus(t, answer, http.StatusOK)
	wantAll(t, answer.Body.String(), "Subdomain created", "The zone already has a record for ftp. It was left as it is.", rowOf("ftp"))
}
