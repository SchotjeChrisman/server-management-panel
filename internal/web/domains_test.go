package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/ips"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

// aliceWithDomains gives alice an address of her own and these domains, and returns her browser.
func (panel *testPanel) aliceWithDomains(names ...string) *visitor {
	panel.t.Helper()
	panel.putAddress(fourthIP, ips.Owned, "hostco", "alice")
	for _, name := range names {
		if err := panel.sites.Add(context.Background(), panel.account("alice"), name, nil); err != nil {
			panel.t.Fatal(err)
		}
	}
	return panel.visitorAs("alice")
}

// askedSince returns what the root service was asked after it had been asked before.
func (panel *testPanel) askedSince(before string) string {
	return strings.TrimPrefix(strings.TrimPrefix(panel.rootService.requests(), before), ", ")
}

func domainFields(name string) url.Values {
	return url.Values{"domain": {name}, "php_version": {"8.5"}}
}

func domainLink(name string) string {
	return `<a href="/user?domain=` + name + `">` + name + `</a>`
}

const typedConfirmDialog = `<dialog class="pf-v6-c-modal-box pf-m-sm" id="confirm-typed" open data-modal`

// Domain setup as drawn on 080: the account's own domains, each leading to the User level home
// page for it.
func TestDomainSetupPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
	panel.putAddress("203.0.113.14", ips.Owned, "boss", "carol")
	if err := panel.sites.Add(context.Background(), panel.account("carol"), "carol.example.org", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := panel.database.Exec("UPDATE domains SET suspended = 1 WHERE name = 'shop.example.org'"); err != nil {
		t.Fatal(err)
	}

	page := alice.get("/user/domains").Body.String()
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Domain setup</h1>`,
		"The domains hosted on this account. Open one to work on it.",
		`<a class="pf-v6-c-button pf-m-primary" href="/user/domains/add">`, "Add another domain",
		`<button class="pf-v6-c-button pf-m-secondary" type="submit" form="ticked-rows" formaction="/user/domains/suspend">`, "Suspend / unsuspend",
		`<button class="pf-v6-c-button pf-m-danger pf-m-secondary" type="submit" form="ticked-rows" formaction="/user/domains/delete">`, "Delete",
		"1 - 2 of 2",
		`<span class="pf-v6-c-table__text">Domain</span>`, `<span class="pf-v6-c-table__text">Subdomains</span>`, `<span class="pf-v6-c-table__text">Status</span>`,
		rowOf("alice.example.org"), domainLink("alice.example.org"), statusLabel("pf-m-green", "Active"),
		rowOf("shop.example.org"), domainLink("shop.example.org"), statusLabel("pf-m-yellow", "Suspended"),
	)
	wantNone(t, page, "carol.example.org", "<dialog")

	// The domains are those of the session's account: a reseller sees its own, not its user's.
	ofHostco := panel.visitorAs("hostco").get("/user/domains").Body.String()
	wantNone(t, ofHostco, "alice.example.org", "shop.example.org", "carol.example.org")
	wantAll(t, panel.visitorAs("boss").get("/user/domains").Body.String(), "Add another domain")
	wantRedirect(t, panel.newVisitor().get("/user/domains"), "/sign-in")
}

// Add another domain as drawn on 081: the name, and the one PHP version the server has.
func TestAddDomainPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	page := panel.visitorAs("alice").get("/user/domains/add").Body.String()
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="/user/domains" class="pf-v6-c-breadcrumb__link">Domain setup</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Add another domain</h1>`,
		`<form class="pf-v6-c-form pf-m-limit-width panel-form panel-columns-0" method="post" action="/user/domains/add">`,
		`<span class="pf-v6-c-form__label-text">Domain</span>`,
		`<input type="text" id="field-domain" name="domain" value="" autocomplete="off" required aria-describedby="field-domain-help">`,
		"Lower-case, without https:// or www.",
		`<span class="pf-v6-c-form__label-text">PHP version</span>`,
		`<select id="field-php_version" name="php_version">`, `<option value="8.5" selected>8.5</option>`, `</select>`,
		`<button class="pf-v6-c-button pf-m-primary" type="submit">`, "Create",
		`<a class="pf-v6-c-button pf-m-link" href="/user/domains">`, "Cancel",
	)
	if versions := strings.Count(page, "<option"); versions != 1 {
		t.Errorf("the form offers %d PHP versions, want 8.5 alone", versions)
	}
}

// Rule: "Create" makes the domain a site on the account's address, with its mail, and leads back
// to the list.
func TestAddDomain(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains()

	wantRedirect(t, alice.post("/user/domains/add", domainFields("alice.example.org")), "/user/domains?notice=domain-added")
	wantAsked := "folders of alice.example.org for alice, pool of alice.example.org, reload PHP, site of alice.example.org on " + fourthIP + ", reload the web server, " +
		"write mail of alice.example.org []"
	if asked := panel.rootService.requests(); asked != wantAsked {
		t.Errorf("the root service was asked %q, want %q", asked, wantAsked)
	}
	page := alice.get("/user/domains?notice=domain-added").Body.String()
	wantAll(t, page, "Domain added", domainLink("alice.example.org"), statusLabel("pf-m-green", "Active"))
}

