package checks

import (
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/monitorrules"
)

// Rule: a user's check asks a name of its own domain without a port; another account's domain, a
// name that is no site, a port, a host field and any kind but a Web page are refused.
func TestUserChecksAskTheirOwnSiteOnly(t *testing.T) {
	fixture := newFixture(t)
	fixture.addSite("alice", "alice.test")
	fixture.addSite("bobby", "bobby.test")
	alice := Owner{Username: "alice", Domain: "alice.test"}

	fixture.add(alice, monitorrules.KindWeb, webForm("Home", "https://www.alice.test/"))
	for _, address := range []string{"https://bobby.test/", "https://elsewhere.example/", "https://alice.test:8443/"} {
		if _, err := fixture.service.Add(ctx, alice, monitorrules.KindWeb, webForm("Other", address)); !isRefusedAt(err, FieldAddress) {
			t.Errorf("a user's check of %s: %v, want a refusal at the address", address, err)
		}
	}
	withHost := webForm("Host", "https://alice.test/")
	withHost.Set(FieldHost, "127.0.0.1")
	if _, err := fixture.service.Add(ctx, alice, monitorrules.KindWeb, withHost); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a user's form with a host field: %v, want not allowed", err)
	}
	port := url.Values{FieldName: {"Port"}, FieldEvery: {"60"}, FieldSeconds: {"10"}, FieldFailures: {"2"}, FieldHost: {"alice.test"}, FieldPort: {"22"}}
	if _, err := fixture.service.Add(ctx, alice, monitorrules.KindPort, port); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a user's Port check: %v, want not allowed", err)
	}
}

// Rule: an admin's Web page check of a site of this server takes no port, as the site is asked
// on 80 or 443; one of another host may name a port.
func TestAdminChecksOfSitesTakeNoPort(t *testing.T) {
	fixture := newFixture(t)
	fixture.addSite("alice", "alice.test")
	if _, err := fixture.service.Add(ctx, Owner{}, monitorrules.KindWeb, webForm("Site", "http://alice.test:8080/")); !isRefusedAt(err, FieldAddress) {
		t.Errorf("an admin's check of a site with a port: %v, want a refusal at the address", err)
	}
	fixture.add(Owner{}, monitorrules.KindWeb, webForm("Other", "https://shop.example.org:8443/health"))
}

// Rule: a Port, a Ping and a DNS form with a Web page's fields, or with those of another kind,
// is refused as a whole.
func TestFormsWithFieldsOfAnotherKindAreRefused(t *testing.T) {
	fixture := newFixture(t)
	shared := url.Values{FieldName: {"Mixed"}, FieldEvery: {"60"}, FieldSeconds: {"10"}, FieldFailures: {"2"}}
	for kind, own := range map[monitorrules.Kind]url.Values{
		monitorrules.KindPort: {FieldHost: {"mail.example.com"}, FieldPort: {"25"}},
		monitorrules.KindPing: {FieldHost: {"mail.example.com"}},
		monitorrules.KindDNS:  {FieldRecordName: {"example.com"}, FieldRecordType: {"MX"}},
	} {
		typed := url.Values{FieldAddress: {"https://shop.example.org/"}}
		for name, values := range shared {
			typed[name] = values
		}
		for name, values := range own {
			typed[name] = values
		}
		if _, err := fixture.service.Add(ctx, Owner{}, kind, typed); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("a %s form with an address: %v, want not allowed", kind, err)
		}
	}
	web := webForm("Mixed", "https://shop.example.org/")
	web.Set(FieldRecordType, "MX")
	if _, err := fixture.service.Add(ctx, Owner{}, monitorrules.KindWeb, web); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a Web page form with a record type: %v, want not allowed", err)
	}
}

