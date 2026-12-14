package dns

import (
	"testing"

	"serverpanel/internal/dnsrules"
)

// eightOf are the eight records every new zone starts with, for a domain on an address and
// with these two name servers.
func eightOf(domain, address, first, second string) []string {
	return []string{
		"@ A " + address, "www CNAME " + domain + ".", "ftp A " + address, "mail A " + address,
		"@ NS " + first + ".", "@ NS " + second + ".", "@ MX 10 mail." + domain + ".", "@ TXT v=spf1 a mx -all",
	}
}

// wantZonePasses wants the zone of a domain to pass the rules of a zone as a whole.
func (fixture *fixture) wantZonePasses(domain string) {
	fixture.t.Helper()
	rows, _, err := fixture.service.readZone(ctx, domain)
	if err != nil {
		fixture.t.Fatal(err)
	}
	if err := dnsrules.CheckZones(domain, nil, rows.recordsOf()); err != nil {
		fixture.t.Errorf("the new zone of %s breaks a rule: %v", domain, err)
	}
}

// Rule: on a server where nothing was set up, a new zone names ns1 and ns2 under its own domain
// and gives them the account's address, so that it passes every rule. Its serial is the time
// it was made.
func TestNewZoneNamesNameServersUnderItsDomain(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDomain("alice", "alice.example.org")

	fixture.wantRecords("alice.example.org", append(eightOf("alice.example.org", sharedAddress, "ns1.alice.example.org", "ns2.alice.example.org"),
		"ns1 A "+sharedAddress, "ns2 A "+sharedAddress)...)
	fixture.wantZonePasses("alice.example.org")
	if serial := fixture.serial("alice.example.org"); serial != fixture.clock().Unix() {
		t.Errorf("the serial of a new zone is %d, want the time it was made, %d", serial, fixture.clock().Unix())
	}
}

// Rule: with NS1 and NS2 of Administrator settings set, a new zone names them. A name under the
// new domain gets an A record with the account's address, unless one of the eight records has
// that name already; names under other domains get none.
func TestNewZoneNamesNS1AndNS2(t *testing.T) {
	fixture := newFixture(t)
	fixture.saveNameServers("mail.boss.example", "ns2.boss.example")

	fixture.addDomain("boss", "boss.example")
	fixture.wantRecords("boss.example", append(eightOf("boss.example", serverAddress, "mail.boss.example", "ns2.boss.example"),
		"ns2 A "+serverAddress)...)
	fixture.wantZonePasses("boss.example")

	fixture.addDomain("alice", "alice.example.org")
	fixture.wantRecords("alice.example.org", eightOf("alice.example.org", sharedAddress, "mail.boss.example", "ns2.boss.example")...)
}

// Rule: a pair of name servers for one of an account's own domains comes before NS1 and NS2:
// the account's new zones and those of the users it created name it. The pair's own domain gets
// the A records with the pair's addresses. With several such pairs the one made first counts; a
// pair for a user's domain is that domain's alone; a pair goes with its domain's row.
func TestNewZoneNamesThePairOfTheAccountAbove(t *testing.T) {
	fixture := newFixture(t)
	fixture.saveNameServers("ns1.boss.example", "ns2.boss.example")
	hostco := fixture.addDomainRow("hostco", "hostco.example")
	fixture.addPair(2, "hostco.example", pairAddresses[0], pairAddresses[1])
	if _, err := fixture.service.DomainAdded(ctx, hostco, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantRecords("hostco.example", append(eightOf("hostco.example", serverAddress, "ns1.hostco.example", "ns2.hostco.example"),
		"ns1 A "+pairAddresses[0], "ns2 A "+pairAddresses[1])...)
	fixture.wantZonePasses("hostco.example")

	// A pair made later for another of hostco's domains does not count; one for alice's domain
	// is not hers to name, and the zones above her are hostco's.
	fixture.addDomain("hostco", "hostco.example.net")
	fixture.addPair(3, "hostco.example.net", pairAddresses[2], pairAddresses[3])
	fixture.addDomain("alice", "alice.example.org")
	fixture.wantRecords("alice.example.org", eightOf("alice.example.org", sharedAddress, "ns1.hostco.example", "ns2.hostco.example")...)
	fixture.exec("UPDATE name_servers SET domain = 'alice.example.org' WHERE pair = 3")
	fixture.addDomain("alice", "alice.example.net")
	fixture.wantRecords("alice.example.net", eightOf("alice.example.net", sharedAddress, "ns1.hostco.example", "ns2.hostco.example")...)
	fixture.addDomain("hostco", "shop.example")
	fixture.wantRecords("shop.example", eightOf("shop.example", serverAddress, "ns1.hostco.example", "ns2.hostco.example")...)

	// boss has no pair, so its zone names NS1 and NS2.
	fixture.addDomain("boss", "boss.example.org")
	fixture.wantRecords("boss.example.org", eightOf("boss.example.org", serverAddress, "ns1.boss.example", "ns2.boss.example")...)

	// Without its domain's row the pair is gone, and new zones name NS1 and NS2 again: alice's
	// pair is not hostco's.
	fixture.exec("DELETE FROM domains WHERE name = 'hostco.example'")
	var pairs int
	if err := fixture.database.QueryRow("SELECT COUNT(*) FROM name_servers WHERE domain = 'hostco.example'").Scan(&pairs); err != nil || pairs != 0 {
		t.Errorf("the pair of a deleted domain has %d rows (%v), want none", pairs, err)
	}
	fixture.addDomain("hostco", "shop.example.net")
	fixture.wantRecords("shop.example.net", eightOf("shop.example.net", serverAddress, "ns1.boss.example", "ns2.boss.example")...)
}

// Rule: the zone, its records and its pair go with the domain's row, and a record of the same
// name, type and value is stored once, also at the domain itself.
func TestZoneRowsGoWithTheDomainAndRecordsAreUnique(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDomain("alice", "alice.example.org")
	if _, err := fixture.database.Exec("INSERT INTO dns_records (domain, name, type, value, priority, subdomain) VALUES ('alice.example.org', '', 'A', ?, 0, 0)", sharedAddress); err == nil {
		t.Error("the same record at the domain itself was stored twice")
	}
	fixture.exec("DELETE FROM domains WHERE name = 'alice.example.org'")
	if fixture.records("alice.example.org") != "" {
		t.Error("the records stayed without their domain")
	}
	if _, hasZone, err := fixture.service.readZone(ctx, "alice.example.org"); hasZone || err != nil {
		t.Errorf("the zone stayed without its domain: %v", err)
	}
}
