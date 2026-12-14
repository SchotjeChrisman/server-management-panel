package sites

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
)

var ctx = context.Background()

// Rule: a new domain is made in this order: folders, zone, name server reloaded, PHP pool, PHP
// reloaded, site, web server reloaded. The row is not finished until the last step is done, and a new domain starts with
// the PHP settings of a fresh install, on the address of its account, with CGI and SSL as the
// limits say and the server's certificate.
func TestAddMakesTheSiteStepByStep(t *testing.T) {
	fixture := newFixture(t)
	if err := fixture.service.Add(ctx, fixture.account("alan"), "alan.example.org", nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"folders alan.example.org of alan",
		"zones alan.example.org",
		"reload-names",
		"pool alan.example.org of alan 256/64/60 opcache=true errors=false",
		"reload-php",
		"site alan.example.org of alan on "+sharedAddress+" cgi",
		"reload-web",
	)
	fixture.wantRows("alan.example.org of alan")

	// alice has no CGI, an admin answers on the server's address and has SSL.
	fixture.add("alice", "alice.example.org")
	fixture.forgetAsked()
	if err := fixture.service.Add(ctx, fixture.account("boss"), "boss.example.org", nil); err != nil {
		t.Fatal(err)
	}
	if asked := fixture.asked(); !strings.Contains(asked, "site boss.example.org of boss on "+serverAddress+" cgi ssl:server") {
		t.Errorf("the site of an admin was asked as %q", asked)
	}
}

// Rule: when a step fails, the domain stays not finished, nothing after that step is asked, and
// its site and pool are taken off the server again so that it is never served; its folder stays.
// The page gets a fixed sentence, or the root service's own reason for a field it refused; its
// output goes to the error for the log and never into the sentence. A domain that is not
// finished can only be deleted.
func TestAddStopsAtTheStepThatFails(t *testing.T) {
	steps := []string{makeFolders, writeZones, reloadNameServer, writePool, reloadPHP, writeSite, reloadWebServer}
	refusalSays := map[string]string{
		makeFolders:      "The server refused: the root service says no.",
		writeZones:       "The server refused: the root service says no.",
		reloadNameServer: "The name server did not accept the change.",
		writePool:        "The server refused: the root service says no.",
		reloadPHP:        "PHP did not accept the change.",
		writeSite:        "The server refused: the root service says no.",
		reloadWebServer:  "The web server did not accept the change.",
	}
	for position, failing := range steps {
		for _, failure := range []error{refusal, notAnswered} {
			fixture := newFixture(t)
			fixture.rootService.failures[failing] = failure
			fixture.rootService.output = []string{outputOfTest}

			err := fixture.service.Add(ctx, fixture.account("alice"), "alice.example.org", nil)
			want := refusalSays[failing]
			if failure == notAnswered {
				want = "The server gave no answer."
			}
			wantFailed(t, err, want)
			var failed *FailedError
			if errors.As(err, &failed) && strings.Contains(failed.Reason, "secret.example.net") {
				t.Errorf("%s: the sentence for the page carries the root service's output: %q", failing, failed.Reason)
			}
			if err == nil || !strings.Contains(err.Error(), outputOfTest) {
				t.Errorf("%s: the error for the log is %q, want the root service's output in it", failing, err)
			}
			fixture.wantRows("alice.example.org of alice not finished")
			asked := fixture.rootService.asked
			if len(asked) != position+1+len(takenOff) || !slices.Equal(asked[position+1:], takenOff) {
				t.Errorf("%s failed, and the root service was asked %q, want the steps up to it and then %q", failing, asked, takenOff)
			}

			fixture.rootService.failures = map[string]error{}
			var refused *accounts.FieldError
			if err := fixture.service.Suspend(ctx, fixture.account("alice"), []string{"alice.example.org"}, nil); !errors.As(err, &refused) {
				t.Errorf("suspending a domain that is not finished: %v, want a refusal", err)
			}
			fixture.wantRows("alice.example.org of alice not finished")
			if err := fixture.service.Delete(ctx, fixture.account("alice"), []string{"alice.example.org"}, nil); err != nil {
				t.Errorf("deleting a domain that is not finished: %v", err)
			}
			fixture.wantRows("")
		}
	}
}

