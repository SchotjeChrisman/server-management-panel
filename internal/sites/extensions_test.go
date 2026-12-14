package sites

import (
	"fmt"
	"slices"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/siterules"
)

// Rule: a mime type row is a type and its extensions, typed with single spaces between them,
// and goes into the site of its domain; "Delete selected" takes it out by its type.
func TestAddAndDeleteMimeTypes(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	if err := fixture.service.AddMimeType(ctx, alice, "one.example.org", "text/calendar", "ics", nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.AddMimeType(ctx, alice, "one.example.org", "application/x-custom", "abc xyz", nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantHangingOn("one.example.org", "mime=application/x-custom:abc,xyz+text/calendar:ics")

	if err := fixture.service.DeleteMimeTypes(ctx, alice, "one.example.org", []string{"text/calendar"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantHangingOn("one.example.org", "mime=application/x-custom:abc,xyz")
}

// Rule: a mime type is refused when the type or the extensions break their rules (Apache's
// internal types among them), when the domain has the type already, when one of the extensions
// stands in another mime type of the domain, and beyond 30 mime types.
func TestMimeTypeRefused(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	add := func(domain, mimeType, extensions string) error {
		return fixture.service.AddMimeType(ctx, alice, domain, mimeType, extensions, nil)
	}
	if err := add("one.example.org", "text/calendar", "ics cal"); err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()

	tests := []struct {
		mimeType, extensions, field, says string
	}{
		{"calendar", "abc", FieldMimeType, ""},
		{"application/x-httpd-cgi", "abc", FieldMimeType, ""},
		{"text/x-server-parsed-html", "abc", FieldMimeType, ""},
		{"httpd/unix-directory", "abc", FieldMimeType, ""},
		{"proxy:unix:/run/php/x.sock|fcgi://localhost", "abc", FieldMimeType, ""},
		{"text/x-one", "", FieldExtensions, ""},
		{"text/x-one", ".abc", FieldExtensions, ""},
		{"text/x-one", "abc  xyz", FieldExtensions, ""},
		{"text/x-one", "abc abc", FieldExtensions, ""},
		{"text/x-one", "a b c d e f g h i j k", FieldExtensions, ""},
		{"text/calendar", "abc", FieldMimeType, "This domain has this mime type already."},
		{"text/x-one", "abc cal", FieldExtensions, "The extension cal has a mime type already."},
	}
	for _, test := range tests {
		err := add("one.example.org", test.mimeType, test.extensions)
		if test.says == "" {
			wantRefusedAtField(t, err, test.field)
			continue
		}
		wantRefusedAt(t, err, test.field, test.says)
	}
	fixture.wantAsked()

	// What one domain has is free on another.
	if err := add("two.example.org", "text/calendar", "ics cal"); err != nil {
		t.Errorf("the type and extensions of another domain: %v", err)
	}
	for number := range siterules.MaxMimeTypes - 1 {
		fixture.exec("INSERT INTO mime_types (domain, type, extensions) VALUES ('two.example.org', ?, ?)", fmt.Sprintf("text/x-%d", number), fmt.Sprintf("e%d", number))
	}
	wantRefusedAt(t, add("two.example.org", "text/x-onemore", "abc"), FieldMimeType, "A domain has at most 30 mime types.")
}

// Rule: a handler is cgi-script or server-parsed and nothing else, cgi-script only for an
// account whose limits have CGI; the extension php is refused; a domain has a handler once,
// and an extension once among its handlers, whatever its mime types hold.
func TestHandlers(t *testing.T) {
	fixture := rowsFixture(t)
	alan, alice := fixture.account("alan"), fixture.account("alice")
	add := func(owner accounts.Account, domain, handler, extensions string) error {
		return fixture.service.AddHandler(ctx, owner, domain, handler, extensions, nil)
	}
	if err := fixture.service.AddMimeType(ctx, alan, "alan.example.org", "text/x-script", "cgi", nil); err != nil {
		t.Fatal(err)
	}
	if err := add(alan, "alan.example.org", "cgi-script", "cgi pl"); err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()

	tests := []struct {
		handler, extensions, field, says string
	}{
		{"proxy:unix:/run/php/panel-one.example.org.sock|fcgi://localhost", "txt", FieldHandler, "Choose one from the list."},
		{"type-map", "var", FieldHandler, "Choose one from the list."},
		{"", "var", FieldHandler, "Choose one from the list."},
		{"server-parsed", "php", FieldExtensions, "Leave out php: PHP files are run by PHP."},
		{"server-parsed", "shtml  html", FieldExtensions, ""},
		{"server-parsed", "", FieldExtensions, ""},
		{"cgi-script", "sh", FieldHandler, "This domain has this handler already. Delete it to give it other extensions."},
		{"server-parsed", "shtml pl", FieldExtensions, "The extension pl has a handler already."},
	}
	for _, test := range tests {
		err := add(alan, "alan.example.org", test.handler, test.extensions)
		if test.says == "" {
			wantRefusedAtField(t, err, test.field)
			continue
		}
		wantRefusedAt(t, err, test.field, test.says)
	}
	wantRefusedAt(t, add(alice, "one.example.org", "cgi-script", "cgi"), FieldHandler, "CGI is switched off for this account.")
	fixture.wantAsked()

	if err := add(alan, "alan.example.org", "server-parsed", "shtml"); err != nil {
		t.Fatal(err)
	}
	fixture.wantHangingOn("alan.example.org", "mime=text/x-script:cgi handlers=cgi-script:cgi,pl+server-parsed:shtml")
	if err := fixture.service.DeleteHandlers(ctx, alan, "alan.example.org", []string{"server-parsed"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantHangingOn("alan.example.org", "mime=text/x-script:cgi handlers=cgi-script:cgi,pl")

	if offered := HandlersFor(alan); !slices.Equal(offered, []string{"cgi-script", "server-parsed"}) {
		t.Errorf("an account with CGI is offered %v", offered)
	}
	if offered := HandlersFor(alice); !slices.Equal(offered, []string{"server-parsed"}) {
		t.Errorf("an account without CGI is offered %v", offered)
	}
}

// Rule: without the CGI tick in the account's limits, stored cgi-script rows are not written:
// they stay in the list and come back with the tick.
func TestStoredCGIRowsAreLeftOutWithoutCGI(t *testing.T) {
	fixture := rowsFixture(t)
	alan := fixture.account("alan")
	for handler, extensions := range map[string]string{"cgi-script": "cgi", "server-parsed": "shtml"} {
		if err := fixture.service.AddHandler(ctx, alan, "alan.example.org", handler, extensions, nil); err != nil {
			t.Fatal(err)
		}
	}
	withCGI := alan.Limits
	withoutCGI := withCGI
	withoutCGI.CGI = false

	fixture.setLimits("alan", withoutCGI)
	fixture.forgetAsked()
	if err := fixture.service.WriteSitesOf(ctx, "alan"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("site alan.example.org of alan on "+sharedAddress+" handlers=server-parsed:shtml", "reload-web")
	handlers, err := fixture.service.Handlers(ctx, "alan.example.org")
	if err != nil || len(handlers) != 2 {
		t.Errorf("the stored handlers are %v (%v), want both rows kept", handlers, err)
	}

	fixture.setLimits("alan", withCGI)
	fixture.wantHangingOn("alan.example.org", "handlers=cgi-script:cgi+server-parsed:shtml")
}