// Rule: for an account with the SSL limit Add another domain has the tick "Request a Let's
// Encrypt certificate", ticked, with the account's address; an account without the limit has
// none, and its tick is not heeded.
func TestAddDomainOffersLetsEncrypt(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains()
	wantNone(t, alice.get("/user/domains/add").Body.String(), `name="certificate"`, "Let&#39;s Encrypt")
	wantRedirect(t, alice.post("/user/domains/add", withCertificate(domainFields("alice.example.org"))), "/user/domains?notice=domain-added")
	if asked := panel.rootService.requests(); strings.Contains(asked, "request certificate") {
		t.Errorf("an account without the SSL limit had Let's Encrypt asked: %s", asked)
	}

	panel.giveAliceSSL()
	wantInOrder(t, alice.get("/user/domains/add").Body.String(), `name="certificate"`, "checked", "Request a Let&#39;s Encrypt certificate",
		"The domain must already point at "+fourthIP+".")
}

func withCertificate(fields url.Values) url.Values {
	fields.Set("certificate", "on")
	return fields
}

// Rule: with the tick, after the domain was added, the job of Let's Encrypt runs as a second
// entry; issued, the list shows the toast of 150 with a link to the site, else the domain stays
// added on the server's certificate and the toast says SSL certificates says why.
func TestAddDomainWithACertificate(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains()
	panel.giveAliceSSL()

	issued := alice.post("/user/domains/add", withCertificate(domainFields("here.example.net")))
	wantStatus(t, issued, http.StatusOK)
	wantAll(t, issued.Body.String(), "here.example.net is online", "The certificate was issued and the site answers on HTTPS.",
		`href="https://here.example.net/"`, "Open the site", domainLink("here.example.net"))
	if asked := panel.rootService.requests(); !strings.Contains(asked, "write mail of here.example.net [], request certificate for here.example.net, site of here.example.net") {
		t.Errorf("the root service was asked %s", asked)
	}
	wantLogged(t, panel, "a domain added with a certificate",
		did("Add domain here.example.net", "alice", "alice"), did("Request certificate for here.example.net", "alice", "alice"))

	notIssued := alice.post("/user/domains/add", withCertificate(domainFields("away.example.net")))
	wantStatus(t, notIssued, http.StatusOK)
	wantAll(t, notIssued.Body.String(), "away.example.net was added. The certificate was not issued; SSL certificates says why.", domainLink("away.example.net"))
	wantAll(t, alice.get("/user/domains/away.example.net/ssl").Body.String(), "away.example.net does not point at "+fourthIP+", so Let&#39;s Encrypt cannot check it.",
		`value="server" checked`)
}

// Rule: a domain is checked before anything is made: its name against the rule and against
// every name the server answers on, the PHP version against the list, the limits, the address.
// The form comes back with the error under the field and the name as it was typed.
func TestAddDomainRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.putAddress("203.0.113.14", ips.Owned, "boss", "carol")
	if err := panel.sites.Add(context.Background(), panel.account("carol"), "carol.example.org", nil); err != nil {
		t.Fatal(err)
	}
	asked := panel.rootService.requests()

	wantEachRefused(t, panel, alice, "/user/domains/add", []wrongField{
		{"no name", domainFields(""), "domain"},
		{"upper case", domainFields("Alice.example.org"), "domain"},
		{"with https://", domainFields("https://shop.example.org"), "domain"},
		{"with www.", domainFields("www.shop.example.org"), "domain"},
		{"one label", domainFields("localhost"), "domain"},
		{"a name it has", domainFields("alice.example.org"), "domain"},
		{"a name another account has", domainFields("carol.example.org"), "domain"},
		{"a name under another account's", domainFields("blog.carol.example.org"), "domain"},
		{"the panel's name", domainFields(panelHostname), "domain"},
		{"a PHP version the server does not have", url.Values{"domain": {"shop.example.org"}, "php_version": {"7.4"}}, "php_version"},
		{"no PHP version", url.Values{"domain": {"shop.example.org"}}, "php_version"},
	})
	if since := panel.askedSince(asked); since != "" {
		t.Errorf("a refused domain reached the root service: %s", since)
	}

	again := alice.post("/user/domains/add", domainFields("Shop.example.org")).Body.String()
	wantAll(t, again, `name="domain" value="Shop.example.org"`, "Give a name such as example.com")
	taken := alice.post("/user/domains/add", domainFields("blog.carol.example.org")).Body.String()
	wantAll(t, taken, "This name belongs with a domain of another account.")
	wantNone(t, taken, ">carol.example.org", "carol.example.org<")

	// bobby has no address to answer on.
	bobby := panel.visitorAs("bobby").post("/user/domains/add", domainFields("bobby.example.org"))
	wantStatus(t, bobby, statusRefusedForm)
	wantAll(t, bobby.Body.String(), fieldErrorMark("domain"), "This account has no IP address yet, so it cannot have a domain.")

	// alice's package allows one more domain than she has, so the limit of 2 is set here.
	limits := limitValues()
	limits.Set("domains", "1")
	wantRedirect(t, panel.visitorAs("hostco").post("/reseller/users/alice/modify", limits), "/reseller/users/alice?notice=account-modified")
	full := alice.post("/user/domains/add", domainFields("shop.example.org"))
	wantStatus(t, full, statusRefusedForm)
	wantAll(t, full.Body.String(), fieldErrorMark("domain"), "This account has as many domains as its limit allows.")
}

