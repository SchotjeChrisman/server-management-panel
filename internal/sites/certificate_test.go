package sites

import (
	"context"
	"net/netip"
	"slices"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// withSSLAccount gives the fixture the account sally, with the SSL limit, and her finished domain
// sally.example.org with a subdomain and a pointer.
func withSSLAccount(t *testing.T) (*fixture, accounts.Account, Domain) {
	t.Helper()
	fixture := newFixture(t)
	fixture.addAccount("sally", accounts.RoleUser, "hostco", accounts.Limits{Domains: accounts.Limit{Value: 2}, SSL: true})
	fixture.exec("INSERT INTO account_ips (username, address) VALUES ('sally', ?)", sharedAddress)
	fixture.add("sally", "sally.example.org")
	fixture.exec("INSERT INTO subdomains (domain, label) VALUES ('sally.example.org', 'blog')")
	fixture.exec("INSERT INTO pointers (name, domain, alias) VALUES ('sally.example.net', 'sally.example.org', 1)")
	sally := fixture.account("sally")
	domain, err := fixture.service.Finished(ctx, sally, "sally.example.org")
	if err != nil {
		t.Fatal(err)
	}
	return fixture, sally, domain
}

// storing is a step that stands in for the operation that stores a pair, answering err.
func storing(fixture *fixture, err error) []steps.Step {
	return []steps.Step{{Phrase: "Store certificate", Run: func(ctx context.Context) ([]string, error) {
		fixture.rootService.answer("store")
		return nil, err
	}}}
}

func certificateOf(t *testing.T, fixture *fixture, owner accounts.Account, name string) string {
	t.Helper()
	domain, err := fixture.service.Finished(ctx, owner, name)
	if err != nil {
		t.Fatal(err)
	}
	return domain.Certificate
}

// Rule: a new domain serves the server's pair, and its names are the domain, its www. name, each
// pointer with its www. name, and each subdomain.
func TestANewDomainServesTheServersPairUnderItsNames(t *testing.T) {
	fixture, sally, domain := withSSLAccount(t)
	if domain.Certificate != rootapi.CertificateServer {
		t.Errorf("a new domain names the pair %q, want the server's", domain.Certificate)
	}
	names, err := fixture.service.NamesOf(ctx, domain)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"sally.example.org", "www.sally.example.org", "sally.example.net", "www.sally.example.net", "blog.sally.example.org"}
	if !slices.Equal(names, want) {
		t.Errorf("names %q, want %q", names, want)
	}
	if _, err := fixture.service.Finished(ctx, fixture.account("alice"), domain.Name); err == nil {
		t.Errorf("alice got %s of %s", domain.Name, sally.Username)
	}
}

// Rule: a change to a pair of the domain's own stores it first, then writes the site for it and
// reloads; the row names the domain's pair once the web server has loaded the site, and not when
// the storing or the reload was refused.
func TestChangePairToTheDomainsOwn(t *testing.T) {
	fixture, sally, domain := withSSLAccount(t)
	fixture.forgetAsked()

	err := fixture.service.ChangePair(ctx, nil, domain, rootapi.CertificateOwn, storing(fixture, refusal), nil)
	wantFailed(t, err, "The server refused: the root service says no.")
	fixture.wantAsked("store")
	if got := certificateOf(t, fixture, sally, domain.Name); got != rootapi.CertificateServer {
		t.Errorf("after a refused store the row names %q", got)
	}

	fixture.forgetAsked()
	fixture.rootService.failures[reloadWebServer] = refusal
	err = fixture.service.ChangePair(ctx, nil, domain, rootapi.CertificateOwn, storing(fixture, nil), nil)
	wantFailed(t, err, "The web server did not accept the change.")
	if got := certificateOf(t, fixture, sally, domain.Name); got != rootapi.CertificateServer {
		t.Errorf("after a refused reload the row names %q", got)
	}

	delete(fixture.rootService.failures, reloadWebServer)
	fixture.forgetAsked()
	if err := fixture.service.ChangePair(ctx, nil, domain, rootapi.CertificateOwn, storing(fixture, nil), nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("store",
		"site sally.example.org of sally on "+sharedAddress+" ssl:own subdomains=blog pointers=sally.example.net(alias)", "reload-web")
	if got := certificateOf(t, fixture, sally, domain.Name); got != rootapi.CertificateOwn {
		t.Errorf("the row names %q, want the domain's own pair", got)
	}

	owning, err := fixture.service.Finished(ctx, sally, domain.Name)
	if err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()
	if err := fixture.service.ChangePair(ctx, nil, owning, rootapi.CertificateOwn, storing(fixture, nil), nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("store", "reload-web")
}

// Rule: going back to the server's pair writes the site for it and reloads, and the steps after,
// such as the removal of the old pair, come once the web server has loaded the site.
func TestChangePairBackToTheServers(t *testing.T) {
	fixture, sally, domain := withSSLAccount(t)
	fixture.exec("UPDATE domains SET certificate = 'own' WHERE name = ?", domain.Name)
	owning, err := fixture.service.Finished(ctx, sally, domain.Name)
	if err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()

	if err := fixture.service.ChangePair(ctx, nil, owning, rootapi.CertificateServer, nil, storing(fixture, nil)); err != nil {
		t.Fatal(err)
	}

	fixture.wantAsked("site sally.example.org of sally on "+sharedAddress+" ssl:server subdomains=blog pointers=sally.example.net(alias)",
		"reload-web", "store")
	if got := certificateOf(t, fixture, sally, domain.Name); got != rootapi.CertificateServer {
		t.Errorf("the row names %q, want the server's pair", got)
	}
}

// Rule: of the names asked about, those whose IPv4 addresses in DNS hold the account's address
// point here, in the order they were asked; a name with another address or none does not.
func TestNamesPointingHere(t *testing.T) {
	fixture, sally, _ := withSSLAccount(t)
	fixture.dns.addresses["sally.example.org"] = []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr(sharedAddress)}
	fixture.dns.addresses["blog.sally.example.org"] = []netip.Addr{netip.MustParseAddr(sharedAddress)}
	fixture.dns.addresses["www.sally.example.org"] = []netip.Addr{netip.MustParseAddr("192.0.2.1")}

	here, address, err := fixture.service.NamesPointingHere(ctx, sally, []string{"sally.example.org", "www.sally.example.org", "sally.example.net", "blog.sally.example.org"})

	if err != nil || address != sharedAddress || !slices.Equal(here, []string{"sally.example.org", "blog.sally.example.org"}) {
		t.Errorf("got %q at %s, %v", here, address, err)
	}
}

// Rule: a name of the server points at it when one of its IPv4 addresses in DNS is an address of
// the IP manager's list, whoever that address is given to.
func TestPointsAtServer(t *testing.T) {
	fixture, _, _ := withSSLAccount(t)
	fixture.dns.addresses["web-01.example.net"] = []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr(sharedAddress)}
	fixture.dns.addresses["elsewhere.example.net"] = []netip.Addr{netip.MustParseAddr("192.0.2.1")}

	for name, want := range map[string]bool{"web-01.example.net": true, "elsewhere.example.net": false, "unknown.example.net": false} {
		if isHere, err := fixture.service.PointsAtServer(ctx, name); err != nil || isHere != want {
			t.Errorf("%s points here: %v (%v), want %v", name, isHere, err, want)
		}
	}
}

