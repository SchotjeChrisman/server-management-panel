package web

import (
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func searched(t *testing.T, who *visitor, text string) string {
	t.Helper()
	answer := who.get(searchPath + "?" + url.Values{paramSearch: {text}}.Encode())
	wantStatus(t, answer, http.StatusOK)
	return contentOf(t, answer.Body.String())
}

func foundLink(path, name string) string {
	return `<a href="` + path + `">` + name + `</a>`
}

// Pages are found by their name on every level the account holds, with the level and group they
// are in.
func TestSearchFindsPagesOfEveryLevelHeld(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss := panel.visitorAs("boss")
	wantInOrder(t, searched(t, asBoss, "RESELLER"),
		`<h2 class="pf-v6-c-card__title-text">Pages</h2>`,
		foundLink("/admin/resellers/create", "Create reseller"), "Admin level · Accounts",
		foundLink("/admin/resellers", "List / modify resellers"), "Admin level · Accounts",
		foundLink("/admin/reseller-packages", "Reseller packages"), "Admin level · Accounts",
	)
	wantInOrder(t, searched(t, asBoss, "dashboard"),
		foundLink("/admin", "Dashboard"), "Admin level", foundLink("/reseller", "Dashboard"), "Reseller level",
		foundLink("/user", "Dashboard"), "User level")

	asAlice := panel.visitorAs("alice")
	alicesPages := searched(t, asAlice, "dashboard")
	wantAll(t, alicesPages, foundLink("/user", "Dashboard"))
	wantNone(t, alicesPages, `href="/admin"`, `href="/reseller"`)
	wantAll(t, searched(t, asAlice, "resellers"), "Nothing found")
}

// Accounts are found by username among those the account's highest level manages; an account it
// does not manage is not on the page at all.
func TestSearchFindsOnlyTheAccountsManaged(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)

	asBoss := panel.visitorAs("boss")
	wantAll(t, searched(t, asBoss, "o"),
		foundLink("/admin/admins?q=boss", "boss"), foundLink("/admin/admins?q=second", "second"),
		foundLink("/admin/resellers/hostco", "hostco"), foundLink("/admin/users?q=bobby", "bobby"),
		foundLink("/admin/users?q=carol", "carol"))

	asHostco := panel.visitorAs("hostco")
	wantInOrder(t, searched(t, asHostco, "AL"), `<h2 class="pf-v6-c-card__title-text">Accounts</h2>`,
		foundLink("/reseller/users/alice", "alice"), "User")
	// Every account hostco does not manage, whose name holds the text searched.
	for _, other := range []string{"boss", "second", "webhaus", "bobby", "carol"} {
		wantNone(t, searched(t, asHostco, other), ">"+other+"</a>")
	}

	asAlice := panel.visitorAs("alice")
	wantNone(t, searched(t, asAlice, "o"), "Accounts</h2>", ">hostco</a>", ">bobby</a>", ">boss</a>")
}

// A session signed in as an account searches as that account, and is offered no page it may not
// open: Password and sign-in and API tokens are the owner's own.
func TestSearchAsAnotherAccount(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	inHostco := panel.visitorAs("boss")
	wantRedirect(t, inHostco.post("/admin/resellers/hostco/sign-in-as", nil), "/")
	wantAll(t, searched(t, inHostco, "alice"), foundLink("/reseller/users/alice", "alice"))
	found := searched(t, inHostco, "o")
	wantNone(t, found, ">boss</a>", ">second</a>", ">webhaus</a>", ">bobby</a>", ">carol</a>", `href="/admin`)

	inAlice := panel.visitorAs("hostco")
	wantRedirect(t, inAlice.post("/reseller/users/alice/sign-in-as", nil), "/")
	wantNone(t, searched(t, inAlice, "password"), "Password and sign-in", passwordPath)
	wantNone(t, searched(t, inAlice, "token"), "API tokens", userTokensPage.Path)
	wantNone(t, inAlice.get("/user").Body.String(), `href="`+passwordPath+`"`, `href="`+userTokensPage.Path+`"`)
	wantAll(t, searched(t, panel.visitorAs("alice"), "password"), foundLink(passwordPath, "Password and sign-in"))
}

// An account finds its own domains, each leading to its home page working on that domain, and
// the domains of the accounts it manages, each leading to where that account is shown.
func TestSearchFindsTheDomainsInReach(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
	wantInOrder(t, searched(t, alice, "EXAMPLE.org"), `<h2 class="pf-v6-c-card__title-text">Domains</h2>`,
		foundLink("/user?domain=alice.example.org", "alice.example.org"), "Your domain",
		foundLink("/user?domain=shop.example.org", "shop.example.org"))
	wantNone(t, searched(t, panel.visitorAs("bobby"), "example"), "alice.example.org", "shop.example.org")
	wantInOrder(t, searched(t, panel.visitorAs("hostco"), "shop"), foundLink("/reseller/users/alice", "shop.example.org"), "User alice")
	wantInOrder(t, searched(t, panel.visitorAs("boss"), "shop"), foundLink("/admin/users?q=alice", "shop.example.org"), "User alice")
	wantNone(t, searched(t, panel.visitorAs("webhaus"), "example"), "alice.example.org", "shop.example.org")
}

