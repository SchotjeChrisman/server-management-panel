package sites

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/siterules"
)

func (fixture *fixture) addPointer(username, domain, name string, isAlias bool) error {
	return fixture.service.AddPointer(ctx, fixture.account(username), domain, Pointer{Name: name, Alias: isAlias}, nil)
}

// Rule: a pointer is a second name for a domain, written into its site as an alias or as a
// name that redirects, and listed by name.
func TestAddAndDeletePointers(t *testing.T) {
	fixture := rowsFixture(t)
	if err := fixture.addPointer("alice", "one.example.org", "one.example.net", false); err != nil {
		t.Fatal(err)
	}
	if err := fixture.addPointer("alice", "one.example.org", "alias.example.net", true); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"zones one.example.org", "reload-names", siteOfOne+" pointers=one.example.net", "reload-web",
		"zones one.example.org", "reload-names", siteOfOne+" pointers=alias.example.net(alias)+one.example.net", "reload-web",
	)

	fixture.forgetAsked()
	if err := fixture.service.DeletePointers(ctx, fixture.account("alice"), "one.example.org", []string{"alias.example.net"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("zones one.example.org", "reload-names", siteOfOne+" pointers=one.example.net", "reload-web")
	if told := fixture.zones.events(); !strings.HasSuffix(told, "pointers removed from one.example.org") {
		t.Errorf("the zones were told %q, want the pointers removed last", told)
	}

	counts, err := fixture.service.PointerCounts(ctx, "alice")
	if err != nil || len(counts) != 1 || counts["one.example.org"] != 1 {
		t.Errorf("alice's pointers are counted as %v (%v), want 1 on one.example.org", counts, err)
	}
}

// Rule: a pointer is refused by the same checks as a domain: the rule of a name, a name a
// site or the panel answers on, with or without www., and a name that equals, lies under or
// lies above a domain or pointer of another account. And the other way round: a new domain is
// checked against the pointers there are.
func TestPointerNamesThatCollide(t *testing.T) {
	const (
		belongs  = "This name belongs with a domain of another account."
		answered = "This domain is on the server already."
	)
	fixture := rowsFixture(t)
	if err := fixture.addPointer("alan", "alan.example.org", "alan.example.net", true); err != nil {
		t.Fatal(err)
	}
	if err := errorOf(fixture.service.CreateSubdomain(ctx, fixture.account("alice"), "two.example.org", "shop", nil)); err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()

	pointers := []struct {
		name, says string
	}{
		{"www.one.example.net", "Leave out www. in front: the site answers with and without it."},
		{"One.example.net", "Give a name such as example.com: two or more parts joined by dots, each of lower-case letters, digits and hyphens."},
		{"localhost", "Give a name such as example.com: two or more parts joined by dots, each of lower-case letters, digits and hyphens."},
		{"panel.example.net", "The panel itself answers on this name."},
		{"one.example.org", answered},
		{"two.example.org", answered},
		{"shop.two.example.org", answered},
		{"alan.example.org", answered},
		{"alan.example.net", answered},
		{"blog.alan.example.org", belongs},
		{"blog.alan.example.net", belongs},
		{"example.org", belongs},
	}
	for _, test := range pointers {
		wantRefusedAt(t, fixture.addPointer("alice", "one.example.org", test.name, true), FieldPointer, test.says)
	}
	for name, says := range map[string]string{"alan.example.net": answered, "blog.alan.example.net": belongs, "example.net": belongs} {
		wantRefused(t, fixture.service.Add(ctx, fixture.account("alice"), name, nil), says)
	}
	fixture.wantAsked()
	fixture.wantHangingOn("one.example.org", "")

	// Under its own pointer an account takes what it likes.
	if err := fixture.service.Add(ctx, fixture.account("alan"), "blog.alan.example.net", nil); err != nil {
		t.Errorf("a domain under the account's own pointer: %v", err)
	}
}

// Rule: pointers are counted against the Domain pointers limit over all domains of the account
// and against that of its reseller, and a domain has at most 50.
func TestPointerLimits(t *testing.T) {
	fixture := rowsFixture(t)
	for number, domain := range []string{"one.example.org", "two.example.org"} {
		if err := fixture.addPointer("alice", domain, fmt.Sprintf("p%d.example.net", number), true); err != nil {
			t.Fatal(err)
		}
	}
	wantRefusedAt(t, fixture.addPointer("alice", "one.example.org", "p3.example.net", true), FieldPointer,
		"This account has as many domain pointers as its limit allows.")
	if err := fixture.addPointer("alan", "alan.example.org", "p4.example.net", true); err != nil {
		t.Fatal(err)
	}
	wantRefusedAt(t, fixture.addPointer("alan", "alan.example.org", "p5.example.net", true), FieldPointer,
		"The reseller of this account has as many domain pointers as its limit allows.")

	fixture.add("webhaus", "webhaus.example.org")
	for number := range siterules.MaxPointers {
		fixture.exec("INSERT INTO pointers (name, domain, alias) VALUES (?, 'webhaus.example.org', 1)", fmt.Sprintf("w%d.example.net", number))
	}
	wantRefusedAt(t, fixture.addPointer("webhaus", "webhaus.example.org", "onemore.example.net", true), FieldPointer,
		"A domain has at most 50 pointers.")
}

func addressesOf(texts ...string) []netip.Addr {
	addresses := make([]netip.Addr, len(texts))
	for position, text := range texts {
		addresses[position] = netip.MustParseAddr(text)
	}
	return addresses
}

// Rule: "Points at this server" is yes when one of the name's addresses is the account's, no
// with the first address when none is, and no address when DNS has none or gives no answer.
// What DNS said is kept for 60 seconds, "no answer" included, so a second view asks nothing;
// a name that is no longer a pointer drops out when its minute is over.
func TestWherePointersLead(t *testing.T) {
	fixture := rowsFixture(t)
	fixture.dns.addresses = map[string][]netip.Addr{
		"here.example.net":      addressesOf("198.51.100.7", sharedAddress),
		"elsewhere.example.net": addressesOf("192.0.2.8", "192.0.2.9"),
	}
	alice := fixture.account("alice")
	pointers := []Pointer{{Name: "here.example.net"}, {Name: "elsewhere.example.net"}, {Name: "nowhere.example.net"}}
	want := map[string]PointsAt{
		"here.example.net":      {IsHere: true},
		"elsewhere.example.net": {Elsewhere: "192.0.2.8"},
		"nowhere.example.net":   {},
	}
	view := func(pointers []Pointer) {
		t.Helper()
		lead, err := fixture.service.WherePointersLead(ctx, alice, pointers)
		if err != nil {
			t.Fatal(err)
		}
		for _, pointer := range pointers {
			if lead[pointer.Name] != want[pointer.Name] {
				t.Errorf("%s leads to %+v, want %+v", pointer.Name, lead[pointer.Name], want[pointer.Name])
			}
		}
	}

	view(pointers)
	if asked := fixture.dns.askedSorted(); asked != "elsewhere.example.net here.example.net nowhere.example.net" {
		t.Errorf("the first view asked DNS about %q, want each pointer once", asked)
	}
	fixture.dns.wait(59 * time.Second)
	view(pointers)
	if asked := fixture.dns.askedSorted(); asked != "" {
		t.Errorf("a second view within the minute asked DNS about %q, want nothing", asked)
	}

	// The same name leads elsewhere for an account with another address.
	lead, err := fixture.service.WherePointersLead(ctx, fixture.account("hostco"), pointers[:1])
	if err != nil || lead["here.example.net"] != (PointsAt{Elsewhere: "198.51.100.7"}) {
		t.Errorf("for hostco here.example.net leads to %+v (%v), want elsewhere", lead["here.example.net"], err)
	}

	fixture.dns.wait(time.Second)
	view(pointers[:2])
	if asked := fixture.dns.askedSorted(); asked != "elsewhere.example.net here.example.net" {
		t.Errorf("a view after the minute asked DNS about %q, want the two pointers that are left", asked)
	}
	if _, isKept := fixture.service.names.answers["nowhere.example.net"]; isKept {
		t.Error("the answer about a name that is no pointer any more outlived its minute")
	}
}

// Rule: DNS is asked about all pointers at once and within 2 seconds.
func TestDNSIsAskedWithinTwoSeconds(t *testing.T) {
	fixture := rowsFixture(t)
	pointers := []Pointer{{Name: "a.example.net"}, {Name: "b.example.net"}}
	deadlines := make(chan time.Duration, len(pointers))
	var allAsked sync.WaitGroup
	allAsked.Add(len(pointers))
	fixture.service.names.lookUp = func(ctx context.Context, name string) ([]netip.Addr, error) {
		deadline, _ := ctx.Deadline()
		deadlines <- time.Until(deadline)
		// Neither answers before the other was asked: one after the other would wait for ever.
		allAsked.Done()
		allAsked.Wait()
		return nil, nil
	}
	if _, err := fixture.service.WherePointersLead(ctx, fixture.account("alice"), pointers); err != nil {
		t.Fatal(err)
	}
	for range pointers {
		if wait := <-deadlines; wait <= 0 || wait > 2*time.Second {
			t.Errorf("DNS was given %s to answer, want at most 2 seconds", wait)
		}
	}
}