// Rule: a name is answered by one site, and the names above and under a domain stay with the
// account that has it. The panel's own names are taken. A refused name writes nothing and asks
// the root service nothing, and its message names no domain of another account.
func TestNamesThatCollide(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "alice.example.org")
	fixture.add("webhaus", "shop.webhaus.example")
	// The panel keeps answering on its previous name beside the new one.
	fixture.saveServerCard("new.example.net", "3")
	const (
		onServer       = "This domain is on the server already."
		ofAnother      = "This name belongs with a domain of another account."
		ofThePanel     = "The panel itself answers on this name."
		labelsAndChars = "Give a name such as example.com"
		withoutWWW     = "Leave out www. in front"
	)
	tests := []struct {
		username, name string
		says           string // empty: the domain is added
	}{
		{"alan", "alice.example.org", onServer},
		{"alice", "alice.example.org", onServer},
		{"alan", "blog.alice.example.org", ofAnother},
		{"alan", "deep.blog.alice.example.org", ofAnother},
		{"alan", "webhaus.example", ofAnother},
		{"alan", "new.example.net", ofThePanel},
		{"alan", panelHostname, ofThePanel},
		{"alan", "Alan.example.org", labelsAndChars},
		{"alan", "https://alan.example.org", labelsAndChars},
		{"alan", "", labelsAndChars},
		{"alan", "www.alan.example.org", withoutWWW},
		// The names under an account's own domain are its own, and a name that only looks alike
		// belongs with nothing.
		{"alice", "blog.alice.example.org", ""},
		{"alan", "malice.example.org", ""},
		{"webhaus", "example.com", ""},
	}
	for _, test := range tests {
		before := fixture.rows()
		err := fixture.service.Add(ctx, fixture.account(test.username), test.name, nil)
		if test.says == "" {
			if err != nil {
				t.Errorf("%s adds %q: %v, want it added", test.username, test.name, err)
			}
			continue
		}
		var refused *accounts.FieldError
		if !errors.As(err, &refused) || refused.Field != FieldDomain || !strings.HasPrefix(refused.Message, test.says) {
			t.Errorf("%s adds %q: %v, want a refusal at the domain field that starts with %q", test.username, test.name, err, test.says)
			continue
		}
		for _, foreign := range []string{"alice.example.org", "webhaus.example"} {
			if test.name != foreign && strings.Contains(refused.Message, foreign) {
				t.Errorf("%s adds %q: the message names %s: %q", test.username, test.name, foreign, refused.Message)
			}
		}
		if fixture.rows() != before {
			t.Errorf("%s adds %q: refused, but the table changed to %q", test.username, test.name, fixture.rows())
		}
	}
}

// Rule: the www form of a name is the same site: a domain whose www form the panel or another
// site answers on is refused.
func TestWWWFormsCollide(t *testing.T) {
	existing := newHosted([]Domain{{Name: "www.shop.example.org", Username: "alice"}}, nil, nil)
	if err := checkName("shop.example.org", "alan", FieldDomain, existing, nil); err == nil {
		t.Error("shop.example.org was taken beside a site that answers on www.shop.example.org")
	}
	if err := checkName("panel.example.net", "alan", FieldDomain, hosted{}, []string{"www.panel.example.net"}); err == nil {
		t.Error("panel.example.net was taken while the panel answers on www.panel.example.net")
	}
	if err := checkName("other.example.org", "alan", FieldDomain, existing, []string{"www.panel.example.net"}); err != nil {
		t.Errorf("a name that collides with nothing was refused: %v", err)
	}
}

