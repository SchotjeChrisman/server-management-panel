package web

import (
	"net/url"
	"strings"
	"testing"
)

// rowMenuOf returns the markup of the menu of one row of a list, or "" when the row has none.
func rowMenuOf(html, key string) string {
	_, after, found := strings.Cut(html, `id="row-menu-`+key+`" popover`)
	if !found {
		return ""
	}
	menu, _, _ := strings.Cut(after, "</ul>")
	return menu
}

// The entries a row menu can have, as the page writes them for the account in the row.
func modifyEntry(list, username string) string {
	return `<a class="pf-v6-c-menu__item" href="` + list + `/` + username + `/modify">`
}

func signInAsEntry(list, username string) string {
	return `<form method="post" action="` + list + `/` + username + `/sign-in-as">`
}

func suspendEntry(list, username string) string {
	return `<form method="post" action="` + list + `/suspend">
          <input type="hidden" name="ticked" value="` + username + `">`
}

func sendMessageEntry(list, username string) string {
	return `<form method="post" action="` + list + `/message">
          <input type="hidden" name="ticked" value="` + username + `">`
}

func deleteEntry(list, username string) string {
	return `<li class="pf-v6-c-menu__list-item pf-m-danger">
        <form method="post" action="` + list + `/delete">
          <input type="hidden" name="ticked" value="` + username + `">`
}

// Rule: a row's menu has Modify, Sign in as, Suspend or Unsuspend, Send a message and Delete,
// and only the entries its list has: no Modify for admins or at "Show all users", no Sign in
// as for admins.
func TestRowMenus(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	tests := []struct {
		session, list, row string
		wantModify         bool
		wantSignInAs       string // the words of the entry; empty: there is none
	}{
		{"boss", "/admin/admins", "second", false, ""},
		{"boss", "/admin/resellers", "hostco", true, "Sign in as this reseller"},
		{"second", "/admin/resellers", "webhaus", true, "Sign in as this reseller"},
		{"boss", "/admin/users", "alice", false, "Sign in as this user"},
		{"boss", "/admin/users", "carol", false, "Sign in as this user"},
		{"hostco", "/reseller/users", "alice", true, "Sign in as this user"},
		{"boss", "/reseller/users", "carol", true, "Sign in as this user"},
	}
	for _, test := range tests {
		html := panel.visitorAs(test.session).get(test.list).Body.String()
		menu := rowMenuOf(html, test.row)
		wantAll(t, html, `popovertarget="row-menu-`+test.row+`" aria-label="Actions for `+test.row+`">`, `<span class="pf-v6-screen-reader">Actions</span>`)
		wantAll(t, menu, suspendEntry(test.list, test.row), ">Suspend</span>", deleteEntry(test.list, test.row), ">Delete</span>")
		wantAll(t, menu, sendMessageEntry(test.list, test.row), ">Send a message</span>")
		wantNone(t, menu, "Unsuspend")
		if strings.Contains(menu, modifyEntry(test.list, test.row)) != test.wantModify || strings.Contains(menu, ">Modify</span>") != test.wantModify {
			t.Errorf("%s at %s: Modify is there or missing by mistake in the menu of %s", test.session, test.list, test.row)
		}
		hasSignInAs := strings.Contains(menu, signInAsEntry(test.list, test.row))
		if hasSignInAs != (test.wantSignInAs != "") || strings.Contains(menu, "Sign in as") != hasSignInAs {
			t.Errorf("%s at %s: Sign in as is there or missing by mistake in the menu of %s", test.session, test.list, test.row)
		}
		if test.wantSignInAs != "" {
			wantAll(t, menu, ">"+test.wantSignInAs+"</span>")
		}
		// A menu is a list of links and buttons, not an ARIA menu, which would promise arrow keys.
		wantNone(t, html, `role="menu"`, `role="menuitem"`, "aria-haspopup")
	}

	// An admin can do nothing to itself in the list, so its own row has no menu.
	admins := panel.visitorAs("boss").get("/admin/admins").Body.String()
	if rowMenuOf(admins, "boss") != "" || rowMenuOf(admins, "second") == "" {
		t.Error("the row of boss has a menu, or the row of second has none")
	}
	// A list shows the menus of its own rows only.
	if resellers := panel.visitorAs("hostco").get("/reseller/users").Body.String(); rowMenuOf(resellers, "bobby") != "" || rowMenuOf(resellers, "carol") != "" {
		t.Error("the list of hostco has a menu for another's user")
	}
	// The lists of packages have no row menus.
	for _, path := range []string{"/admin/reseller-packages", "/reseller/user-packages"} {
		wantNone(t, panel.visitorAs("boss").get(path).Body.String(), "row-menu-", `<span class="pf-v6-screen-reader">Actions</span>`)
	}
}