// Rule: when the server stops halfway, the domain is listed as not finished and the page says
// why in the panel's own words: the root service's output can name files of other accounts.
func TestAddDomainThatTheServerDoesNotFinish(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// writeSite and reload are what the two operations answer; nil: done.
		writeSite, reload error
		says              string
	}{
		{"no answer", errors.New("the socket closed"), nil, "The server gave no answer."},
		{"a failed test", nil, &rootapi.RefusedError{Reason: "apache2ctl configtest failed"}, "The web server did not accept the change."},
		{"a refused field", &rootapi.RefusedError{Reason: "the domain is not the account's"}, nil, "The server refused: the domain is not the account&#39;s."},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			alice := panel.aliceWithDomains()
			panel.rootService.failWriteSite, panel.rootService.failReload = test.writeSite, test.reload

			answer := alice.post("/user/domains/add", domainFields("alice.example.org"))
			wantStatus(t, answer, http.StatusInternalServerError)
			page := answer.Body.String()
			wantAll(t, page, failureMessageMark, "Domain alice.example.org could not be created", test.says,
				"It is listed as not finished: delete it and add it again.", rowOf("alice.example.org"), statusLabel("pf-m-red", "Not finished"))
			wantNone(t, page, "panel-secret", "AH00526", "configtest", "socket")

			// A domain that is not finished can only be deleted.
			panel.rootService.failWriteSite, panel.rootService.failReload = nil, nil
			suspended := alice.post("/user/domains/suspend", ticked("alice.example.org"))
			wantStatus(t, suspended, statusRefusedForm)
			wantAll(t, suspended.Body.String(), "alice.example.org is not finished: it can only be deleted.")
			wantRedirect(t, alice.post("/user/domains/delete", confirmedDelete("alice.example.org")), "/user/domains?notice=domains-deleted")
			if rows := panel.rowsOf("domains"); rows != "" {
				t.Errorf("the domain is still stored: %s", rows)
			}
		})
	}
}

// Rule: "Suspend / unsuspend" turns each ticked domain around and writes its site again.
func TestSuspendDomains(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
	asked := panel.rootService.requests()

	wantRedirect(t, alice.post("/user/domains/suspend", nil), "/user/domains")
	wantRedirect(t, alice.post("/user/domains/suspend", ticked("shop.example.org")), "/user/domains?notice=domains-suspended")
	if since := panel.askedSince(asked); since != "site of shop.example.org on "+fourthIP+" suspended, reload the web server, write mail of shop.example.org []" {
		t.Errorf("the root service was asked %q, want the suspended site written and loaded, and then its mail", since)
	}
	page := alice.get("/user/domains?notice=domains-suspended").Body.String()
	wantAll(t, page, "Suspension changed", statusLabel("pf-m-green", "Active"), statusLabel("pf-m-yellow", "Suspended"))

	asked = panel.rootService.requests()
	wantRedirect(t, alice.post("/user/domains/suspend", ticked("alice.example.org", "shop.example.org")), "/user/domains?notice=domains-suspended")
	want := "site of alice.example.org on " + fourthIP + " suspended, reload the web server, write mail of alice.example.org [], " +
		"site of shop.example.org on " + fourthIP + ", reload the web server, write mail of shop.example.org []"
	if since := panel.askedSince(asked); since != want {
		t.Errorf("the root service was asked %q, want %q", since, want)
	}

	// The server does not take the change: the row is undone and the page says so.
	panel.rootService.failReload = &rootapi.RefusedError{Reason: "apache2ctl configtest failed"}
	before := panel.stateBesideActivity()
	failed := alice.post("/user/domains/suspend", ticked("shop.example.org"))
	wantStatus(t, failed, http.StatusInternalServerError)
	wantAll(t, failed.Body.String(), failureMessageMark, "The web server did not accept the change. Nothing was changed.", rowOf("shop.example.org")+` aria-label="Select shop.example.org" checked>`)
	wantNone(t, failed.Body.String(), "panel-secret", "AH00526", "configtest")
	if panel.stateBesideActivity() != before {
		t.Error("a suspension the server did not take changed what is stored")
	}
}

// Rule: a domain that is not the account's is refused as a page of another account is, with
// nothing changed, whether another account has it or nobody.
func TestDomainOfAnotherAccountIsRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.putAddress("203.0.113.14", ips.Owned, "boss", "carol")
	if err := panel.sites.Add(context.Background(), panel.account("carol"), "carol.example.org", nil); err != nil {
		t.Fatal(err)
	}
	before, asked := panel.state(), panel.rootService.requests()

	for _, names := range [][]string{{"carol.example.org"}, {"alice.example.org", "carol.example.org"}, {"alice.example.org", "nobody.example.org"}, {"<b>markup</b>"}} {
		wantStatus(t, alice.post("/user/domains/suspend", ticked(names...)), http.StatusForbidden)
		wantStatus(t, alice.post("/user/domains/delete", ticked(names...)), http.StatusForbidden)
		wantStatus(t, alice.post("/user/domains/delete", confirmedDelete(names...)), http.StatusForbidden)
	}
	// hostco reaches the domains of its user by signing in as it, not from its own account.
	hostco := panel.visitorAs("hostco")
	wantStatus(t, hostco.post("/user/domains/delete", confirmedDelete("alice.example.org")), http.StatusForbidden)
	wantStatus(t, hostco.get("/user?domain=alice.example.org"), http.StatusForbidden)
	wantStatus(t, alice.get("/user?domain=carol.example.org"), http.StatusForbidden)
	wantStatus(t, alice.get("/user?domain=nobody.example.org"), http.StatusForbidden)
	// A name given twice is refused whatever the first one is: only one domain is chosen.
	wantStatus(t, alice.get("/user?domain=alice.example.org&domain=carol.example.org"), http.StatusForbidden)
	wantStatus(t, alice.get("/user?domain=alice.example.org&domain=nobody.example.org"), http.StatusForbidden)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused request changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}

	own := alice.get("/user?domain=alice.example.org")
	wantStatus(t, own, http.StatusOK)
	wantAll(t, own.Body.String(), "Signed in as alice", `<option value="alice.example.org" selected>alice.example.org</option>`)
}

