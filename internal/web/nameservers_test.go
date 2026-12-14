package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/ips"
)

const nameServerSix = "ns1.alice.example.org"

// nameServerFields is the form of "Create nameservers for".
func nameServerFields(domain string, addresses ...string) url.Values {
	return url.Values{"ticked": addresses, "domain": {domain}}
}

// Rule: Name servers (071) lists the addresses of IP assignment with the name each carries and
// offers the finished domains of the account and of its users. Creating a pair on two of the
// account's addresses names them on 071, 070 and 018 and is an Activity entry with its steps;
// deleting it is noted as a change that touches no file. A refusal shows the list again with
// the rows ticked. A user has no such page.
func TestNameServersPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDomains("alice.example.org")
	hostco := panel.visitorAs("hostco")

	page := hostco.get(nameServersPath).Body.String()
	wantAll(t, page,
		"Gives a customer&#39;s domain its own ns1 and ns2 on two of your addresses. An address with a name server stays free for sites.",
		`formaction="/reseller/name-servers/create"`, "Create nameservers for",
		`<select name="domain" form="ticked-rows" aria-label="Domain">`, `<option value="alice.example.org">alice.example.org</option>`,
		`formaction="/reseller/name-servers/delete"`, "Delete nameservers",
		rowOf(thirdIP), rowOf(fourthIP), cellOf("Name server", noneText),
	)
	wantStatus(t, panel.visitorAs("alice").get(nameServersPath), http.StatusForbidden)

	before := panel.state()
	refused := hostco.post(createNameServersPath, nameServerFields("alice.example.org", thirdIP))
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), "Tick exactly two addresses", tickedRow(thirdIP))
	if panel.state() != before {
		t.Error("a refused request changed what is stored")
	}

	count := len(panel.logged())
	wantRedirect(t, hostco.post(createNameServersPath, nameServerFields("alice.example.org", fourthIP, thirdIP)), nameServersPath+"?notice=name-servers-created")
	wantLoggedNext(t, panel, count, "creating name servers", did("Create name servers of alice.example.org", "hostco", "hostco"))
	for _, page := range []string{hostco.get(nameServersPath).Body.String(), hostco.get(ipAssignmentPath).Body.String(), panel.visitorAs("boss").get(ipManagerPath).Body.String()} {
		wantAll(t, page, cellOf("Name server", nameServerSix), cellOf("Name server", "ns2.alice.example.org"))
	}

	// The IP manager does not take an address that carries a name away.
	takeBack := panel.visitorAs("boss").post(unassignIPsPath, ticked(thirdIP))
	wantStatus(t, takeBack, statusRefusedForm)
	wantAll(t, takeBack.Body.String(), thirdIP+" carries the name server "+nameServerSix+". Delete its name servers first.")

	count = len(panel.logged())
	wantRedirect(t, hostco.post(deleteNameServersPath, ticked(fourthIP)), nameServersPath+"?notice=name-servers-deleted")
	wantLoggedNext(t, panel, count, "deleting name servers", did("Delete the name servers of alice.example.org", "hostco", "hostco"))
	wantNone(t, hostco.get(nameServersPath).Body.String(), nameServerSix)
	again := hostco.post(deleteNameServersPath, ticked(thirdIP))
	wantStatus(t, again, statusRefusedForm)
	wantAll(t, again.Body.String(), thirdIP+" carries no name server.")
}