// The entries do what the list's buttons do, for the one row.
func TestRowMenuSuspendTurnsAround(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss := panel.visitorAs("boss")
	const list = "/admin/resellers"

	wantRedirect(t, asBoss.post(list+"/suspend", url.Values{"ticked": {"hostco"}}), list+"?notice=accounts-suspended")
	html := asBoss.get(list).Body.String()
	wantAll(t, rowMenuOf(html, "hostco"), suspendEntry(list, "hostco"), ">Unsuspend</span>")
	wantNone(t, rowMenuOf(html, "hostco"), ">Suspend</span>")
	wantAll(t, rowMenuOf(html, "webhaus"), ">Suspend</span>")

	wantRedirect(t, asBoss.post(list+"/suspend", url.Values{"ticked": {"hostco"}}), list+"?notice=accounts-suspended")
	wantAll(t, rowMenuOf(asBoss.get(list).Body.String(), "hostco"), ">Suspend</span>")
}

// A session somebody works in does not lead on to a third account, so its menus do not offer it.
func TestRowMenuOfASessionSomebodyWorksIn(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/resellers/hostco/sign-in-as", nil), "/")

	menu := rowMenuOf(boss.get("/reseller/users").Body.String(), "alice")
	wantAll(t, menu, modifyEntry("/reseller/users", "alice"), suspendEntry("/reseller/users", "alice"), deleteEntry("/reseller/users", "alice"))
	wantNone(t, menu, "Sign in as", "sign-in-as")
}

func TestRowMenuPart(t *testing.T) {
	html := renderPart(t, "row-menu", RowMenu{ID: "row-menu-hostco", Label: "Actions for hostco", Items: []MenuItem{
		{Label: "Modify", Path: "/admin/resellers/hostco/modify"},
		{Label: "Sign in as this reseller", PostsTo: "/admin/resellers/hostco/sign-in-as"},
		{Label: "Suspend", PostsTo: "/admin/resellers/suspend", Field: "ticked", Value: "hostco"},
		{Label: "Delete", PostsTo: "/admin/resellers/delete", Field: "ticked", Value: "hostco", IsDanger: true},
	}})
	wantInOrder(t, html,
		`<button class="pf-v6-c-menu-toggle pf-m-plain" type="button" popovertarget="row-menu-hostco" aria-label="Actions for hostco">`,
		`<div class="pf-v6-c-menu panel-menu" id="row-menu-hostco" popover aria-label="Actions for hostco">`,
		`<a class="pf-v6-c-menu__item" href="/admin/resellers/hostco/modify">`,
		`<form method="post" action="/admin/resellers/hostco/sign-in-as">`,
		`<button class="pf-v6-c-menu__item" type="submit">`,
		`<form method="post" action="/admin/resellers/suspend">`,
		`<input type="hidden" name="ticked" value="hostco">`,
		`<li class="pf-v6-c-divider" role="separator"></li>`,
		`<li class="pf-v6-c-menu__list-item pf-m-danger">`,
		`<form method="post" action="/admin/resellers/delete">`,
		`<input type="hidden" name="ticked" value="hostco">`,
	)
	// Only the entries that post a field have a hidden field, and only Delete stands under a line.
	if hidden := strings.Count(html, `type="hidden"`); hidden != 2 {
		t.Errorf("%d hidden fields, want 2", hidden)
	}
	if lines := strings.Count(html, `role="separator"`); lines != 1 {
		t.Errorf("%d lines in the menu, want 1", lines)
	}
}

