package dnsrules

import (
	"strings"
	"testing"
)

// The value the plan tried against BIND: it came back from the name server byte for byte.
const zoneFileSyntaxText = "$INCLUDE /etc/passwd ; not a comment ( still text ) @ $ORIGIN x. <a href=x>&"

func TestParseValue(t *testing.T) {
	taken := []struct {
		recordType   Type
		typed        string
		wantValue    string
		wantPriority int
	}{
		{A, "203.0.113.10", "203.0.113.10", 0},
		{A, "0.0.0.0", "0.0.0.0", 0},
		{A, "127.0.0.1", "127.0.0.1", 0},
		{AAAA, "2001:db8::1", "2001:db8::1", 0},
		{AAAA, "::1", "::1", 0},
		{AAAA, "fe80::1", "fe80::1", 0},
		{CNAME, "example.com.", "example.com", 0},
		{CNAME, "shop", "shop.example.com", 0},
		{CNAME, "www.other.example.", "www.other.example", 0},
		{CNAME, "_dmarc", "_dmarc.example.com", 0},
		{CNAME, "_dmarc.example.net.", "_dmarc.example.net", 0},
		{CNAME, "_a._b.example.net.", "_a._b.example.net", 0},
		{NS, "ns1", "ns1.example.com", 0},
		{NS, "ns1.example.net.", "ns1.example.net", 0},
		// Without its period a full name lies under the domain.
		{NS, "ns1.example.net", "ns1.example.net.example.com", 0},
		{MX, "10 mail.example.com.", "mail.example.com", 10},
		{MX, "0 mail", "mail.example.com", 0},
		{MX, "65535 mx.example.net.", "mx.example.net", 65535},
		{TXT, "v=spf1 a mx -all", "v=spf1 a mx -all", 0},
		{TXT, zoneFileSyntaxText, zoneFileSyntaxText, 0},
		{TXT, " ", " ", 0},
		{TXT, "~!#%&'*+,-./:<=>?[]^`{|}", "~!#%&'*+,-./:<=>?[]^`{|}", 0},
		{TXT, strings.Repeat("x", 1000), strings.Repeat("x", 1000), 0},
	}
	for _, test := range taken {
		value, priority, err := ParseValue(test.recordType, test.typed, domain)
		if err != nil || value != test.wantValue || priority != test.wantPriority {
			t.Errorf("ParseValue(%s, %q) = %q, %d, %v, want %q, %d", test.recordType, test.typed, value, priority, err, test.wantValue, test.wantPriority)
		}
	}

	refused := []struct {
		recordType Type
		typed      string
	}{
		{A, ""},
		{A, "203.0.113.011"},
		{A, "1.2.3"},
		{A, "1.2.3.4.5"},
		{A, "256.1.1.1"},
		{A, " 203.0.113.10"},
		{A, "203.0.113.10 "},
		{A, "203.0.113.10\n"},
		{A, "2001:db8::1"},
		{A, "::ffff:192.0.2.1"},
		{AAAA, ""},
		{AAAA, "2001:DB8::1"},
		{AAAA, "2001:db8:0:0::1"},
		{AAAA, "2001:0db8::1"},
		{AAAA, "::ffff:192.0.2.1"},
		{AAAA, "fe80::1%eth0"},
		{AAAA, "203.0.113.10"},
		{AAAA, "[2001:db8::1]"},
		{CNAME, ""},
		{CNAME, "."},
		{CNAME, "$INCLUDE /etc/passwd"},
		{CNAME, "$INCLUDE."},
		{CNAME, "$GENERATE"},
		{CNAME, "$GENERATE.example.net."},
		{CNAME, "@"},
		{CNAME, "@."},
		{CNAME, "a b"},
		{CNAME, "a\tb.example.net."},
		{CNAME, "a\nb"},
		{CNAME, "a;b"},
		{CNAME, "a(b"},
		{CNAME, `a"b`},
		{CNAME, `a\b`},
		{CNAME, "Mail.example.net."},
		{CNAME, "*.example.net."},
		{CNAME, "_dmarc."},
		{CNAME, "example._x."},
		{CNAME, "a..example.net."},
		{CNAME, "1.2.3.4."},
		{CNAME, "example.net.."},
		{CNAME, label64 + ".example.net."},
		{NS, ""},
		{NS, "_x"},
		{NS, "_x.example.net."},
		{NS, "ns1.example.net. "},
		{NS, "$INCLUDE /etc/passwd"},
		{NS, "$GENERATE."},
		{NS, "@"},
		{NS, "ns1;x"},
		{NS, "ns1(x"},
		{NS, `ns1"x`},
		{NS, `ns1\x`},
		{MX, ""},
		{MX, "10"},
		{MX, "10 "},
		{MX, "mail.example.com."},
		{MX, "010 mail.example.com."},
		{MX, "00 mail.example.com."},
		{MX, "65536 mail.example.com."},
		{MX, "-1 mail.example.com."},
		{MX, "+10 mail.example.com."},
		{MX, "1e3 mail.example.com."},
		{MX, "10  mail.example.com."},
		{MX, " 10 mail.example.com."},
		{MX, "10\tmail.example.com."},
		{MX, "10 mail.example.com. "},
		{MX, "10 _x"},
		{MX, "10 _x.example.net."},
		{MX, "10 $INCLUDE"},
		{MX, "10 @"},
		{MX, "10 mail;x"},
		{TXT, ""},
		{TXT, strings.Repeat("x", 1001)},
		{TXT, `say "hi"`},
		{TXT, `a\b`},
		{TXT, `a\`},
		{TXT, "a\x7fb"},
		{TXT, "a\x80b"},
		{TXT, "a\xffb"},
		{TXT, "café"},
		{TXT, "a\nb"},
		{TXT, "a\rb"},
		{TXT, "a\tb"},
		{TXT, "a\x00b"},
		{"PTR", "host.example.net."},
	}
	for _, test := range refused {
		if value, priority, err := ParseValue(test.recordType, test.typed, domain); err == nil {
			t.Errorf("ParseValue(%s, %q) = %q, %d, want it refused", test.recordType, test.typed, value, priority)
		}
	}
}

func TestCheckRecord(t *testing.T) {
	taken := []Record{
		{"", A, "203.0.113.10", 0},
		{"*.shop", AAAA, "2001:db8::1", 0},
		{"_dmarc", CNAME, "_dmarc.example.net", 0},
		{"", MX, "mail.example.com", 65535},
		{"", MX, "mail.example.com", 0},
		{"", NS, "ns1.example.com", 0},
		{"_dmarc", TXT, "v=DMARC1; p=none", 0},
	}
	for _, record := range taken {
		if err := CheckRecord(record, domain); err != nil {
			t.Errorf("CheckRecord(%+v) = %v, want it taken", record, err)
		}
	}
	refused := []Record{
		{"", "PTR", "host.example.net", 0},
		{"", "a", "203.0.113.10", 0},
		{"", "", "203.0.113.10", 0},
		{"", A, "203.0.113.10", 10},
		{"", TXT, "text", 1},
		{"", NS, "ns1.example.com", 10},
		{"", MX, "mail.example.com", 65536},
		{"", MX, "mail.example.com", -1},
		{"", MX, "mail.example.com.", 10},
		{"", CNAME, "example.net", 0},
		{"", NS, "ns1.example.com.", 0},
		{"shop", NS, "ns1.example.net", 0},
		{"_x", A, "203.0.113.10", 0},
		{"Shop", A, "203.0.113.10", 0},
		{part242, A, "203.0.113.10", 0},
		{"\nshop", A, "203.0.113.10", 0},
	}
	for _, record := range refused {
		if err := CheckRecord(record, domain); err == nil {
			t.Errorf("CheckRecord(%+v) was taken, want it refused", record)
		}
	}
}

func TestShownValue(t *testing.T) {
	tests := []struct {
		record Record
		want   string
	}{
		{Record{"", A, "203.0.113.10", 0}, "203.0.113.10"},
		{Record{"", AAAA, "2001:db8::1", 0}, "2001:db8::1"},
		{Record{"www", CNAME, "example.com", 0}, "example.com."},
		{Record{"", NS, "ns1.example.com", 0}, "ns1.example.com."},
		{Record{"", MX, "mail.example.com", 10}, "10 mail.example.com."},
		{Record{"", TXT, "v=spf1 a mx -all", 0}, "v=spf1 a mx -all"},
	}
	for _, test := range tests {
		if shown := ShownValue(test.record); shown != test.want {
			t.Errorf("ShownValue(%+v) = %q, want %q", test.record, shown, test.want)
		}
	}
}

// What is shown, typed again, gives back what is kept.
func TestShownValueParsesBack(t *testing.T) {
	records := []Record{
		{"", A, "203.0.113.10", 0},
		{"www", CNAME, "_dmarc.example.net", 0},
		{"", NS, "ns1.example.com", 0},
		{"", MX, "mx.example.net", 20},
		{"", TXT, zoneFileSyntaxText, 0},
	}
	for _, record := range records {
		value, priority, err := ParseValue(record.Type, ShownValue(record), domain)
		if err != nil || value != record.Value || priority != record.Priority {
			t.Errorf("ParseValue(ShownValue(%+v)) = %q, %d, %v", record, value, priority, err)
		}
	}
}
