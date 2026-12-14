package dns

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/dnsrules"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// numberOf returns the number of the record of a zone that a delete request names it by.
func (fixture *fixture) numberOf(domain string, record dnsrules.Record) string {
	fixture.t.Helper()
	records, err := fixture.service.Records(ctx, domain)
	if err != nil {
		fixture.t.Fatal(err)
	}
	position := slices.IndexFunc(records, func(stored Record) bool { return stored.Record == record })
	if position < 0 {
		fixture.t.Fatalf("the zone of %s has no record %+v", domain, record)
	}
	return strconv.FormatInt(records[position].Number, 10)
}

// wantUnchanged wants the zone of a domain to hold what it held before and its serial, and the
// root service not to have been asked anything.
func (fixture *fixture) wantUnchanged(domain, records string, serial int64) {
	fixture.t.Helper()
	if fixture.records(domain) != records || fixture.serial(domain) != serial {
		fixture.t.Errorf("the zone of %s changed to %q, serial %d", domain, fixture.records(domain), fixture.serial(domain))
	}
	fixture.wantAsked()
}

// Rule: a record typed on a zone page is added after the others, by the rule of its type, with
// the zone's next serial, and the zones of the domain and its pointers are sent and loaded. A
// typed name and target may be the part before the domain or a full name with its period.
func TestAddRecordOfEachType(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomain("alice", "alice.example.org")
	fixture.addPointerRow("alice.example.org", "alice.example.net")
	fixture.forgetAsked()
	typed := []TypedRecord{
		{Name: "shop", Type: "A", Value: "198.51.100.7"},
		{Name: "alice.example.org.", Type: "AAAA", Value: "2001:db8::1"},
		{Name: "_dmarc.eu", Type: "CNAME", Value: "dmarc.example.net."},
		{Name: "eu", Type: "MX", Value: "20 mail"},
		{Name: "alice.example.org.", Type: "NS", Value: "ns.example.net."},
		{Name: "*", Type: "TXT", Value: "<script>alert(1)</script>"},
	}
	for _, record := range typed {
		if err := fixture.service.AddRecord(ctx, alice, record, nil); err != nil {
			t.Fatalf("adding %+v: %v", record, err)
		}
	}
	fixture.wantRecords("alice.example.org", withRecords(
		"shop A 198.51.100.7", "@ AAAA 2001:db8::1", "_dmarc.eu CNAME dmarc.example.net.", "eu MX 20 mail.alice.example.org.",
		"@ NS ns.example.net.", "* TXT <script>alert(1)</script>",
	)...)
	var asked []string
	for count := len(aliceZone) + 1; count <= len(aliceZone)+len(typed); count++ {
		asked = append(asked, fmt.Sprintf("write alice.example.org of alice pointers=alice.example.net records=%d", count), "reload")
	}
	fixture.wantAsked(asked...)
}

// Rule: the serial of a changed zone is the time of the change, or one more than the stored
// serial when that is higher: two changes in one second and a clock set back still raise it.
func TestRecordChangesRaiseTheSerial(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomain("alice", "alice.example.org")
	made := fixture.serial("alice.example.org")
	add := func(name string) {
		t.Helper()
		if err := fixture.service.AddRecord(ctx, alice, TypedRecord{Name: name, Type: "A", Value: sharedAddress}, nil); err != nil {
			t.Fatal(err)
		}
	}

	add("one")
	if serial := fixture.serial("alice.example.org"); serial != made+1 {
		t.Errorf("a change in the second the zone was made gave the serial %d, want %d", serial, made+1)
	}
	fixture.setClock(fixture.clock().Add(time.Hour))
	add("two")
	if serial := fixture.serial("alice.example.org"); serial != fixture.clock().Unix() {
		t.Errorf("a change an hour later gave the serial %d, want the time %d", serial, fixture.clock().Unix())
	}
	later := fixture.serial("alice.example.org")
	fixture.setClock(fixture.clock().Add(-2 * time.Hour))
	if err := fixture.service.DeleteRecords(ctx, alice, []string{fixture.numberOf("alice.example.org", dnsrules.Record{Name: "one", Type: dnsrules.A, Value: sharedAddress})}, nil); err != nil {
		t.Fatal(err)
	}
	if serial := fixture.serial("alice.example.org"); serial != later+1 {
		t.Errorf("a change under a clock set back gave the serial %d, want %d", serial, later+1)
	}
}

