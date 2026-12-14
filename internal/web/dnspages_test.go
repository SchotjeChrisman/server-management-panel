package web

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"serverpanel/internal/activity"
	"serverpanel/internal/rootapi"
)

// The addresses of the zone pages of alice.example.org.
const (
	aliceRecordsPath = "/user/domains/alice.example.org/dns"
	aliceMXPath      = "/user/domains/alice.example.org/mx"
	aliceZonePath    = "/admin/dns/alice.example.org"
)

// giveAliceDNSControl turns on DNS control in alice's limits.
func (panel *testPanel) giveAliceDNSControl() {
	panel.t.Helper()
	if _, err := panel.database.Exec("UPDATE accounts SET limits = json_set(limits, '$.DNSControl', json('true')) WHERE username = 'alice'"); err != nil {
		panel.t.Fatal(err)
	}
}

// recordNumber returns the number of a record of a domain's zone, as a delete request names it.
// name is "" for a record at the domain itself.
func (panel *testPanel) recordNumber(domain, name, recordType string) string {
	panel.t.Helper()
	var number int64
	const query = "SELECT number FROM dns_records WHERE domain = ? AND name = ? AND type = ? ORDER BY number LIMIT 1"
	if err := panel.database.QueryRow(query, domain, name, recordType).Scan(&number); err != nil {
		panel.t.Fatalf("the record %q %s of %s: %v", name, recordType, domain, err)
	}
	return strconv.FormatInt(number, 10)
}

// zoneState is what the zone tables hold, as a text to compare.
func (panel *testPanel) zoneState() string {
	panel.t.Helper()
	return panel.stateOf([]string{"dns_zones", "dns_records"})
}

// zoneRoute is one route of the zone pages as a test asks it.
type zoneRoute struct {
	method string
	path   string
	fields url.Values
}

// aliceZoneRoutes are the six routes of the zone pages of User level for alice.example.org;
// both deletes tick the record ftp.
func aliceZoneRoutes(ftp string) []zoneRoute {
	return []zoneRoute{
		{http.MethodGet, aliceRecordsPath, nil},
		{http.MethodPost, aliceRecordsPath + "/add", url.Values{"name": {"shop"}, "type": {"A"}, "value": {fourthIP}}},
		{http.MethodPost, aliceRecordsPath + "/delete", ticked(ftp)},
		{http.MethodGet, aliceMXPath, nil},
		{http.MethodPost, aliceMXPath + "/add", url.Values{"mail_server": {"mail2.example.net."}, "priority": {"20"}}},
		{http.MethodPost, aliceMXPath + "/delete", ticked(ftp)},
	}
}

// statusOf returns the status the route answers the visitor with.
func (visitor *visitor) statusOf(route zoneRoute) int {
	if route.method == http.MethodGet {
		return visitor.get(route.path).Code
	}
	return visitor.post(route.path, route.fields).Code
}

// Rule: the zone pages of User level are only for an account whose limits have DNS control, and
// only for a finished domain of its own: every other request is refused on all six routes,
// changes nothing, and the home page has no links to them.
func TestZonePagesAreClosed(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	ftp := panel.recordNumber("alice.example.org", "ftp", "A")
	before := panel.zoneState()

	for _, route := range aliceZoneRoutes(ftp) {
		if status := alice.statusOf(route); status != http.StatusForbidden {
			t.Errorf("without DNS control %s %s answered %d", route.method, route.path, status)
		}
	}
	wantNone(t, alice.get("/user").Body.String(), "DNS records", "MX records", aliceRecordsPath)

	panel.giveAliceDNSControl()
	wantAll(t, alice.get("/user").Body.String(), `href="`+aliceRecordsPath+`"`, `href="`+aliceMXPath+`"`, "E-mail")
	hostco := panel.visitorAs("hostco")
	for _, route := range aliceZoneRoutes(ftp) {
		if status := hostco.statusOf(route); status != http.StatusForbidden {
			t.Errorf("another account's %s %s answered %d", route.method, route.path, status)
		}
	}
	if _, err := panel.database.Exec("UPDATE domains SET not_finished = 1 WHERE name = 'alice.example.org'"); err != nil {
		t.Fatal(err)
	}
	for _, route := range aliceZoneRoutes(ftp) {
		if status := alice.statusOf(route); status != http.StatusForbidden {
			t.Errorf("for an unfinished domain %s %s answered %d", route.method, route.path, status)
		}
	}
	wantNone(t, alice.get("/user").Body.String(), aliceRecordsPath)
	if panel.zoneState() != before {
		t.Error("a refused request changed the zone")
	}
}

