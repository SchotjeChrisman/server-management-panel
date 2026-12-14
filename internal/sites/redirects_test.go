package sites

import (
	"fmt"
	"testing"

	"serverpanel/internal/siterules"
)

func (fixture *fixture) addRedirect(domain, path, destination string, code int) error {
	redirect := Redirect{Path: path, Destination: destination, Code: code}
	return fixture.service.AddRedirect(ctx, fixture.account("alice"), domain, redirect, nil)
}

// Rule: a redirect has a path, a destination and a kind, 301 or 302, and goes into the site
// of its domain; "Delete selected" takes it out by its path.
func TestAddAndDeleteRedirects(t *testing.T) {
	fixture := rowsFixture(t)
	if err := fixture.addRedirect("one.example.org", "/shop", "https://shop.example.net/", 302); err != nil {
		t.Fatal(err)
	}
	if err := fixture.addRedirect("one.example.org", "/blog/*", "https://example.net/news/$1", 301); err != nil {
		t.Fatal(err)
	}
	// The same path on another domain is another redirect.
	if err := fixture.addRedirect("two.example.org", "/shop", "https://shop.example.net/", 301); err != nil {
		t.Fatal(err)
	}
	fixture.wantHangingOn("one.example.org", "redirects=/blog/*>https://example.net/news/$1(301)+/shop>https://shop.example.net/(302)")

	if err := fixture.service.DeleteRedirects(ctx, fixture.account("alice"), "one.example.org", []string{"/blog/*"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantHangingOn("one.example.org", "redirects=/shop>https://shop.example.net/(302)")
	fixture.wantHangingOn("two.example.org", "redirects=/shop>https://shop.example.net/(301)")
}

// Rule: a redirect is refused when its path, destination or kind breaks its rule, when its
// path has a redirect on that domain already, and when it takes the whole site ("/" or "/*")
// to a name the domain answers on itself: the domain, a pointer, either with www., or a
// subdomain. A domain has at most 50.
func TestRedirectRefused(t *testing.T) {
	const loops = "This redirect would send the whole site to itself and never end."
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	if err := fixture.addRedirect("one.example.org", "/shop", "https://shop.example.net/", 302); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.AddPointer(ctx, alice, "one.example.org", Pointer{Name: "one.example.net"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := errorOf(fixture.service.CreateSubdomain(ctx, alice, "one.example.org", "blog", nil)); err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()

	tests := []struct {
		path, destination string
		code              int
		field, says       string
	}{
		{"shop", "https://example.net/", 301, FieldPath, ""},
		{"/shop/", "https://example.net/", 301, FieldPath, ""},
		{"/a/../b", "https://example.net/", 301, FieldPath, ""},
		{`/a"b`, "https://example.net/", 301, FieldPath, ""},
		{"/new", "example.net", 301, FieldDestination, ""},
		{"/new", "https://example.net/${APACHE_RUN_USER}", 301, FieldDestination, ""},
		{"/new", "https://example.net/$1", 301, FieldDestination, ""},
		{"/new/*", "https://example.net/$1/$1", 301, FieldDestination, ""},
		{"/new", "https://example.net/", 303, FieldCode, ""},
		{"/new", "https://example.net/", 0, FieldCode, ""},
		{"/shop", "https://example.net/", 301, FieldPath, "This path has a redirect already."},
		{"/", "https://one.example.org/", 301, FieldDestination, loops},
		{"/*", "http://www.one.example.org/$1", 301, FieldDestination, loops},
		{"/", "https://one.example.net/", 301, FieldDestination, loops},
		{"/", "https://www.one.example.net:8443/x", 301, FieldDestination, loops},
		{"/", "https://blog.one.example.org/", 301, FieldDestination, loops},
	}
	for _, test := range tests {
		err := fixture.addRedirect("one.example.org", test.path, test.destination, test.code)
		if test.says == "" {
			wantRefusedAtField(t, err, test.field)
			continue
		}
		wantRefusedAt(t, err, test.field, test.says)
	}
	fixture.wantAsked()

	// Only a redirect of the whole site can never end, and only on the domain that has the name.
	if err := fixture.addRedirect("one.example.org", "/old", "https://one.example.org/new", 301); err != nil {
		t.Errorf("a redirect of one path to the domain itself: %v", err)
	}
	if err := fixture.addRedirect("two.example.org", "/", "https://one.example.org/", 301); err != nil {
		t.Errorf("a redirect of the whole site to another domain: %v", err)
	}

	for number := range siterules.MaxRedirects - 1 {
		fixture.exec("INSERT INTO redirects (domain, path, destination, code) VALUES ('two.example.org', ?, 'https://example.net/', 301)", fmt.Sprintf("/r%d", number))
	}
	wantRefusedAt(t, fixture.addRedirect("two.example.org", "/onemore", "https://example.net/", 301), FieldPath, "A domain has at most 50 redirects.")
}

// Rule: the other way round, a domain whose whole site is redirected to a name gets neither a
// pointer nor a subdomain of that name: its site would answer on a name it sends itself to.
func TestANameTheWholeSiteIsRedirectedToCannotBeAdded(t *testing.T) {
	const says = "A redirect sends the whole site of this domain to this name. Delete that redirect first."
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	if err := fixture.addRedirect("one.example.org", "/", "https://www.one.example.net/", 301); err != nil {
		t.Fatal(err)
	}
	if err := fixture.addRedirect("two.example.org", "/*", "https://blog.two.example.org/$1", 301); err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()

	err := fixture.service.AddPointer(ctx, alice, "one.example.org", Pointer{Name: "one.example.net", Alias: true}, nil)
	wantRefusedAt(t, err, FieldPointer, says)
	wantRefusedAt(t, errorOf(fixture.service.CreateSubdomain(ctx, alice, "two.example.org", "blog", nil)), FieldSubdomain, says)
	fixture.wantAsked()

	if err := fixture.service.AddPointer(ctx, alice, "two.example.org", Pointer{Name: "one.example.net", Alias: true}, nil); err != nil {
		t.Errorf("the name as a pointer of a domain that is not redirected to it: %v", err)
	}
}