// Rule: Add refuses, under the field, a record that breaks a rule of its type, a record that
// exists (also the same record at the domain itself twice), a CNAME beside other records and a
// record beside a CNAME, the 21st of a set, a full zone, and a zone rule the record would break
// in the zone of a pointer, with the pointer named. Nothing is changed or sent.
func TestAddRecordRefused(t *testing.T) {
	full := "A zone holds at most 300 records."
	tests := []struct {
		name  string
		fill  func(fixture *fixture)
		typed TypedRecord
		field string
		says  string
	}{
		{"no type", nil, TypedRecord{Name: "www2", Type: "PTR", Value: "x"}, FieldType, "Choose A, AAAA, CNAME, MX, NS or TXT."},
		{"name of another domain", nil, TypedRecord{Name: "www.other.example.", Type: "A", Value: sharedAddress}, FieldName,
			"A full name must be alice.example.org. or end in .alice.example.org. with the period."},
		{"upper case", nil, TypedRecord{Name: "WWW2", Type: "A", Value: sharedAddress}, FieldName,
			"Give labels of lower-case letters, digits and hyphens joined by dots, such as ftp or shop.eu; a * can only stand first."},
		{"address with a leading zero", nil, TypedRecord{Name: "www2", Type: "A", Value: "203.0.113.011"}, FieldValue,
			"Give an IPv4 address such as 203.0.113.10, without leading zeros."},
		{"text with a quote", nil, TypedRecord{Name: "x", Type: "TXT", Value: `say "hi"`}, FieldValue,
			"Give 1 to 1000 characters of letters, digits, spaces and punctuation, without \" or \\."},
		{"the same record at the domain itself", nil, TypedRecord{Name: "alice.example.org.", Type: "A", Value: sharedAddress}, FieldValue,
			"alice.example.org. already has this A record."},
		{"a CNAME beside records", nil, TypedRecord{Name: "ftp", Type: "CNAME", Value: "alice.example.org."}, FieldValue,
			"ftp is a CNAME and can hold nothing else."},
		{"a record beside a CNAME", nil, TypedRecord{Name: "www", Type: "TXT", Value: "x"}, FieldValue,
			"www is a CNAME and can hold nothing else."},
		{"the 21st of a set", func(fixture *fixture) {
			for number := range dnsrules.MaxRecordsPerSet {
				fixture.addRecord("alice.example.org", dnsrules.Record{Name: "many", Type: dnsrules.TXT, Value: strconv.Itoa(number)})
			}
		}, TypedRecord{Name: "many", Type: "TXT", Value: "one more"}, FieldValue, "many can hold at most 20 TXT records."},
		{"the 301st", func(fixture *fixture) {
			for number := len(aliceZone); number < dnsrules.MaxRecords; number++ {
				fixture.addRecord("alice.example.org", dnsrules.Record{Name: fmt.Sprintf("t%d", number), Type: dnsrules.TXT, Value: "x"})
			}
		}, TypedRecord{Name: "one-more", Type: "TXT", Value: "x"}, FieldValue, full},
		{"131072 bytes", func(fixture *fixture) {
			for number := range 130 {
				fixture.addRecord("alice.example.org", dnsrules.Record{Name: fmt.Sprintf("t%d", number), Type: dnsrules.TXT, Value: strings.Repeat("x", 1000)})
			}
		}, TypedRecord{Name: "one-more", Type: "TXT", Value: strings.Repeat("x", 1000)}, FieldValue, full},
		{"too long under a pointer", func(fixture *fixture) {
			fixture.addPointerRow("alice.example.org", longPointer)
		}, TypedRecord{Name: strings.Repeat("x", 63), Type: "A", Value: sharedAddress}, FieldValue,
			strings.Repeat("x", 63) + " is too long under the pointer " + longPointer + "."},
		{"a name server under a pointer", func(fixture *fixture) {
			fixture.addPointerRow("alice.example.org", "example.net")
		}, TypedRecord{Name: "alice.example.org.", Type: "NS", Value: "dns.example.net."}, FieldValue,
			"In the zone of the pointer example.net: dns.example.net is a name server of this zone and needs an address."},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newFixture(t)
			alice := fixture.addDomain("alice", "alice.example.org")
			if test.fill != nil {
				test.fill(fixture)
			}
			before, serial := fixture.records("alice.example.org"), fixture.serial("alice.example.org")
			fixture.forgetAsked()

			wantRefusedAt(t, fixture.service.AddRecord(ctx, alice, test.typed, nil), test.field, test.says)
			fixture.wantUnchanged("alice.example.org", before, serial)
		})
	}
}

