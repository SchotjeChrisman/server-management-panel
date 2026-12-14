package dnsrules

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

const address = "203.0.113.10"

// newZone holds the records a new zone of example.com gets, with name servers outside it.
func newZone() []Record {
	return []Record{
		{"", A, address, 0},
		{"www", CNAME, domain, 0},
		{"ftp", A, address, 0},
		{"mail", A, address, 0},
		{"", NS, "ns1.server.example", 0},
		{"", NS, "ns2.server.example", 0},
		{"", MX, "mail.example.com", 10},
		{"", TXT, "v=spf1 a mx -all", 0},
	}
}

func withRecords(records ...Record) []Record {
	return append(newZone(), records...)
}

func withoutType(records []Record, recordType Type) []Record {
	return slices.DeleteFunc(records, func(record Record) bool { return record.Type == recordType })
}

// textRecords returns as many TXT records under names of their own.
func textRecords(count int) []Record {
	records := make([]Record, count)
	for number := range records {
		records[number] = Record{fmt.Sprintf("t%d", number), TXT, "x", 0}
	}
	return records
}

func TestCheckZonesTakes(t *testing.T) {
	zones := []struct {
		name     string
		pointers []string
		records  []Record
	}{
		{"a new zone", nil, newZone()},
		{"a new zone with pointers", []string{"example.org", "shop.example.net"}, newZone()},
		{"name servers under the domain with their addresses", nil, append(withoutType(newZone(), NS),
			Record{"", NS, "ns1.example.com", 0}, Record{"", NS, "ns2.example.com", 0},
			Record{"ns1", A, address, 0}, Record{"ns2", AAAA, "2001:db8::1", 0})},
		{"the domain itself as name server", nil, withRecords(Record{"", NS, domain, 0})},
		{"a name server that only ends like the domain", nil, withRecords(Record{"", NS, "ns1.xexample.com", 0})},
		{"a name server outside the zone", nil, withRecords(Record{"", NS, "ns1.example.net", 0})},
		{"two values under one name and type", nil, withRecords(Record{"ftp", A, "203.0.113.11", 0})},
		{"one mail server with two priorities", nil, withRecords(Record{"", MX, "mail.example.com", 20})},
		{"one value under two names", nil, withRecords(Record{"shop", A, address, 0})},
		{"20 records of one set", nil, withRecords(addressRecords("multi", 20)...)},
		{"300 records", nil, append(newZone(), textRecords(MaxRecords-len(newZone()))...)},
		{"an MX target in the zone without an address", nil, withRecords(Record{"", MX, "mx2.example.com", 20})},
		{"a CNAME alone under its name beside a star", nil, withRecords(Record{"*", A, address, 0})},
	}
	for _, zone := range zones {
		if err := CheckZones(domain, zone.pointers, zone.records); err != nil {
			t.Errorf("%s: CheckZones = %v, want it taken", zone.name, err)
		}
		for _, record := range zone.records {
			if err := CheckRecord(record, domain); err != nil {
				t.Errorf("%s: the record %+v of this test breaks its own rule: %v", zone.name, record, err)
			}
		}
	}
}

// addressRecords returns as many A records under one name, each with an address of its own.
func addressRecords(name string, count int) []Record {
	records := make([]Record, count)
	for number := range records {
		records[number] = Record{name, A, fmt.Sprintf("198.51.100.%d", number+1), 0}
	}
	return records
}

