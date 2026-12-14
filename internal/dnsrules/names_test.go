package dnsrules

import (
	"strings"
	"testing"
)

const domain = "example.com"

var (
	label63 = strings.Repeat("a", 63)
	label64 = strings.Repeat("a", 64)
	// The longest part before example.com: with ".example.com" it has 253 bytes.
	part241 = label63 + "." + label63 + "." + label63 + "." + strings.Repeat("b", 49)
	part242 = label63 + "." + label63 + "." + label63 + "." + strings.Repeat("b", 50)
)

func TestParseName(t *testing.T) {
	if len(part241+"."+domain) != 253 || len(part242+"."+domain) != 254 {
		t.Fatalf("the long names of this test have %d and %d bytes with the domain, want 253 and 254", len(part241+"."+domain), len(part242+"."+domain))
	}
	taken := []struct {
		recordType Type
		typed      string
		want       string
	}{
		{A, "ftp", "ftp"},
		{A, "ftp.example.com.", "ftp"},
		{A, "example.com.", ""},
		{A, "shop.eu", "shop.eu"},
		{A, "shop.eu.example.com.", "shop.eu"},
		// Without its period a full name is a part like any other.
		{A, "example.com", "example.com"},
		{A, "*", "*"},
		{A, "*.shop", "*.shop"},
		{A, "web-01", "web-01"},
		{A, "0", "0"},
		{A, label63, label63},
		{A, part241, part241},
		{A, part241 + ".example.com.", part241},
		{AAAA, "*.shop.example.com.", "*.shop"},
		{MX, "example.com.", ""},
		{MX, "shop", "shop"},
		{NS, "example.com.", ""},
		{CNAME, "www", "www"},
		{CNAME, "*", "*"},
		{CNAME, "_dmarc", "_dmarc"},
		{CNAME, "_acme-challenge.shop.example.com.", "_acme-challenge.shop"},
		{CNAME, "_" + strings.Repeat("a", 62), "_" + strings.Repeat("a", 62)},
		{TXT, "example.com.", ""},
		{TXT, "_dmarc.example.com.", "_dmarc"},
		{TXT, "*._domainkey", "*._domainkey"},
		{TXT, "mail._domainkey", "mail._domainkey"},
	}
	for _, test := range taken {
		name, err := ParseName(test.recordType, test.typed, domain)
		if err != nil || name != test.want {
			t.Errorf("ParseName(%s, %q) = %q, %v, want %q", test.recordType, test.typed, name, err, test.want)
		}
	}

	refused := []struct {
		recordType Type
		typed      string
	}{
		{A, ""},
		{A, "."},
		{A, ".example.com."},
		{A, "..example.com."},
		{A, "ftp."},
		{A, "ftp.example.com.."},
		{A, "www.other.example."},
		{A, "xexample.com."},
		{A, "ftp.xexample.com."},
		{A, "Ftp"},
		{A, "FTP.example.com."},
		{A, "ftp.EXAMPLE.COM."},
		{A, "EXAMPLE.COM."},
		{A, "$INCLUDE /etc/passwd"},
		{A, "$INCLUDE"},
		{A, "$GENERATE"},
		{A, "$GENERATE 1-9 x$ A 1.2.3.4"},
		{TXT, "$INCLUDE"},
		{CNAME, "$GENERATE"},
		{A, "@"},
		{TXT, "@"},
		{MX, "@"},
		{A, "a b"},
		{A, "a\tb"},
		{A, "a\nb"},
		{A, "a\rb"},
		{A, "a;b"},
		{A, "a(b"},
		{A, "a)b"},
		{A, `a"b`},
		{A, `a\b`},
		{A, "a\x00b"},
		{A, " ftp"},
		{A, "ftp "},
		{A, "ftp\n"},
		{A, "exämple"},
		{A, "ftp\xff"},
		{A, "ftp..x"},
		{A, "-ftp"},
		{A, "ftp-"},
		{A, "f_tp"},
		{A, "ftp/x"},
		{A, label64},
		{A, label64 + ".example.com."},
		{A, part242},
		{A, part242 + ".example.com."},
		{A, "www.*"},
		{A, "**"},
		{A, "*x"},
		{A, "*.*"},
		{TXT, "a.*"},
		{CNAME, "www.*"},
		{A, "_x"},
		{AAAA, "_x"},
		{MX, "_x"},
		{MX, "_x.example.com."},
		{A, "*._x"},
		{TXT, "_"},
		{TXT, "__x"},
		{TXT, "_-x"},
		{TXT, "_x-"},
		{TXT, "x_"},
		{CNAME, "_" + label63},
		{NS, "shop"},
		{NS, "ns1"},
		{NS, "shop.example.com."},
		{NS, "*"},
		{CNAME, "example.com."},
	}
	for _, test := range refused {
		if name, err := ParseName(test.recordType, test.typed, domain); err == nil {
			t.Errorf("ParseName(%s, %q) = %q, want it refused", test.recordType, test.typed, name)
		}
	}
}

func TestShownName(t *testing.T) {
	if shown := ShownName("", domain); shown != "example.com." {
		t.Errorf("ShownName of the domain itself = %q, want example.com.", shown)
	}
	if shown := ShownName("shop.eu", domain); shown != "shop.eu" {
		t.Errorf("ShownName(shop.eu) = %q, want the part", shown)
	}
}