// The text is plain text: it matches only names that hold it, and comes back escaped, in the
// search box too. Blank text searches nothing; text past what the box takes is cut off.
func TestSearchTextIsPlainText(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss := panel.visitorAs("boss")
	for _, pattern := range []string{"%", "_", "*", ".*", "[a-z]", `\`} {
		wantAll(t, searched(t, asBoss, pattern), "Nothing found")
	}
	page := asBoss.get(searchPath + "?" + url.Values{paramSearch: {markup}}.Encode()).Body.String()
	echoed := html.EscapeString(markup)
	wantAll(t, page, `value="`+echoed+`"`, "No page, account or domain has “"+echoed+"” in its name.")
	wantNone(t, page, markup)

	// Spaces count as typed: none of boss's pages or accounts has its name between spaces.
	wantAll(t, searched(t, asBoss, " boss "), "Nothing found")
	wantAll(t, searched(t, asBoss, " modify"), foundLink("/admin/resellers", "List / modify resellers"))
	blank := searched(t, asBoss, "   ")
	wantAll(t, blank, "Type part of the name")
	wantNone(t, blank, "<h2", "Nothing found")

	long := searched(t, asBoss, "boss"+strings.Repeat("x", 100))
	wantAll(t, long, "No page, account or domain has “boss"+strings.Repeat("x", maxSearchLength-4)+"”")
	wantNone(t, long, strings.Repeat("x", maxSearchLength-3))
}

// A section shows its first results and counts the rest.
func TestSearchSectionCountsWhatItLeavesOut(t *testing.T) {
	found := make([]Found, shownPerSection+3)
	section := cutSection("Accounts", found)
	if len(section.Found) != shownPerSection || section.Left != 3 {
		t.Errorf("a section of %d shows %d and leaves %d, want %d and 3", len(found), len(section.Found), section.Left, shownPerSection)
	}
	wantAll(t, renderPage(t, "search", Page{Content: SearchResults{Query: "a", Sections: []SearchSection{section}}}), "3 more not shown.")
}

// The top bar's search box sends what is typed to the search page, and "/" puts the cursor in it.
func TestTopBarSearchBox(t *testing.T) {
	html := renderFrame(t, Page{Searched: "hostco"})
	wantAll(t, html, `<form class="pf-v6-c-text-input-group" method="get" action="/search" role="search">`,
		`type="search" name="q" value="hostco" maxlength="64"`, `aria-keyshortcuts="/" autocomplete="off" data-search-shortcut>`,
		`<div class="pf-v6-c-menu panel-live-search" id="live-search-results" hidden>`)
}

func liveSearched(t *testing.T, who *visitor, text string) SearchResults {
	t.Helper()
	answer := who.get(liveSearchPath + "?" + url.Values{paramSearch: {text}}.Encode())
	wantStatus(t, answer, http.StatusOK)
	if kind := answer.Header().Get("Content-Type"); kind != "application/json" {
		t.Fatalf("the live search answers %q", kind)
	}
	var results SearchResults
	if err := json.Unmarshal(answer.Body.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	return results
}

// While the search box is typed in it gets the search page's results as JSON, for the account
// searching and no further, and nothing for spaces; a visitor without a session gets none.
func TestLiveSearch(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asAlice := panel.aliceWithDomains("shop.example.org")
	found := liveSearched(t, asAlice, "shop")
	want := SearchSection{Title: "Domains", Found: []Found{{Link: Link{Name: "shop.example.org", Path: "/user?domain=shop.example.org"}, Where: "Your domain"}}}
	if found.Query != "shop" || len(found.Sections) != 1 || !reflect.DeepEqual(found.Sections[0], want) {
		t.Errorf("alice finds %+v, want %+v", found, want)
	}
	if found := liveSearched(t, asAlice, "bobby"); len(found.Sections) != 0 {
		t.Errorf("alice finds %+v of another account", found.Sections)
	}
	if found := liveSearched(t, panel.visitorAs("hostco"), "alice"); !slices.ContainsFunc(found.Sections, func(section SearchSection) bool {
		return section.Title == "Accounts" && section.Found[0].Path == "/reseller/users/alice"
	}) {
		t.Errorf("hostco does not find its user alice: %+v", found.Sections)
	}
	if found := liveSearched(t, asAlice, "   "); found.Query != "" || len(found.Sections) != 0 {
		t.Errorf("spaces find %+v", found)
	}
	if answer := panel.newVisitor().get(liveSearchPath + "?q=shop"); answer.Code == http.StatusOK || strings.Contains(answer.Body.String(), "shop.example.org") {
		t.Errorf("a visitor without a session gets %d: %s", answer.Code, answer.Body.String())
	}
}

// An admin's own domain is among every domain too, and the search names it once, as its own.
func TestSearchNamesAnOwnDomainOnce(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.exec(`INSERT INTO domains (name, username, suspended, not_finished, memory_mb, upload_mb, run_seconds, opcache, show_errors)
		VALUES ('boss.example.org', 'boss', 0, 0, 256, 64, 60, 1, 0)`)
	found := searched(t, panel.visitorAs("boss"), "boss.example")
	wantAll(t, found, foundLink("/user?domain=boss.example.org", "boss.example.org"))
	if count := strings.Count(found, ">boss.example.org</a>"); count != 1 {
		t.Errorf("boss's own domain is found %d times", count)
	}
}