// Rule (drawing 148): Delete asks for a typed word before anything goes: the name of the one
// ticked row, or "delete" for several. The list comes back with the question open and the
// ticked names inside its form; another word asks again, and only the right one deletes.
func TestDeleteDomainsAsksForTheWord(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org", "blog.example.org")
	before, asked := panel.state(), panel.rootService.requests()

	wantRedirect(t, alice.post("/user/domains/delete", nil), "/user/domains")

	question := alice.post("/user/domains/delete", ticked("alice.example.org"))
	wantStatus(t, question, http.StatusOK)
	wantInOrder(t, question.Body.String(),
		rowOf("alice.example.org")+` aria-label="Select alice.example.org" checked>`,
		typedConfirmDialog,
		`<a class="pf-v6-c-button pf-m-plain" href="/user/domains" aria-label="Close">`,
		"Delete domain alice.example.org?",
		`<form class="pf-v6-c-form" id="confirm-typed-form" method="post" action="/user/domains/delete">`,
		`<input type="hidden" name="ticked" value="alice.example.org">`,
		"Deletes the domain with its site, its mail and every file in its folder. This cannot be undone.",
		"Type alice.example.org to confirm",
		`<input type="text" id="field-confirmation" name="confirmation" value="" autocomplete="off" required autofocus>`,
		`<button class="pf-v6-c-button pf-m-danger" type="submit" form="confirm-typed-form">`, "Delete domain",
		`<a class="pf-v6-c-button pf-m-link" href="/user/domains">`, "Cancel",
	)

	for _, word := range []string{"", "delete", "Alice.example.org", "alice.example.org ", "shop.example.org"} {
		wrong := alice.post("/user/domains/delete", url.Values{"ticked": {"alice.example.org"}, "confirmation": {word}})
		wantStatus(t, wrong, statusRefusedForm)
		wantAll(t, wrong.Body.String(), typedConfirmDialog, fieldErrorMark("confirmation"), "That is not alice.example.org.", `<input type="hidden" name="ticked" value="alice.example.org">`)
	}

	several := alice.post("/user/domains/delete", ticked("shop.example.org", "alice.example.org"))
	wantStatus(t, several, http.StatusOK)
	wantInOrder(t, several.Body.String(), typedConfirmDialog, "Delete 2 domains?",
		`<input type="hidden" name="ticked" value="alice.example.org"><input type="hidden" name="ticked" value="shop.example.org">`,
		"Deletes the 2 domains with their sites, their mail and every file in their folders. This cannot be undone.",
		"Type delete to confirm", "Delete domains")
	nameOfOne := alice.post("/user/domains/delete", url.Values{"ticked": {"shop.example.org", "alice.example.org"}, "confirmation": {"alice.example.org"}})
	wantStatus(t, nameOfOne, statusRefusedForm)
	wantAll(t, nameOfOne.Body.String(), "That is not delete.")

	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Fatalf("asking for the word changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}

	wantRedirect(t, alice.post("/user/domains/delete", confirmedDelete("blog.example.org")), "/user/domains?notice=domains-deleted")
	want := "remove all ftp of alice blog.example.org, remove mail of blog.example.org of alice, remove the site of blog.example.org for alice, " +
		"reload PHP, reload the web server, remove the folders of blog.example.org for alice, remove certificate of blog.example.org with request true"
	if since := panel.askedSince(asked); since != want {
		t.Errorf("the root service was asked %q, want %q", since, want)
	}
	wantRedirect(t, alice.post("/user/domains/delete", confirmedDelete("alice.example.org", "shop.example.org")), "/user/domains?notice=domains-deleted")
	if rows := panel.rowsOf("domains"); rows != "" {
		t.Errorf("deleted domains are still stored: %s", rows)
	}
	wantAll(t, alice.get("/user/domains?notice=domains-deleted").Body.String(), "Domains deleted")
}

// Rule (drawing 148): the account lists ask the same way, and say what goes with the accounts.
func TestDeleteAccountsAsksForTheWord(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	before := panel.state()
	tests := []struct {
		path   string
		ticked []string
		title  string
		text   string
		word   string
		button string
	}{
		{"/admin/resellers", []string{"hostco"}, "Delete reseller hostco?", "Deletes the reseller, its 1 user and all their sites, mail and databases. This cannot be undone.", "hostco", "Delete reseller"},
		{"/admin/resellers", []string{"webhaus", "hostco"}, "Delete 2 resellers?", "Deletes the 2 resellers, their 2 users and all their sites, mail and databases. This cannot be undone.", "delete", "Delete resellers"},
		{"/admin/users", []string{"alice"}, "Delete user alice?", "Deletes the user and all its sites, mail and databases. This cannot be undone.", "alice", "Delete user"},
		{"/admin/users", []string{"alice", "bobby", "carol"}, "Delete 3 users?", "Deletes the 3 users and all their sites, mail and databases. This cannot be undone.", "delete", "Delete users"},
		{"/admin/admins", []string{"second"}, "Delete admin second?", "Deletes the admin and all its sites, mail and databases. This cannot be undone.", "second", "Delete admin"},
		{"/reseller/users", []string{"carol"}, "Delete user carol?", "Deletes the user and all its sites, mail and databases. This cannot be undone.", "carol", "Delete user"},
	}
	for _, test := range tests {
		question := boss.post(test.path+"/delete", ticked(test.ticked...))
		wantStatus(t, question, http.StatusOK)
		wantInOrder(t, question.Body.String(), typedConfirmDialog,
			`<a class="pf-v6-c-button pf-m-plain" href="`+test.path+`" aria-label="Close">`, test.title,
			`<form class="pf-v6-c-form" id="confirm-typed-form" method="post" action="`+test.path+`/delete">`,
			test.text, "Type "+test.word+" to confirm", test.button)
		for _, name := range test.ticked {
			wantAll(t, question.Body.String(), `<input type="hidden" name="ticked" value="`+name+`">`, rowOf(name)+` aria-label="Select `+name+`" checked>`)
		}
		wrong := boss.post(test.path+"/delete", url.Values{"ticked": test.ticked, "confirmation": {"yes"}})
		wantStatus(t, wrong, statusRefusedForm)
		wantAll(t, wrong.Body.String(), typedConfirmDialog, fieldErrorMark("confirmation"), "That is not "+test.word+".")
	}
	// What the account service refuses is refused before the question is asked.
	refused := panel.visitorAs("second").post("/admin/admins/delete", ticked("boss"))
	wantStatus(t, refused, statusRefusedForm)
	wantNone(t, refused.Body.String(), `id="confirm-typed"`)
	if panel.state() != before || panel.rootService.requests() != "" {
		t.Fatalf("asking for the word changed what is stored or reached the root service: %s", panel.rootService.requests())
	}

	wantRedirect(t, boss.post("/admin/resellers/delete", confirmedDelete("hostco")), "/admin/resellers?notice=accounts-deleted")
	if panel.hasAccount("hostco") || panel.hasAccount("alice") {
		t.Error("the reseller or its user is still there after the right word")
	}
}

// The create forms of a reseller and of a user as drawn on 013 and 061: Domain under the
// password, then the package and the address. The form of an admin has neither.
func TestCreateFormsAskForDomainAndAddress(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	const domainBox = `<input type="text" id="field-domain" name="domain" value="" autocomplete="off" required aria-describedby="field-domain-help">`

	reseller := panel.visitorAs("boss").get("/admin/resellers/create").Body.String()
	wantInOrder(t, reseller, `name="password"`, `<span class="pf-v6-c-form__label-text">Domain</span>`, domainBox, "Lower-case, without https:// or www.",
		`<select id="field-package" name="package" required>`,
		`<span class="pf-v6-c-form__label-text">Domain IP</span>`, `<select id="field-domain_ip" name="domain_ip" required>`,
		`<option value="server">Shared - server</option><option value="assigned">Assigned</option>`)

	user := panel.visitorAs("hostco").get("/reseller/users/create").Body.String()
	wantInOrder(t, user, `name="password"`, `<span class="pf-v6-c-form__label-text">Domain</span>`, domainBox,
		`<select id="field-package" name="package" required>`,
		`<span class="pf-v6-c-form__label-text">IP</span>`, `<select id="field-ip" name="ip" required>`,
		`<option value="`+serverIP+`">`+serverIP+` - server</option><option value="`+thirdIP+`">`+thirdIP+` - free</option>`)
	wantNone(t, user, secondIP)

	admin := panel.visitorAs("boss").get("/admin/admins/create").Body.String()
	wantNone(t, admin, `name="domain"`, `name="domain_ip"`, `name="ip"`)

	// Without an address in the IP manager no domain can be made, which the form says.
	empty := newTestPanel(t)
	hostco := empty.addHostco(empty.addBoss())
	empty.addAlice(hostco)
	for _, username := range []string{"boss", "hostco"} {
		storeQuickPassword(t, empty.database, username)
	}
	const noAddress = "There is no IP address to give yet, so no domain can be made. An admin adds the server&#39;s address in the IP manager first."
	wantAll(t, empty.visitorAs("boss").get("/admin/resellers/create").Body.String(), noAddress)
	wantAll(t, empty.visitorAs("hostco").get("/reseller/users/create").Body.String(), noAddress)
}

// Rule: the domain and the address are checked with the rest of the form, before the account
// is made: a refused one leaves no account behind and never reaches the root service.
func TestCreateWithADomainOrAddressThatIsRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDomains("alice.example.org")
	asked := panel.rootService.requests()
	with := func(packageName, field, value string) url.Values {
		fields := accountFields("newacc", packageName)
		fields.Set(field, value)
		return fields
	}

	wantEachRefused(t, panel, panel.visitorAs("hostco"), "/reseller/users/create", []wrongField{
		{"no domain", with(userPackage, "domain", ""), "domain"},
		{"a domain with www.", with(userPackage, "domain", "www.newacc.example.org"), "domain"},
		{"a domain another account has", with(userPackage, "domain", "alice.example.org"), "domain"},
		{"a domain under another account's", with(userPackage, "domain", "shop.alice.example.org"), "domain"},
		{"the panel's name", with(userPackage, "domain", panelHostname), "domain"},
		{"no address", with(userPackage, "ip", ""), "ip"},
		{"an address of the server that is not on the list", with(userPackage, "ip", secondIP), "ip"},
		{"an address a user owns", with(userPackage, "ip", fourthIP), "ip"},
	})
	wantEachRefused(t, panel, panel.visitorAs("boss"), "/admin/resellers/create", []wrongField{
		{"no domain", with(resellerPackage, "domain", ""), "domain"},
		{"a domain another account has", with(resellerPackage, "domain", "alice.example.org"), "domain"},
		{"no choice of address", with(resellerPackage, "domain_ip", ""), "domain_ip"},
		{"a choice that is not on the list", with(resellerPackage, "domain_ip", secondIP), "domain_ip"},
	})
	if panel.hasAccount("newacc") || panel.askedSince(asked) != "" {
		t.Errorf("a refused form made the account or reached the root service: %s", panel.askedSince(asked))
	}

	// The account's own fields are checked first, and the form shows the domain again.
	again := panel.visitorAs("hostco").post("/reseller/users/create", with(userPackage, "username", "alice")).Body.String()
	wantAll(t, again, fieldErrorMark("username"), `name="domain" value="newacc.example.org"`, `<option value="`+serverIP+`" selected>`)
}

