package web

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// writePerlModule puts a module file into the one library folder the test panel's Perl has.
func (panel *testPanel) writePerlModule(file, content string) {
	panel.t.Helper()
	path := filepath.Join(panel.perlFolder, file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panel.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		panel.t.Fatal(err)
	}
}

// Installed Perl modules as drawn on 140: every module file of Perl's library folders with its
// version, or a dash where the file does not say one, under the search and paging every list
// has. It is a page of User level that needs no domain.
func TestPerlModulesPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.writePerlModule("CGI.pm", "package CGI;\nour $VERSION = '4.67';\n")
	panel.writePerlModule("DBD/mysql.pm", "our $VERSION = '5.011';\n")
	panel.writePerlModule("DBI.pm", "$DBI::VERSION = \"1.647\";\n")
	panel.writePerlModule("Digest/MD5.pm", "our $VERSION = 2.59;\n")
	panel.writePerlModule("LWP.pm", "our $VERSION = $LWP::Protocol::VERSION;\n")
	panel.writePerlModule("Odd<b>name.pm", "our $VERSION = '<i>1</i>';\n")
	for number := range 20 {
		panel.writePerlModule(fmt.Sprintf("Test/Part%02d.pm", number), "our $VERSION = '0.1';\n")
	}
	alice := panel.visitorAs("alice")

	page := alice.get("/user/perl-modules").Body.String()
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Installed Perl modules</h1>`,
		`<form class="pf-v6-c-text-input-group" method="get" action="/user/perl-modules" role="search">`,
		`type="search" name="q" value="" maxlength="64" placeholder="Find a module" aria-label="Find a module">`,
		`<span class="pf-v6-c-menu-toggle__text">1 - 20 of 26</span>`,
		`<a class="pf-v6-c-table__button" href="/user/perl-modules?sort=module">`, "Module",
		`<a class="pf-v6-c-table__button" href="/user/perl-modules?sort=version">`, "Version",
		cellOf("Module", "CGI"), cellOf("Version", "4.67"),
		cellOf("Module", "DBD::mysql"), cellOf("Version", "5.011"),
		cellOf("Module", "DBI"), cellOf("Version", "1.647"),
		cellOf("Module", "Digest::MD5"), cellOf("Version", "2.59"),
		cellOf("Module", "LWP"), cellOf("Version", "-"),
		cellOf("Module", "Odd&lt;b&gt;name"), cellOf("Version", "-"),
		cellOf("Module", "Test::Part00"), cellOf("Version", "0.1"),
	)
	wantNone(t, page, "<b>name", "<i>1</i>", "Test::Part14", `name="ticked"`)

	wantAll(t, alice.get("/user/perl-modules?page=2").Body.String(), "21 - 26 of 26", cellOf("Module", "Test::Part19"))
	found := alice.get("/user/perl-modules?q=dbd").Body.String()
	wantAll(t, found, "1 - 1 of 1", cellOf("Module", "DBD::mysql"), `name="q" value="dbd"`)
	wantNone(t, found, cellOf("Module", "DBI"))
	wantInOrder(t, alice.get("/user/perl-modules?sort=version&desc=1&per=10").Body.String(),
		"1 - 10 of 26", cellOf("Version", "5.011"), cellOf("Version", "4.67"), cellOf("Version", "2.59"), cellOf("Version", "1.647"))
	wantAll(t, alice.get("/user/perl-modules?q=nothing").Body.String(), "0 of 0", nothingFound)

	// A reseller and an admin have User level too; nobody gets the page without a session.
	wantStatus(t, panel.visitorAs("hostco").get("/user/perl-modules"), 200)
	wantRedirect(t, panel.newVisitor().get("/user/perl-modules"), "/sign-in")
}