// Rule: every field another kind has, a Web page's scheme and path included, refuses a form on
// add and on edit, at Admin and at User level, and nothing is stored.
func TestEveryFieldOfAnotherKindIsRefusedOnAddAndEdit(t *testing.T) {
	fixture := newFixture(t)
	fixture.addSite("alice", "alice.test")
	shared := url.Values{FieldName: {"Mixed"}, FieldEvery: {"60"}, FieldSeconds: {"10"}, FieldFailures: {"2"}}
	ownFields := map[monitorrules.Kind]url.Values{
		monitorrules.KindWeb:  {FieldAddress: {"https://shop.example.org/"}, FieldExpectedStatus: {"200"}},
		monitorrules.KindPort: {FieldHost: {"mail.example.com"}, FieldPort: {"25"}},
		monitorrules.KindPing: {FieldHost: {"mail.example.com"}},
		monitorrules.KindDNS:  {FieldRecordName: {"example.com"}, FieldRecordType: {"MX"}},
	}
	fieldsOf := map[monitorrules.Kind][]string{
		monitorrules.KindWeb:  {FieldAddress, FieldExpectedStatus, FieldPageText, FieldCertificate, partScheme, partPath},
		monitorrules.KindPort: {FieldHost, FieldPort},
		monitorrules.KindPing: {FieldHost},
		monitorrules.KindDNS:  {FieldRecordName, FieldRecordType, FieldExpected},
	}
	formOf := func(kind monitorrules.Kind, extra string) url.Values {
		typed := url.Values{extra: {"/x"}}
		for _, fields := range []url.Values{shared, ownFields[kind]} {
			for name, values := range fields {
				typed[name] = values
			}
		}
		return typed
	}
	userCheck := fixture.add(Owner{Username: "alice", Domain: "alice.test"}, monitorrules.KindWeb, webForm("Home", "https://alice.test/"))
	for kind := range ownFields {
		stored := fixture.add(Owner{}, kind, formOf(kind, "unknown"))
		for otherKind, fields := range fieldsOf {
			for _, field := range fields {
				if slices.Contains(fieldsOf[kind], field) {
					continue
				}
				if _, err := fixture.service.Add(ctx, Owner{}, kind, formOf(kind, field)); !errors.Is(err, accounts.ErrNotAllowed) {
					t.Errorf("adding a %s check with %s's field %s: %v, want not allowed", kind, otherKind, field, err)
				}
				if _, err := fixture.service.Save(ctx, stored, formOf(kind, field)); !errors.Is(err, accounts.ErrNotAllowed) {
					t.Errorf("editing a %s check with %s's field %s: %v, want not allowed", kind, otherKind, field, err)
				}
				if kind != monitorrules.KindWeb {
					continue
				}
				userForm := webForm("Home", "https://alice.test/")
				userForm.Set(field, "/x")
				if _, err := fixture.service.Add(ctx, userCheck.Owner, kind, userForm); !errors.Is(err, accounts.ErrNotAllowed) {
					t.Errorf("a user adding a Web page check with %s's field %s: %v, want not allowed", otherKind, field, err)
				}
				if _, err := fixture.service.Save(ctx, userCheck, userForm); !errors.Is(err, accounts.ErrNotAllowed) {
					t.Errorf("a user editing a Web page check with %s's field %s: %v, want not allowed", otherKind, field, err)
				}
			}
		}
	}
	if rows := fixture.rowsOf("SELECT COUNT(*) FROM checks"); rows[0] != "5" {
		t.Errorf("checks stored: %v, want the 5 allowed ones", rows)
	}
}

// Rule: each kind's fields keep their rules, the panel's own name is never a host, and a Ping
// check is refused where the server lets the panel ping nothing.
func TestCheckFieldsKeepTheirRules(t *testing.T) {
	fixture := newFixture(t)
	shared := func(values url.Values) url.Values {
		values.Set(FieldName, "Check")
		values.Set(FieldEvery, "60")
		values.Set(FieldSeconds, "10")
		values.Set(FieldFailures, "2")
		return values
	}
	for _, example := range []struct {
		kind  monitorrules.Kind
		typed url.Values
		field string
	}{
		{monitorrules.KindPort, url.Values{FieldHost: {"127.0.0.1"}, FieldPort: {"25"}}, FieldHost},
		{monitorrules.KindPort, url.Values{FieldHost: {panelName}, FieldPort: {"25"}}, FieldHost},
		{monitorrules.KindPort, url.Values{FieldHost: {"mail.example.com"}, FieldPort: {"65536"}}, FieldPort},
		{monitorrules.KindPing, url.Values{FieldHost: {"[::1]"}}, FieldHost},
		{monitorrules.KindDNS, url.Values{FieldRecordName: {"example.com"}, FieldRecordType: {"SRV"}}, FieldRecordType},
		{monitorrules.KindDNS, url.Values{FieldRecordName: {"example.com."}, FieldRecordType: {"A"}}, FieldRecordName},
		{monitorrules.KindWeb, url.Values{FieldAddress: {"https://" + panelName + "/"}, FieldExpectedStatus: {"200"}}, FieldAddress},
		{monitorrules.KindWeb, url.Values{FieldAddress: {"https://shop.example.org/"}, FieldExpectedStatus: {"600"}}, FieldExpectedStatus},
	} {
		if _, err := fixture.service.Add(ctx, Owner{}, example.kind, shared(example.typed)); !isRefusedAt(err, example.field) {
			t.Errorf("%s %v: %v, want a refusal at %s", example.kind, example.typed, err, example.field)
		}
	}
	every := webForm("Check", "https://shop.example.org/")
	every.Set(FieldEvery, "120")
	if _, err := fixture.service.Add(ctx, Owner{}, monitorrules.KindWeb, every); !isRefusedAt(err, FieldEvery) {
		t.Errorf("every 120 seconds: %v, want a refusal at Every", err)
	}

	fixture.network.mayPing = false
	_, err := fixture.service.Add(ctx, Owner{}, monitorrules.KindPing, shared(url.Values{FieldHost: {"mail.example.com"}}))
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Message != pingRefusal {
		t.Errorf("a Ping check where pinging is refused: %v, want %q", err, pingRefusal)
	}
}

