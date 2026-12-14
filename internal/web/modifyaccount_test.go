package web

import (
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
)

// The limit fields every limits form has, and the ones only a reseller's has.
var (
	limitFieldNames = []string{
		"bandwidth", "disk_space", "domains", "subdomains", "email_accounts", "forwarders",
		"mailing_lists", "autoresponders", "mysql_databases", "domain_pointers", "ftp_accounts",
	}
	resellerOnlyFieldNames = []string{"ips", "name_servers", "ssh_for_users", "share_server_ip"}
)

// wrongLimits is a limits form with each number field wrong in each way rule 12 names.
// base is the form with every field right.
func wrongLimits(base url.Values, fields []string) []wrongField {
	notLimits := []string{"-1", "2147483648", "1.5", " 5", "5 ", "+5", "1_000", "five", "0x10", "٥"}
	var wrong []wrongField
	for _, field := range fields {
		for _, value := range notLimits {
			wrong = append(wrong, wrongField{field + " = " + value, with(base, field, value), field})
		}
	}
	return wrong
}

func TestOneAccountPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)

	reseller := panel.visitorAs("second").get("/admin/resellers/hostco").Body.String()
	wantAll(t, reseller, `<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">hostco</h1>`,
		resellerPackage, "hostco@example.com", detailOf("Bandwidth", "0 MB"), detailOf("Disk usage", "0 MB of 97.6 GB"), "Active",
		`href="/admin/resellers/hostco/modify"`, "Modify reseller hostco", `href="/admin/resellers" class="pf-v6-c-breadcrumb__link"`)

	asHostco := panel.visitorAs("hostco")
	user := asHostco.get("/reseller/users/alice").Body.String()
	wantAll(t, user, userPackage, "alice@example.com", detailOf("Disk usage", "0 MB of 4.8 GB"), "Active",
		`href="/reseller/users/alice/modify"`, "Modify user alice", `href="/reseller/users" class="pf-v6-c-breadcrumb__link"`)

	wantRedirect(t, asHostco.post("/reseller/users/suspend", url.Values{"ticked": {"alice"}}), "/reseller/users?notice=accounts-suspended")
	wantRedirect(t, asHostco.post("/reseller/users/alice/modify", limitValues()), "/reseller/users/alice?notice=account-modified")
	changed := asHostco.get("/reseller/users/alice").Body.String()
	wantAll(t, changed, handSetLimits, detailOf("Bandwidth", "0 MB of 48.8 GB"), "Suspended")
	wantNone(t, changed, userPackage)
}

func TestModifyPageIsShown(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)

	user := panel.visitorAs("hostco").get("/reseller/users/alice/modify").Body.String()
	wantAll(t, user, "Modify user alice", "Change package", "Manually change settings",
		`<option value="`+userPackage+`" selected>`, `<option value="`+spareUserPackage+`">`,
		`name="disk_space" value="5000"`, `name="email_accounts" value="25"`, `name="bandwidth" value=""`,
		`href="/reseller/users/alice" class="pf-v6-c-breadcrumb__link"`)
	if strings.Count(user, `action="/reseller/users/alice/modify"`) != 2 {
		t.Error("the Modify page does not hold two forms that post to its own address")
	}
	wantNone(t, user, `<option value="`+webhausPackage+`"`, `<option value="`+resellerPackage+`"`)
	for _, name := range resellerOnlyFieldNames {
		wantNone(t, user, `name="`+name+`"`)
	}

	reseller := panel.visitorAs("boss").get("/admin/resellers/hostco/modify").Body.String()
	wantAll(t, reseller, "Modify reseller hostco", `<option value="`+resellerPackage+`" selected>`,
		`name="disk_space" value="100000"`, `<option value="none" selected>`)
	for _, name := range append(limitFieldNames, resellerOnlyFieldNames...) {
		wantAll(t, reseller, `name="`+name+`"`)
	}

	// Another admin has no package of that name: the choice starts on its first line.
	bySecond := panel.visitorAs("second").get("/admin/resellers/hostco/modify").Body.String()
	wantAll(t, bySecond, `<option value="">Choose a package</option>`, `<option value="`+secondsPackage+`">`)
	wantNone(t, bySecond, `<option value="`+secondsPackage+`" selected>`)
	wantNone(t, bySecond, `<option value="`+resellerPackage+`"`)
}

