package web

import (
	"net/http"
	"net/url"
	"testing"

	"serverpanel/internal/accounts"
)

// What the limit fields show for stored limits, posted back as it is, gives the same limits.
func TestLimitFieldsRoundTrip(t *testing.T) {
	unlimited := accounts.Limit{Unlimited: true}
	stored := accounts.Limits{
		BandwidthMB: accounts.Limit{Value: 50000}, DiskSpaceMB: accounts.Limit{Value: 5000}, Domains: accounts.Limit{Value: 3},
		Subdomains: unlimited, EmailAccounts: accounts.Limit{Value: 25}, Forwarders: accounts.Limit{Value: 0},
		MailingLists: accounts.Limit{Value: 2}, Autoresponders: unlimited, MySQLDatabases: accounts.Limit{Value: 5},
		DomainPointers: accounts.Limit{Value: accounts.MaxLimit}, FTPAccounts: accounts.Limit{Value: 7},
		AnonymousFTP: true, SSL: true, DNSControl: true,
	}
	forReseller := stored
	forReseller.IPs = accounts.Limit{Value: 3}
	forReseller.ShareServerIP = true
	forReseller.NameServers = accounts.NameServersThreeIPs

	tests := []struct {
		kind       accounts.PackageKind
		limits     accounts.Limits
		fieldCount int
	}{
		// Eleven numbers and the tick boxes; a reseller has IPs and the name servers as well.
		{accounts.KindUser, stored, 12},
		{accounts.KindReseller, forReseller, 14},
	}
	for _, test := range tests {
		fields := limitFields(limitsAsTyped(test.limits), test.kind)
		if len(fields) != test.fieldCount {
			t.Errorf("%s: %d fields, want %d", test.kind, len(fields), test.fieldCount)
		}
		request := formRequest("/", posted(fields))
		if err := request.ParseForm(); err != nil {
			t.Fatal(err)
		}
		readBack, err := accounts.ParseLimits(readLimits(request), test.kind)
		if err != nil {
			t.Fatalf("%s: the fields as shown are refused: %v", test.kind, err)
		}
		if readBack != test.limits {
			t.Errorf("%s: read back\n%+v, want\n%+v", test.kind, readBack, test.limits)
		}
	}
}

// posted is what a browser sends for these fields when nothing is changed in them.
func posted(fields []Field) url.Values {
	values := url.Values{}
	for _, field := range fields {
		if field.Kind != Checkboxes {
			values.Set(field.Name, field.Value)
			continue
		}
		for _, tick := range field.Ticks {
			if tick.Checked {
				values.Set(tick.Name, "on")
			}
		}
	}
	return values
}

func TestReadLimitsTakesNothingFromTheAddress(t *testing.T) {
	request := formRequest("/?domains=5&cgi=on", url.Values{"bandwidth": {"7"}})
	if err := request.ParseForm(); err != nil {
		t.Fatal(err)
	}
	want := accounts.LimitsForm{BandwidthMB: "7"}
	if got := readLimits(request); got != want {
		t.Errorf("readLimits = %+v, want %+v", got, want)
	}
	if request.Method != http.MethodPost {
		t.Fatal("the request of this test is not a POST")
	}
}