// Rule: a new reseller or user gets its address and its first domain once it exists; the
// created page lists what was made, the welcome message names the domain, and the account's
// page shows both.
func TestCreatedAccountHasItsDomainAndAddress(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	hostco := panel.visitorAs("hostco")
	fields := accountFields("newuser", userPackage)
	fields.Set("ip", thirdIP)

	created := hostco.post("/reseller/users/create", fields)
	wantStatus(t, created, http.StatusOK)
	wantInOrder(t, created.Body.String(), "<li>System user newuser created</li>", "<li>Home folder /home/newuser created</li>",
		"<li>Folder /home/newuser/domains/newuser.example.org created</li>", "<li>Domain newuser.example.org created</li>",
		"<li>Package "+userPackage+" given</li>")
	wantNone(t, created.Body.String(), "could not be created", `class="pf-v6-c-alert pf-m-warning`)
	if rows := panel.rowsOf("domains"); !strings.HasPrefix(rows, "newuser.example.org newuser 0 0 ") {
		t.Errorf("the domains are %q, want the finished domain of newuser", rows)
	}
	if list := panel.addressList(); !strings.Contains(list, thirdIP+" owned of hostco used by newuser") {
		t.Errorf("the address list is %q, want the chosen address owned by the new user", list)
	}
	if messages := panel.rowsOf("messages") + panel.rowsOf("message_entries"); !strings.Contains(messages, "Domain: newuser.example.org") {
		t.Errorf("the welcome message does not name the domain: %s", messages)
	}

	account := hostco.get("/reseller/users/newuser").Body.String()
	wantInOrder(t, account, `<span class="pf-v6-c-description-list__text">Package</span>`,
		`<span class="pf-v6-c-description-list__text">Domain</span>`, `<div class="pf-v6-c-description-list__text">newuser.example.org</div>`,
		`<span class="pf-v6-c-description-list__text">IP</span>`, `<div class="pf-v6-c-description-list__text">`+thirdIP+`</div>`,
		`<span class="pf-v6-c-description-list__text">E-mail</span>`)

	// A reseller that shares the server's address, and one more domain on its account.
	boss := panel.visitorAs("boss")
	wantStatus(t, boss.post("/admin/resellers/create", accountFields("newres", resellerPackage)), http.StatusOK)
	wantRedirect(t, panel.visitorAs("newres").post("/user/domains/add", domainFields("second.example.org")), "/user/domains?notice=domain-added")
	page := boss.get("/admin/resellers/newres").Body.String()
	wantInOrder(t, page, `<div class="pf-v6-c-description-list__text">newres.example.org and 1 more</div>`, `<div class="pf-v6-c-description-list__text">`+serverIP+`</div>`)
	withoutDomain := boss.get("/admin/resellers/webhaus").Body.String()
	wantInOrder(t, withoutDomain, `<span class="pf-v6-c-description-list__text">Domain</span>`, `<div class="pf-v6-c-description-list__text">None</div>`,
		`<span class="pf-v6-c-description-list__text">IP</span>`, `<div class="pf-v6-c-description-list__text">None</div>`)
}

