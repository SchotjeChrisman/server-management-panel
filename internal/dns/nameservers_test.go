package dns

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/dnsrules"
	"serverpanel/internal/sites"
)

// namesByAddress is NamesByAddress as a text to compare: "203.0.113.12 ns1.alice.example.org".
func (fixture *fixture) namesByAddress() string {
	fixture.t.Helper()
	names, err := NamesByAddress(ctx, fixture.database)
	if err != nil {
		fixture.t.Fatal(err)
	}
	var lines []string
	for _, address := range slices.Sorted(maps.Keys(names)) {
		lines = append(lines, address+" "+names[address])
	}
	return strings.Join(lines, "; ")
}

func (fixture *fixture) wantNames(want ...string) {
	fixture.t.Helper()
	if got := fixture.namesByAddress(); got != strings.Join(want, "; ") {
		fixture.t.Errorf("the addresses carry\n%q, want\n%q", got, strings.Join(want, "; "))
	}
}

func (fixture *fixture) account(username string) accounts.Account {
	fixture.t.Helper()
	account, found, err := fixture.store.Account(ctx, username)
	if err != nil || !found {
		fixture.t.Fatalf("there is no account %s: %v", username, err)
	}
	return account
}

// pairNumbers are the numbers of the pairs that are stored, lowest first.
func (fixture *fixture) pairNumbers() []int64 {
	fixture.t.Helper()
	rows, err := fixture.database.Query("SELECT DISTINCT pair FROM name_servers ORDER BY pair")
	if err != nil {
		fixture.t.Fatal(err)
	}
	defer rows.Close()
	var numbers []int64
	for rows.Next() {
		var number int64
		if err := rows.Scan(&number); err != nil {
			fixture.t.Fatal(err)
		}
		numbers = append(numbers, number)
	}
	return numbers
}