// Rule: Admin level makes at most 100 checks, and a user at most 5 for one domain.
func TestChecksStayWithinTheirCaps(t *testing.T) {
	fixture := newFixture(t)
	for number := range monitorrules.MaxAdminChecks {
		fixture.add(Owner{}, monitorrules.KindWeb, webForm(numbered("Check ", number), "https://shop.example.org/"))
	}
	if _, err := fixture.service.Add(ctx, Owner{}, monitorrules.KindWeb, webForm("One more", "https://shop.example.org/")); !isRefusedAt(err, "") {
		t.Errorf("the 101st check of Admin level: %v, want a refusal", err)
	}

	fixture.addSite("alice", "alice.test")
	fixture.addSite("alice", "second.test")
	alice := Owner{Username: "alice", Domain: "alice.test"}
	for number := range monitorrules.MaxChecksPerDomain {
		fixture.add(alice, monitorrules.KindWeb, webForm(numbered("Page ", number), "https://alice.test/"))
	}
	if _, err := fixture.service.Add(ctx, alice, monitorrules.KindWeb, webForm("Sixth", "https://alice.test/")); !isRefusedAt(err, "") {
		t.Errorf("the sixth check of a domain: %v, want a refusal", err)
	}
	fixture.add(Owner{Username: "alice", Domain: "second.test"}, monitorrules.KindWeb, webForm("Other domain", "https://second.test/"))
}

// Rule: a check is saved with its kind and owner kept; pausing ends its outage and counts it as
// neither up nor down; delete takes its runs and outages along.
func TestSavePauseAndDelete(t *testing.T) {
	fixture := newFixture(t)
	fixture.network.answers["shop.example.org"] = [][]netip.Addr{{publicAddress}}
	fixture.network.dialErr = errors.New("unreachable")
	check := fixture.add(Owner{}, monitorrules.KindWeb, webForm("Shop", "https://shop.example.org/"))
	fixture.run(check)
	fixture.run(fixture.reread(check))
	if !fixture.reread(check).IsDown() {
		t.Fatal("the check is not down after 2 failures")
	}

	changed := webForm("Shop checkout", "https://shop.example.org/checkout")
	saved, err := fixture.service.Save(ctx, fixture.reread(check), changed)
	if err != nil {
		t.Fatal(err)
	}
	if stored := fixture.reread(check); stored.Name != "Shop checkout" || stored.Address.Path != "/checkout" || stored.Kind != monitorrules.KindWeb || saved.Number != check.Number {
		t.Errorf("saved %+v", stored)
	}

	paused, err := fixture.service.SwitchPause(ctx, fixture.reread(check))
	if err != nil {
		t.Fatal(err)
	}
	figures, err := fixture.service.FiguresOf(ctx, []Check{paused})
	if err != nil {
		t.Fatal(err)
	}
	if stored := fixture.reread(check); !stored.IsPaused || stored.IsDown() || figures[0].Outages[0].IsOpen() {
		t.Errorf("paused: %+v with outages %+v, want paused, not down and the outage ended", stored, figures[0].Outages)
	}
	if err := fixture.service.Delete(ctx, paused); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.Numbered(ctx, check.Number); !errors.Is(err, ErrNoCheck) {
		t.Errorf("the deleted check: %v", err)
	}
	var left int
	fixture.service.database.QueryRow("SELECT (SELECT COUNT(*) FROM check_runs) + (SELECT COUNT(*) FROM check_outages)").Scan(&left)
	if left != 0 {
		t.Errorf("%d runs and outages are left of the deleted check", left)
	}
}