// Rule: the account exists once its system user does, whatever happens to its domain: a domain
// the server did not finish is a warning on the created page and stands as not finished in the
// new account.
func TestCreatedAccountWhoseDomainTheServerDoesNotFinish(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.rootService.failWriteSite = errors.New("the socket closed")

	created := panel.visitorAs("hostco").post("/reseller/users/create", accountFields("newuser", userPackage))
	wantStatus(t, created, http.StatusOK)
	page := created.Body.String()
	wantAll(t, page, "User newuser created", "Domain newuser.example.org could not be created",
		"The server gave no answer. The domain is listed as not finished in that account.", "<li>System user newuser created</li>")
	wantNone(t, page, "<li>Domain newuser.example.org created</li>", "socket")
	if account := panel.account("newuser"); account.NotFinished {
		t.Error("the account is not finished although its system user exists")
	}
	if rows := panel.rowsOf("domains"); !strings.HasPrefix(rows, "newuser.example.org newuser 0 1 ") {
		t.Errorf("the domains are %q, want the domain of newuser as not finished", rows)
	}
	wantAll(t, panel.visitorAs("newuser").get("/user/domains").Body.String(), statusLabel("pf-m-red", "Not finished"))
}

// Rule: a reseller that is to get addresses of its own gets as many as are free, and the
// created page says when that is fewer than its limit.
func TestNewResellerGetsFewerAddressesThanItsLimit(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	limits := accounts.LimitsForm{IPs: "3", NameServers: string(accounts.NameServersNone)}
	if _, err := panel.service.AddPackage(context.Background(), panel.account("boss"), accounts.KindReseller, accounts.PackageForm{Name: "Three", Limits: limits}); err != nil {
		t.Fatal(err)
	}
	fields := accountFields("newres", "Three")
	fields.Set("domain_ip", "assigned")

	created := panel.visitorAs("boss").post("/admin/resellers/create", fields)
	wantStatus(t, created, http.StatusOK)
	wantAll(t, created.Body.String(), "The reseller only got 1 of its 3 IPs", "No free addresses are left in the IP manager.",
		"<li>Domain newres.example.org created</li>")
	if asked := panel.rootService.requests(); !strings.Contains(asked, "site of newres.example.org on "+secondIP) {
		t.Errorf("the root service was asked %q, want the site on the one address the reseller got", asked)
	}
}