// Rule: "Create nameservers for" stores the pair, ns1 on the lower of the two ticked addresses,
// replaces every A record named ns1 or ns2 in the domain's zone by one with the pair's address,
// raises the serial and has the zones sent and loaded. A pair for a user's domain is that
// domain's alone: no new zone names it.
func TestCreatePair(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDomain("alice", "alice.example.org")
	fixture.addPointerRow("alice.example.org", "alice.example.net")
	fixture.addRecord("alice.example.org", dnsrules.Record{Name: "ns2", Type: dnsrules.A, Value: "198.51.100.9"})
	made := fixture.serial("alice.example.org")
	fixture.setClock(fixture.clock().Add(time.Hour))
	fixture.forgetAsked()

	ticked := []string{pairAddresses[1], pairAddresses[0]}
	if err := fixture.service.CreatePair(ctx, fixture.account("hostco"), ticked, "alice.example.org", nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantNames(pairAddresses[0]+" ns1.alice.example.org", pairAddresses[1]+" ns2.alice.example.org")
	fixture.wantRecords("alice.example.org", append(eightOf("alice.example.org", sharedAddress, "ns1.alice.example.org", "ns2.alice.example.org"),
		"ns1 A "+pairAddresses[0], "ns2 A "+pairAddresses[1])...)
	if serial := fixture.serial("alice.example.org"); serial <= made {
		t.Errorf("the serial stayed %d", serial)
	}
	fixture.wantAsked("write alice.example.org of alice pointers=alice.example.net records=10", "reload")

	fixture.addDomain("alice", "alice.example.com")
	fixture.wantRecords("alice.example.com", append(eightOf("alice.example.com", sharedAddress, "ns1.alice.example.com", "ns2.alice.example.com"),
		"ns1 A "+sharedAddress, "ns2 A "+sharedAddress)...)
}

// Rule: an admin's own addresses are those assigned to it and the server's address.
func TestAdminCreatesAPairOnTheServerAddress(t *testing.T) {
	fixture := newFixture(t)
	fixture.exec("INSERT INTO ips (address, netmask, status, reseller) VALUES ('203.0.113.20', '255.255.255.0', 'free', 'boss')")
	fixture.addDomain("boss", "boss.example")
	if err := fixture.service.CreatePair(ctx, fixture.account("boss"), []string{"203.0.113.20", serverAddress}, "boss.example", nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantNames(serverAddress+" ns1.boss.example", "203.0.113.20 ns2.boss.example")
}

// Rule: creating a pair needs exactly two ticked addresses, both the account's own and neither
// carrying a name, and a finished domain of the account or of a user it created that has no pair
// yet; a record other than A under ns1 or ns2 refuses it. One thing wrong refuses the request
// and changes nothing.
func TestCreatePairRefused(t *testing.T) {
	const (
		exactlyTwo   = "Tick exactly two addresses: ns1 goes on the lower one and ns2 on the higher."
		chooseDomain = "Choose a domain from the list."
	)
	fixture := newFixture(t)
	fixture.addDomain("alice", "alice.example.org")
	fixture.addDomain("alice", "alice.example.net")
	fixture.addDomain("hostco", "hostco.example")
	fixture.addDomain("boss", "boss.example")
	fixture.addDomain("alice", "unfinished.example.org")
	fixture.exec("UPDATE domains SET not_finished = 1 WHERE name = 'unfinished.example.org'")
	fixture.addRecord("alice.example.net", dnsrules.Record{Name: "ns2", Type: dnsrules.TXT, Value: "not an address"})
	if err := fixture.service.CreatePair(ctx, fixture.account("hostco"), pairAddresses[2:], "hostco.example", nil); err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()
	before, serial, names := fixture.records("alice.example.org"), fixture.serial("alice.example.org"), fixture.namesByAddress()

	tests := []struct {
		name    string
		ticked  []string
		domain  string
		refusal string // empty: not allowed
	}{
		{"one address", pairAddresses[:1], "alice.example.org", exactlyTwo},
		{"three addresses", pairAddresses[:3], "alice.example.org", exactlyTwo},
		{"one address twice", []string{pairAddresses[0], pairAddresses[0]}, "alice.example.org", exactlyTwo},
		{"an address of nobody's list", []string{pairAddresses[0], "203.0.113.200"}, "alice.example.org", ""},
		{"the server's address of a reseller", []string{pairAddresses[0], serverAddress}, "alice.example.org", serverAddress + " is the server's address and not one of yours."},
		{"an address with a name", pairAddresses[1:3], "alice.example.org", pairAddresses[2] + " carries the name server ns1.hostco.example already."},
		{"a domain of the admin", pairAddresses[:2], "boss.example", chooseDomain},
		{"an unfinished domain", pairAddresses[:2], "unfinished.example.org", chooseDomain},
		{"no domain", pairAddresses[:2], "", chooseDomain},
		{"a domain with a pair", []string{sharedAddress, pairAddresses[0]}, "hostco.example", "hostco.example has name servers already. Delete them first."},
		{"another record under ns2", pairAddresses[:2], "alice.example.net", "ns2.alice.example.net has other records. Delete them on DNS records first."},
	}
	for _, test := range tests {
		err := fixture.service.CreatePair(ctx, fixture.account("hostco"), test.ticked, test.domain, nil)
		if test.refusal == "" {
			if !errors.Is(err, accounts.ErrNotAllowed) {
				t.Errorf("%s: %v, want ErrNotAllowed", test.name, err)
			}
		} else {
			wantRefusedAt(t, err, "", test.refusal)
		}
	}
	if err := fixture.service.CreatePair(ctx, fixture.account("alice"), pairAddresses[:2], "alice.example.org", nil); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a user creating name servers: %v, want ErrNotAllowed", err)
	}
	fixture.wantUnchanged("alice.example.org", before, serial)
	if fixture.namesByAddress() != names {
		t.Errorf("a refused request changed the name servers to %q", fixture.namesByAddress())
	}
}

// Rule: when the name server does not take the zones, the pair, the rows and the serial go
// back, and the page says why.
func TestCreatePairTheNameServerDoesNotTake(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDomain("hostco", "hostco.example")
	before, serial := fixture.records("hostco.example"), fixture.serial("hostco.example")
	fixture.setClock(fixture.clock().Add(time.Hour))
	fixture.rootService.failures[reloadNameServer] = refusal

	err := fixture.service.CreatePair(ctx, fixture.account("hostco"), pairAddresses[:2], "hostco.example", nil)
	var failed *sites.FailedError
	if !errors.As(err, &failed) || failed.Reason != "The name server did not accept the change. Nothing was changed." {
		t.Errorf("the answer is %v, want the name server's refusal", err)
	}
	fixture.wantNames()
	if fixture.records("hostco.example") != before || fixture.serial("hostco.example") != serial {
		t.Error("the rows were not put back")
	}
}

// Rule: "Delete nameservers" removes the pair of every ticked address as a whole, also when
// only one of its two addresses is ticked, and touches no record. An address that carries no
// name, or is not the account's, refuses the request.
func TestDeletePairs(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDomain("hostco", "hostco.example")
	fixture.addDomain("alice", "alice.example.org")
	hostco := fixture.account("hostco")
	for domain, addresses := range map[string][]string{"hostco.example": pairAddresses[:2], "alice.example.org": pairAddresses[2:]} {
		if err := fixture.service.CreatePair(ctx, hostco, addresses, domain, nil); err != nil {
			t.Fatal(err)
		}
	}
	records := fixture.records("hostco.example")
	names := fixture.namesByAddress()
	fixture.forgetAsked()

	for ticked, says := range map[string]string{
		sharedAddress: sharedAddress + " carries no name server.",
		serverAddress: serverAddress + " is the server's address and not one of yours.",
	} {
		_, err := fixture.service.DeletePairs(ctx, hostco, []string{pairAddresses[0], ticked})
		wantRefusedAt(t, err, "", says)
	}
	if _, err := fixture.service.DeletePairs(ctx, hostco, []string{"203.0.113.200"}); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("an address of nobody's list: %v, want ErrNotAllowed", err)
	}
	if _, err := fixture.service.DeletePairs(ctx, fixture.account("alice"), pairAddresses[:1]); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a user deleting name servers: %v, want ErrNotAllowed", err)
	}
	if fixture.namesByAddress() != names {
		t.Errorf("a refused request changed the name servers to %q", fixture.namesByAddress())
	}

	deleted, err := fixture.service.DeletePairs(ctx, hostco, []string{pairAddresses[1], pairAddresses[3], pairAddresses[2]})
	if err != nil || !slices.Equal(deleted, []string{"alice.example.org", "hostco.example"}) {
		t.Errorf("deleted the pairs of %v (%v), want those of alice.example.org and hostco.example", deleted, err)
	}
	fixture.wantNames()
	if fixture.records("hostco.example") != records {
		t.Error("deleting a pair touched its records")
	}
	fixture.wantAsked()
}