func TestGiveAPackage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asHostco := panel.visitorAs("hostco")
	const path = "/reseller/users/alice/modify"

	wrong := []wrongField{{"no package", url.Values{"package": {""}}, "package"}}
	for _, name := range []string{webhausPackage, bossUserPackage, resellerPackage, "NoSuch", "starter", spareUserPackage + " "} {
		wrong = append(wrong, wrongField{"the package " + name, url.Values{"package": {name}}, "package"})
	}
	wantEachRefused(t, panel, asHostco, path, wrong)
	// The refused page still shows the limits the account has, not empty boxes.
	refused := asHostco.post(path, url.Values{"package": {"NoSuch"}}).Body.String()
	wantAll(t, refused, `name="disk_space" value="5000"`, "You have no package of this name.")

	bigger := accounts.PackageForm{Name: "Bigger", Limits: accounts.LimitsForm{DiskSpaceMB: "9000", SSH: true}}
	if _, err := panel.service.AddPackage(t.Context(), panel.account("hostco"), accounts.KindUser, bigger); err != nil {
		t.Fatal(err)
	}
	wantRedirect(t, asHostco.post(path, url.Values{"package": {"Bigger"}}), "/reseller/users/alice?notice=account-modified")
	alice := panel.account("alice")
	if alice.PackageName != "Bigger" || alice.PackageOwner != "hostco" {
		t.Errorf("alice has the package %s of %s, want Bigger of hostco", alice.PackageName, alice.PackageOwner)
	}
	if alice.Limits.DiskSpaceMB.Value != 9000 || !alice.Limits.SSH || !alice.Limits.EmailAccounts.Unlimited {
		t.Errorf("alice did not get a copy of the package's limits: %+v", alice.Limits)
	}
}

func TestSetLimitsByHand(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		session string
		path    string
		account string
		fields  []string
	}{
		{"user", "hostco", "/reseller/users/alice/modify", "alice", limitFieldNames},
		{"reseller", "boss", "/admin/resellers/hostco/modify", "hostco", append(limitFieldNames, "ips")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			visitor := panel.visitorAs(test.session)
			valid := limitValues()

			wrong := wrongLimits(valid, test.fields)
			if test.name == "reseller" {
				for _, choice := range []string{"", "4-ips", "None", "2-ips "} {
					wrong = append(wrong, wrongField{"name_servers = " + choice, with(valid, "name_servers", choice), "name_servers"})
				}
			}
			wantEachRefused(t, panel, visitor, test.path, wrong)
			// The refused form keeps what was typed, the right fields and the wrong one.
			refused := visitor.post(test.path, with(valid, "domains", "many")).Body.String()
			wantAll(t, refused, `name="domains" value="many"`, `name="bandwidth" value="50000"`, `name="cgi" checked`)
			wantNone(t, refused, `name="ssh" checked`)

			wantRedirect(t, visitor.post(test.path, valid), strings.TrimSuffix(test.path, "/modify")+"?notice=account-modified")
			account := panel.account(test.account)
			limits := account.Limits
			if account.PackageName != "" || account.PackageOwner != "" {
				t.Errorf("the account still names the package %s", account.PackageName)
			}
			if limits.BandwidthMB.Value != 50000 || limits.Autoresponders.Value != 0 || limits.Autoresponders.Unlimited ||
				!limits.MySQLDatabases.Unlimited || limits.FTPAccounts.Value != accounts.MaxLimit {
				t.Errorf("the numbers were not stored as typed: %+v", limits)
			}
			if !limits.CGI || !limits.SSL || limits.SSH || limits.AnonymousFTP || limits.DNSControl {
				t.Errorf("the tick boxes were not stored as ticked: %+v", limits)
			}
			isReseller := test.name == "reseller"
			if limits.SSHForUsers != isReseller || (limits.NameServers == accounts.NameServersTwoIPs) != isReseller || (limits.IPs.Value == 3) != isReseller {
				t.Errorf("the fields only a reseller has were stored for a user, or not for a reseller: %+v", limits)
			}
		})
	}
}

// What a user's form says about the fields only a reseller has is not looked at.
func TestUserLimitsDoNotReadResellerFields(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	fields := with(with(limitValues(), "ips", "not a number"), "name_servers", "not a choice")
	wantRedirect(t, panel.visitorAs("hostco").post("/reseller/users/alice/modify", fields), "/reseller/users/alice?notice=account-modified")
}