// Rule: the lists of resellers and users count each account's domains, and the home pages show
// the domains against the limit: an account's own at User level, with those of its users at
// Reseller level, and all of the server at Admin level. The list of resellers and the page of
// one count its users too, as drawn on 011 and 012.
func TestDomainCounts(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
	panel.putAddress("203.0.113.14", ips.Shared, "hostco", "hostco")
	if err := panel.sites.Add(context.Background(), panel.account("hostco"), "hostco.example.org", nil); err != nil {
		t.Fatal(err)
	}
	domainsFigure := func(text string) []string {
		return []string{`<span class="pf-v6-c-description-list__text">Domains</span>`, `<div class="pf-v6-c-description-list__text">` + text + `</div>`}
	}

	wantInOrder(t, alice.get("/user").Body.String(), append([]string{sidebarLink("/user/domains", "Domain setup"), sidebarLink("/user/password", "Password and sign-in")}, "Domains 2 of Unlimited")...)
	hostco := panel.visitorAs("hostco")
	wantInOrder(t, hostco.get("/reseller").Body.String(), tileFigure("Domains", "3", "Unlimited")...)
	wantAll(t, hostco.get("/user").Body.String(), "Domains 1 of Unlimited")
	boss := panel.visitorAs("boss")
	wantInOrder(t, boss.get("/admin").Body.String(), tileFigure("Domains", "3", "")...)
	wantInOrder(t, boss.get("/reseller").Body.String(), tileFigure("Domains", "0", "Unlimited")...)

	users := hostco.get("/reseller/users").Body.String()
	wantInOrder(t, users, `<span class="pf-v6-c-table__text">Package</span>`, `<span class="pf-v6-c-table__text">Domains</span>`, `<span class="pf-v6-c-table__text">Status</span>`,
		rowOf("alice"), cellOf("Domains", "2"))
	resellers := boss.get("/admin/resellers?sort=domains&desc=1").Body.String()
	// A reseller's number is what counts against its limit: its own domain and those of its users.
	wantInOrder(t, resellers, `<span class="pf-v6-c-table__text">Package</span>`, `<span class="pf-v6-c-table__text">Users</span>`, `<span class="pf-v6-c-table__text">Domains</span>`,
		rowOf("hostco"), cellOf("Users", "1"), cellOf("Domains", "3"), rowOf("webhaus"), cellOf("Users", "1"), cellOf("Domains", "0"))
	usersFigure := func(text string) []string {
		return []string{`<span class="pf-v6-c-description-list__text">Users</span>`, `<div class="pf-v6-c-description-list__text">` + text + `</div>`}
	}
	wantInOrder(t, boss.get("/admin/resellers/hostco").Body.String(), append(usersFigure("1"), domainsFigure("3")...)...)
	wantNone(t, hostco.get("/reseller/users/alice").Body.String(), usersFigure("")[0], domainsFigure("")[0])
	wantNone(t, users, `<span class="pf-v6-c-table__text">Users</span>`)
	wantInOrder(t, boss.get("/admin/users").Body.String(), rowOf("alice"), cellOf("Domains", "2"), rowOf("bobby"), cellOf("Domains", "0"))
	wantNone(t, boss.get("/admin/admins").Body.String(), `<span class="pf-v6-c-table__text">Domains</span>`)
}

// Rule: no site and the panel answer on one name: the hostname of the Server card is refused
// when a site answers on it, with or without www.
func TestHostnameOfASiteIsRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDomains("alice.example.org")
	boss := panel.visitorAs("boss")
	before := panel.state()
	for _, hostname := range []string{"alice.example.org", "www.alice.example.org"} {
		refused := boss.post("/admin/settings/server", serverCardFields(hostname))
		wantStatus(t, refused, statusRefusedForm)
		wantAll(t, refused.Body.String(), fieldErrorMark("hostname"), "A site on this server answers on this name.")
	}
	if panel.state() != before {
		t.Error("a refused hostname changed what is stored")
	}
	wantRedirect(t, boss.post("/admin/settings/server", serverCardFields("panel.alice.example.net")), "/admin/settings?notice=settings-saved")
}

