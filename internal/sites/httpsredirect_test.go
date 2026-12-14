package sites

import (
	"errors"
	"fmt"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

func addHTTPSRedirect(fixture *fixture, owner accounts.Account, domain string, code int) error {
	redirect := Redirect{Path: HTTPSRedirectPath, Destination: HTTPSRedirectDestination, Code: code}
	return fixture.service.AddRedirect(ctx, owner, domain, redirect, nil)
}

func httpsRedirectOf(t *testing.T, fixture *fixture, owner accounts.Account, name string) int {
	t.Helper()
	domain, err := fixture.service.Finished(ctx, owner, name)
	if err != nil {
		t.Fatal(err)
	}
	return domain.HTTPSRedirect
}

const sallySite = "site sally.example.org of sally on " + sharedAddress

// Rule: the row http://* to https://* with 301 or 302 is taken only for a domain of an account
// with SSL that serves a pair of its own; the site is then written with the redirect, and
// "Delete selected" takes it out again by its path.
func TestTheRowToHTTPSNeedsSSLAndAPairOfItsOwn(t *testing.T) {
	fixture, sally, domain := withSSLAccount(t)
	fixture.forgetAsked()

	wantRefusedAt(t, addHTTPSRedirect(fixture, sally, domain.Name, 301), FieldPath, "Choose a certificate for this domain first.")
	fixture.exec("UPDATE domains SET certificate = 'own' WHERE name = ?", domain.Name)
	wantRefusedAtField(t, addHTTPSRedirect(fixture, sally, domain.Name, 303), FieldCode)
	withoutSSL := sally
	withoutSSL.Limits.SSL = false
	wantRefusedAt(t, addHTTPSRedirect(fixture, withoutSSL, domain.Name, 301), FieldPath, "This account has no SSL.")
	fixture.wantAsked()

	if err := addHTTPSRedirect(fixture, sally, domain.Name, 302); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(sallySite+" ssl:own https:302 subdomains=blog pointers=sally.example.net(alias)", "reload-web")
	if code := httpsRedirectOf(t, fixture, sally, domain.Name); code != 302 {
		t.Errorf("the row holds %d, want 302", code)
	}
	wantRefusedAt(t, addHTTPSRedirect(fixture, sally, domain.Name, 301), FieldPath, "This path has a redirect already.")

	fixture.forgetAsked()
	if err := fixture.service.DeleteRedirects(ctx, sally, domain.Name, []string{HTTPSRedirectPath}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(sallySite+" ssl:own subdomains=blog pointers=sally.example.net(alias)", "reload-web")
	if code := httpsRedirectOf(t, fixture, sally, domain.Name); code != 0 {
		t.Errorf("after the delete the row holds %d", code)
	}
	err := fixture.service.DeleteRedirects(ctx, sally, domain.Name, []string{HTTPSRedirectPath}, nil)
	if !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("deleting a row to https that is not there: %v, want not allowed", err)
	}
}

// Rule: either text of the row to https beside anything else is refused by the rules of a path
// or a destination.
func TestEveryNearMissOfTheRowToHTTPSIsRefused(t *testing.T) {
	fixture, sally, domain := withSSLAccount(t)
	fixture.exec("UPDATE domains SET certificate = 'own' WHERE name = ?", domain.Name)
	fixture.forgetAsked()
	tests := []struct{ path, destination, field string }{
		{HTTPSRedirectPath, "https://sally.example.net/", FieldPath},
		{HTTPSRedirectPath, "https://*/", FieldPath},
		{HTTPSRedirectPath, "http://*", FieldPath},
		{"/", HTTPSRedirectDestination, FieldDestination},
		{"/*", HTTPSRedirectDestination, FieldDestination},
		{"http://*/", HTTPSRedirectDestination, FieldPath},
		{"HTTP://*", HTTPSRedirectDestination, FieldPath},
		{"https://*", HTTPSRedirectDestination, FieldPath},
		{" http://*", HTTPSRedirectDestination, FieldPath},
		{HTTPSRedirectPath, "HTTPS://*", FieldPath},
		{HTTPSRedirectPath, "https://* ", FieldPath},
	}
	for _, test := range tests {
		err := fixture.service.AddRedirect(ctx, sally, domain.Name, Redirect{Path: test.path, Destination: test.destination, Code: 301}, nil)
		wantRefusedAtField(t, err, test.field)
	}
	fixture.wantAsked()
}

// Rule: the row to https counts against the cap of 50 redirects, both ways.
func TestTheRowToHTTPSCountsAgainstTheCap(t *testing.T) {
	fixture, sally, domain := withSSLAccount(t)
	fixture.exec("UPDATE domains SET certificate = 'own' WHERE name = ?", domain.Name)
	for number := range siterules.MaxRedirects - 1 {
		fixture.exec("INSERT INTO redirects (domain, path, destination, code) VALUES (?, ?, 'https://example.net/', 301)", domain.Name, fmt.Sprintf("/r%d", number))
	}
	if err := addHTTPSRedirect(fixture, sally, domain.Name, 301); err != nil {
		t.Fatal(err)
	}
	err := fixture.service.AddRedirect(ctx, sally, domain.Name, Redirect{Path: "/onemore", Destination: "https://example.net/", Code: 301}, nil)
	wantRefusedAt(t, err, FieldPath, "A domain has at most 50 redirects.")

	fixture.exec("UPDATE domains SET https_redirect = 0 WHERE name = ?", domain.Name)
	fixture.exec("INSERT INTO redirects (domain, path, destination, code) VALUES (?, '/last', 'https://example.net/', 301)", domain.Name)
	wantRefusedAt(t, addHTTPSRedirect(fixture, sally, domain.Name, 301), FieldPath, "A domain has at most 50 redirects.")
}

// Rule: the row to https is sent to the root service only while the domain is served on port 443
// with a pair of its own; for an account that lost the SSL limit it stays and does nothing.
func TestTheRowToHTTPSIsWrittenOnlyForAnOwnPairWithSSL(t *testing.T) {
	fixture, _, domain := withSSLAccount(t)
	fixture.exec("UPDATE domains SET certificate = 'own', https_redirect = 301 WHERE name = ?", domain.Name)
	fixture.setLimits("sally", accounts.Limits{Domains: accounts.Limit{Value: 2}})
	withoutSSL := fixture.account("sally")
	fixture.forgetAsked()

	redirect := Redirect{Path: "/old", Destination: "https://example.net/", Code: 301}
	if err := fixture.service.AddRedirect(ctx, withoutSSL, domain.Name, redirect, nil); err != nil {
		t.Fatal(err)
	}

	fixture.wantAsked(sallySite+" subdomains=blog pointers=sally.example.net(alias) redirects=/old>https://example.net/(301)", "reload-web")
	if code := httpsRedirectOf(t, fixture, withoutSSL, domain.Name); code != 301 {
		t.Errorf("the row holds %d, want it kept", code)
	}
}

// Rule: every pair stored for a domain with the row to https writes the site anew, since the
// names the new pair covers decide which names go to https.
func TestChangePairWritesTheSiteAgainForTheRowToHTTPS(t *testing.T) {
	fixture, sally, domain := withSSLAccount(t)
	fixture.exec("UPDATE domains SET certificate = 'own', https_redirect = 301 WHERE name = ?", domain.Name)
	owning, err := fixture.service.Finished(ctx, sally, domain.Name)
	if err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()

	if err := fixture.service.ChangePair(ctx, nil, owning, rootapi.CertificateOwn, storing(fixture, nil), nil); err != nil {
		t.Fatal(err)
	}

	fixture.wantAsked("store", sallySite+" ssl:own https:301 subdomains=blog pointers=sally.example.net(alias)", "reload-web")
}