// Rule: Delete selected removes the ticked records and sends the zones without them. It is
// refused as a whole when a ticked number is no record of the domain, and when the zone, or that
// of a pointer, would break a rule: no NS record left, or a name server of the zone left without
// its address. Nothing is changed or sent then.
func TestDeleteRecords(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomain("alice", "alice.example.org")
	fixture.addDomain("alice", "alice.example.net")
	nameServers := []string{
		fixture.numberOf("alice.example.org", dnsrules.Record{Type: dnsrules.NS, Value: "ns1.alice.example.org"}),
		fixture.numberOf("alice.example.org", dnsrules.Record{Type: dnsrules.NS, Value: "ns2.alice.example.org"}),
	}
	ns1 := fixture.numberOf("alice.example.org", dnsrules.Record{Name: "ns1", Type: dnsrules.A, Value: sharedAddress})
	ofTheOtherDomain := fixture.numberOf("alice.example.net", dnsrules.Record{Name: "ftp", Type: dnsrules.A, Value: sharedAddress})
	before, serial := fixture.records("alice.example.org"), fixture.serial("alice.example.org")
	fixture.forgetAsked()

	for _, ticked := range [][]string{{ofTheOtherDomain}, {"0"}, {"x"}, {ns1, "999999"}} {
		if err := fixture.service.DeleteRecords(ctx, alice, ticked, nil); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("deleting %v answered %v, want ErrNotAllowed", ticked, err)
		}
	}
	wantRefusedAt(t, fixture.service.DeleteRecords(ctx, alice, nameServers, nil), "", "A zone needs at least one NS record.")
	wantRefusedAt(t, fixture.service.DeleteRecords(ctx, alice, []string{ns1}, nil), "", "ns1.alice.example.org is a name server of this zone and needs an address.")
	fixture.wantUnchanged("alice.example.org", before, serial)

	// The address of a name server under a pointer counts for the pointer's zone.
	fixture.addPointerRow("alice.example.org", "example.net")
	fixture.addRecord("alice.example.org", dnsrules.Record{Type: dnsrules.NS, Value: "dns.example.net"})
	fixture.addRecord("alice.example.org", dnsrules.Record{Name: "dns", Type: dnsrules.A, Value: sharedAddress})
	dns := fixture.numberOf("alice.example.org", dnsrules.Record{Name: "dns", Type: dnsrules.A, Value: sharedAddress})
	wantRefusedAt(t, fixture.service.DeleteRecords(ctx, alice, []string{dns}, nil), "",
		"In the zone of the pointer example.net: dns.example.net is a name server of this zone and needs an address.")
	fixture.wantAsked()

	// One name server and the same number ticked twice go.
	if err := fixture.service.DeleteRecords(ctx, alice, []string{nameServers[1], nameServers[1]}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantRecords("alice.example.org", slices.DeleteFunc(withRecords("@ NS dns.example.net.", "dns A "+sharedAddress), func(record string) bool {
		return record == "@ NS ns2.alice.example.org."
	})...)
	fixture.wantAsked("write alice.example.org of alice pointers=example.net records=11", "reload")
}

// Rule: MX records lists the MX records at the domain itself, by priority and then by mail
// server. Add takes a full name with its period and a priority and adds the record the zone
// page would; Delete selected takes MX records at the domain itself only, and may leave the
// domain without any.
func TestMXRecords(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomain("alice", "alice.example.org")
	fixture.addRecord("alice.example.org", dnsrules.Record{Name: "eu", Type: dnsrules.MX, Value: "mail.alice.example.org", Priority: 5})
	fixture.forgetAsked()

	wantRefusedAt(t, fixture.service.AddMXRecord(ctx, alice, "mail2", "20", nil), FieldMailServer,
		"Give the mail server's full name with a period at the end, such as mail.example.net.")
	// The priority is one of the page's choice, 0 to 100 in steps of 10, written as the choice
	// writes it.
	for _, priority := range []string{"5", "110", "010", "-10", "", "10 "} {
		wantRefusedAt(t, fixture.service.AddMXRecord(ctx, alice, "mail2.example.com.", priority, nil), FieldPriority, "Choose one from the list.")
	}
	wantRefusedAt(t, fixture.service.AddMXRecord(ctx, alice, "mail.alice.example.org.", "10", nil), FieldMailServer,
		"alice.example.org. already has this MX record.")
	fixture.wantAsked()
	for _, server := range []string{"b.example.com.", "a.example.com."} {
		if err := fixture.service.AddMXRecord(ctx, alice, server, "20", nil); err != nil {
			t.Fatal(err)
		}
	}
	fixture.wantRecords("alice.example.org", withRecords("eu MX 5 mail.alice.example.org.", "@ MX 20 b.example.com.", "@ MX 20 a.example.com.")...)

	listed, err := fixture.service.MXRecords(ctx, "alice.example.org")
	if err != nil {
		t.Fatal(err)
	}
	var shown []string
	for _, record := range listed {
		shown = append(shown, dnsrules.ShownValue(record.Record))
	}
	if got := strings.Join(shown, ", "); got != "10 mail.alice.example.org., 20 a.example.com., 20 b.example.com." {
		t.Errorf("MX records lists %q", got)
	}

	notMX := []string{
		fixture.numberOf("alice.example.org", dnsrules.Record{Name: "ftp", Type: dnsrules.A, Value: sharedAddress}),
		fixture.numberOf("alice.example.org", dnsrules.Record{Name: "eu", Type: dnsrules.MX, Value: "mail.alice.example.org", Priority: 5}),
	}
	for _, number := range notMX {
		if err := fixture.service.DeleteMXRecords(ctx, alice, []string{number}, nil); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("deleting the record %s on MX records answered %v, want ErrNotAllowed", number, err)
		}
	}
	var every []string
	for _, record := range listed {
		every = append(every, strconv.FormatInt(record.Number, 10))
	}
	if err := fixture.service.DeleteMXRecords(ctx, alice, every, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantRecords("alice.example.org", slices.DeleteFunc(withRecords("eu MX 5 mail.alice.example.org."), func(record string) bool {
		return record == "@ MX 10 mail.alice.example.org."
	})...)
}

