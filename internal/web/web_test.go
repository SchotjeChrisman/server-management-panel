package web

import (
	"bytes"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"serverpanel/internal/sites"
	"strings"
	"testing"
)

// markup is what a person could type to try to get their own HTML into a page.
const (
	markup        = `<script>alert("x")</script>`
	markupEscaped = "&lt;script&gt;"
)

func renderPage(t *testing.T, name string, data any) string {
	t.Helper()
	var html bytes.Buffer
	if err := Render(&html, name, data); err != nil {
		t.Fatalf("Render(%q): %v", name, err)
	}
	return html.String()
}

// sidebarLink is how the sidebar writes a link to a page other than the one shown.
func sidebarLink(path, name string) string {
	return `<a class="pf-v6-c-nav__link" href="` + path + `"><span class="pf-v6-c-nav__link-text">` + name + `</span></a>`
}

// sidebarGroup is the title of a group of links in the sidebar.
func sidebarGroup(title string) string {
	return `<span class="pf-v6-c-nav__link-text">` + title + `</span>`
}

// tileFigure is a figure of a dashboard tile, in the order the tile writes it: the term, the
// value, and the limit it is of when it has one.
func tileFigure(term, value, limit string) []string {
	pieces := []string{`<div class="panel-tile-term">` + term + `</div>`, `<span class="panel-tile-value">` + value + `</span>`}
	if limit != "" {
		pieces = append(pieces, `<span class="panel-description">of `+limit+`</span>`)
	}
	return pieces
}

func renderPart(t *testing.T, name string, data any) string {
	t.Helper()
	var html bytes.Buffer
	if err := shared.ExecuteTemplate(&html, name, data); err != nil {
		t.Fatalf("template %q: %v", name, err)
	}
	return html.String()
}

// frameWithContent is the shared templates with a "content" that only prints Page.Content. It is
// made before any test runs: html/template clones nothing that a test has already rendered.
var frameWithContent = template.Must(template.Must(shared.Clone()).Parse(`{{define "content"}}<p id="content">{{.Content}}</p>{{end}}`))

// renderFrame renders a page inside the frame the way a page file does.
func renderFrame(t *testing.T, page Page) string {
	t.Helper()
	var html bytes.Buffer
	if err := frameWithContent.ExecuteTemplate(&html, "frame", page); err != nil {
		t.Fatalf("frame: %v", err)
	}
	return html.String()
}

func wantAll(t *testing.T, html string, wanted ...string) {
	t.Helper()
	for _, piece := range wanted {
		if !strings.Contains(html, piece) {
			t.Errorf("missing %q in:\n%s", piece, html)
		}
	}
}

// contentOf is a page from its main element on: without the top bar and the sidebar, which list
// the pages of the level on every page.
func contentOf(t *testing.T, html string) string {
	t.Helper()
	_, content, isFound := strings.Cut(html, "<main ")
	if !isFound {
		t.Fatalf("no main element in:\n%s", html)
	}
	return content
}

func wantNone(t *testing.T, html string, unwanted ...string) {
	t.Helper()
	for _, piece := range unwanted {
		if strings.Contains(html, piece) {
			t.Errorf("unexpected %q in:\n%s", piece, html)
		}
	}
}

func TestRenderUnknownPageWritesNothing(t *testing.T) {
	var html bytes.Buffer
	err := Render(&html, "no-such-page", nil)
	if err == nil {
		t.Fatal("no error for a page that does not exist")
	}
	if html.Len() != 0 {
		t.Errorf("wrote %q for a page that does not exist", html.String())
	}
}

func TestRenderFailureWritesNothing(t *testing.T) {
	var html bytes.Buffer
	err := Render(&html, "sign-in", "not a SignIn")
	if err == nil {
		t.Fatal("no error for data the page cannot read")
	}
	if html.Len() != 0 {
		t.Errorf("wrote %q before failing", html.String())
	}
}

func TestSignInPage(t *testing.T) {
	html := renderPage(t, "sign-in", SignIn{})
	wantAll(t, html,
		"<title>Sign in - Server Panel</title>",
		`method="post" action="/sign-in"`,
		`name="username"`,
		`type="password" id="field-password" name="password"`,
		`autocomplete="current-password"`,
		"Sign in</span>",
	)
	wantNone(t, html, "pf-v6-c-alert", "pf-v6-c-masthead")
}

