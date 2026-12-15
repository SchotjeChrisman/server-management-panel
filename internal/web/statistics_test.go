package web

import (
	"net/http"
	"net/url"
	"regexp"
	"testing"
)

const (
	statisticsPath = "/user/domains/alice.example.org/statistics"
	ownEmailRoute  = statisticsPath + "/email"
)

// Statistics / logs as drawn on 082, with what the plan keeps of it: the links to the logs
// without Webalizer, the rows Disk space, Bandwidth, Domains, Subdomains, MySQL databases, Domain
// pointers and FTP accounts and the five On or Off rows, the account, and the account's own
// e-mail address with the drawn helper line.
func TestStatisticsPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
	for _, row := range []struct {
		path   string
		fields url.Values
	}{
		{"/user/domains/alice.example.org/subdomains/create", url.Values{"subdomain": {"blog"}}},
		{"/user/domains/alice.example.org/subdomains/create", url.Values{"subdomain": {"docs"}}},
		{"/user/domains/shop.example.org/subdomains/create", url.Values{"subdomain": {"docs"}}},
		{"/user/domains/shop.example.org/pointers/add", url.Values{"pointer": {"shop.example.net"}}},
		{"/user/domains/alice.example.org/ftp/create", ftpFields("web", "domain")},
	} {
		wantStatus(t, alice.post(row.path, row.fields), http.StatusSeeOther)
	}
	const limits = `json_set(limits, '$.Domains', json('{"Unlimited":false,"Value":3}'), '$.Subdomains', json('{"Unlimited":false,"Value":10}'),
		'$.SSL', json('true'), '$.CGI', json('true'), '$.DNSControl', json('true'))`
	if _, err := panel.database.Exec("UPDATE accounts SET limits = " + limits + " WHERE username = 'alice'"); err != nil {
		t.Fatal(err)
	}
	const (
		on  = `<span class="pf-v6-c-label pf-m-filled pf-m-green"><span class="pf-v6-c-label__content"><span class="pf-v6-c-label__text">On</span></span></span>`
		off = `<span class="pf-v6-c-label pf-m-filled "><span class="pf-v6-c-label__content"><span class="pf-v6-c-label__text">Off</span></span></span>`
	)

	page := alice.get(statisticsPath).Body.String()
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Statistics / logs</h1>`,
		"The limits count the whole account, not one domain. Over the bandwidth limit the site stops until next month.</p>",
		`<a class="pf-v6-c-button pf-m-link" href="/user/domains/alice.example.org/logs">`, "Apache usage log",
		`<a class="pf-v6-c-button pf-m-link" href="/user/domains/alice.example.org/logs?log=errors">`, "Apache error log",
		`<a class="pf-v6-c-button pf-m-link" href="/user/domains/alice.example.org/logs/backups">`, "Backed up Apache logs",
		`scope="col">Setting</th>`, `scope="col">alice.example.org</th>`, `scope="col">Whole account</th>`, `scope="col">Maximum usage</th>`,
		cellOf("Setting", "Disk space"), cellOf("alice.example.org", "0 MB"), cellOf("Whole account", "0 MB"), cellOf("Maximum usage", "4.8 GB"),
		cellOf("Setting", "Bandwidth"), cellOf("alice.example.org", "0 MB"), cellOf("Whole account", "0 MB"), cellOf("Maximum usage", "Unlimited"),
		cellOf("Setting", "Domains"), cellOf("alice.example.org", "-"), cellOf("Whole account", "2"), cellOf("Maximum usage", "3"),
		cellOf("Setting", "Subdomains"), cellOf("alice.example.org", "2"), cellOf("Whole account", "3"), cellOf("Maximum usage", "10"),
		cellOf("Setting", "E-mail accounts"), cellOf("alice.example.org", "1"), cellOf("Whole account", "1"), cellOf("Maximum usage", "25"),
		cellOf("Setting", "E-mail forwarders"), cellOf("alice.example.org", "0"), cellOf("Whole account", "0"),
		cellOf("Setting", "Autoresponders"), cellOf("alice.example.org", "0"), cellOf("Whole account", "0"),
		cellOf("Setting", "MySQL databases"), cellOf("alice.example.org", "-"), cellOf("Whole account", "0"),
		cellOf("Setting", "Domain pointers"), cellOf("alice.example.org", "0"), cellOf("Whole account", "1"), cellOf("Maximum usage", "Unlimited"),
		cellOf("Setting", "FTP accounts"), cellOf("alice.example.org", "2"), cellOf("Whole account", "2"), cellOf("Maximum usage", "Unlimited"),
		cellOf("Setting", "Shell access (SSH)"), cellOf("alice.example.org", "-"), cellOf("Whole account", off), cellOf("Maximum usage", "-"),
		cellOf("Setting", "Secure socket layer (SSL)"), cellOf("Whole account", on),
		cellOf("Setting", "CGI-bin"), cellOf("Whole account", on),
		cellOf("Setting", "Anonymous FTP"), cellOf("Whole account", off),
		cellOf("Setting", "DNS control"), cellOf("alice.example.org", "-"), cellOf("Whole account", on), cellOf("Maximum usage", "-"),
		`<h2 class="pf-v6-c-card__title-text">Account</h2>`,
		`<span class="pf-v6-c-description-list__text">Username</span>`, `<div class="pf-v6-c-description-list__text">alice</div>`,
		`<span class="pf-v6-c-description-list__text">Package</span>`, `<div class="pf-v6-c-description-list__text">Standard</div>`,
		`<span class="pf-v6-c-description-list__text">IP</span>`, `<div class="pf-v6-c-description-list__text">`+fourthIP+`</div>`,
		`<span class="pf-v6-c-description-list__text">Name servers</span>`,
		`<div class="pf-v6-c-description-list__text">ns1.alice.example.org, ns2.alice.example.org</div>`,
		`<form class="pf-v6-c-form panel-inline-form panel-row-form" method="post" action="`+ownEmailRoute+`">`,
		`<span class="pf-v6-c-form__label-text">E-mail</span>`,
		`<input type="text" id="field-email" name="email" value="alice@example.com" autocomplete="email" required aria-describedby="field-email-help">`,
		"Where warnings about this account&#39;s limits go.",
		`<button class="pf-v6-c-button pf-m-secondary" type="submit">`, "Save",
	)
	// What the plan leaves out until its milestone, and Webalizer for good.
	wantNone(t, page, "Webalizer", "Mailing lists")

	// The columns of the other domain count that domain; the account's are the same.
	wantInOrder(t, alice.get("/user/domains/shop.example.org/statistics").Body.String(),
		`scope="col">shop.example.org</th>`,
		cellOf("Setting", "Subdomains"), cellOf("shop.example.org", "1"), cellOf("Whole account", "3"),
		cellOf("Setting", "Domain pointers"), cellOf("shop.example.org", "1"), cellOf("Whole account", "1"),
		cellOf("Setting", "FTP accounts"), cellOf("shop.example.org", "1"), cellOf("Whole account", "2"),
	)
}

// Rule: the E-mail field is the account's own e-mail address by the rule of a new account's,
// and saving changes it. A refused address comes back as typed, escaped, with nothing stored.
func TestStatisticsPageSavesTheOwnEmailAddress(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	before, asked := panel.state(), panel.rootService.requests()

	for _, typed := range []string{"", "alice", "Alice <alice@example.com>", `"><script>alert(1)</script>`} {
		refused := alice.post(ownEmailRoute, url.Values{"email": {typed}})
		wantStatus(t, refused, statusRefusedForm)
		wantAll(t, refused.Body.String(), fieldErrorMark("email"), "Give an e-mail address, such as name@example.com.",
			`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Statistics / logs</h1>`, cellOf("Setting", "Domains"))
		wantNone(t, refused.Body.String(), "<script>alert", "Where warnings about this account&#39;s limits go.")
	}
	wantAll(t, alice.post(ownEmailRoute, url.Values{"email": {"Alice <alice@example.com>"}}).Body.String(), `name="email" value="Alice &lt;alice@example.com&gt;"`)
	if panel.state() != before {
		t.Error("a refused e-mail address changed what is stored")
	}

	wantRedirect(t, alice.post(ownEmailRoute, url.Values{"email": {"alice@example.net"}}), statisticsPath+"?notice=email-saved")
	wantAll(t, alice.get(statisticsPath+"?notice=email-saved").Body.String(), "E-mail address saved", `name="email" value="alice@example.net"`)
	if email := panel.account("alice").Email; email != "alice@example.net" {
		t.Errorf("alice's e-mail address is %q after saving", email)
	}
	if email := panel.account("hostco").Email; email != "hostco@example.com" {
		t.Errorf("saving alice's e-mail address made hostco's %q", email)
	}
	if since := panel.askedSince(asked); since != "" {
		t.Errorf("saving an e-mail address asked the root service %q", since)
	}
	// The account's own session saved its own address: that is written for an acting session only.
	wantLogged(t, panel, "saving the own e-mail address")
}

// Every link of the sidebar on the home page of User level leads to a page that exists, for an account with a
// domain and for one without.
func TestUserHomeLeadsToPagesThatExist(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	linkToAPage := regexp.MustCompile(`<a class="pf-v6-c-nav__link" href="([^"]+)"><span class="pf-v6-c-nav__link-text">`)
	follow := func(visitor *visitor, want int) {
		t.Helper()
		links := linkToAPage.FindAllStringSubmatch(visitor.get("/user").Body.String(), -1)
		if len(links) != want {
			t.Errorf("/user has %d links, want %d", len(links), want)
		}
		for _, link := range links {
			wantStatus(t, visitor.get(link[1]), http.StatusOK)
		}
	}
	follow(panel.visitorAs("alice"), 11)
	withDomain := panel.aliceWithDomains("alice.example.org")
	// The folder of the site is there once the domain is made.
	panel.home.put("alice", "domains/alice.example.org/public_html")
	follow(withDomain, 29)
}