// Rule: the server follows the account: a suspended account's sites answer as suspended, those
// of a suspended reseller's users with it, then their FTP accounts are locked, their own mailboxes
// locked, their domains' mail written as suspended and their crontabs removed, and their
// processes ended; a deleted account's crontab, FTP accounts, mail and sites go before the account.
// The server's address stays in the IP manager while a domain exists.
func TestAccountChangesReachTheSites(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDomains("alice.example.org")
	boss := panel.visitorAs("boss")

	asked := panel.rootService.requests()
	wantRedirect(t, boss.post("/admin/resellers/suspend", ticked("hostco")), "/admin/resellers?notice=accounts-suspended")
	if since, want := panel.askedSince(asked), "site of alice.example.org on "+fourthIP+" suspended, reload the web server, "+
		"lock ftp of hostco locked=true, lock ftp of alice locked=true, "+
		"lock mailbox of hostco locked=true, lock mailbox of alice locked=true, write mail of alice.example.org [], "+
		"remove crontab of hostco, remove crontab of alice, end processes of hostco, end processes of alice"; since != want {
		t.Errorf("after the reseller was suspended the root service was asked %q, want the site of its user written as suspended", since)
	}
	asked = panel.rootService.requests()
	wantRedirect(t, boss.post("/admin/resellers/suspend", ticked("hostco")), "/admin/resellers?notice=accounts-suspended")
	if since, want := panel.askedSince(asked), "site of alice.example.org on "+fourthIP+", reload the web server, "+
		"lock ftp of hostco locked=false, lock ftp of alice locked=false, "+
		"lock mailbox of hostco locked=false, lock mailbox of alice locked=false, write mail of alice.example.org []"; since != want {
		t.Errorf("after the reseller was unsuspended the root service was asked %q, want the site written as active", since)
	}

	everyOther := ticked(secondIP, thirdIP)
	wantRedirect(t, boss.post("/admin/ips/unassign", ticked(thirdIP)), "/admin/ips?notice=ips-unassigned")
	wantRedirect(t, boss.post("/admin/ips/delete", everyOther), "/admin/ips?notice=ips-deleted")
	wantStatus(t, boss.post("/admin/ips/delete", ticked(serverIP)), statusRefusedForm)

	asked = panel.rootService.requests()
	wantRedirect(t, boss.post("/admin/users/delete", confirmedDelete("alice")), "/admin/users?notice=accounts-deleted")
	if since := panel.askedSince(asked); !strings.HasPrefix(since, "remove crontab of alice, remove all ftp of alice, remove mail of alice.example.org of alice, remove the site of alice.example.org for alice, reload PHP, reload the web server, ") || !strings.HasSuffix(since, "delete alice") {
		t.Errorf("deleting the account asked the root service %q, want its crontab, FTP accounts, mail and sites removed before its system user", since)
	}
	if rows := panel.rowsOf("domains"); rows != "" {
		t.Errorf("the domains of the deleted account are still stored: %s", rows)
	}
}

// Rule: a change that is stored while the sites could not follow is answered as such, and the
// account keeps its new state.
func TestAccountChangeTheSitesDoNotFollow(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDomains("alice.example.org")
	panel.rootService.failReload = &rootapi.RefusedError{Reason: "apache2ctl configtest failed"}

	answer := panel.visitorAs("hostco").post("/reseller/users/suspend", ticked("alice"))
	wantStatus(t, answer, http.StatusInternalServerError)
	wantAll(t, answer.Body.String(), "The change is stored, but the server does not follow it yet")
	wantNone(t, answer.Body.String(), "panel-secret", "AH00526", "configtest")
	if !panel.account("alice").Suspended {
		t.Error("the suspension is not stored")
	}
}

// Rule: a request that waited in vain for the running job is answered 503 with Retry-After of
// the wait and the fixed sentence; the request can be sent again as it is.
func TestBusyAnswer(t *testing.T) {
	answer := httptest.NewRecorder()
	fail(answer, fmt.Errorf("add the domain: %w", sites.ErrBusy))
	if answer.Code != http.StatusServiceUnavailable || answer.Header().Get("Retry-After") != "10" {
		t.Errorf("status %d with Retry-After %q, want 503 with 10", answer.Code, answer.Header().Get("Retry-After"))
	}
	wantAll(t, answer.Body.String(), "The server is busy with another change. Try again in a moment.")

	form := httptest.NewRecorder()
	if fieldError := errorForForm(form, sites.ErrBusy); fieldError != nil || form.Code != http.StatusServiceUnavailable {
		t.Errorf("a busy server on a form: status %d and the field error %v, want 503", form.Code, fieldError)
	}
}

// The question arrives open in the page; the script opens it again as a modal dialog, so the
// page behind it is out of reach as behind a dialog a button opened.
func TestScriptMakesTheQuestionModal(t *testing.T) {
	answer := httptest.NewRecorder()
	StaticFiles().ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/static/panel.js", nil))
	wantInOrder(t, answer.Body.String(), "document.querySelectorAll('dialog[open][data-modal]')", "dialog.close();", "dialog.showModal();")
}
