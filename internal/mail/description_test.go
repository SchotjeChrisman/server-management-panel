package mail

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

// Rule: this server takes a domain's mail unless its zone has MX records and none of them names
// mail.<domain>, the domain itself or the panel's hostname; a domain without MX records is taken.
func TestTakesMailOf(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		mailServers []string
		hostname    string
		isTaken     bool
	}{
		{nil, hostname, true},
		{[]string{"mail.example.org"}, hostname, true},
		{[]string{"example.org"}, hostname, true},
		{[]string{hostname}, hostname, true},
		{[]string{"mx.other.example", "mail.example.org"}, hostname, true},
		{[]string{"mx.other.example"}, hostname, false},
		{[]string{"mx1.other.example", "mx2.other.example"}, hostname, false},
		{[]string{"mail.example.org.other.example"}, hostname, false},
		{[]string{"other.example.org"}, hostname, false},
		// Without a hostname, an empty name is no name of this server.
		{[]string{""}, "", false},
	} {
		if got := takesMailOf("example.org", test.hostname, test.mailServers); got != test.isTaken {
			t.Errorf("MX %q with the hostname %q: taken %t, want %t", test.mailServers, test.hostname, got, test.isTaken)
		}
	}
}

// Rule: the description of a domain holds everything of its rows, the address of its account,
// its pointers, suspended by its own mark or its account kept out, and local by its MX records.
func TestDomainFields(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addMailbox(aliceDomain, "half", 50, true)
	fixture.addForwarder(aliceDomain, "sales", "a@example.net,b@example.net")
	fixture.exec("INSERT INTO mail_autoresponders (domain, name, text, cc) VALUES (?, 'help', 'We answer soon.', 'boss@example.net'), (?, 'info', 'Hi.', '')", aliceDomain, aliceDomain)
	fixture.addVacation(aliceDomain, "alice")
	fixture.exec("INSERT INTO mail_domains (domain, catch_all_kind, catch_all_address, adult) VALUES (?, 'address', 'all@example.net', 1)", aliceDomain)
	fixture.exec(`INSERT INTO mail_blocks (domain, kind, value) VALUES (?, 'address', 'spam@example.net'), (?, 'domain', 'spam.example'),
		(?, 'word', 'cheap pills'), (?, 'size', '2048')`, aliceDomain, aliceDomain, aliceDomain, aliceDomain)
	fixture.addPointer(aliceDomain, "alice.example.com")
	fixture.addForwarder(alanDomain, "other", ":fail:")

	fields, err := fixture.service.domainFields(ctx, fixture.domain(aliceDomain))
	if err != nil {
		t.Fatal(err)
	}
	want := rootapi.MailDomainFields{
		Username: "alice", Domain: aliceDomain, Address: aliceAddress, Pointers: []string{"alice.example.com"}, Local: true,
		Mailboxes:        []rootapi.Mailbox{{Name: "half", SizeMB: 50}, {Name: "info", SizeMB: 0}},
		Forwarders:       []rootapi.Forwarder{{Name: "sales", Destination: "a@example.net,b@example.net"}},
		Autoresponders:   []rootapi.Autoresponder{{Name: "help", CC: "boss@example.net"}, {Name: "info"}},
		Vacations:        []rootapi.Vacation{{Name: "alice", Start: 100, End: 200}},
		CatchAll:         "all@example.net",
		BlockedAddresses: []string{"spam@example.net"}, BlockedDomains: []string{"spam.example"}, BlockedWords: []string{"cheap pills"},
		MaxKB: 2048, Adult: true,
	}
	if !reflect.DeepEqual(fields, want) {
		t.Errorf("the description is\n%+v, want\n%+v", fields, want)
	}

	// A domain with nothing of its own is described all the same.
	empty, err := fixture.service.domainFields(ctx, fixture.domain(alanDomain))
	if err != nil {
		t.Fatal(err)
	}
	if empty.Address != alanAddress || empty.CatchAll != "" || len(empty.Mailboxes) != 0 || empty.Suspended || !empty.Local {
		t.Errorf("the description of %s is %+v", alanDomain, empty)
	}
}

func TestDomainFieldsOfCatchAllKinds(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.setCatchAll(aliceDomain, CatchAllIgnore, "")
	fields, err := fixture.service.domainFields(ctx, fixture.domain(aliceDomain))
	if err != nil {
		t.Fatal(err)
	}
	if fields.CatchAll != ":blackhole:" {
		t.Errorf("Ignore is sent as %q, want :blackhole:", fields.CatchAll)
	}
	fixture.exec("UPDATE mail_domains SET catch_all_kind = 'fail'")
	fields, err = fixture.service.domainFields(ctx, fixture.domain(aliceDomain))
	if err != nil {
		t.Fatal(err)
	}
	if fields.CatchAll != "" {
		t.Errorf("Fail is sent as %q, want nothing", fields.CatchAll)
	}
}

// Rule: a domain is suspended for the mail servers by its own mark and while its account is
// kept out, a user also by its reseller's suspension; and not local when its MX records name
// another server.
func TestDomainFieldsSuspendedAndLocal(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	suspended := func() bool {
		t.Helper()
		fields, err := fixture.service.domainFields(ctx, fixture.domain(aliceDomain))
		if err != nil {
			t.Fatal(err)
		}
		return fields.Suspended
	}
	if suspended() {
		t.Error("an active domain is sent as suspended")
	}
	fixture.exec("UPDATE domains SET suspended = 1 WHERE name = ?", aliceDomain)
	if !suspended() {
		t.Error("a suspended domain is not sent as suspended")
	}
	fixture.exec("UPDATE domains SET suspended = 0")
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'hostco'")
	if !suspended() {
		t.Error("the domain of a user whose reseller is suspended is not sent as suspended")
	}

	fixture.addMXRecords(aliceDomain, "mx.other.example")
	fields, err := fixture.service.domainFields(ctx, fixture.domain(aliceDomain))
	if err != nil {
		t.Fatal(err)
	}
	goesElsewhere, err := fixture.service.GoesElsewhere(ctx, fixture.domain(aliceDomain))
	if err != nil {
		t.Fatal(err)
	}
	if fields.Local || !goesElsewhere {
		t.Errorf("a domain whose MX names another server is local=%t and goes elsewhere=%t", fields.Local, goesElsewhere)
	}
	fixture.exec("INSERT INTO dns_records (domain, name, type, value, priority, subdomain) VALUES (?, '', 'MX', ?, 20, 0)", aliceDomain, hostname)
	if goesElsewhere, err := fixture.service.GoesElsewhere(ctx, fixture.domain(aliceDomain)); err != nil || goesElsewhere {
		t.Errorf("a domain whose MX names the hostname goes elsewhere=%t, %v", goesElsewhere, err)
	}
}

// Rule: a description that would pass the root service's 131072 bytes of a request is refused
// with "This domain's mail settings are full."
func TestCheckFits(t *testing.T) {
	t.Parallel()
	fields := rootapi.MailDomainFields{Username: "alice", Domain: aliceDomain, Address: aliceAddress}
	if err := checkFits(fields); err != nil {
		t.Errorf("a small description is refused: %v", err)
	}
	for len(fields.Forwarders) < 500 {
		fields.Forwarders = append(fields.Forwarders, rootapi.Forwarder{Name: strings.Repeat("f", 32), Destination: strings.Repeat("d", 250) + "@example.net"})
	}
	if err := checkFits(fields); !errors.Is(err, errMailFull) {
		t.Errorf("a description of more than 131072 bytes answers %v, want it refused as full", err)
	}
	wantRefusedAt(t, checkFits(fields), "", "This domain's mail settings are full.")
}