func TestCheckZonesRefuses(t *testing.T) {
	zones := []struct {
		name     string
		pointers []string
		records  []Record
		want     string
	}{
		{"rule 1, a CNAME beside an A record", nil, withRecords(Record{"www", A, address, 0}),
			"www is a CNAME and can hold nothing else."},
		{"rule 1, a record before the CNAME", nil, append([]Record{{"shop", TXT, "x", 0}}, withRecords(Record{"shop", CNAME, domain, 0})...),
			"shop is a CNAME and can hold nothing else."},
		{"rule 1, two CNAMEs under one name", nil, withRecords(Record{"www", CNAME, "example.net", 0}),
			"www is a CNAME and can hold nothing else."},
		{"rule 2, no NS record", nil, withoutType(newZone(), NS),
			"A zone needs at least one NS record."},
		{"rule 3, a name server under the domain without an address", nil, withRecords(Record{"", NS, "ns1.example.com", 0}),
			"ns1.example.com is a name server of this zone and needs an address."},
		{"rule 3, an address under another name only", nil, withRecords(Record{"", NS, "ns1.example.com", 0}, Record{"ns1.x", A, address, 0}, Record{"x.ns1", A, address, 0}),
			"ns1.example.com is a name server of this zone and needs an address."},
		{"rule 3, a name server named by a star record only", nil, withRecords(Record{"", NS, "ns1.example.com", 0}, Record{"*", A, address, 0}),
			"ns1.example.com is a name server of this zone and needs an address."},
		{"rule 3, the domain itself without an address", nil, append(withoutType(newZone(), A), Record{"", NS, domain, 0}),
			"example.com is a name server of this zone and needs an address."},
		{"rule 3 in a pointer's zone", []string{"example.org"}, withRecords(Record{"", NS, "ns1.example.org", 0}),
			"In the zone of the pointer example.org: ns1.example.org is a name server of this zone and needs an address."},
		{"rule 4, the 21st record of a set", nil, withRecords(addressRecords("multi", 21)...),
			"multi can hold at most 20 A records."},
		{"rule 4, the 21st at the domain itself", nil, withRecords(addressRecords("", 20)...),
			"example.com. can hold at most 20 A records."},
		{"rule 5, a record twice", nil, withRecords(Record{"ftp", A, address, 0}),
			"ftp already has this A record."},
		{"rule 5, an MX record twice", nil, withRecords(Record{"", MX, "mail.example.com", 10}),
			"example.com. already has this MX record."},
		{"rule 5, the 301st record", nil, append(newZone(), textRecords(MaxRecords-len(newZone())+1)...),
			"A zone holds at most 300 records."},
	}
	for _, zone := range zones {
		err := CheckZones(domain, zone.pointers, zone.records)
		if err == nil || err.Error() != zone.want {
			t.Errorf("%s: CheckZones = %v, want %q", zone.name, err, zone.want)
		}
	}
}

// Rule 6: a name of 253 bytes with a domain of 4 bytes fits, and is too long beside a pointer of
// 5 bytes or more.
func TestCheckZonesNameUnderAPointer(t *testing.T) {
	const shortDomain = "a.io"
	longName := label63 + "." + label63 + "." + label63 + "." + strings.Repeat("b", 56)
	if len(longName+"."+shortDomain) != MaxNameBytes {
		t.Fatalf("the long name of this test has %d bytes with the domain, want %d", len(longName+"."+shortDomain), MaxNameBytes)
	}
	records := []Record{
		{"", NS, "ns1.server.example", 0},
		{longName, TXT, "x", 0},
	}
	for _, record := range records {
		if err := CheckRecord(record, shortDomain); err != nil {
			t.Fatalf("CheckRecord(%+v) = %v, want the record taken alone", record, err)
		}
	}
	if err := CheckZones(shortDomain, []string{"b.io"}, records); err != nil {
		t.Errorf("CheckZones with a pointer as long as the domain = %v, want it taken", err)
	}
	for _, pointer := range []string{"ab.io", strings.Repeat("p", 76) + ".com"} {
		err := CheckZones(shortDomain, []string{"b.io", pointer}, records)
		want := longName + " is too long under the pointer " + pointer + "."
		if err == nil || err.Error() != want {
			t.Errorf("CheckZones with the pointer %s = %v, want %q", pointer, err, want)
		}
	}
	tooLong := []Record{{"", NS, "ns1.server.example", 0}, {longName + "b", TXT, "x", 0}}
	if err := CheckZones(shortDomain, nil, tooLong); err == nil {
		t.Errorf("CheckZones with a name of 254 bytes under the domain was taken, want it refused")
	}
}
