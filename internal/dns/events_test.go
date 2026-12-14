package dns

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/dnsrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

// aliceZone are the records of alice.example.org as it is made.
var aliceZone = append(eightOf("alice.example.org", sharedAddress, "ns1.alice.example.org", "ns2.alice.example.org"),
	"ns1 A "+sharedAddress, "ns2 A "+sharedAddress)

func withRecords(records ...string) []string {
	return append(append([]string{}, aliceZone...), records...)
}

// Rule: the serial grows with every change of records: the time of the change, or one more than
// the stored serial when that is higher, within one second and under a clock set back alike.
func TestNextSerial(t *testing.T) {
	now := time.Date(2026, time.December, 11, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name   string
		stored int64
		want   int64
	}{
		{"an older serial", now.Unix() - 60, now.Unix()},
		{"a change in the same second", now.Unix(), now.Unix() + 1},
		{"a clock set back", now.Unix() + 3600, now.Unix() + 3601},
	} {
		if got := nextSerial(test.stored, now); got != test.want {
			t.Errorf("%s: the next serial after %d is %d, want %d", test.name, test.stored, got, test.want)
		}
	}
}

// Rule: creating a subdomain adds its A record, marked, and sets the serial; putting the rows
// back restores the zone and its serial. A second change in the same second still raises it.
func TestSubdomainAddsItsRecord(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomain("alice", "alice.example.org")
	made := fixture.serial("alice.example.org")

	change, err := fixture.service.SubdomainAdded(ctx, alice, "blog")
	if err != nil || change.Notice != "" {
		t.Fatalf("creating blog answered %q, %v", change.Notice, err)
	}
	fixture.wantRecords("alice.example.org", withRecords("blog A "+sharedAddress+" (subdomain)")...)
	if serial := fixture.serial("alice.example.org"); serial != made+1 {
		t.Errorf("a change in the second the zone was made has the serial %d, want %d", serial, made+1)
	}
	if phrases := phrases(change); phrases != "Write DNS zones of alice.example.org, Reload name server" {
		t.Errorf("the steps are %q", phrases)
	}
	if err := change.PutBack(ctx); err != nil {
		t.Fatal(err)
	}
	fixture.wantRecords("alice.example.org", aliceZone...)
	if serial := fixture.serial("alice.example.org"); serial != made {
		t.Errorf("after the put back the serial is %d, want %d", serial, made)
	}
}

// Rule: a subdomain whose name the zone has a record of any type under adds nothing, and the
// notice says so; deleting it leaves that record, which it did not add.
func TestSubdomainOverARecordLeavesIt(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomain("alice", "alice.example.org")
	for _, label := range []string{"mail", "ns1", "www"} {
		change, err := fixture.service.SubdomainAdded(ctx, alice, label)
		if want := "The zone already has a record for " + label + ". It was left as it is."; err != nil || change.Notice != want {
			t.Errorf("creating %s answered %q, %v, want the notice %q", label, change.Notice, err, want)
		}
		if change.PutBack != nil {
			t.Errorf("creating %s changed rows to put back", label)
		}
	}
	fixture.wantRecords("alice.example.org", aliceZone...)

	change, err := fixture.service.SubdomainsRemoved(ctx, alice, []string{"mail", "ns1", "www"})
	if err != nil || change.Notice != "" {
		t.Fatalf("deleting them answered %q, %v", change.Notice, err)
	}
	fixture.wantRecords("alice.example.org", aliceZone...)
}

// Rule: deleting a subdomain removes the record that carries its mark and no other. A record of
// the same name added on DNS records after the marked one was deleted there has no mark and stays.
func TestSubdomainTakesOnlyItsMarkedRecord(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomain("alice", "alice.example.org")
	for _, label := range []string{"blog", "shop"} {
		if _, err := fixture.service.SubdomainAdded(ctx, alice, label); err != nil {
			t.Fatal(err)
		}
	}
	fixture.addRecord("alice.example.org", dnsrules.Record{Name: "blog", Type: dnsrules.TXT, Value: "kept"})
	// shop's record is deleted on DNS records and added again there.
	fixture.exec("DELETE FROM dns_records WHERE name = 'shop'")
	fixture.addRecord("alice.example.org", dnsrules.Record{Name: "shop", Type: dnsrules.A, Value: sharedAddress})
	before := fixture.serial("alice.example.org")

	change, err := fixture.service.SubdomainsRemoved(ctx, alice, []string{"blog", "shop"})
	if err != nil || change.Notice != "" {
		t.Fatalf("deleting the subdomains answered %q, %v", change.Notice, err)
	}
	fixture.wantRecords("alice.example.org", withRecords("blog TXT kept", "shop A "+sharedAddress)...)
	if serial := fixture.serial("alice.example.org"); serial <= before {
		t.Errorf("the serial stayed %d after a record went", serial)
	}
	if err := change.PutBack(ctx); err != nil {
		t.Fatal(err)
	}
	fixture.wantRecords("alice.example.org", withRecords("blog A "+sharedAddress+" (subdomain)", "blog TXT kept", "shop A "+sharedAddress)...)
	if serial := fixture.serial("alice.example.org"); serial != before {
		t.Errorf("after the put back the serial is %d, want %d", serial, before)
	}
}