// Rule: an account's domains, unfinished ones included, count against its Domains limit, and
// those of a user also against the limit of the account that created it, with that account's
// own domains and those of its other users. A limit without a number refuses nothing.
func TestLimits(t *testing.T) {
	const (
		ofAccount  = "This account has as many domains as its limit allows."
		ofReseller = "The reseller of this account has as many domains as its limit allows."
	)
	fixture := newFixture(t)
	// alice may have 2, alan 2 and hostco 3 with those of its users.
	fixture.add("alice", "one.example.org")
	fixture.rootService.failures[makeFolders] = notAnswered
	if err := fixture.service.Add(ctx, fixture.account("alice"), "two.example.org", nil); err == nil {
		t.Fatal("the second domain was to stay not finished")
	}
	fixture.rootService.failures = map[string]error{}
	wantRefused(t, fixture.service.Add(ctx, fixture.account("alice"), "three.example.org", nil), ofAccount)

	fixture.add("alan", "four.example.org")
	wantRefused(t, fixture.service.Add(ctx, fixture.account("alan"), "five.example.org", nil), ofReseller)
	wantRefused(t, fixture.service.Add(ctx, fixture.account("hostco"), "six.example.org", nil), ofAccount)
	fixture.wantRows("four.example.org of alan; one.example.org of alice; two.example.org of alice not finished")
	fixture.wantAsked()

	if counted, err := fixture.service.CountedAgainst(ctx, fixture.account("hostco")); err != nil || counted != 3 {
		t.Errorf("%d domains count against hostco (%v), want 3", counted, err)
	}
	if counted, err := fixture.service.CountedAgainst(ctx, fixture.account("alice")); err != nil || counted != 2 {
		t.Errorf("%d domains count against alice (%v), want 2", counted, err)
	}

	// A deleted domain makes room again.
	if err := fixture.service.Delete(ctx, fixture.account("alice"), []string{"two.example.org"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.add("hostco", "six.example.org")

	for number := range 5 {
		fixture.add("webhaus", "site"+string(rune('a'+number))+".example.com")
	}
}

// Rule: a domain needs the address its site answers on.
func TestAddNeedsAnAddress(t *testing.T) {
	fixture := newFixture(t)
	err := fixture.service.Add(ctx, fixture.account("bobby"), "bobby.example.org", nil)
	wantRefused(t, err, "This account has no IP address yet, so it cannot have a domain.")
	fixture.wantRows("")
	fixture.wantAsked()
}

// Rule: the create forms check the first domain of an account that does not exist yet as Add
// would, and write nothing.
func TestCheckFirst(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "alice.example.org")
	fixture.add("alan", "alan.example.org", "alan.example.com")
	newUser := accounts.Account{Username: "newuser", Role: accounts.RoleUser, Creator: "webhaus", Limits: accounts.Limits{Domains: accounts.Limit{Value: 1}}}
	if err := fixture.service.CheckFirst(ctx, newUser, "newuser.example.org"); err != nil {
		t.Errorf("a first domain that fits was refused: %v", err)
	}
	wantRefused(t, fixture.service.CheckFirst(ctx, newUser, "alice.example.org"), "This domain is on the server already.")
	wantRefused(t, fixture.service.CheckFirst(ctx, newUser, "blog.alice.example.org"), "This name belongs with a domain of another account.")

	withoutRoom := newUser
	withoutRoom.Limits.Domains = accounts.Limit{}
	wantRefused(t, fixture.service.CheckFirst(ctx, withoutRoom, "newuser.example.org"), "This account has as many domains as its limit allows.")
	ofHostco := newUser
	ofHostco.Creator = "hostco"
	wantRefused(t, fixture.service.CheckFirst(ctx, ofHostco, "newuser.example.org"), "The reseller of this account has as many domains as its limit allows.")

	fixture.wantRows("alan.example.com of alan; alan.example.org of alan; alice.example.org of alice")
	fixture.wantAsked()
}

// Rule: when the zone of a new domain cannot be written, the domain's row goes again and the
// root service is asked nothing.
func TestAddWhoseZoneCannotBeWrittenLeavesNoRow(t *testing.T) {
	fixture := newFixture(t)
	fixture.zones.refusal = errors.New("the zone was not written")

	if err := fixture.service.Add(ctx, fixture.account("alice"), "alice.example.org", nil); err == nil {
		t.Fatal("the add went through without its zone")
	}
	fixture.wantRows("")
	fixture.wantAsked()
}

// Rule: an account that is not an admin cannot add a domain or a pointer that is one of the
// server's own names (the hostname, the previous hostname, NS1 and NS2) or lies above one; an
// admin can.
func TestServerNamesStayWithAdmins(t *testing.T) {
	fixture := newFixture(t)
	// The panel keeps answering on panel.example.net beside its new name.
	fixture.saveServerNames("new.example.info", "ns1.dns.example.com", "ns2.dns.example.com")
	fixture.add("alice", "alice.example.org")
	tests := []struct {
		username, name, serverName string
	}{
		{"alice", "example.info", "new.example.info"},
		{"hostco", "example.net", "panel.example.net"},
		{"webhaus", "example.com", "ns1.dns.example.com"},
		{"bobby", "dns.example.com", "ns1.dns.example.com"},
		{"alan", "ns2.dns.example.com", "ns2.dns.example.com"},
	}
	for _, test := range tests {
		says := "The server's own name " + test.serverName + " lies in this name, so only an admin can have it."
		wantRefused(t, fixture.service.Add(ctx, fixture.account(test.username), test.name, nil), says)
		wantRefused(t, fixture.service.CheckFirst(ctx, fixture.account(test.username), test.name), says)
		wantRefusedAt(t, fixture.addPointer("alice", "alice.example.org", test.name, true), FieldPointer, says)
	}
	fixture.wantRows("alice.example.org of alice")

	// A name under one of them, or beside it, is anybody's; above them all, an admin's.
	fixture.add("webhaus", "shop.ns1.dns.example.com", "example.biz")
	fixture.add("boss", "example.net", "example.info")
}

// Rule: Administrator settings takes none of the server's own names that is, or lies under, a
// domain or pointer of an account that is not an admin. An admin's domain is no hindrance.
func TestLiesInAccountsDomain(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "alice.example.org")
	fixture.exec("INSERT INTO pointers (name, domain, alias) VALUES ('alice.example.com', 'alice.example.org', 1)")
	fixture.add("boss", "boss.example.org")
	for name, want := range map[string]bool{
		"alice.example.org": true, "panel.alice.example.org": true, "ns1.alice.example.com": true,
		"boss.example.org": false, "panel.boss.example.org": false, "example.org": false, "malice.example.org": false,
	} {
		got, err := fixture.service.LiesInAccountsDomain(ctx, name)
		if err != nil || got != want {
			t.Errorf("%s lies in an account's domain: %v (%v), want %v", name, got, err, want)
		}
	}
}

// Rule: the first domain of a new reseller whose package gives it name servers carries the two
// addresses of its pair to its zone; any other domain carries none.
func TestAddWithNameServersHandsTheAddressesToTheZone(t *testing.T) {
	fixture := newFixture(t)
	if err := fixture.service.AddWithNameServers(ctx, fixture.account("webhaus"), "webhaus.example", []string{"203.0.113.12", "203.0.113.13"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.add("webhaus", "webhaus.example.net")
	want := "added webhaus.example with name servers on 203.0.113.12 203.0.113.13, added webhaus.example.net"
	if got := fixture.zones.events(); got != want {
		t.Errorf("the zones were told %q, want %q", got, want)
	}
}
