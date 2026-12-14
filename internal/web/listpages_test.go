package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
)

// wantInOrder wants every piece in the page, each after the one before it.
func wantInOrder(t *testing.T, html string, pieces ...string) {
	t.Helper()
	rest := html
	for _, piece := range pieces {
		_, after, found := strings.Cut(rest, piece)
		if !found {
			t.Errorf("%q is missing, or not in its place among %q", piece, pieces)
			return
		}
		rest = after
	}
}

// Rule: every table of the account and package pages takes its search, order and paging from
// its address.
func TestListsFollowTheirAddress(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco := panel.visitorAs("boss"), panel.visitorAs("hostco")
	before := panel.state()

	plain := asBoss.get("/admin/users").Body.String()
	wantInOrder(t, plain, rowOf("alice"), rowOf("bobby"), rowOf("carol"))
	wantAll(t, plain,
		`<div class="pf-v6-c-toolbar__item panel-search">`,
		`<form class="pf-v6-c-text-input-group" method="get" action="/admin/users" role="search">`,
		`type="search" name="q" value="" maxlength="64" placeholder="Find a user" aria-label="Find a user">`,
		`<span class="pf-v6-c-menu-toggle__text">1 - 3 of 3</span>`,
		`<a class="pf-v6-c-table__button" href="/admin/users?sort=username">`,
		`<a class="pf-v6-c-table__button" href="/admin/users?sort=creator">`,
		`<a class="pf-v6-c-table__button" href="/admin/users?sort=status">`,
		`href="/admin/users?per=50"`, "50 per page",
	)
	wantNone(t, plain, "aria-sort", nothingFound)

	turned := asBoss.get("/admin/users?sort=username&desc=1").Body.String()
	wantInOrder(t, turned, rowOf("carol"), rowOf("bobby"), rowOf("alice"))
	wantAll(t, turned, `aria-sort="descending"`, `<a class="pf-v6-c-table__button" href="/admin/users?sort=username">`)

	// The creators are hostco, webhaus and boss.
	byCreator := asBoss.get("/admin/users?sort=creator").Body.String()
	wantInOrder(t, byCreator, rowOf("carol"), rowOf("alice"), rowOf("bobby"))
	wantAll(t, byCreator, `aria-sort="ascending"`, `<a class="pf-v6-c-table__button" href="/admin/users?desc=1&amp;sort=creator">`)

	found := asBoss.get("/admin/users?q=AL").Body.String()
	wantAll(t, found, rowOf("alice"), `name="q" value="AL"`, "1 - 1 of 1")
	wantNone(t, found, rowOf("bobby"), rowOf("carol"))
	// The search looks at the name alone: hostco made alice, and is no user.
	wantAll(t, asBoss.get("/admin/users?q=hostco").Body.String(), "0 of 0", nothingFound)

	// Each list searches under its own words.
	for path, label := range map[string]string{
		"/admin/admins": "Find an admin", "/admin/resellers": "Find a reseller", "/admin/users": "Find a user",
		"/admin/reseller-packages": "Find a package",
	} {
		wantAll(t, asBoss.get(path).Body.String(), `placeholder="`+label+`"`)
	}
	wantAll(t, asHostco.get("/reseller/users").Body.String(), `placeholder="Find a user"`)
	wantAll(t, asHostco.get("/reseller/user-packages").Body.String(), `placeholder="Find a package"`)

	// A value outside what a list takes counts as not given, whatever it tries to be.
	for _, address := range []string{
		"/admin/users?sort=password_hash", "/admin/users?sort=username%3BDROP+TABLE+accounts", "/admin/users?desc=1",
		"/admin/users?page=0", "/admin/users?page=-3", "/admin/users?page=abc", "/admin/users?per=7", "/admin/users?per=100000",
		"/admin/users?q=" + strings.Repeat("a", 65),
	} {
		answer := asBoss.get(address)
		wantStatus(t, answer, http.StatusOK)
		wantInOrder(t, answer.Body.String(), "1 - 3 of 3", rowOf("alice"), rowOf("bobby"), rowOf("carol"))
	}
	// What is searched for is text to compare and to show, and nothing else.
	for _, typed := range []string{`' OR '1'='1`, `%`, `_`, `alice'; DROP TABLE accounts; --`, markup} {
		answer := asBoss.get("/admin/users?q=" + url.QueryEscape(typed))
		wantStatus(t, answer, http.StatusOK)
		wantAll(t, answer.Body.String(), "0 of 0")
		wantNone(t, answer.Body.String(), rowOf("alice"), markup, "<script>alert")
	}
	// A page past the end shows the last one.
	wantAll(t, asBoss.get("/admin/users?page=99").Body.String(), "1 - 3 of 3", rowOf("carol"))

	if panel.state() != before {
		t.Error("looking at lists changed what is stored")
	}
}