func TestSignInPageAfterFailure(t *testing.T) {
	html := renderPage(t, "sign-in", SignIn{Username: "chris", Error: "Wrong username or password."})
	wantAll(t, html, `name="username" value="chris"`, "pf-v6-c-alert pf-m-danger", "Wrong username or password.")
}

func TestFirstRunPage(t *testing.T) {
	html := renderPage(t, "first-run", FirstRun{SetupCodePath: "/var/lib/server-panel/setup-code", Username: "chris", Email: "chris@example.net", SetupCode: "abc123"})
	wantAll(t, html,
		"<title>Create the first account - Server Panel</title>",
		`method="post" action="/first-run"`,
		`name="username" value="chris"`,
		`name="email" value="chris@example.net"`,
		`type="password" id="field-password" name="password"`,
		`type="password" id="field-password_repeat" name="password_repeat"`,
		`name="setup_code" value="abc123"`,
		"At least 12 characters.",
		"/var/lib/server-panel/setup-code",
		"Create account</span>",
	)
	wantNone(t, html, "pf-m-error", "pf-v6-c-alert")
}

func TestFirstRunPageShowsEachError(t *testing.T) {
	html := renderPage(t, "first-run", FirstRun{
		UsernameError:       "username is wrong",
		EmailError:          "e-mail is wrong",
		PasswordError:       "password is wrong",
		PasswordRepeatError: "repeat is wrong",
		SetupCodeError:      "code is wrong",
		Error:               "nothing was saved",
	})
	wantAll(t, html,
		"username is wrong", "e-mail is wrong", "password is wrong", "repeat is wrong", "code is wrong",
		"pf-v6-c-alert pf-m-danger", "nothing was saved",
	)
	wantNone(t, html, "At least 12 characters.")
}

func TestSignedOutPage(t *testing.T) {
	html := renderPage(t, "signed-out", nil)
	wantAll(t, html, "<title>You are signed out - Server Panel</title>", `href="/sign-in"`, "Sign in again")
}

func TestBarePagesEscapeWhatWasTyped(t *testing.T) {
	signIn := renderPage(t, "sign-in", SignIn{Username: markup, Error: markup})
	firstRun := renderPage(t, "first-run", FirstRun{
		Username: markup, Email: markup, SetupCode: markup,
		UsernameError: markup, EmailError: markup, PasswordError: markup,
		PasswordRepeatError: markup, SetupCodeError: markup, Error: markup,
	})
	for _, html := range []string{signIn, firstRun} {
		wantAll(t, html, markupEscaped)
		wantNone(t, html, markup)
	}
}