// Rule: the first domain of a new reseller whose package gives it name servers gets its pair
// with its zone: ns1 on the lower address, the zone naming the pair, and the A records with
// the pair's addresses. The reseller's users' new zones name it. A pair's number is never given
// twice, also after the pair made last was deleted.
func TestDomainAddedWithAPair(t *testing.T) {
	fixture := newFixture(t)
	hostco := fixture.addDomainRow("hostco", "hostco.example")
	if _, err := fixture.service.DomainAdded(ctx, hostco, []string{pairAddresses[1], pairAddresses[0]}); err != nil {
		t.Fatal(err)
	}
	fixture.wantNames(pairAddresses[0]+" ns1.hostco.example", pairAddresses[1]+" ns2.hostco.example")
	fixture.wantRecords("hostco.example", append(eightOf("hostco.example", serverAddress, "ns1.hostco.example", "ns2.hostco.example"),
		"ns1 A "+pairAddresses[0], "ns2 A "+pairAddresses[1])...)
	fixture.addDomain("alice", "alice.example.org")
	fixture.wantRecords("alice.example.org", eightOf("alice.example.org", sharedAddress, "ns1.hostco.example", "ns2.hostco.example")...)

	if err := fixture.service.CreatePair(ctx, fixture.account("hostco"), pairAddresses[2:], "alice.example.org", nil); err != nil {
		t.Fatal(err)
	}
	first := fixture.pairNumbers()
	if _, err := fixture.service.DeletePairs(ctx, fixture.account("hostco"), pairAddresses[2:3]); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.CreatePair(ctx, fixture.account("hostco"), pairAddresses[2:], "alice.example.org", nil); err != nil {
		t.Fatal(err)
	}
	if again := fixture.pairNumbers(); len(first) != 2 || len(again) != 2 || again[1] <= first[1] {
		t.Errorf("the pair numbers were %v and are %v, want a new number for the new pair", first, again)
	}
}

