package rootservice

import (
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

const (
	alicePointer = "example.net"
	aliceSerial  = 1765400000
)

// newZoneRecords are the eight records a new zone of alice's domain gets, with its two name
// servers, in the plan's order.
func newZoneRecords(firstNameServer, secondNameServer string) []rootapi.ZoneRecord {
	return []rootapi.ZoneRecord{
		{Name: "", Type: "A", Value: address},
		{Name: "www", Type: "CNAME", Value: aliceDomain},
		{Name: "ftp", Type: "A", Value: address},
		{Name: "mail", Type: "A", Value: address},
		{Name: "", Type: "NS", Value: firstNameServer},
		{Name: "", Type: "NS", Value: secondNameServer},
		{Name: "", Type: "MX", Value: "mail." + aliceDomain, Priority: 10},
		{Name: "", Type: "TXT", Value: "v=spf1 a mx -all"},
	}
}

// aliceZones is a new zone of alice's domain on a server where nothing was set up: its name
// servers are ns1 and ns2 of the domain itself, which get the account's address.
func aliceZones() rootapi.ZonesFields {
	records := append(newZoneRecords("ns1."+aliceDomain, "ns2."+aliceDomain),
		rootapi.ZoneRecord{Name: "ns1", Type: "A", Value: address},
		rootapi.ZoneRecord{Name: "ns2", Type: "A", Value: address},
	)
	return rootapi.ZonesFields{Username: alice, Domain: aliceDomain, Serial: aliceSerial, Records: records}
}

func zonesWith(records []rootapi.ZoneRecord) rootapi.ZonesFields {
	zones := aliceZones()
	zones.Records = records
	return zones
}

func TestZoneFilesAgainstGoldenFiles(t *testing.T) {
	everyType := []rootapi.ZoneRecord{
		{Name: "", Type: "A", Value: address},
		{Name: "*", Type: "A", Value: "198.51.100.7"},
		{Name: "v6", Type: "AAAA", Value: "2001:db8::1"},
		{Name: "www", Type: "CNAME", Value: aliceDomain},
		{Name: "_dmarc.shop", Type: "CNAME", Value: "_dmarc.elsewhere.example"},
		{Name: "", Type: "MX", Value: "mail.elsewhere.example", Priority: 0},
		{Name: "lists", Type: "MX", Value: "mx.elsewhere.example", Priority: 65535},
		{Name: "", Type: "NS", Value: "ns1.elsewhere.example"},
		{Name: "", Type: "NS", Value: "ns2.elsewhere.example"},
		{Name: "_dmarc", Type: "TXT", Value: "v=DMARC1; p=none"},
		{Name: "t255", Type: "TXT", Value: strings.Repeat("a", 254) + "b"},
		{Name: "t256", Type: "TXT", Value: strings.Repeat("a", 255) + "b"},
		{Name: "t1000", Type: "TXT", Value: strings.Repeat("a", 254) + "b" + strings.Repeat("c", 254) + "d" + strings.Repeat("e", 254) + "f" + strings.Repeat("g", 234) + "h"},
	}
	ofSettings := newZoneRecords("ns1.panel.example", "ns2.panel.example")
	tests := []struct {
		golden string
		zones  rootapi.ZonesFields
		zone   string
	}{
		{"zone-name-servers-of-the-account-above.db", zonesWith(newZoneRecords("ns1.reseller.example", "ns2.reseller.example")), aliceDomain},
		{"zone-name-servers-of-settings.db", zonesWith(ofSettings), aliceDomain},
		{"zone-name-servers-of-the-domain.db", aliceZones(), aliceDomain},
		{"zone-every-type.db", zonesWith(everyType), aliceDomain},
		{"zone-pointer.db", aliceZones(), alicePointer},
	}
	for _, test := range tests {
		t.Run(test.golden, func(t *testing.T) {
			test.zones.Pointers = []string{alicePointer}
			if err := checkZones(test.zones); err != nil {
				t.Fatalf("the request is refused: %v", err)
			}
			content, err := zoneFileContent(test.zones, test.zone)
			if err != nil {
				t.Fatal(err)
			}
			checkGolden(t, test.golden, content)
		})
	}
}

// nastyRecords are valid records with what matters in a zone file: stars, service labels, the
// longest label and name, the characters of zone-file syntax inside a text, and texts that fill
// one, two and four quoted pieces.
func nastyRecords() []rootapi.ZoneRecord {
	longestLabel := strings.Repeat("x", 63)
	// 253 bytes with ".example.org" and with ".example.net".
	longestName := longestLabel + "." + longestLabel + "." + longestLabel + "." + strings.Repeat("y", 49)
	return []rootapi.ZoneRecord{
		{Name: "", Type: "NS", Value: "ns1.elsewhere.example"},
		{Name: "", Type: "A", Value: "0.0.0.0"},
		{Name: "*", Type: "A", Value: "255.255.255.255"},
		{Name: "*.a-b.c0", Type: "AAAA", Value: "::"},
		{Name: "123", Type: "AAAA", Value: "::1"},
		{Name: longestLabel, Type: "A", Value: address},
		{Name: longestName, Type: "TXT", Value: "x"},
		{Name: "xn--bcher-kva", Type: "MX", Value: "xn--bcher-kva." + aliceDomain, Priority: 0},
		{Name: "*.w", Type: "CNAME", Value: aliceDomain},
		{Name: "_acme-challenge.x", Type: "CNAME", Value: "_acme-challenge.elsewhere.example"},
		{Name: "_dmarc", Type: "TXT", Value: "$INCLUDE /etc/passwd ; not a comment ( still text ) @ $ORIGIN x. <a href=x>&"},
		{Name: "", Type: "TXT", Value: " "},
		{Name: "", Type: "TXT", Value: " $GENERATE 1-9 x$ A 1.2.3.4 "},
		{Name: "", Type: "TXT", Value: "'single' `back` {braces} [brackets] ;;; ((( ))) @@@ $$$"},
		{Name: "_x", Type: "TXT", Value: strings.Repeat(";", 255)},
		{Name: "_y", Type: "TXT", Value: strings.Repeat("(", 256)},
		{Name: "_z", Type: "TXT", Value: strings.Repeat("$", 1000)},
	}
}

func TestEveryLineOfAZoneFileBeginsWithAFullNameOfItsZone(t *testing.T) {
	job := newJob(t, twoAccounts())
	zones := zonesWith(nastyRecords())
	zones.Pointers = []string{alicePointer, "a.io"}

	ask(t, job, rootapi.WriteZones, zones)

	for _, zone := range zoneNamesOf(zones) {
		lines := strings.Split(strings.TrimSuffix(readFile(t, job.path(zoneFile(aliceDomain, zone))), "\n"), "\n")
		if len(lines) != len(zones.Records)+3 {
			t.Errorf("the zone %s has %d lines, want one per record and three more", zone, len(lines))
		}
		if !strings.HasPrefix(lines[0], "; Written by the server panel for account alice1, domain example.org.") || lines[1] != "$TTL 3600" {
			t.Errorf("the zone %s begins %q, want the comment and the $TTL line", zone, lines[:2])
		}
		for _, line := range lines[2:] {
			owner, _, _ := strings.Cut(line, " ")
			if owner != zone+"." && !strings.HasSuffix(owner, "."+zone+".") {
				t.Errorf("a line of the zone %s begins with %q, which is no full name of the zone: %q", zone, owner, line)
			}
		}
	}
}