func TestListIsCutIntoPages(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	hostco := panel.account("hostco")
	for number := range 23 {
		panel.addPackage(hostco, accounts.KindUser, fmt.Sprintf("Pack-%02d", number))
	}
	asHostco := panel.visitorAs("hostco")
	const list = "/reseller/user-packages"

	// hostco has Standard and Starter as well, which come after the others by name.
	first := asHostco.get(list).Body.String()
	wantAll(t, first, "1 - 20 of 25", rowOf("Pack-00"), rowOf("Pack-19"), `href="`+list+`?page=2" aria-label="Next page"`)
	wantAll(t, first, `<button class="pf-v6-c-button pf-m-plain" type="button" disabled aria-label="Previous page">`)
	wantNone(t, first, rowOf("Pack-20"), rowOf("Standard"))

	second := asHostco.get(list + "?page=2").Body.String()
	wantAll(t, second, "21 - 25 of 25", rowOf("Pack-20"), rowOf("Pack-22"), rowOf("Standard"), rowOf("Starter"),
		`href="`+list+`" aria-label="Previous page"`,
		`<button class="pf-v6-c-button pf-m-plain" type="button" disabled aria-label="Next page">`)
	wantNone(t, second, rowOf("Pack-19"))

	tens := asHostco.get(list + "?per=10&page=3&sort=name&desc=1").Body.String()
	wantInOrder(t, tens, "21 - 25 of 25", rowOf("Pack-04"), rowOf("Pack-00"))
	wantAll(t, tens,
		`href="`+list+`?desc=1&amp;page=2&amp;per=10&amp;sort=name" aria-label="Previous page"`,
		`<a class="pf-v6-c-menu__item pf-m-selected" href="`+list+`?desc=1&amp;per=10&amp;sort=name" aria-current="true">`,
		`<input type="hidden" name="sort" value="name"><input type="hidden" name="desc" value="1"><input type="hidden" name="per" value="10">`,
	)
	wantNone(t, tens, rowOf("Pack-05"), rowOf("Starter"))

	wantAll(t, asHostco.get(list+"?per=100").Body.String(), "1 - 25 of 25", rowOf("Pack-00"), rowOf("Starter"))
	wantAll(t, asHostco.get(list+"?q=pack-1").Body.String(), "1 - 10 of 10", rowOf("Pack-10"), rowOf("Pack-19"))
}

// A limit is sorted by its number, with unlimited above every number.
func TestPackageListSortsLimitsByNumber(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asHostco := panel.visitorAs("hostco")
	for name, diskSpace := range map[string]string{"Tiny": "900", "Huge": "20000", "Open": ""} {
		wantRedirect(t, asHostco.post("/reseller/user-packages/add", with(packageFields(name), "disk_space", diskSpace)), "/reseller/user-packages?notice=package-added")
	}
	// Standard has 5000 MB and Starter no limit. Packages with the same limit keep the order of
	// the plain list, which is that of their names.
	rising := asHostco.get("/reseller/user-packages?sort=disk_space").Body.String()
	wantInOrder(t, rising, rowOf("Tiny"), rowOf("Standard"), rowOf("Huge"), rowOf("Open"), rowOf("Starter"))
	falling := asHostco.get("/reseller/user-packages?sort=disk_space&desc=1").Body.String()
	wantInOrder(t, falling, rowOf("Open"), rowOf("Starter"), rowOf("Huge"), rowOf("Standard"), rowOf("Tiny"))
}

func TestCompareLimits(t *testing.T) {
	unlimited := accounts.Limit{Unlimited: true}
	tests := []struct {
		a, b accounts.Limit
		want int
	}{
		{accounts.Limit{Value: 5}, accounts.Limit{Value: 10}, -1},
		{accounts.Limit{Value: 10}, accounts.Limit{Value: 5}, 1},
		{accounts.Limit{Value: 5}, accounts.Limit{Value: 5}, 0},
		{accounts.Limit{Value: 2147483647}, unlimited, -1},
		{unlimited, accounts.Limit{Value: 0}, 1},
		{unlimited, unlimited, 0},
	}
	for _, test := range tests {
		if got := compareLimits(test.a, test.b); got != test.want {
			t.Errorf("compareLimits(%+v, %+v) = %d, want %d", test.a, test.b, got, test.want)
		}
	}
}

// A list shown again after a refused POST is the plain list: its address is read on GET only.
func TestRefusedPostShowsThePlainList(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asSecond := panel.visitorAs("second")
	// boss still has accounts under it, so it cannot be deleted; q in the body is no search.
	refused := asSecond.post("/admin/admins/delete", url.Values{"ticked": {"boss"}, "q": {"second"}, "sort": {"username"}, "desc": {"1"}})
	wantStatus(t, refused, statusRefusedForm)
	wantInOrder(t, refused.Body.String(), "1 - 2 of 2", rowOf("boss"), rowOf("second"))
	wantNone(t, refused.Body.String(), "aria-sort")
}