// Rule: DNS records lists every record in the order it was added, with its name, type, value
// and TTL, adds a record from its short form and deletes the ticked ones after its confirm
// dialog; MX records does the same for the MX records at the domain itself. Each change is an
// Activity entry of its own, and a ticked record must be one of the domain in the address, on
// MX records an MX record.
func TestZonePagesOfUserLevel(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
	panel.giveAliceDNSControl()

	page := alice.get(aliceRecordsPath)
	wantStatus(t, page, http.StatusOK)
	wantAll(t, page.Body.String(),
		"A name is either the part before the domain, such as ftp, or the full name ending with a period. Changing NS records can make the site stop working.",
		cellOf("Name", "alice.example.org."), cellOf("Value", fourthIP), cellOf("Name", "www"), cellOf("Value", "alice.example.org."),
		cellOf("Value", "ns1.alice.example.org."), cellOf("TTL", "1 day"), cellOf("Value", "10 mail.alice.example.org."),
		cellOf("Value", "v=spf1 a mx -all"), cellOf("TTL", "1 hour"),
		`<option value="A">A</option><option value="AAAA">AAAA</option>`,
		`command="show-modal" commandfor="confirm-delete"`, `<dialog class="pf-v6-c-modal-box pf-m-sm" id="confirm-delete"`,
	)
	wantNone(t, page.Body.String(), "answer with the same records")

	wantRedirect(t, alice.post(aliceRecordsPath+"/add", url.Values{"name": {"shop"}, "type": {"A"}, "value": {fourthIP}}), aliceRecordsPath+"?notice=record-added")
	shop := panel.recordNumber("alice.example.org", "shop", "A")
	// A tick box is called by the record it ticks, not by the number it posts.
	wantAll(t, alice.get(aliceRecordsPath).Body.String(), rowOf(shop)+` aria-label="Select shop A `+fourthIP+`"`, cellOf("Name", "shop"))
	wantStatus(t, alice.post("/user/domains/shop.example.org/dns/delete", ticked(shop)), http.StatusForbidden)
	wantRedirect(t, alice.post(aliceRecordsPath+"/delete", ticked(shop)), aliceRecordsPath+"?notice=records-deleted")
	wantNone(t, alice.get(aliceRecordsPath).Body.String(), rowOf(shop))

	mxPage := alice.get(aliceMXPath).Body.String()
	wantAll(t, mxPage, "Only needed when another server handles the mail. The name ends with a period.",
		cellOf("Mail server", "mail.alice.example.org."), cellOf("Priority", "10"), `<option value="10" selected>10</option>`, `<option value="100">100</option>`)
	wantRedirect(t, alice.post(aliceMXPath+"/add", url.Values{"mail_server": {"mail2.example.net."}, "priority": {"20"}}), aliceMXPath+"?notice=mx-record-added")
	wantAll(t, alice.get(aliceMXPath).Body.String(), cellOf("Mail server", "mail2.example.net."), cellOf("Priority", "20"), `aria-label="Select 20 mail2.example.net."`)
	wantStatus(t, alice.post(aliceMXPath+"/delete", ticked(panel.recordNumber("alice.example.org", "ftp", "A"))), http.StatusForbidden)
	wantRedirect(t, alice.post(aliceMXPath+"/delete", ticked(panel.recordNumber("alice.example.org", "", "MX"))), aliceMXPath+"?notice=mx-records-deleted")

	wantLoggedNext(t, panel, len(panel.logged())-4, "the changes of the zone",
		did("Add DNS record to alice.example.org", "alice", "alice"), did("Delete DNS records of alice.example.org", "alice", "alice"),
		did("Add MX record to alice.example.org", "alice", "alice"), did("Delete MX records of alice.example.org", "alice", "alice"))
}