// Rule: when taking a subdomain's record away would break a rule of a zone, because an NS record
// added since names it, the record stays and loses its mark, and the notice says so.
func TestSubdomainThatIsANameServerKeepsItsRecord(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomain("alice", "alice.example.org")
	for _, label := range []string{"dns", "blog"} {
		if _, err := fixture.service.SubdomainAdded(ctx, alice, label); err != nil {
			t.Fatal(err)
		}
	}
	fixture.addRecord("alice.example.org", dnsrules.Record{Type: dnsrules.NS, Value: "dns.alice.example.org"})
	before := fixture.serial("alice.example.org")

	change, err := fixture.service.SubdomainsRemoved(ctx, alice, []string{"blog", "dns"})
	if want := "The record dns was kept: dns.alice.example.org is a name server of this zone."; err != nil || change.Notice != want {
		t.Errorf("deleting the subdomains answered %q, %v, want the notice %q", change.Notice, err, want)
	}
	fixture.wantRecords("alice.example.org", withRecords("dns A "+sharedAddress, "@ NS dns.alice.example.org.")...)
	if serial := fixture.serial("alice.example.org"); serial <= before {
		t.Errorf("the serial stayed %d after blog's record went", serial)
	}

	// With only the mark lost, the records and the serial are as they were.
	if _, err := fixture.service.SubdomainAdded(ctx, alice, "ns3"); err != nil {
		t.Fatal(err)
	}
	fixture.addRecord("alice.example.org", dnsrules.Record{Type: dnsrules.NS, Value: "ns3.alice.example.org"})
	before = fixture.serial("alice.example.org")
	if _, err := fixture.service.SubdomainsRemoved(ctx, alice, []string{"ns3"}); err != nil {
		t.Fatal(err)
	}
	if serial := fixture.serial("alice.example.org"); serial != before {
		t.Errorf("a record that only lost its mark changed the serial to %d, want %d", serial, before)
	}
}

// Rule: a subdomain's record that a pointer's zone needs stays too: an NS record whose target lies
// under the pointer needs the address there, which is the subdomain's record. The notice names
// the subdomain under the domain, as it does for a name server of the domain's own zone.
func TestSubdomainThatIsANameServerUnderAPointerKeepsItsRecord(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomain("alice", "alice.example.org")
	if _, err := fixture.service.SubdomainAdded(ctx, alice, "dns"); err != nil {
		t.Fatal(err)
	}
	fixture.addPointerRow("alice.example.org", "example.net")
	fixture.addRecord("alice.example.org", dnsrules.Record{Type: dnsrules.NS, Value: "dns.example.net"})

	change, err := fixture.service.SubdomainsRemoved(ctx, alice, []string{"dns"})
	if want := "The record dns was kept: dns.alice.example.org is a name server of this zone."; err != nil || change.Notice != want {
		t.Errorf("deleting the subdomain answered %q, %v, want the notice %q", change.Notice, err, want)
	}
	fixture.wantRecords("alice.example.org", withRecords("dns A "+sharedAddress, "@ NS dns.example.net.")...)
}

// longPointer is a pointer of 199 bytes, beside which a name of 63 bytes is too long.
var longPointer = strings.Repeat("p", 63) + "." + strings.Repeat("q", 63) + "." + strings.Repeat("r", 63) + ".example"

// Rule: a subdomain that the zone, or the zone of a pointer, cannot take is refused at its
// field and changes nothing: a zone of 300 records, a zone whose request would pass the root
// service's 131072 bytes, and a name too long under a pointer.
func TestSubdomainAZoneCannotTakeIsRefused(t *testing.T) {
	full := "A zone holds at most 300 records."
	tests := map[string]struct {
		fill  func(fixture *fixture)
		label string
		says  string
	}{
		"300 records": {func(fixture *fixture) {
			for number := len(aliceZone); number < dnsrules.MaxRecords; number++ {
				fixture.addRecord("alice.example.org", dnsrules.Record{Name: fmt.Sprintf("t%d", number), Type: dnsrules.TXT, Value: "x"})
			}
		}, "blog", full},
		"131072 bytes": {func(fixture *fixture) {
			for number := range 130 {
				fixture.addRecord("alice.example.org", dnsrules.Record{Name: fmt.Sprintf("t%d", number), Type: dnsrules.TXT, Value: strings.Repeat("x", 1000)})
			}
		}, "blog", full},
		"too long under a pointer": {func(fixture *fixture) {
			fixture.addPointerRow("alice.example.org", longPointer)
		}, strings.Repeat("x", 63), strings.Repeat("x", 63) + " is too long under the pointer " + longPointer + "."},
	}
	for name, test := range tests {
		fixture := newFixture(t)
		alice := fixture.addDomain("alice", "alice.example.org")
		test.fill(fixture)
		before, serial := fixture.records("alice.example.org"), fixture.serial("alice.example.org")

		_, err := fixture.service.SubdomainAdded(ctx, alice, test.label)
		wantRefusedAt(t, err, sites.FieldSubdomain, test.says)
		if fixture.records("alice.example.org") != before || fixture.serial("alice.example.org") != serial {
			t.Errorf("%s: the refused subdomain changed the zone", name)
		}
	}
}

