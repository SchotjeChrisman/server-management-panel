package accounts

import (
	"errors"
	"strings"
	"testing"
)

func TestParseLimit(t *testing.T) {
	tests := []struct {
		text    string
		want    Limit
		refused bool
	}{
		{"", Limit{Unlimited: true}, false},
		{"0", Limit{Value: 0}, false},
		{"25", Limit{Value: 25}, false},
		{"2147483647", Limit{Value: 2147483647}, false},
		{"2147483648", Limit{}, true},
		{"-1", Limit{}, true},
		{"+1", Limit{}, true},
		{" 5", Limit{}, true},
		{"5.0", Limit{}, true},
		{"1_000", Limit{}, true},
		{"unlimited", Limit{}, true},
	}
	for _, test := range tests {
		got, err := ParseLimit(test.text)
		if got != test.want || (err != nil) != test.refused {
			t.Errorf("ParseLimit(%q) = %v, %v; want %v, refused %v", test.text, got, err, test.want, test.refused)
		}
	}
}

func TestLimitString(t *testing.T) {
	for _, text := range []string{"", "0", "2147483647"} {
		limit, err := ParseLimit(text)
		if err != nil {
			t.Fatal(err)
		}
		if limit.String() != text {
			t.Errorf("limit %q is shown as %q", text, limit.String())
		}
	}
}

func TestParseLimits(t *testing.T) {
	form := LimitsForm{
		BandwidthMB: "50000", DiskSpaceMB: "5000", Domains: "3", FTPAccounts: "",
		CGI: true, SSL: true,
		IPs: "3", SSHForUsers: true, ShareServerIP: true, NameServers: "2-ips",
	}

	reseller, err := ParseLimits(form, KindReseller)
	if err != nil {
		t.Fatal(err)
	}
	if reseller.BandwidthMB != (Limit{Value: 50000}) || !reseller.FTPAccounts.Unlimited || !reseller.CGI || reseller.SSH {
		t.Errorf("the reseller's limits are %+v", reseller)
	}
	if reseller.IPs != (Limit{Value: 3}) || !reseller.SSHForUsers || !reseller.ShareServerIP || reseller.NameServers != NameServersTwoIPs {
		t.Errorf("the reseller's own limits are %+v", reseller)
	}

	user, err := ParseLimits(form, KindUser)
	if err != nil {
		t.Fatal(err)
	}
	if user.Domains != (Limit{Value: 3}) {
		t.Errorf("the user's limits are %+v", user)
	}
	if user.IPs != (Limit{}) || user.SSHForUsers || user.ShareServerIP || user.NameServers != "" {
		t.Errorf("a user got limits only a reseller has: %+v", user)
	}
}

// Rule: a personal name servers choice needs its IPs: 2 or more for "Uses 2 IPs", 3 or more for
// "Uses 3 IPs", or unlimited.
func TestNameServersChoiceNeedsItsIPs(t *testing.T) {
	for _, test := range []struct{ ips, choice string }{
		{"2", "2-ips"}, {"", "2-ips"}, {"3", "3-ips"}, {"", "3-ips"}, {"0", "none"},
	} {
		if _, err := ParseLimits(LimitsForm{IPs: test.ips, NameServers: test.choice}, KindReseller); err != nil {
			t.Errorf("IPs %q with %s: %v", test.ips, test.choice, err)
		}
	}
}

func TestParseLimitsNamesTheWrongField(t *testing.T) {
	valid := LimitsForm{NameServers: "none"}
	tests := []struct {
		name   string
		kind   PackageKind
		change func(form *LimitsForm)
		field  string
	}{
		{"bandwidth", KindUser, func(form *LimitsForm) { form.BandwidthMB = "lots" }, FieldBandwidth},
		{"disk space", KindUser, func(form *LimitsForm) { form.DiskSpaceMB = "-1" }, FieldDiskSpace},
		{"domains", KindUser, func(form *LimitsForm) { form.Domains = "x" }, FieldDomains},
		{"subdomains", KindUser, func(form *LimitsForm) { form.Subdomains = "x" }, FieldSubdomains},
		{"e-mail accounts", KindUser, func(form *LimitsForm) { form.EmailAccounts = "x" }, FieldEmailAccounts},
		{"forwarders", KindUser, func(form *LimitsForm) { form.Forwarders = "x" }, FieldForwarders},
		{"mailing lists", KindUser, func(form *LimitsForm) { form.MailingLists = "x" }, FieldMailingLists},
		{"autoresponders", KindUser, func(form *LimitsForm) { form.Autoresponders = "x" }, FieldAutoresponders},
		{"MySQL databases", KindUser, func(form *LimitsForm) { form.MySQLDatabases = "x" }, FieldMySQLDatabases},
		{"domain pointers", KindUser, func(form *LimitsForm) { form.DomainPointers = "x" }, FieldDomainPointers},
		{"FTP accounts", KindUser, func(form *LimitsForm) { form.FTPAccounts = "2147483648" }, FieldFTPAccounts},
		{"IPs of a reseller", KindReseller, func(form *LimitsForm) { form.IPs = "x" }, FieldIPs},
		{"name servers of a reseller", KindReseller, func(form *LimitsForm) { form.NameServers = "4-ips" }, FieldNameServers},
		{"no name servers choice for a reseller", KindReseller, func(form *LimitsForm) { form.NameServers = "" }, FieldNameServers},
		{"2 IPs of name servers with 1 IP", KindReseller, func(form *LimitsForm) { form.IPs, form.NameServers = "1", "2-ips" }, FieldNameServers},
		{"3 IPs of name servers with 2 IPs", KindReseller, func(form *LimitsForm) { form.IPs, form.NameServers = "2", "3-ips" }, FieldNameServers},
		{"the first of two wrong fields", KindUser, func(form *LimitsForm) { form.Subdomains, form.FTPAccounts = "x", "x" }, FieldSubdomains},
	}
	for _, test := range tests {
		form := valid
		test.change(&form)
		_, err := ParseLimits(form, test.kind)
		var fieldError *FieldError
		if !errors.As(err, &fieldError) || fieldError.Field != test.field {
			t.Errorf("%s: error %v, want a FieldError on %s", test.name, err, test.field)
		}
	}

	// What only a reseller has is not read for a user, wrong or not.
	if _, err := ParseLimits(LimitsForm{IPs: "1", NameServers: "2-ips"}, KindUser); err != nil {
		t.Errorf("a user's limits are refused for a reseller's name servers: %v", err)
	}
	if _, err := ParseLimits(LimitsForm{IPs: "x", NameServers: "4-ips"}, KindUser); err != nil {
		t.Errorf("a user's limits are refused for a reseller's field: %v", err)
	}
}

func TestCheckPackageName(t *testing.T) {
	tests := []struct {
		name    string
		refused bool
	}{
		{"Reseller_500", false},
		{"a", false},
		{"user-basic", false},
		{strings.Repeat("a", 32), false},
		{strings.Repeat("a", 33), true},
		{"", true},
		{"two words", true},
		{"café", true},
		{"name.dot", true},
		{"semi;colon", true},
	}
	for _, test := range tests {
		if err := CheckPackageName(test.name); (err != nil) != test.refused {
			t.Errorf("CheckPackageName(%q) = %v, want refused %v", test.name, err, test.refused)
		}
	}
}