// Rule: a record that cannot be added comes back under its field with what was typed, escaped;
// a delete the zone cannot take comes back as the page's message with the rows still ticked.
// Nothing is changed.
func TestZonePagesRefuse(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.giveAliceDNSControl()
	before := panel.zoneState()

	refused := alice.post(aliceRecordsPath+"/add", url.Values{"name": {`"><b>x`}, "type": {"TXT"}, "value": {"x"}})
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), "a label may begin with _", `value="&#34;&gt;&lt;b&gt;x"`, `<option value="TXT" selected>TXT</option>`)
	twice := alice.post(aliceRecordsPath+"/add", url.Values{"name": {"alice.example.org."}, "type": {"A"}, "value": {fourthIP}})
	wantStatus(t, twice, statusRefusedForm)
	wantAll(t, twice.Body.String(), "alice.example.org. already has this A record.")
	notFull := alice.post(aliceMXPath+"/add", url.Values{"mail_server": {"mail2"}, "priority": {"20"}})
	wantStatus(t, notFull, statusRefusedForm)
	wantAll(t, notFull.Body.String(), "Give the mail server&#39;s full name with a period at the end", `<option value="20" selected>20</option>`)
	notOffered := alice.post(aliceMXPath+"/add", url.Values{"mail_server": {"mail2.example.net."}, "priority": {"5"}})
	wantStatus(t, notOffered, statusRefusedForm)
	wantAll(t, notOffered.Body.String(), "Choose one from the list.", `value="mail2.example.net."`)

	ns1 := panel.recordNumber("alice.example.org", "ns1", "A")
	lastAddress := alice.post(aliceRecordsPath+"/delete", ticked(ns1))
	wantStatus(t, lastAddress, statusRefusedForm)
	wantAll(t, lastAddress.Body.String(), failureMessageMark, "ns1.alice.example.org is a name server of this zone and needs an address.",
		rowOf(ns1)+` aria-label="Select ns1 A `+fourthIP+`" checked>`)
	if panel.zoneState() != before {
		t.Error("a refused change changed the zone")
	}
}

// Rule: when the name server does not take a change, the rows go back and the page says so in
// the panel's own words; the test's output goes to Activity only.
func TestZoneChangeTheNameServerDoesNotTake(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.giveAliceDNSControl()
	before := panel.zoneState()
	panel.rootService.failNameServerReload = &rootapi.RefusedError{Reason: "zone alice.example.org/IN: loading from master file failed"}

	failed := alice.post(aliceRecordsPath+"/add", url.Values{"name": {"shop"}, "type": {"A"}, "value": {fourthIP}})
	wantStatus(t, failed, http.StatusInternalServerError)
	wantAll(t, failed.Body.String(), "The server did not do this", "The name server did not accept the change. Nothing was changed.", `name="name" value="shop"`)
	wantNone(t, failed.Body.String(), "master file")
	if panel.zoneState() != before {
		t.Error("a change the name server did not take changed the zone")
	}
	if entries := panel.logged(); entries[len(entries)-1] != (logged{What: "Add DNS record to alice.example.org", For: "alice", StartedBy: "alice", Result: activity.Failed}) {
		t.Errorf("the last Activity entry is %+v, want the failed add", entries[len(entries)-1])
	}
}