// Rule: an account's sites are served on port 443, and not as suspended, while it has the SSL
// limit and is not kept out of the panel, nor its reseller.
func TestHTTPSOwner(t *testing.T) {
	fixture, _, _ := withSSLAccount(t)
	fixture.addAccount("noel", accounts.RoleUser, "hostco", accounts.Limits{Domains: accounts.Limit{Value: 1}})
	check := func(username string, want bool) {
		t.Helper()
		owner, isServed, err := fixture.service.HTTPSOwner(ctx, username)
		if err != nil || isServed != want || (isServed && owner.Username != username) {
			t.Errorf("%s is served on 443: %v as %q (%v), want %v", username, isServed, owner.Username, err, want)
		}
	}
	check("sally", true)
	check("noel", false)
	check("nobody", false)
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'hostco'")
	check("sally", false)
	fixture.exec("UPDATE accounts SET suspended = 0 WHERE username = 'hostco'")
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'sally'")
	check("sally", false)
}

// Rule: a pair stored without holding the server is served by one job: the steps before run
// without the lock, then the site as it stands is written to name the domain's own pair and the
// web server reloaded under the lock, and the row names the own pair once the reload passed.
func TestServeOwnPairAfterHoldsTheServerOnlyForTheSite(t *testing.T) {
	fixture, sally, domain := withSSLAccount(t)
	fixture.forgetAsked()
	fixture.service.lockWait = time.Millisecond
	slowStore := []steps.Step{{Phrase: "Request certificate from Let's Encrypt", Run: func(ctx context.Context) ([]string, error) {
		if err := fixture.service.RunAlone(ctx, func(context.Context) error { return nil }); err != nil {
			t.Errorf("another job waited for the slow step: %v", err)
		}
		fixture.exec("DELETE FROM pointers")
		fixture.rootService.answer("store")
		return nil, nil
	}}}
	told := &stepNotes{}

	if err := fixture.service.ServeOwnPairAfter(ctx, told, sally, domain.Name, slowStore); err != nil {
		t.Fatal(err)
	}

	fixture.wantAsked("store", "site sally.example.org of sally on "+sharedAddress+" ssl:own subdomains=blog", "reload-web")
	if got := certificateOf(t, fixture, sally, domain.Name); got != rootapi.CertificateOwn {
		t.Errorf("the row names %q, want the domain's own pair", got)
	}
	if want := []string{"Request certificate from Let's Encrypt", "Write web server configuration of sally.example.org", "Reload web server"}; !slices.Equal(told.phrases, want) {
		t.Errorf("the watcher saw %q, want one job of %q", told.phrases, want)
	}
	if err := fixture.service.RunAlone(ctx, func(context.Context) error { return nil }); err != nil {
		t.Errorf("the server is still held after the job: %v", err)
	}

	fixture.exec("UPDATE domains SET certificate = 'server'")
	fixture.rootService.failures[reloadWebServer] = refusal
	err := fixture.service.ServeOwnPairAfter(ctx, nil, sally, domain.Name, storing(fixture, nil))
	wantFailed(t, err, "The web server did not accept the change.")
	if got := certificateOf(t, fixture, sally, domain.Name); got != rootapi.CertificateServer {
		t.Errorf("after a refused reload the row names %q", got)
	}

	held, release := make(chan struct{}), make(chan struct{})
	go fixture.service.RunAlone(ctx, func(context.Context) error { close(held); <-release; return nil })
	<-held
	err = fixture.service.ServeOwnPairAfter(ctx, nil, sally, domain.Name, storing(fixture, nil))
	close(release)
	wantFailed(t, err, "The server was busy with another change. Try again.")
}

// stepNotes is a watcher that writes down the phrases of the jobs it is told of.
type stepNotes struct {
	phrases []string
}

func (notes *stepNotes) Begin(ctx context.Context, subject string, phrases []string) {
	notes.phrases = append(notes.phrases, phrases...)
}
func (notes *stepNotes) StepStarts(context.Context, int) bool           { return true }
func (notes *stepNotes) StepEnded(context.Context, int, []string, bool) {}
func (notes *stepNotes) End(context.Context, bool)                      {}