// Rule: when the root service refuses the zones, the name server's test refuses them or no
// answer comes, the rows and the serial go back and the page says why, ending in "Nothing was
// changed."; the test's words stay out of it.
func TestRecordChangeTheNameServerDoesNotTake(t *testing.T) {
	tests := []struct {
		failing string
		failure error
		says    string
	}{
		{writeZones, refusal, "The server refused: the root service says no. Nothing was changed."},
		{reloadNameServer, refusal, "The name server did not accept the change. Nothing was changed."},
		{reloadNameServer, notAnswered, "The server gave no answer. Nothing was changed."},
	}
	for _, test := range tests {
		fixture := newFixture(t)
		alice := fixture.addDomain("alice", "alice.example.org")
		before, serial := fixture.records("alice.example.org"), fixture.serial("alice.example.org")
		fixture.setClock(fixture.clock().Add(time.Hour))
		fixture.rootService.failures[test.failing] = test.failure

		ftp := fixture.numberOf("alice.example.org", dnsrules.Record{Name: "ftp", Type: dnsrules.A, Value: sharedAddress})
		changes := map[string]error{
			"add":    fixture.service.AddRecord(ctx, alice, TypedRecord{Name: "shop", Type: "A", Value: sharedAddress}, nil),
			"delete": fixture.service.DeleteRecords(ctx, alice, []string{ftp}, nil),
		}
		for change, err := range changes {
			var failed *sites.FailedError
			if !errors.As(err, &failed) || failed.Reason != test.says || !errors.Is(err, test.failure) {
				t.Errorf("%s with %s failing answered %v, want the reason %q", change, test.failing, err, test.says)
			}
		}
		if fixture.records("alice.example.org") != before || fixture.serial("alice.example.org") != serial {
			t.Errorf("with %s failing the rows were not put back", test.failing)
		}
	}
}

// stopsAfterTheFirstStep is an admin who presses Stop in Activity while the first step of a job
// runs: no later step starts.
type stopsAfterTheFirstStep struct{}

func (stopsAfterTheFirstStep) Begin(context.Context, string, []string) {}

func (stopsAfterTheFirstStep) StepStarts(ctx context.Context, position int) bool {
	return position == 0
}

func (stopsAfterTheFirstStep) StepEnded(context.Context, int, []string, bool) {}

func (stopsAfterTheFirstStep) End(context.Context, bool) {}

// Rule: a change stopped after the zones were written and before the reload ends like one that
// failed: the rows and the serial go back, and the zones are sent again from them and loaded,
// so the files do not keep the change.
func TestRecordChangeStoppedBeforeTheReload(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomain("alice", "alice.example.org")
	before, serial := fixture.records("alice.example.org"), fixture.serial("alice.example.org")
	fixture.setClock(fixture.clock().Add(time.Hour))
	fixture.forgetAsked()

	err := fixture.service.AddRecord(ctx, alice, TypedRecord{Name: "shop", Type: "A", Value: sharedAddress}, stopsAfterTheFirstStep{})

	var failed *sites.FailedError
	if !errors.As(err, &failed) || failed.Reason != "An administrator stopped this before it was finished. Nothing was changed." {
		t.Errorf("the answer is %v, want the stop", err)
	}
	if fixture.records("alice.example.org") != before || fixture.serial("alice.example.org") != serial {
		t.Error("the rows were not put back")
	}
	fixture.wantAsked("write alice.example.org of alice pointers= records=11", "write alice.example.org of alice pointers= records=10", "reload")
	if sent := fixture.rootService.written["alice.example.org"]; sent.Serial != serial {
		t.Errorf("the zones were sent last with the serial %d, want the one put back, %d", sent.Serial, serial)
	}
}

