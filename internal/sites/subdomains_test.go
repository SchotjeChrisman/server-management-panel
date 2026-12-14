package sites

import (
	"fmt"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/siterules"
)

// Rule: creating a subdomain makes its folder as the account, sends the zones with its record
// and reloads the name server, then writes the site again with the subdomain in it and reloads
// the web server. The watcher is told of the five steps. The zones' notice is the change's.
func TestCreateSubdomain(t *testing.T) {
	fixture := rowsFixture(t)
	watcher := &follower{}

	fixture.zones.notice = "The zone kept a record."
	notice, err := fixture.service.CreateSubdomain(ctx, fixture.account("alice"), domainOne, "shop", watcher)
	if err != nil || notice != "The zone kept a record." {
		t.Fatalf("creating a subdomain answered %q, %v, want the zones' notice", notice, err)
	}
	fixture.wantAsked("subdomain-folder shop of one.example.org of alice", "zones one.example.org", "reload-names", siteOfOne+" subdomains=shop", "reload-web")
	fixture.wantHangingOn("one.example.org", "subdomains=shop")
	watcher.want(t,
		"begin one.example.org: Create folder /home/alice/domains/one.example.org/public_html/shop, "+
			"Write DNS zones of one.example.org, Reload name server, Write web server configuration of one.example.org, Reload web server",
		"step 0 ended, failed false: ", "step 1 ended, failed false: ", "step 2 ended, failed false: ",
		"step 3 ended, failed false: ", "step 4 ended, failed false: ",
		"end one.example.org, failed false",
	)
	if told := fixture.zones.events(); !strings.HasSuffix(told, ", subdomain shop added to one.example.org") {
		t.Errorf("the zones were told %q", told)
	}

	counts, err := fixture.service.SubdomainCounts(ctx, "alice")
	if err != nil || len(counts) != 1 || counts["one.example.org"] != 1 {
		t.Errorf("alice's subdomains are counted as %v (%v), want 1 on one.example.org", counts, err)
	}
}

// Rule: a subdomain is refused when its label breaks the rule or its site name is already
// answered by any site or by the panel. Nothing is written and the root service is not asked.
func TestCreateSubdomainRefused(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	fixture.add("alice", "shop.one.example.org")
	// Added before the server's own names were closed to accounts that are not admins.
	fixture.exec(`INSERT INTO domains (name, username, suspended, not_finished, memory_mb, upload_mb, run_seconds, opcache, show_errors)
		VALUES ('example.net', 'alice', 0, 0, 256, 64, 60, 1, 0)`)
	if err := errorOf(fixture.service.CreateSubdomain(ctx, alice, "one.example.org", "blog", nil)); err != nil {
		t.Fatal(err)
	}
	if err := fixture.addPointer("alice", "two.example.org", "docs.one.example.org", true); err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()

	tests := []struct {
		domain, label, says string
	}{
		{"one.example.org", "", "Give 1 to 63 lower-case letters, digits and hyphens, without a hyphen at either end."},
		{"one.example.org", "Shop", "Give 1 to 63 lower-case letters, digits and hyphens, without a hyphen at either end."},
		{"one.example.org", "a.b", "Give 1 to 63 lower-case letters, digits and hyphens, without a hyphen at either end."},
		{"one.example.org", "-shop", "Give 1 to 63 lower-case letters, digits and hyphens, without a hyphen at either end."},
		{"one.example.org", "www", "www is not a subdomain: the domain answers on it already."},
		{"one.example.org", "blog", "A site answers on blog.one.example.org already."},
		// A pointer of alice's other domain answers there.
		{"one.example.org", "docs", "A site answers on docs.one.example.org already."},
		// alice's own domain shop.one.example.org answers there.
		{"one.example.org", "shop", "A site answers on shop.one.example.org already."},
		// The panel answers on panel.example.net.
		{"example.net", "panel", "A site answers on panel.example.net already."},
	}
	for _, test := range tests {
		err := errorOf(fixture.service.CreateSubdomain(ctx, alice, test.domain, test.label, nil))
		wantRefusedAt(t, err, FieldSubdomain, test.says)
	}
	fixture.wantAsked()
	fixture.wantHangingOn("one.example.org", "subdomains=blog")
}

// Rule: the name of a subdomain is answered by its site, so no domain of that name can be
// added and the panel takes no hostname of that name.
func TestASubdomainHoldsItsName(t *testing.T) {
	fixture := rowsFixture(t)
	if err := createShop.change(fixture, nil); err != nil {
		t.Fatal(err)
	}
	err := fixture.service.Add(ctx, fixture.account("alice"), "shop.one.example.org", nil)
	wantRefused(t, err, "This domain is on the server already.")
	for name, want := range map[string]bool{"shop.one.example.org": true, "www.shop.one.example.org": false, "blog.one.example.org": false} {
		if answers, err := fixture.service.Answers(ctx, name); err != nil || answers != want {
			t.Errorf("a site answers on %s: %t (%v), want %t", name, answers, err, want)
		}
	}
}