// Rule: the choice of Name servers holds the finished domains of the account and of the users
// it created, by name.
func TestPairDomains(t *testing.T) {
	fixture := newFixture(t)
	for _, domain := range []struct{ username, name string }{
		{"alice", "zeta.example.org"}, {"hostco", "hostco.example"}, {"alice", "alice.example.org"},
		{"boss", "boss.example"}, {"alice", "unfinished.example.org"},
	} {
		fixture.addDomain(domain.username, domain.name)
	}
	fixture.exec("UPDATE domains SET not_finished = 1 WHERE name = 'unfinished.example.org'")
	for username, want := range map[string]string{
		"hostco": "alice.example.org, hostco.example, zeta.example.org",
		"boss":   "boss.example",
	} {
		domains, err := fixture.service.PairDomains(ctx, fixture.account(username))
		var names []string
		for _, domain := range domains {
			names = append(names, domain.Name)
		}
		if got := strings.Join(names, ", "); err != nil || got != want {
			t.Errorf("%s may choose %q (%v), want %q", username, got, err, want)
		}
	}
}

// Rule: a name of the server that lies in a zone here is warned about when that zone, the one
// with the longest name, has no A or AAAA record of exactly that name; for the hostname a CNAME
// counts as well. A pointer's zone holds its domain's records, and a name outside every zone
// gets no warning.
func TestZoneWithoutAddress(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDomain("boss", "boss.example")
	fixture.addDomain("boss", "sub.boss.example")
	fixture.addPointerRow("boss.example", "boss.example.net")
	fixture.addRecord("boss.example", dnsrules.Record{Name: "v6", Type: dnsrules.AAAA, Value: "2001:db8::1"})
	tests := []struct {
		name       string
		mayBeAlias bool
		zone       string
	}{
		{"ns1.boss.example", false, ""},
		{"boss.example", false, ""},
		{"v6.boss.example", false, ""},
		{"panel.boss.example", false, "boss.example"},
		{"www.boss.example", false, "boss.example"},
		{"www.boss.example", true, ""},
		{"panel.sub.boss.example", false, "sub.boss.example"},
		{"ns1.boss.example.net", false, ""},
		{"panel.boss.example.net", false, "boss.example.net"},
		{"panel.example.org", false, ""},
		{"xboss.example", false, ""},
	}
	for _, test := range tests {
		zone, err := fixture.service.ZoneWithoutAddress(ctx, test.name, test.mayBeAlias)
		if err != nil || zone != test.zone {
			t.Errorf("%s (alias %v): zone %q (%v), want %q", test.name, test.mayBeAlias, zone, err, test.zone)
		}
	}
}

// Rule: Statistics / logs shows the targets of the domain's NS records in the order they were
// added.
func TestNameServersOf(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDomain("alice", "alice.example.org")
	fixture.addRecord("alice.example.org", dnsrules.Record{Type: dnsrules.NS, Value: "ns.example.net"})
	targets, err := fixture.service.NameServersOf(ctx, "alice.example.org")
	want := []string{"ns1.alice.example.org", "ns2.alice.example.org", "ns.example.net"}
	if err != nil || !slices.Equal(targets, want) {
		t.Errorf("the name servers are %v (%v), want %v", targets, err, want)
	}
}

// Rule: the name servers a reseller's users get are its own pair, else NS1 and NS2 of
// Administrator settings; without either each zone names its own, so none is fixed.
func TestTheNameServersOfAResellersUsers(t *testing.T) {
	fixture := newFixture(t)
	hostco := fixture.account("hostco")
	wantNames := func(want [2]string, wantFixed bool) {
		t.Helper()
		names, isFixed, err := fixture.service.NameServersOfUsers(ctx, hostco)
		if err != nil || isFixed != wantFixed || (isFixed && names != want) {
			t.Errorf("the names are %v, fixed %t (%v); want %v, fixed %t", names, isFixed, err, want, wantFixed)
		}
	}
	wantNames([2]string{}, false)
	fixture.saveNameServers("ns1.hostco.example", "ns2.hostco.example")
	wantNames([2]string{"ns1.hostco.example", "ns2.hostco.example"}, true)
	fixture.addDomain("hostco", "hostco.example.org")
	fixture.addPair(1, "hostco.example.org", pairAddresses[0], pairAddresses[1])
	wantNames([2]string{"ns1.hostco.example.org", "ns2.hostco.example.org"}, true)
}