// Rule: the job works on the domain as it stands once it holds the server: a domain that is
// gone, another account's or not finished by then is refused, and nothing is changed.
func TestRecordChangeOfADomainThatChanged(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomain("alice", "alice.example.org")
	fixture.exec("UPDATE domains SET not_finished = 1")
	asHostco := alice
	asHostco.Username = "hostco"
	gone := sites.Domain{Name: "gone.example.org", Username: "alice"}
	fixture.forgetAsked()

	for _, domain := range []sites.Domain{alice, asHostco, gone} {
		err := fixture.service.AddRecord(ctx, domain, TypedRecord{Name: "shop", Type: "A", Value: sharedAddress}, nil)
		if !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("adding to %+v answered %v, want ErrNotAllowed", domain, err)
		}
	}
	fixture.wantRecords("alice.example.org", aliceZone...)
	fixture.wantAsked()
}

// Rule: DNS administration lists every finished domain with its owner, the number of its
// records and the targets of its NS records in the order they were added.
func TestSummaries(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDomain("alice", "alice.example.org")
	fixture.addRecord("alice.example.org", dnsrules.Record{Type: dnsrules.NS, Value: "ns.example.net"})
	fixture.addDomain("hostco", "hostco.example")
	fixture.addDomain("alice", "unfinished.example.org")
	fixture.exec("UPDATE domains SET not_finished = 1 WHERE name = 'unfinished.example.org'")

	summaries, err := fixture.service.Summaries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, zone := range summaries {
		got = append(got, fmt.Sprintf("%s %s %d %s", zone.Domain, zone.Owner, zone.Records, strings.Join(zone.NameServers, ",")))
	}
	want := []string{
		"alice.example.org alice 11 ns1.alice.example.org,ns2.alice.example.org,ns.example.net",
		"hostco.example hostco 10 ns1.hostco.example,ns2.hostco.example",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the summaries are\n%q, want\n%q", got, want)
	}
}

// Rule: what CallToFollowRecords was given is asked with the domain and the targets of its MX
// records before the change, and its steps come once the name server has loaded the zones, in the
// same job. When one of them fails the records stay changed and the page says so; when the name
// server does not take the zones, they do not run.
func TestRecordChangeIsFollowedInTheSameJob(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.addDomain("alice", "alice.example.org")
	var told []string
	fixture.service.CallToFollowRecords(func(ctx context.Context, domain sites.Domain, mailServersBefore []string) ([]sites.ZoneStep, error) {
		told = append(told, domain.Name+" before "+strings.Join(mailServersBefore, "+"))
		return []sites.ZoneStep{{
			Step:         steps.Step{Phrase: "Follow", Run: func(ctx context.Context) ([]string, error) { return fixture.rootService.answer("follow") }},
			RefusalMeans: "The follower did not take it.",
		}}, nil
	})
	fixture.forgetAsked()

	if err := fixture.service.AddMXRecord(ctx, alice, "b.example.com.", "20", nil); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(told, ", "); got != "alice.example.org before mail.alice.example.org" {
		t.Errorf("what follows the records was told %q", got)
	}
	fixture.wantAsked("write alice.example.org of alice pointers= records=11", "reload", "follow")

	fixture.rootService.failures["follow"] = refusal
	records := fixture.records("alice.example.org")
	err := fixture.service.AddMXRecord(ctx, alice, "c.example.com.", "30", nil)
	var failed *sites.FailedError
	if !errors.As(err, &failed) || failed.Reason != "The follower did not take it. The records are changed all the same." {
		t.Errorf("a change whose follower failed answered %v", err)
	}
	if fixture.records("alice.example.org") == records {
		t.Error("a change whose follower failed was put back")
	}

	fixture.forgetAsked()
	fixture.rootService.failures = map[string]error{reloadNameServer: refusal}
	if err := fixture.service.AddMXRecord(ctx, alice, "d.example.com.", "40", nil); err == nil {
		t.Error("a change the name server did not take answered no error")
	}
	if asked := strings.Join(fixture.rootService.asked, ", "); strings.Contains(asked, "follow") {
		t.Errorf("a change the name server did not take asked %q, want nothing followed", asked)
	}
}