// Rule: subdomains are counted against the Subdomains limit over all domains of the account,
// and for a user also against the limit of its reseller, with the reseller's own and those of
// its other users. A domain has at most 100.
func TestSubdomainLimits(t *testing.T) {
	const (
		ofAccount  = "This account has as many subdomains as its limit allows."
		ofReseller = "The reseller of this account has as many subdomains as its limit allows."
	)
	fixture := rowsFixture(t)
	create := func(username, domain, label string) error {
		return errorOf(fixture.service.CreateSubdomain(ctx, fixture.account(username), domain, label, nil))
	}
	// alice may have 2 over both her domains, hostco 3 with those of alice and alan.
	for _, made := range [][3]string{{"alice", "one.example.org", "a"}, {"alice", "two.example.org", "b"}} {
		if err := create(made[0], made[1], made[2]); err != nil {
			t.Fatal(err)
		}
	}
	wantRefusedAt(t, create("alice", "one.example.org", "c"), FieldSubdomain, ofAccount)
	if err := create("alan", "alan.example.org", "c"); err != nil {
		t.Fatal(err)
	}
	wantRefusedAt(t, create("alan", "alan.example.org", "d"), FieldSubdomain, ofReseller)
	wantRefusedAt(t, create("hostco", "hostco.example.org", "d"), FieldSubdomain, ofAccount)

	// Lowering a limit removes nothing and only refuses the next one; no number refuses nothing.
	fixture.setLimits("alice", accounts.Limits{Domains: accounts.Limit{Unlimited: true}, Subdomains: accounts.Limit{Value: 1}})
	fixture.wantHangingOn("one.example.org", "subdomains=a")
	fixture.wantHangingOn("two.example.org", "subdomains=b")
	fixture.setLimits("hostco", accounts.UnlimitedLimits())
	if err := create("alan", "alan.example.org", "d"); err != nil {
		t.Errorf("a subdomain under limits without a number: %v", err)
	}

	for number := range siterules.MaxSubdomains - 2 {
		fixture.exec("INSERT INTO subdomains (domain, label) VALUES ('alan.example.org', ?)", fmt.Sprintf("s%d", number))
	}
	wantRefusedAt(t, create("alan", "alan.example.org", "onemore"), FieldSubdomain, "A domain has at most 100 subdomains.")
}

// Rule: a file where the subdomain's folder should be refuses it: the root service says so, the
// row is undone, and the site is not written.
func TestCreateSubdomainWhoseFolderCannotBeMade(t *testing.T) {
	fixture := rowsFixture(t)
	fixture.rootService.failures[makeSubdomain] = refusal

	wantFailed(t, createShop.change(fixture, nil), "The server refused: the root service says no. Nothing was changed.")
	fixture.wantAsked("subdomain-folder shop of one.example.org of alice")
	fixture.wantHangingOn("one.example.org", "")
}

// Rule: "Delete selected" removes the ticked subdomains from the site. With "Remove directory
// contents" the folders go too, once the web server no longer serves them; without it they stay.
func TestDeleteSubdomains(t *testing.T) {
	fixture := rowsFixture(t)
	alan := fixture.account("alan")
	for _, label := range []string{"blog", "docs", "shop"} {
		if err := errorOf(fixture.service.CreateSubdomain(ctx, alan, "alan.example.org", label, nil)); err != nil {
			t.Fatal(err)
		}
	}
	fixture.forgetAsked()
	const siteOfAlan = "site alan.example.org of alan on " + sharedAddress + " cgi"

	if err := errorOf(fixture.service.DeleteSubdomains(ctx, alan, "alan.example.org", []string{"docs"}, false, nil)); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("zones alan.example.org", "reload-names", siteOfAlan+" subdomains=blog+shop", "reload-web")

	fixture.forgetAsked()
	watcher := &follower{}
	if err := errorOf(fixture.service.DeleteSubdomains(ctx, alan, "alan.example.org", []string{"shop", "blog"}, true, watcher)); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("zones alan.example.org", "reload-names", siteOfAlan, "reload-web",
		"remove-subdomain-folder blog of alan.example.org of alan", "remove-subdomain-folder shop of alan.example.org of alan")
	fixture.wantHangingOn("alan.example.org", "")
	if begun := watcher.told[0]; !strings.HasSuffix(begun, "Reload web server, Remove folder /home/alan/domains/alan.example.org/public_html/blog, "+
		"Remove folder /home/alan/domains/alan.example.org/public_html/shop") {
		t.Errorf("the watcher was told of the steps %q, want the two folders after the reload", begun)
	}
	// The zones are told of the subdomains that were rows, each once, in the order of their names.
	if told := fixture.zones.events(); !strings.HasSuffix(told, "subdomains docs removed from alan.example.org, subdomains blog+shop removed from alan.example.org") {
		t.Errorf("the zones were told %q", told)
	}
}

// Rule: once the web server has loaded the site without the subdomains they are deleted, also
// when a folder cannot be removed or the job is stopped before it: the page says so.
func TestDeleteSubdomainsWhoseFolderStays(t *testing.T) {
	const folderStays = " The subdomains are deleted, but not every folder is removed."
	tests := map[string]struct {
		prepare func(fixture *fixture, watcher *follower)
		says    string
	}{
		"refused": {func(fixture *fixture, watcher *follower) { fixture.rootService.failures[removeSubdomain] = refusal },
			"The server refused: the root service says no." + folderStays},
		"stopped": {func(fixture *fixture, watcher *follower) { watcher.stopBefore = "one.example.org 4" }, stoppedSays + folderStays},
	}
	for name, test := range tests {
		fixture := rowsFixture(t)
		if err := createShop.change(fixture, nil); err != nil {
			t.Fatal(err)
		}
		watcher := &follower{}
		test.prepare(fixture, watcher)

		err := errorOf(fixture.service.DeleteSubdomains(ctx, fixture.account("alice"), "one.example.org", []string{"shop"}, true, watcher))
		wantFailed(t, err, test.says)
		if hanging := fixture.hangingOn("one.example.org"); hanging != "" {
			t.Errorf("%s: after the web server loaded the site without it, the subdomain is back: %s", name, hanging)
		}
	}
}