func TestTableShowsMenusOnlyWhereARowHasOne(t *testing.T) {
	menu := RowMenu{ID: "row-menu-anna", Label: "Actions for anna", Items: []MenuItem{{Label: "Modify", Path: "/modify"}}}
	columns := []Column{{Title: "User"}}
	with := renderPart(t, "table", Table{Label: "Users", Columns: columns, Rows: []Row{
		{Key: "anna", Cells: []Cell{{Text: "anna"}}, Menu: menu},
		{Key: "bert", Cells: []Cell{{Text: "bert"}}},
	}})
	if toggles, cells := strings.Count(with, "popovertarget="), strings.Count(with, "pf-v6-c-table__action"); toggles != 1 || cells != 2 {
		t.Errorf("%d menu buttons in %d cells for them, want 1 in 2", toggles, cells)
	}
	wantAll(t, with, `<span class="pf-v6-screen-reader">Actions</span>`)

	without := renderPart(t, "table", Table{Label: "Users", Columns: columns, Rows: []Row{{Key: "anna", Cells: []Cell{{Text: "anna"}}}}})
	wantNone(t, without, "pf-v6-c-table__action", "popovertarget", "Actions")
}

func TestListViewPartsEscapeWhatWasTyped(t *testing.T) {
	menu := renderPart(t, "row-menu", RowMenu{ID: markup, Label: markup, Items: []MenuItem{
		{Label: markup, Path: "/" + markup},
		{Label: markup, PostsTo: "/" + markup, Field: markup, Value: markup},
		{Label: markup, PostsTo: "/" + markup, Field: markup, Value: markup, IsDanger: true},
	}})
	toolbar := renderPart(t, "toolbar", Toolbar{
		Search: Search{Path: "/" + markup, Name: markup, MaxLength: 64, Label: markup, Value: markup, Kept: []HiddenField{{Name: markup, Value: markup}}},
		Paging: Paging{Count: markup, Previous: "/" + markup, Next: "/" + markup, PerPage: []Choice{{Label: markup, Path: "/" + markup}}},
	})
	for _, html := range []string{menu, toolbar} {
		wantAll(t, html, markupEscaped)
		wantNone(t, html, markup, "<script>alert")
	}
}

func TestSortableColumnTitle(t *testing.T) {
	unsorted := renderPart(t, "column-title", Column{Title: "Package", SortPath: "/list?sort=package"})
	wantAll(t, unsorted, `<th class="pf-v6-c-table__th pf-v6-c-table__sort" role="columnheader" scope="col">`,
		`<a class="pf-v6-c-table__button" href="/list?sort=package">`, `<span class="pf-v6-c-table__text">Package</span>`, "fa-arrows-alt-v")
	wantNone(t, unsorted, "aria-sort", "pf-m-selected")

	ascending := renderPart(t, "column-title", Column{Title: "Package", SortPath: "/list?desc=1&sort=package", Sorted: Ascending})
	wantAll(t, ascending, `pf-v6-c-table__sort pf-m-selected" role="columnheader" scope="col" aria-sort="ascending">`, "fa-long-arrow-alt-up")
	descending := renderPart(t, "column-title", Column{Title: "Package", SortPath: "/list?sort=package", Sorted: Descending})
	wantAll(t, descending, `aria-sort="descending">`, "fa-long-arrow-alt-down")

	plain := renderPart(t, "column-title", Column{Title: "Package"})
	wantAll(t, plain, `scope="col">Package</th>`)
	wantNone(t, plain, "<a ", "pf-v6-c-table__sort")
}