// Rule: a reseller package's personal name servers act once, when the reseller is created:
// "Uses 2 IPs" makes the pair for the new domain on the first and second of its new addresses,
// "Uses 3 IPs" on the second and third. With fewer new addresses the created page warns and no
// pair is made; "None" makes nothing.
func TestNewResellerGetsItsNameServers(t *testing.T) {
	t.Parallel()
	const fifthIP = "203.0.113.14"
	const made = "Name servers ns1.newres.example.org and ns2.newres.example.org created"
	tests := []struct {
		name         string
		choice       accounts.NameServers
		ips          string
		free         []string
		names        string
		says         string
		hasNoWarning bool
	}{
		{"2 IPs", accounts.NameServersTwoIPs, "2", []string{fourthIP}, secondIP + " ns1; " + fourthIP + " ns2", made, true},
		{"3 IPs", accounts.NameServersThreeIPs, "3", []string{fourthIP, fifthIP}, fourthIP + " ns1; " + fifthIP + " ns2", made, true},
		{"2 IPs with 1 address", accounts.NameServersTwoIPs, "2", nil, "", "The reseller got 1 of the 2 addresses they need.", false},
		{"3 IPs with 2 addresses", accounts.NameServersThreeIPs, "3", []string{fourthIP}, "", "The reseller got 2 of the 3 addresses they need.", false},
		{"none", accounts.NameServersNone, "2", []string{fourthIP}, "", "Domain newres.example.org created", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			for _, address := range test.free {
				panel.putAddress(address, ips.Free, "")
			}
			limits := accounts.LimitsForm{IPs: test.ips, NameServers: string(test.choice)}
			if _, err := panel.service.AddPackage(context.Background(), panel.account("boss"), accounts.KindReseller, accounts.PackageForm{Name: "Named", Limits: limits}); err != nil {
				t.Fatal(err)
			}
			created := panel.visitorAs("boss").post("/admin/resellers/create", accountFields("newres", "Named"))
			wantStatus(t, created, http.StatusOK)
			wantAll(t, created.Body.String(), test.says)
			if hasWarning := strings.Contains(created.Body.String(), "Name servers were not made"); hasWarning == test.hasNoWarning {
				t.Errorf("the created page warns of the name servers: %v", hasWarning)
			}
			if names := panel.nameServerRows(); names != test.names {
				t.Errorf("the name servers are %q, want %q", names, test.names)
			}
		})
	}
}

// nameServerRows are the stored name servers as a text to compare: "203.0.113.11 ns1".
func (panel *testPanel) nameServerRows() string {
	panel.t.Helper()
	rows, err := panel.database.Query("SELECT address, position FROM name_servers ORDER BY position")
	if err != nil {
		panel.t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var address, position string
		if err := rows.Scan(&address, &position); err != nil {
			panel.t.Fatal(err)
		}
		lines = append(lines, address+" ns"+position)
	}
	return strings.Join(lines, "; ")
}

// Rule: Administrator settings saves NS1 and NS2 as a pair, refuses a hostname, NS1 or NS2 that
// is or lies under a domain of an account that is not an admin, and warns of each of these
// names that a zone here holds without an address.
func TestSettingsAndTheServersOwnNames(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDomains("alice.example.org")
	if err := panel.sites.Add(context.Background(), panel.account("boss"), "boss.example.org", nil); err != nil {
		t.Fatal(err)
	}
	boss := panel.visitorAs("boss")
	wantAll(t, boss.get(adminSettingsPage.Path).Body.String(), nameServersHelp)

	before := panel.state()
	const inAccountsDomain = "This name lies in a domain of an account on this server, whose zone would answer for it."
	for _, test := range []struct {
		hostname, first, second, field, says string
	}{
		{panelHostname, "ns1.example.net", "", "ns2", "Give NS2 as well, or leave both empty."},
		{"panel.alice.example.org", "", "", "hostname", inAccountsDomain},
		{panelHostname, "ns1.alice.example.org", "ns2.example.net", "ns1", inAccountsDomain},
	} {
		fields := serverCardFields(test.hostname)
		fields.Set("ns1", test.first)
		fields.Set("ns2", test.second)
		refused := boss.post("/admin/settings/server", fields)
		wantStatus(t, refused, statusRefusedForm)
		wantAll(t, refused.Body.String(), fieldErrorMark(test.field), test.says)
	}
	if panel.state() != before {
		t.Error("a refused card changed what is stored")
	}

	fields := serverCardFields(panelHostname)
	fields.Set("ns1", "ns1.boss.example.org")
	fields.Set("ns2", "panel.boss.example.org")
	wantRedirect(t, boss.post("/admin/settings/server", fields), adminSettingsPage.Path+"?notice=settings-saved")
	page := boss.get(adminSettingsPage.Path).Body.String()
	wantAll(t, page, "panel.boss.example.org has no address in the zone boss.example.org on this server.", "Add an A record under DNS administration.")
	wantNone(t, page, "ns1.boss.example.org has no address")
}

// Rule: the question before a domain is deleted names the name servers that go with it.
func TestDeletingADomainNamesItsNameServers(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantRedirect(t, panel.visitorAs("hostco").post(createNameServersPath, nameServerFields("alice.example.org", thirdIP, fourthIP)), nameServersPath+"?notice=name-servers-created")
	question := alice.post(deleteDomainsPath, ticked("alice.example.org")).Body.String()
	wantAll(t, question, "Deletes the domain with its site, its mail and every file in its folder, and its name servers ns1.alice.example.org and ns2.alice.example.org. This cannot be undone.")
}