// Rule: a pointer whose zone would break a rule of a zone is refused at its field with the
// pointer named: an NS record whose target lies under the pointer without an address there
// (rule 3), and a name too long under it (rule 6). One that passes sends the zones with it.
func TestPointerWhoseZoneBreaksARuleIsRefused(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomain("alice", "alice.example.org")
	fixture.addRecord("alice.example.org", dnsrules.Record{Type: dnsrules.NS, Value: "dns.example.net"})

	_, err := fixture.service.PointerAdded(ctx, alice, "example.net")
	wantRefusedAt(t, err, sites.FieldPointer, "In the zone of the pointer example.net: dns.example.net is a name server of this zone and needs an address.")

	fixture.addRecord("alice.example.org", dnsrules.Record{Name: strings.Repeat("x", 63), Type: dnsrules.A, Value: sharedAddress})
	_, err = fixture.service.PointerAdded(ctx, alice, longPointer)
	wantRefusedAt(t, err, sites.FieldPointer, strings.Repeat("x", 63)+" is too long under the pointer "+longPointer+".")

	change, err := fixture.service.PointerAdded(ctx, alice, "alice.example.net")
	if err != nil {
		t.Fatal(err)
	}
	fixture.addPointerRow("alice.example.org", "alice.example.net")
	if err := runSteps(change); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("write alice.example.org of alice pointers=alice.example.net records=12", "reload")
}

// Rule: the steps send every record of the domain in the order they were added, with the zone's
// serial, the account and the pointers as they stand when the step runs; the zones of a deleted
// pointer are sent without it.
func TestStepsSendTheZonesAsTheRowsStand(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomainRow("alice", "alice.example.org")
	added, err := fixture.service.DomainAdded(ctx, alice, nil)
	if err != nil {
		t.Fatal(err)
	}
	if phrases := phrases(added); phrases != "Create DNS zone alice.example.org, Reload name server" {
		t.Errorf("the steps of a new domain are %q", phrases)
	}
	fixture.addPointerRow("alice.example.org", "alice.example.net")
	if err := runSteps(added); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("write alice.example.org of alice pointers=alice.example.net records=10", "reload")
	written := fixture.rootService.written["alice.example.org"]
	if written.Serial != fixture.serial("alice.example.org") || written.Records[1] != (rootapi.ZoneRecord{Name: "www", Type: "CNAME", Value: "alice.example.org"}) ||
		written.Records[6] != (rootapi.ZoneRecord{Type: "MX", Value: "mail.alice.example.org", Priority: 10}) {
		t.Errorf("the zones were sent as %+v", written)
	}

	fixture.forgetAsked()
	fixture.exec("DELETE FROM pointers")
	if err := runSteps(fixture.service.PointersRemoved(alice)); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("write alice.example.org of alice pointers= records=10", "reload")
}

// Rule: the zones of domains that are deleted leave the name server, which reloads once.
func TestDomainsRemovedTakeTheirZonesAway(t *testing.T) {
	fixture := newFixture(t)
	one, two := fixture.addDomain("alice", "alice.example.org"), fixture.addDomain("alice", "alice.example.net")

	change := fixture.service.DomainsRemoved([]sites.Domain{one, two})
	if phrases := phrases(change); phrases != "Remove DNS zones of alice.example.org, Remove DNS zones of alice.example.net, Reload name server" {
		t.Errorf("the steps are %q", phrases)
	}
	if err := runSteps(change); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("remove alice.example.org of alice", "remove alice.example.net of alice", "reload")
}

// Rule: a step answers with the root service's refusal or failure as it came, so that the job
// stops there; the reload's refusal is the name server's fixed sentence on the page.
func TestStepsAnswerWithTheRootServicesFailure(t *testing.T) {
	for _, failing := range []string{writeZones, reloadNameServer, removeZones} {
		for _, failure := range []error{refusal, notAnswered} {
			fixture := newFixture(t)
			alice := fixture.addDomain("alice", "alice.example.org")
			fixture.rootService.failures[failing] = failure

			err := errors.Join(runSteps(fixture.service.PointersRemoved(alice)), runSteps(fixture.service.DomainsRemoved([]sites.Domain{alice})))
			if !errors.Is(err, failure) {
				t.Errorf("with %s failing the steps answered %v, want %v", failing, err, failure)
			}
		}
	}
	reload := newFixture(t).service.reloadNameServer()
	if reload.RefusalMeans != "The name server did not accept the change." {
		t.Errorf("a refused reload says %q", reload.RefusalMeans)
	}
}