// Rule: a value is shown as text and never as HTML, on DNS records and on the zone of DNS
// administration alike. Under the table of a domain with pointers stands that they answer
// with the same records.
func TestZonePagesEscapeValuesAndNamePointers(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.giveAliceDNSControl()
	wantStatus(t, alice.post(aliceRecordsPath+"/add", url.Values{"name": {"x"}, "type": {"TXT"}, "value": {"<script>alert(1)</script>"}}), http.StatusSeeOther)
	wantStatus(t, alice.post("/user/domains/alice.example.org/pointers/add", url.Values{"pointer": {"alice.example.net"}}), http.StatusSeeOther)

	boss := panel.visitorAs("boss")
	for _, page := range []string{alice.get(aliceRecordsPath).Body.String(), boss.get(aliceZonePath).Body.String()} {
		wantAll(t, page, cellOf("Value", "&lt;script&gt;alert(1)&lt;/script&gt;"), "The pointer alice.example.net answers with the same records.")
		wantNone(t, page, "<script>alert(1)")
	}
	wantStatus(t, alice.post("/user/domains/alice.example.org/pointers/add", url.Values{"pointer": {"alice.example.com"}}), http.StatusSeeOther)
	wantAll(t, alice.get(aliceRecordsPath).Body.String(), "The pointers alice.example.com and alice.example.net answer with the same records.")
}

// Rule: DNS administration is for admins only. It lists every finished domain with its owner,
// the number of its records and its name servers, and leads to the zone of each, where an
// admin changes the records whatever the owner's limits say. Its changes are Activity entries
// for the owner, started by the admin; a domain that is not finished, or none, is refused.
func TestDNSAdministration(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDomains("alice.example.org", "unfinished.example.org")
	if _, err := panel.database.Exec("UPDATE domains SET not_finished = 1 WHERE name = 'unfinished.example.org'"); err != nil {
		t.Fatal(err)
	}
	hostco, boss := panel.visitorAs("hostco"), panel.visitorAs("boss")

	wantStatus(t, hostco.get("/admin/dns"), http.StatusForbidden)
	wantStatus(t, hostco.get(aliceZonePath), http.StatusForbidden)
	wantStatus(t, hostco.post(aliceZonePath+"/add", url.Values{"name": {"shop"}, "type": {"A"}, "value": {fourthIP}}), http.StatusForbidden)
	wantAll(t, boss.get("/admin").Body.String(), `href="/admin/dns"`)

	list := boss.get("/admin/dns")
	wantStatus(t, list, http.StatusOK)
	wantAll(t, list.Body.String(), "Open one to change its A, AAAA, CNAME, MX, NS and TXT records.", "Find a domain",
		`<a href="`+aliceZonePath+`">alice.example.org</a>`, cellOf("Owner", "alice"), cellOf("Records", "10"),
		cellOf("Name servers", "ns1.alice.example.org, ns2.alice.example.org"))
	wantNone(t, list.Body.String(), "unfinished.example.org")
	wantNone(t, boss.get("/admin/dns?q=nothing").Body.String(), "alice.example.org</a>")

	zone := boss.get(aliceZonePath)
	wantStatus(t, zone, http.StatusOK)
	wantAll(t, zone.Body.String(), `<a href="/admin/dns" class="pf-v6-c-breadcrumb__link">DNS administration</a>`, cellOf("Name", "ftp"), `action="`+aliceZonePath+`/add"`)
	wantRedirect(t, boss.post(aliceZonePath+"/add", url.Values{"name": {"shop"}, "type": {"A"}, "value": {fourthIP}}), aliceZonePath+"?notice=record-added")
	shop := panel.recordNumber("alice.example.org", "shop", "A")
	wantRedirect(t, boss.post(aliceZonePath+"/delete", ticked(shop)), aliceZonePath+"?notice=records-deleted")
	wantLoggedNext(t, panel, len(panel.logged())-2, "the admin's changes of alice's zone",
		did("Add DNS record to alice.example.org", "alice", "boss"), did("Delete DNS records of alice.example.org", "alice", "boss"))

	for _, path := range []string{"/admin/dns/unfinished.example.org", "/admin/dns/nobody.example.org"} {
		wantStatus(t, boss.get(path), http.StatusForbidden)
		wantStatus(t, boss.post(path+"/add", url.Values{"name": {"shop"}, "type": {"A"}, "value": {fourthIP}}), http.StatusForbidden)
	}
}