func TestFrameTopBar(t *testing.T) {
	html := renderFrame(t, Page{
		Title:    "Admin level",
		Username: "chris",
		Initials: "CH",
		Levels:   []Link{AdminLevel, ResellerLevel, UserLevel},
		Level:    ResellerLevel,
		Content:  "the content",
	})
	wantAll(t, html,
		"<title>Admin level - Server Panel</title>",
		`<span class="panel-brand-name">Server Panel</span></a>`,
		// The level switch names the account and the level, and its menu holds the levels.
		`<button class="pf-v6-c-menu-toggle pf-m-full-width panel-level-switch" type="button" popovertarget="level-menu">`,
		`<span class="panel-initials" aria-hidden="true">CH</span>`,
		`<span class="panel-level-switch-name">chris</span>`,
		`<span class="panel-level-switch-level">Reseller level</span>`,
		`<a class="pf-v6-c-menu__item" href="/admin">`,
		`<a class="pf-v6-c-menu__item pf-m-selected" href="/reseller" aria-current="page">`,
		`<a class="pf-v6-c-menu__item" href="/user">`,
		`<span class="pf-v6-c-menu-toggle__text">chris</span>`,
		`<form id="sign-out" method="post" action="/sign-out"></form>`,
		`type="submit" form="sign-out"`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Admin level</h1>`,
		`<p id="content">the content</p>`,
		`<header class="pf-v6-c-masthead">`,
		// Below PatternFly's xl width the sidebar is out of sight, behind a button.
		`aria-controls="sidebar" data-sidebar-toggle>`, `<div class="pf-v6-c-page__sidebar panel-sidebar" id="sidebar">`,
	)
	if marked := strings.Count(html, "pf-m-selected"); marked != 1 {
		t.Errorf("%d levels marked as the page's, want 1", marked)
	}
}

func TestFrameShowsOnlyTheLevelsGiven(t *testing.T) {
	html := renderFrame(t, Page{Username: "alice", Levels: []Link{UserLevel}, Level: UserLevel})
	wantAll(t, html, `<span class="panel-level-switch-level">User level</span>`)
	// One level has nothing to switch to.
	wantNone(t, html, `href="/admin"`, `href="/reseller"`, `popovertarget="level-menu"`)
}

// The sidebar: the dashboard, then each group with its icon, the page shown marked and its group
// the one drawn open.
func TestFrameSidebar(t *testing.T) {
	groups := []LinkGroup{
		{Title: "Accounts", Icon: "users", Links: []Link{{Name: "List / modify resellers", Path: "/admin/resellers"}, {Name: markup, Path: "/admin/" + markup}}},
		{Title: "Server", Icon: "server", Links: []Link{{Name: "IP manager", Path: "/admin/ips"}}},
	}
	html := renderFrame(t, Page{Level: AdminLevel, Sidebar: sidebarOf(AdminLevel, groups, "/admin/resellers/hostco")})
	wantInOrder(t, html,
		`<nav class="pf-v6-c-nav" aria-label="Pages of Admin level">`,
		`<a class="pf-v6-c-nav__link" href="/admin">`, `<span class="pf-v6-c-nav__link-text">Dashboard</span>`,
		`<details class="panel-nav-group" open>`, `<i class="fas fa-users" aria-hidden="true"></i>`, `<span class="pf-v6-c-nav__link-text">Accounts</span>`,
		`<a class="pf-v6-c-nav__link pf-m-current" href="/admin/resellers" aria-current="page">`, markupEscaped,
		`<details class="panel-nav-group">`, `<i class="fas fa-server" aria-hidden="true"></i>`, `<a class="pf-v6-c-nav__link" href="/admin/ips">`,
	)
	wantNone(t, html, markup)
}

func TestSidebarMarksThePageItBelongsTo(t *testing.T) {
	groups := []LinkGroup{{Links: []Link{
		{Path: "/user/domains"}, {Path: "/user/domains/a.example/subdomains"}, {Path: "/user/files?path=domains"},
	}}}
	for path, want := range map[string]string{
		"/user":                                   "/user",
		"/user/domains":                           "/user/domains",
		"/user/domains/create":                    "/user/domains",
		"/user/domains/a.example/subdomains":      "/user/domains/a.example/subdomains",
		"/user/domains/a.example/subdomains/blog": "/user/domains/a.example/subdomains",
		"/user/files":                             "/user/files",
		"/user/domainsx":                          "",
		"/user/password":                          "",
	} {
		if got := currentPath(UserLevel, groups, path); got != want {
			t.Errorf("the page at %s belongs to %q, want %q", path, got, want)
		}
	}
}

func TestFrameOptionalParts(t *testing.T) {
	bare := renderFrame(t, Page{Title: "Admin level"})
	wantNone(t, bare, "pf-v6-c-breadcrumb", "pf-v6-c-action-list", "panel-description", "pf-v6-c-alert")

	full := renderFrame(t, Page{
		Title:       "hostco",
		Description: "A reseller.",
		Breadcrumb:  []Link{AdminLevel, {Name: "List / modify resellers", Path: "/admin/resellers"}},
		Actions:     []Link{{Name: "Modify", Path: "/admin/resellers/hostco/modify"}, {Name: "Other", Path: "/other"}},
		Message:     Alert{Kind: Success, Title: "Reseller hostco created", Text: "Its home folder exists."},
	})
	wantAll(t, full,
		`<a href="/admin" class="pf-v6-c-breadcrumb__link">Admin level</a>`,
		`<a href="/admin/resellers" class="pf-v6-c-breadcrumb__link">List / modify resellers</a>`,
		`<a class="pf-v6-c-breadcrumb__link pf-m-current" aria-current="page">hostco</a>`,
		`<a class="pf-v6-c-button pf-m-primary" href="/admin/resellers/hostco/modify">`,
		`<a class="pf-v6-c-button pf-m-secondary" href="/other">`,
		`<p class="pf-v6-c-content--p panel-description">A reseller.</p>`,
		"pf-v6-c-alert-group pf-m-toast",
		"pf-v6-c-alert pf-m-success",
		"Reseller hostco created",
		"Its home folder exists.",
		`<form class="pf-v6-c-alert__action" method="dialog">`,
	)
}

func TestFrameEscapesWhatWasTyped(t *testing.T) {
	typed := Link{Name: markup, Path: "/" + markup}
	html := renderFrame(t, Page{
		Title: markup, Description: markup, Username: markup,
		Levels: []Link{typed}, Level: typed,
		Breadcrumb: []Link{typed}, Actions: []Link{typed},
		Message: Alert{Kind: Failure, Title: markup, Text: markup},
		Content: markup,
	})
	wantAll(t, html, markupEscaped)
	wantNone(t, html, markup, "<script>alert")
}

func TestFormError(t *testing.T) {
	alert := Form{Error: "It failed."}.ErrorAlert()
	if alert != (Alert{Kind: Failure, Title: "It failed."}) {
		t.Errorf("ErrorAlert() = %+v", alert)
	}
	wantNone(t, renderPart(t, "form", Form{Action: "/admin/admins/new", Submit: "Create"}), "pf-v6-c-alert")
	wantAll(t, renderPart(t, "form", Form{Error: "It failed."}), "pf-v6-c-form__alert", "pf-v6-c-alert pf-m-danger pf-m-inline", "It failed.")
}

func TestFormActions(t *testing.T) {
	withoutCancel := renderPart(t, "form", Form{Action: "/admin/admins/new", Submit: "Create"})
	wantAll(t, withoutCancel, `method="post" action="/admin/admins/new"`, "panel-columns-0", `<button class="pf-v6-c-button pf-m-primary" type="submit">`, "Create</span>")
	wantNone(t, withoutCancel, "Cancel")

	withCancel := renderPart(t, "form", Form{Columns: 2, Submit: "Save", CancelPath: "/admin/admins"})
	wantAll(t, withCancel, "panel-columns-2", `<a class="pf-v6-c-button pf-m-link" href="/admin/admins">`, "Cancel")
}

func TestTextField(t *testing.T) {
	plain := renderPart(t, "field", Field{Kind: Text, Name: "email", Label: "E-mail", Value: "sam@example.net"})
	wantAll(t, plain, `<label class="pf-v6-c-form__label" for="field-email">`, "E-mail", `<input type="text" id="field-email" name="email" value="sam@example.net">`)
	wantNone(t, plain, "required", "pf-m-error", "aria-invalid", "aria-describedby", "panel-field-wide", "autocomplete", "pf-v6-c-form__helper-text")

	full := renderPart(t, "field", Field{Kind: Text, Name: "email", Label: "E-mail", Help: "Where notices go.", Required: true, Wide: true, Autocomplete: "email"})
	wantAll(t, full,
		"panel-field-wide", "pf-v6-c-form__label-required", "pf-m-required",
		`autocomplete="email" required aria-describedby="field-email-help">`,
		`<div class="pf-v6-c-helper-text__item" id="field-email-help">`, "Where notices go.",
	)
}

func TestFieldErrorReplacesHelp(t *testing.T) {
	html := renderPart(t, "field", Field{Kind: Text, Name: "username", Label: "Username", Value: "Sam", Help: "Lower case.", Error: "Too short."})
	wantAll(t, html,
		"pf-v6-c-form-control pf-m-error", `aria-invalid="true" aria-describedby="field-username-help"`,
		`<div class="pf-v6-c-helper-text__item pf-m-error" id="field-username-help">`, "Too short.", "pf-m-status",
	)
	wantNone(t, html, "Lower case.")
}

func TestPasswordFieldNeverShowsItsValue(t *testing.T) {
	html := renderPart(t, "field", Field{Kind: Password, Name: "password", Label: "Password", Value: "correct horse battery"})
	wantAll(t, html, `<input type="password" id="field-password" name="password">`)
	wantNone(t, html, "correct horse battery", "value=")
}

func TestSelectField(t *testing.T) {
	html := renderPart(t, "field", Field{
		Kind: Select, Name: "package", Label: "Package", Value: "Reseller_100",
		Options: []Option{{Value: "Reseller_100", Label: "Reseller 100"}, {Value: "Unlimited", Label: "No limits"}},
	})
	wantAll(t, html,
		`<select id="field-package" name="package">`,
		`<option value="Reseller_100" selected>Reseller 100</option>`,
		`<option value="Unlimited">No limits</option>`,
		"pf-v6-c-form-control__toggle-icon",
	)
	wantNone(t, html, "<input", "pf-m-status")

	withError := renderPart(t, "field", Field{Kind: Select, Name: "package", Label: "Package", Required: true, Error: "Choose one."})
	wantAll(t, withError, `name="package" required aria-invalid="true"`, "pf-m-status", "pf-v6-c-form-control__toggle-icon", "Choose one.")
}

func TestCheckboxesField(t *testing.T) {
	html := renderPart(t, "field", Field{
		Kind: Checkboxes, Name: "allowed", Label: "Allowed", Help: "What users may use.", Wide: true,
		Ticks: []Tick{{Name: "ssh", Label: "SSH access", Checked: true}, {Name: "cgi", Label: "CGI access"}},
	})
	wantAll(t, html,
		`class="pf-v6-c-form__group panel-field-wide" role="group" aria-labelledby="field-allowed-label"`,
		`<input class="pf-v6-c-check__input" type="checkbox" id="field-ssh" name="ssh" checked>`,
		`<label class="pf-v6-c-check__label" for="field-ssh">SSH access</label>`,
		`<input class="pf-v6-c-check__input" type="checkbox" id="field-cgi" name="cgi">`,
		"What users may use.",
	)
	notWide := renderPart(t, "field", Field{Kind: Checkboxes, Name: "allowed", Label: "Allowed", Error: "Tick one."})
	wantAll(t, notWide, "Tick one.", "pf-m-error")
	wantNone(t, notWide, "panel-field-wide")
}

func TestFormEscapesWhatWasTyped(t *testing.T) {
	everyKind := []Field{
		{Kind: Text, Name: markup, Label: markup, Value: markup, Help: markup, Autocomplete: markup},
		{Kind: Text, Name: "b", Error: markup},
		{Kind: Select, Name: "c", Value: markup, Options: []Option{{Value: markup, Label: markup}}},
		{Kind: Checkboxes, Name: "d", Label: markup, Ticks: []Tick{{Name: markup, Label: markup}}},
	}
	html := renderPart(t, "form", Form{Action: "/" + markup, Fields: everyKind, Error: markup, Submit: markup, CancelPath: "/" + markup})
	wantAll(t, html, markupEscaped)
	wantNone(t, html, markup, "<script>alert")
}

func TestToolbarButtonKinds(t *testing.T) {
	html := renderPart(t, "toolbar", Toolbar{Form: "resellers", Buttons: []ToolbarButton{
		{Label: "Create reseller", Path: "/admin/resellers/new"},
		{Label: "Suspend / unsuspend", PostsTo: "/admin/resellers/suspend"},
		{Label: "Delete", Opens: "delete-resellers"},
	}, Links: []Link{{Name: "Edit passwords", Path: "/admin/passwords"}}})
	wantAll(t, html,
		`<a class="pf-v6-c-button pf-m-primary" href="/admin/resellers/new">`,
		`<a class="pf-v6-c-button pf-m-link" href="/admin/passwords">`, "Edit passwords",
		`<button class="pf-v6-c-button pf-m-secondary" type="submit" form="resellers" formaction="/admin/resellers/suspend">`,
		`<button class="pf-v6-c-button pf-m-danger pf-m-secondary" type="button" command="show-modal" commandfor="delete-resellers">`,
		"Create reseller", "Suspend / unsuspend", "Delete",
	)
}

// The choice of a toolbar belongs to the form of the ticked rows, so every button posts it along.
func TestToolbarSelect(t *testing.T) {
	html := renderPart(t, "toolbar", Toolbar{
		Form:    "addresses",
		Select:  Field{Kind: Select, Name: "reseller", Label: "Reseller", Value: "webhaus", Options: []Option{{Value: "hostco", Label: "hostco"}, {Value: "webhaus", Label: "webhaus"}}},
		Buttons: []ToolbarButton{{Label: "Assign to", PostsTo: "/admin/ips/assign"}},
	})
	wantAll(t, html, `<select name="reseller" form="addresses" aria-label="Reseller">`,
		`<option value="hostco">hostco</option>`, `<option value="webhaus" selected>webhaus</option>`)
	wantNone(t, renderPart(t, "toolbar", Toolbar{Form: "addresses"}), "<select")
}

func TestTableWithTickColumn(t *testing.T) {
	html := renderPart(t, "table", Table{
		Label: "Resellers", Form: "resellers", Columns: []Column{{Title: "Reseller"}, {Title: "Package"}, {Title: "Status"}},
		Rows: []Row{
			{Key: "hostco", Cells: []Cell{{Text: "hostco", Path: "/admin/resellers/hostco"}, {Text: "Reseller_500"}, {Status: Active}}},
			{Key: "studio9", Ticked: true, Cells: []Cell{{Text: "studio9"}, {Text: "Unlimited"}, {Status: Suspended}}},
		},
	})
	wantAll(t, html,
		`<form id="resellers" method="post"></form>`,
		`aria-label="Resellers"`,
		"data-tick-all",
		`form="resellers" name="`+TickedField+`" value="hostco" aria-label="Select hostco">`,
		`form="resellers" name="`+TickedField+`" value="studio9" aria-label="Select studio9" checked>`,
		`scope="col">Package</th>`,
		`data-label="Reseller"><a href="/admin/resellers/hostco">hostco</a></td>`,
		`data-label="Package">Reseller_500</td>`,
		`data-label="Status"><span class="pf-v6-c-label pf-m-filled pf-m-green">`,
	)
}

func TestTableWithoutTickColumn(t *testing.T) {
	html := renderPart(t, "table", Table{Label: "Users", Columns: []Column{{Title: "User"}}, Rows: []Row{{Key: "anna", Cells: []Cell{{Text: "anna"}}}}})
	wantAll(t, html, `data-label="User">anna</td>`)
	wantNone(t, html, "<form", "checkbox", "data-tick-all", nothingFound)
}

// nothingFound is the line under the titles of a table without rows.
const nothingFound = `<div class="pf-v6-c-empty-state__body">Nothing found.</div>`

func TestTableWithoutRowsSaysSo(t *testing.T) {
	html := renderPart(t, "table", Table{Label: "Users", Columns: []Column{{Title: "User"}}})
	wantAll(t, html, `scope="col">User</th>`, nothingFound)
}

func TestStatusLabelColours(t *testing.T) {
	colours := map[Status]string{
		Active: "pf-m-green", Suspended: "pf-m-yellow", NotFinished: "pf-m-red",
		Server: "pf-m-purple", Free: "pf-m-green", Shared: "pf-m-blue", Owned: "pf-m-teal",
	}
	for status, colour := range colours {
		html := renderPart(t, "status-label", status)
		wantAll(t, html, `class="pf-v6-c-label pf-m-filled `+colour+`"`, ">"+string(status)+"</span>")
	}
}

func TestConfirmDialog(t *testing.T) {
	html := renderPart(t, "confirm-dialog", ConfirmDialog{
		ID: "delete-resellers", Title: "Delete the ticked resellers?", Text: "This cannot be undone.",
		Confirm: "Delete resellers", Form: "resellers", PostsTo: "/admin/resellers/delete",
	})
	wantAll(t, html,
		`<dialog class="pf-v6-c-modal-box pf-m-sm" id="delete-resellers"`,
		`<form class="pf-v6-c-modal-box__close" id="delete-resellers-close" method="dialog">`,
		`id="delete-resellers-title">Delete the ticked resellers?</h2>`,
		`id="delete-resellers-text">This cannot be undone.</div>`,
		`<button class="pf-v6-c-button pf-m-danger" type="submit" form="resellers" formaction="/admin/resellers/delete">`,
		"Delete resellers",
		`<button class="pf-v6-c-button pf-m-link" type="submit" form="delete-resellers-close">`,
	)
	wantNone(t, html, "<dialog open", " open")
}

func TestListPartsEscapeWhatWasTyped(t *testing.T) {
	toolbar := renderPart(t, "toolbar", Toolbar{Form: markup, Buttons: []ToolbarButton{
		{Label: markup, Path: "/" + markup}, {Label: markup, PostsTo: "/" + markup}, {Label: markup, Opens: markup},
	}})
	table := renderPart(t, "table", Table{
		Label: markup, Form: markup, Columns: []Column{{Title: markup}, {Title: "Link", SortPath: "/" + markup, Sorted: markup}, {Title: "Status"}},
		Rows: []Row{{Key: markup, Cells: []Cell{{Text: markup}, {Text: markup, Path: "/" + markup}, {Status: Status(markup)}}}},
	})
	dialog := renderPart(t, "confirm-dialog", ConfirmDialog{ID: markup, Title: markup, Text: markup, Confirm: markup, Form: markup, PostsTo: "/" + markup})
	for _, html := range []string{toolbar, table, dialog} {
		wantAll(t, html, markupEscaped)
		wantNone(t, html, markup, "<script>alert")
	}
}

func TestAlertKinds(t *testing.T) {
	for _, kind := range []string{Success, Warning, Failure} {
		html := renderPart(t, "alert", Alert{Kind: kind, Title: "The title"})
		wantAll(t, html, "pf-v6-c-alert pf-m-"+kind+" pf-m-inline", kind+" alert:</span> The title")
		wantNone(t, html, "pf-v6-c-alert__description")
	}
	withText := renderPart(t, "alert", Alert{Kind: Warning, Title: "The title", Text: "More words."})
	wantAll(t, withText, `<div class="pf-v6-c-alert__description"><p>More words.</p></div>`)
}

func TestAlertIconFollowsItsKind(t *testing.T) {
	icons := map[string]string{}
	for _, kind := range []string{Success, Warning, Failure} {
		icons[renderPart(t, "alert-title", Alert{Kind: kind})] = kind
	}
	if len(icons) != 3 {
		t.Errorf("%d different icons for 3 kinds of alert", len(icons))
	}
}

func TestAlertEscapesWhatWasTyped(t *testing.T) {
	for _, part := range []string{"alert", "message"} {
		html := renderPart(t, part, Alert{Kind: Failure, Title: markup, Text: markup})
		wantAll(t, html, markupEscaped)
		wantNone(t, html, markup)
	}
}

func TestDescriptionList(t *testing.T) {
	html := renderPart(t, "description-list", []Detail{
		{Term: "Package", Value: Cell{Text: "Reseller_500"}},
		{Term: "Created by", Value: Cell{Text: "chris", Path: "/admin/admins/chris"}},
		{Term: "Status", Value: Cell{Status: NotFinished}},
		{Term: markup, Value: Cell{Text: markup}},
	})
	wantAll(t, html,
		`<span class="pf-v6-c-description-list__text">Package</span>`,
		`<div class="pf-v6-c-description-list__text">Reseller_500</div>`,
		`<a href="/admin/admins/chris">chris</a>`,
		"pf-m-red", "Not finished",
		markupEscaped,
	)
	wantNone(t, html, markup)
}

func TestCard(t *testing.T) {
	html := renderPart(t, "card-start", markup) + "the body" + renderPart(t, "card-end", nil)
	wantAll(t, html, `<div class="pf-v6-c-card">`, `<h2 class="pf-v6-c-card__title-text">`+markupEscaped, "the body")
	wantNone(t, html, markup)
	if opened, closed := strings.Count(html, "<div"), strings.Count(html, "</div>"); opened != closed {
		t.Errorf("card opens %d div elements and closes %d", opened, closed)
	}
}

// A dashboard: its tiles share one row, its cards their row, and every text is escaped.
func TestDashboard(t *testing.T) {
	html := renderPage(t, "level-home", Page{Content: Dashboard{
		Tiles: []Tile{tileOf("hdd", barFigure("Disk space", "1.3 GB of 5 GB", 13, 50)), tileOf("user", figure(markup, "3"))},
		Rows: [][]DashboardCard{{
			{Title: "Domains", More: Link{Name: "Domain setup", Path: "/user/domains"}, Columns: 6,
				Items: []Item{{Icon: "globe", Link: Link{Name: markup, Path: "/user?domain=a"}, Text: markup, Status: Suspended}}},
			{Title: "Quick actions", Columns: 6, Actions: []Action{{Link: Link{Name: "Databases", Path: "/user/databases"}, Icon: "database"}}},
			{Title: "Resources", Columns: 12, Gauges: []Detail{barFigure("Memory", "3 GB of 8 GB", 3, 8)}},
			{Title: "Activity", Columns: 12, Empty: "Nothing yet."},
		}},
	}})
	wantAll(t, html,
		`<li class="pf-v6-l-grid__item pf-m-6-col pf-m-6-col-on-lg">`,
		`<span class="panel-tile-value">1.3 GB</span> <span class="panel-description">of 5 GB</span>`, `value="26"`,
		`<div class="pf-v6-l-grid__item pf-m-12-col pf-m-6-col-on-lg">`,
		`<div class="pf-v6-c-card__actions"><a href="/user/domains">Domain setup</a></div>`,
		`<a href="/user?domain=a">`+markupEscaped, `<span class="pf-v6-c-label pf-m-filled pf-m-yellow">`,
		`<a class="pf-v6-c-card pf-m-compact pf-m-full-height panel-action" href="/user/databases">`,
		`stroke-dasharray="37 100"`, "Memory 3 GB of 8 GB",
		`<p class="panel-description">Nothing yet.</p>`,
	)
	wantNone(t, contentOf(t, html), markup)
}

func TestStaticFiles(t *testing.T) {
	server := http.NewServeMux()
	server.Handle("GET /static/", StaticFiles())
	found := []string{"/static/panel.css", "/static/panel.js", "/static/patternfly/patternfly.css"}
	for _, path := range found {
		answer := httptest.NewRecorder()
		server.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, path, nil))
		if answer.Code != http.StatusOK || answer.Body.Len() == 0 {
			t.Errorf("GET %s: status %d, %d bytes", path, answer.Code, answer.Body.Len())
		}
	}
	answer := httptest.NewRecorder()
	server.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/static/no-such-file.css", nil))
	if answer.Code != http.StatusNotFound {
		t.Errorf("GET of a file that does not exist: status %d, want 404", answer.Code)
	}
}

// A menu entry that posts is a button in a form. PatternFly lifts the children of an entry above
// the entry's background; a form without a box of its own left its button under it, where no
// mouse click reached it.
func TestStylesheetLeavesEveryFormItsBox(t *testing.T) {
	answer := httptest.NewRecorder()
	StaticFiles().ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/static/panel.css", nil))
	wantNone(t, answer.Body.String(), "display: contents")
}

// PatternFly takes the outline offset of a form control from a text area's padding inside a
// calc(). A bare 0 there throws the whole value out, and the text sits on the border.
func TestStylesheetGivesOutlineOffsetsAUnit(t *testing.T) {
	answer := httptest.NewRecorder()
	StaticFiles().ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/static/panel.css", nil))
	wantAll(t, answer.Body.String(), "--pf-v6-c-form-control--OutlineOffset: 0px;", "--pf-v6-c-text-input-group__text-input--OutlineOffset: 0px;")
	wantNone(t, answer.Body.String(), "OutlineOffset: 0;")
}

func TestStaticFilesDoNotListFolders(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", StaticFiles())
	// A real server and client, because a folder asked for without its "/" is sent on to the path
	// with it and the client follows.
	server := httptest.NewServer(mux)
	defer server.Close()
	for _, path := range []string{"/static/", "/static", "/static/patternfly/", "/static/patternfly", "/static/patternfly/assets/"} {
		answer, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(answer.Body)
		answer.Body.Close()
		if answer.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s: status %d, want 404", path, answer.StatusCode)
		}
		if strings.Contains(string(body), "<a href") {
			t.Errorf("GET %s lists files: %s", path, body)
		}
	}
}

// The sidebar's pages of a domain are for the domain the address names, by its path or its query,
// when it is the account's own; else for the account's first domain.
func TestSidebarDomainIsOneOfTheAccountsOwn(t *testing.T) {
	own := []sites.Domain{{Name: "a.example"}, {Name: "b.example"}}
	for _, test := range []struct {
		asked []string
		want  string
	}{
		{[]string{"b.example", ""}, "b.example"},
		{[]string{"", "b.example"}, "b.example"},
		{[]string{"other.example", "b.example"}, "b.example"},
		{[]string{"other.example", ""}, "a.example"},
		{[]string{"", ""}, "a.example"},
	} {
		if got := domainForGroups(own, test.asked).Name; got != test.want {
			t.Errorf("asked %q: the sidebar works on %q, want %q", test.asked, got, test.want)
		}
	}
	if got := domainForGroups(nil, []string{"a.example"}).Name; got != "" {
		t.Errorf("an account without domains: the sidebar works on %q, want none", got)
	}
}
