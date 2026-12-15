package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/activity"
	"serverpanel/internal/ips"
)

// The list the populated panel starts with, and what the root service is asked after a change of it.
const (
	populatedAddresses = serverIP + " server; " + secondIP + " free; " + thirdIP + " free of hostco"
	reloadAsked        = "reload the web server"
)

func cellOf(column, text string) string {
	return `data-label="` + column + `">` + text + `</td>`
}

func ticked(addresses ...string) url.Values {
	return url.Values{"ticked": addresses}
}

func tickedRow(address string) string {
	return rowOf(address) + ` aria-label="Select ` + address + `" checked>`
}

// giveHostcoThreeIPs sets the IPs limit of hostco to 3, with or without "Share server IP".
func (panel *testPanel) giveHostcoThreeIPs(mayShareServerIP bool) {
	panel.t.Helper()
	limits := limitValues()
	if mayShareServerIP {
		limits.Set("share_server_ip", "on")
	}
	wantRedirect(panel.t, panel.visitorAs("boss").post("/admin/resellers/hostco/modify", limits), "/admin/resellers/hostco?notice=account-modified")
	// New limits have the FTP accounts of hostco and its users follow, which the tests of the
	// addresses do not look at.
	panel.rootService.forgetRequests()
}

// The IP manager as drawn on 018, with the "Delete" button the plan adds.
func TestIPManagerPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.putAddress(fourthIP, ips.Owned, "hostco", "alice")
	page := panel.visitorAs("boss").get("/admin/ips").Body.String()
	wantAll(t, page,
		"Only free addresses can be removed, and an address owned by one reseller cannot be given to another.",
		`<form class="pf-v6-c-form panel-inline-form" method="post" action="/admin/ips/add">`,
		`<input type="text" id="field-address" name="address" value="">`, `<input type="text" id="field-netmask" name="netmask" value="">`,
		"IP address", "Netmask", "Add IP",
		`<select name="reseller" form="ticked-rows" aria-label="Reseller">`,
		`<option value="hostco">hostco</option><option value="webhaus">webhaus</option><option value="boss">boss</option><option value="second">second</option>`,
		`formaction="/admin/ips/assign"`, "Assign to", `formaction="/admin/ips/unassign"`, "Remove from reseller",
		`commandfor="confirm-delete"`, `formaction="/admin/ips/delete"`, "1 - 4 of 4",
		rowOf(serverIP), statusLabel("pf-m-purple", "Server"), statusLabel("pf-m-green", "Free"), statusLabel("pf-m-teal", "Owned"),
		cellOf("Reseller", noneText), cellOf("Reseller", "hostco"), cellOf("Users", "0"), cellOf("Users", "1"),
		cellOf("Name server", noneText),
	)
	wantNone(t, page, "alice", netmaskOfIPs)

	// The addresses stand in the order of their numbers, not of their letters.
	panel.putAddress("203.0.113.9", ips.Free, "")
	page = panel.visitorAs("boss").get("/admin/ips?sort=address").Body.String()
	if ninth, tenth := strings.Index(page, rowOf("203.0.113.9")), strings.Index(page, rowOf(serverIP)); ninth < 0 || ninth > tenth {
		t.Error("203.0.113.9 does not stand before 203.0.113.10")
	}
}

// Rule: "Add IP" takes an address and a netmask the server carries, makes it Free and no
// reseller's, and has the root service write the default sites again. What is refused stands at
// its field, with what was typed, and nothing is stored or asked.
func TestAddIP(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	before := panel.state()
	for why, refused := range map[string]struct{ address, netmask, field, reason string }{
		"an address the server does not have": {"203.0.113.200", netmaskOfIPs, "address", "The server does not have this address"},
		"another netmask than the server has": {fourthIP, "255.255.0.0", "address", "The server does not have this address"},
		"a netmask that is none":              {fourthIP, "255.0.255.0", "netmask", ""},
		"an address that is none":             {markup, netmaskOfIPs, "address", ""},
		"nothing typed":                       {"", "", "address", ""},
	} {
		answer := boss.post("/admin/ips/add", url.Values{"address": {refused.address}, "netmask": {refused.netmask}})
		wantStatus(t, answer, statusRefusedForm)
		wantAll(t, answer.Body.String(), fieldErrorMark(refused.field), refused.reason, rowOf(serverIP), `name="netmask" value="`+refused.netmask+`"`)
		wantNone(t, answer.Body.String(), markup)
		if panel.state() != before || panel.rootService.requests() != "" {
			t.Fatalf("%s: the refused address changed what is stored, or the root service was asked %q", why, panel.rootService.requests())
		}
	}
	listed := boss.post("/admin/ips/add", url.Values{"address": {serverIP}, "netmask": {netmaskOfIPs}})
	wantStatus(t, listed, statusRefusedForm)
	wantAll(t, listed.Body.String(), "is in the list already")

	wantRedirect(t, boss.post("/admin/ips/add", url.Values{"address": {fourthIP}, "netmask": {netmaskOfIPs}}), "/admin/ips?notice=ip-added")
	if list := panel.addressList(); list != populatedAddresses+"; "+fourthIP+" free" {
		t.Errorf("after adding an address the list is %q", list)
	}
	wantDefaultSites := "default sites " + strings.Join([]string{serverIP, secondIP, thirdIP, fourthIP}, " ") + ", " + reloadAsked
	if asked := panel.rootService.requests(); asked != wantDefaultSites {
		t.Errorf("the root service was asked %q, want %q", asked, wantDefaultSites)
	}
	wantLogged(t, panel, "an address added", did("Add the IP address "+fourthIP, activity.ForServer, "boss"))
	wantAll(t, boss.get("/admin/ips?notice=ip-added").Body.String(), "Address added", rowOf(fourthIP))
}

// Rule: the first address added is the server's.
func TestTheFirstAddressAddedIsTheServers(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	boss := panel.visitorAs("boss")
	wantAll(t, boss.get("/admin/ips").Body.String(), "Add IP", "Nothing found.")
	wantRedirect(t, boss.post("/admin/ips/add", url.Values{"address": {secondIP}, "netmask": {netmaskOfIPs}}), "/admin/ips?notice=ip-added")
	wantRedirect(t, boss.post("/admin/ips/add", url.Values{"address": {serverIP}, "netmask": {netmaskOfIPs}}), "/admin/ips?notice=ip-added")
	if list := panel.addressList(); list != serverIP+" free; "+secondIP+" server" {
		t.Errorf("the list is %q", list)
	}
}

// Rule: every change of the list has the root service write the default sites again. When it
// fails at that, the change is undone, the page says the panel failed and not why, and
// Activity holds the failure: the entry of each job, and no second one of the request.
func TestAChangeOfTheAddressesTheRootServiceFailsAt(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	panel.rootService.failReload = errors.New("the test of the web server's files failed")
	before := panel.addressList()

	failedAdd := boss.post("/admin/ips/add", url.Values{"address": {fourthIP}, "netmask": {netmaskOfIPs}})
	wantStatus(t, failedAdd, http.StatusInternalServerError)
	failedDelete := boss.post("/admin/ips/delete", ticked(secondIP))
	wantStatus(t, failedDelete, http.StatusInternalServerError)
	wantNone(t, failedAdd.Body.String()+failedDelete.Body.String(), "AH00526", "panel-secret", "sites-enabled")
	if list := panel.addressList(); list != before {
		t.Errorf("after two changes the root service failed at the list is %q, want %q", list, before)
	}
	wantLogged(t, panel, "two changes the root service failed at",
		logged{What: "Add the IP address " + fourthIP, For: activity.ForServer, StartedBy: "boss", Result: activity.Failed},
		logged{What: "Delete the IP address " + secondIP, For: activity.ForServer, StartedBy: "boss", Result: activity.Failed})
}

// Rule: "Assign to" gives the ticked addresses to the reseller chosen, when each is Free and no
// reseller's and the reseller stays within its IPs limit; "Remove from reseller" takes the Free
// ones back; "Delete" removes those that are Free and no reseller's. Each ticked address is a
// request of its own, in address order: one that does not allow it is refused with those after
// it, and the page keeps the ticks and the reseller chosen.
func TestIPManagerButtons(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.giveHostcoThreeIPs(false)
	panel.putAddress(fourthIP, ips.Free, "")
	boss := panel.visitorAs("boss")
	logged := len(panel.logged())
	before := panel.state()

	refusals := []struct {
		why, path string
		fields    url.Values
		reason    string
	}{
		{"an address a reseller has", "/admin/ips/assign", url.Values{"reseller": {"webhaus"}, "ticked": {thirdIP}}, thirdIP + " is assigned to hostco already."},
		{"the server's address", "/admin/ips/assign", url.Values{"reseller": {"webhaus"}, "ticked": {serverIP}}, serverIP},
		{"a receiver that is a user", "/admin/ips/assign", url.Values{"reseller": {"alice"}, "ticked": {secondIP}}, "Choose the reseller the addresses go to."},
		{"a receiver nobody is", "/admin/ips/assign", url.Values{"reseller": {markup}, "ticked": {secondIP}}, "Choose the reseller the addresses go to."},
		{"an address no reseller has", "/admin/ips/unassign", ticked(thirdIP, secondIP), secondIP},
		{"an address a reseller has", "/admin/ips/delete", ticked(thirdIP, fourthIP), thirdIP},
		{"the server's address while others are listed", "/admin/ips/delete", ticked(serverIP), serverIP},
	}
	for _, refused := range refusals {
		answer := boss.post(refused.path, refused.fields)
		wantStatus(t, answer, statusRefusedForm)
		page := answer.Body.String()
		wantAll(t, page, failureMessageMark, refused.reason)
		for _, address := range refused.fields["ticked"] {
			wantAll(t, page, tickedRow(address))
		}
		wantNone(t, page, markup)
		if panel.state() != before || panel.rootService.requests() != "" {
			t.Fatalf("%s at %s: the refused request changed what is stored, or the root service was asked", refused.why, refused.path)
		}
	}
	keptChoice := boss.post("/admin/ips/assign", url.Values{"reseller": {"webhaus"}, "ticked": {thirdIP}}).Body.String()
	wantAll(t, keptChoice, `<option value="webhaus" selected>webhaus</option>`)

	// An address that is not in the list is not on the page, so it is not this session's to tick.
	for _, path := range []string{"/admin/ips/assign", "/admin/ips/unassign", "/admin/ips/delete"} {
		wantStatus(t, boss.post(path, url.Values{"reseller": {"hostco"}, "ticked": {secondIP, "203.0.113.200"}}), http.StatusForbidden)
		wantRedirect(t, boss.post(path, url.Values{"reseller": {"hostco"}}), "/admin/ips")
	}
	if panel.state() != before {
		t.Fatal("requests that tick nothing or an address not listed changed what is stored")
	}

	// hostco has one address and may have three.
	wantRedirect(t, boss.post("/admin/ips/assign", url.Values{"reseller": {"hostco"}, "ticked": {fourthIP, secondIP}}), "/admin/ips?notice=ips-assigned")
	logged = wantLoggedNext(t, panel, logged, "two addresses assigned",
		did("Assign the IP address "+secondIP+" to hostco", "hostco", "boss"), did("Assign the IP address "+fourthIP+" to hostco", "hostco", "boss"))
	wantRedirect(t, boss.post("/admin/ips/unassign", ticked(secondIP, thirdIP, fourthIP)), "/admin/ips?notice=ips-unassigned")
	if list := panel.addressList(); list != serverIP+" server; "+secondIP+" free; "+thirdIP+" free; "+fourthIP+" free" {
		t.Errorf("after assigning and taking back the list is %q", list)
	}
	logged = wantLoggedNext(t, panel, logged, "three addresses taken back",
		did("Take the IP address "+secondIP+" back from its reseller", activity.ForServer, "boss"),
		did("Take the IP address "+thirdIP+" back from its reseller", activity.ForServer, "boss"),
		did("Take the IP address "+fourthIP+" back from its reseller", activity.ForServer, "boss"))
	if asked := panel.rootService.requests(); asked != "" {
		t.Errorf("assigning and taking back asked the root service %q; the addresses the server answers on did not change", asked)
	}

	wantRedirect(t, boss.post("/admin/ips/delete", ticked(secondIP, fourthIP)), "/admin/ips?notice=ips-deleted")
	if list := panel.addressList(); list != serverIP+" server; "+thirdIP+" free" {
		t.Errorf("after deleting two addresses the list is %q", list)
	}
	// One job per address, each with its own entry.
	want := "default sites " + serverIP + " " + thirdIP + " " + fourthIP + ", " + reloadAsked + ", default sites " + serverIP + " " + thirdIP + ", " + reloadAsked
	if asked := panel.rootService.requests(); asked != want {
		t.Errorf("the root service was asked %q, want %q", asked, want)
	}
	wantLoggedNext(t, panel, logged, "two addresses deleted",
		did("Delete the IP address "+secondIP, activity.ForServer, "boss"), did("Delete the IP address "+fourthIP, activity.ForServer, "boss"))
}

// Rule: a reseller has no more addresses than its IPs limit. The addresses ticked before the one
// that would pass it are assigned.
// Address order is by number: 203.0.113.9 goes before 203.0.113.10.
func TestAssignKeepsToTheIPsLimitOfTheReseller(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.giveHostcoThreeIPs(false)
	panel.putAddress(fourthIP, ips.Free, "")
	panel.putAddress("203.0.113.14", ips.Free, "")
	boss := panel.visitorAs("boss")
	overLimit := boss.post("/admin/ips/assign", url.Values{"reseller": {"hostco"}, "ticked": {"203.0.113.14", fourthIP, secondIP}})
	wantStatus(t, overLimit, statusRefusedForm)
	wantAll(t, overLimit.Body.String(), failureMessageMark, "hostco may have 3 IP addresses and has 3.", `<option value="hostco" selected>hostco</option>`)
	want := serverIP + " server; " + secondIP + " free of hostco; " + thirdIP + " free of hostco; " + fourthIP + " free of hostco; 203.0.113.14 free"
	if list := panel.addressList(); list != want {
		t.Errorf("after an assignment over the limit the list is %q, want %q", list, want)
	}

	panel.putAddress("203.0.113.9", ips.Free, "")
	boss.post("/admin/ips/unassign", ticked(fourthIP))
	byNumber := boss.post("/admin/ips/assign", url.Values{"reseller": {"hostco"}, "ticked": {"203.0.113.14", "203.0.113.9"}})
	wantStatus(t, byNumber, statusRefusedForm)
	want = "203.0.113.9 free of hostco; " + serverIP + " server; " + secondIP + " free of hostco; " + thirdIP + " free of hostco; " + fourthIP + " free; 203.0.113.14 free"
	if list := panel.addressList(); list != want {
		t.Errorf("after assigning 203.0.113.9 and .14 over the limit the list is %q, want %q", list, want)
	}
}

// Rule: the server's address can be deleted when it is the last one.
func TestTheLastAddressCanBeDeleted(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/ips/unassign", ticked(thirdIP)), "/admin/ips?notice=ips-unassigned")
	wantRedirect(t, boss.post("/admin/ips/delete", ticked(secondIP, thirdIP)), "/admin/ips?notice=ips-deleted")
	wantRedirect(t, boss.post("/admin/ips/delete", ticked(serverIP)), "/admin/ips?notice=ips-deleted")
	if list := panel.addressList(); list != "" {
		t.Errorf("the list still holds %q", list)
	}
	if asked := panel.rootService.requests(); !strings.HasSuffix(asked, "default sites , "+reloadAsked) {
		t.Errorf("the root service was asked %q, want the default sites of no address last", asked)
	}
}

// IP assignment as drawn on 070, without the column "Name server". A reseller sees its own
// addresses, and the server's when its limits have "Share server IP"; an admin sees the server's.
func TestIPAssignmentPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.putAddress(fourthIP, ips.Owned, "hostco", "alice")
	panel.putAddress("203.0.113.14", ips.Shared, "hostco", "hostco")
	panel.putAddress("203.0.113.15", ips.Free, "webhaus")
	panel.giveHostcoThreeIPs(false)
	asHostco := panel.visitorAs("hostco")

	page := asHostco.get("/reseller/ips").Body.String()
	wantAll(t, page,
		"The server&#39;s address is not yours to change. An address a user owns cannot be shared, and only addresses without sites can be freed.",
		`formaction="/reseller/ips/share"`, "Share selected", `formaction="/reseller/ips/free"`, "Free selected", "1 - 3 of 3",
		rowOf(thirdIP), statusLabel("pf-m-green", "Free"), cellOf("Users", noneText),
		rowOf(fourthIP), statusLabel("pf-m-teal", "Owned"), cellOf("Users", "alice"),
		rowOf("203.0.113.14"), statusLabel("pf-m-blue", "Shared"), cellOf("Users", "1"), cellOf("Name server", noneText),
	)
	wantNone(t, page, rowOf(serverIP), rowOf(secondIP), rowOf("203.0.113.15"), "<dialog", "<select")

	panel.giveHostcoThreeIPs(true)
	wantAll(t, asHostco.get("/reseller/ips").Body.String(), rowOf(serverIP), statusLabel("pf-m-purple", "Server"), "1 - 4 of 4")
	asBoss := panel.visitorAs("boss").get("/reseller/ips").Body.String()
	wantAll(t, asBoss, rowOf(serverIP), "1 - 1 of 1")
	// The package of webhaus has "Share server IP".
	wantAll(t, panel.visitorAs("webhaus").get("/reseller/ips").Body.String(), rowOf("203.0.113.15"), rowOf(serverIP), "1 - 2 of 2")
}

// Rule: "Share selected" turns Free addresses into Shared ones, "Free selected" turns Shared
// ones without accounts back. Each ticked address is a request of its own, in address order: one
// that does not allow it is refused with those after it.
// An address of another reseller is not on the page.
func TestShareAndFreeIPs(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.giveHostcoThreeIPs(true)
	panel.putAddress(fourthIP, ips.Owned, "hostco", "alice")
	panel.putAddress("203.0.113.14", ips.Shared, "hostco", "hostco")
	panel.putAddress("203.0.113.15", ips.Free, "webhaus")
	asHostco := panel.visitorAs("hostco")
	logged := len(panel.logged())
	before := panel.state()

	refusals := []struct {
		why, path string
		ticked    []string
		reason    string
	}{
		{"the server's address", "/reseller/ips/share", []string{thirdIP, serverIP}, serverIP + " is the server&#39;s address and not yours to change."},
		{"an address a user owns", "/reseller/ips/share", []string{fourthIP, "203.0.113.14"}, fourthIP},
		{"an address that is shared", "/reseller/ips/share", []string{"203.0.113.14"}, "203.0.113.14"},
		{"an address accounts use", "/reseller/ips/free", []string{"203.0.113.14"}, "203.0.113.14 cannot be freed: accounts still use it."},
		{"an address that is free", "/reseller/ips/free", []string{thirdIP}, thirdIP},
		{"the server's address", "/reseller/ips/free", []string{serverIP}, serverIP},
	}
	for _, refused := range refusals {
		answer := asHostco.post(refused.path, ticked(refused.ticked...))
		wantStatus(t, answer, statusRefusedForm)
		page := answer.Body.String()
		wantAll(t, page, failureMessageMark, refused.reason)
		for _, address := range refused.ticked {
			wantAll(t, page, tickedRow(address))
		}
		if panel.state() != before {
			t.Fatalf("%s at %s: the refused request changed what is stored", refused.why, refused.path)
		}
	}
	for _, path := range []string{"/reseller/ips/share", "/reseller/ips/free"} {
		for _, notOnThePage := range []string{"203.0.113.15", secondIP, "203.0.113.200", markup} {
			wantStatus(t, asHostco.post(path, ticked(thirdIP, notOnThePage)), http.StatusForbidden)
		}
		wantRedirect(t, asHostco.post(path, nil), "/reseller/ips")
	}
	if panel.state() != before {
		t.Fatal("requests that tick nothing or an address of another changed what is stored")
	}

	wantRedirect(t, asHostco.post("/reseller/ips/share", ticked(thirdIP)), "/reseller/ips?notice=ips-shared")
	if list := panel.addressList(); !strings.Contains(list, thirdIP+" shared of hostco;") {
		t.Errorf("after sharing the list is %q", list)
	}
	wantRedirect(t, asHostco.post("/reseller/ips/free", ticked(thirdIP)), "/reseller/ips?notice=ips-freed")
	if list := panel.addressList(); !strings.Contains(list, thirdIP+" free of hostco;") {
		t.Errorf("after freeing the list is %q", list)
	}
	wantLoggedNext(t, panel, logged, "an address shared and freed",
		did("Share the IP address "+thirdIP, "hostco", "hostco"), did("Free the IP address "+thirdIP, "hostco", "hostco"))
	if asked := panel.rootService.requests(); asked != "" {
		t.Errorf("sharing and freeing asked the root service %q", asked)
	}
	wantAll(t, asHostco.get("/reseller/ips?notice=ips-freed").Body.String(), "Addresses freed")
}

// Rule: deleting a user frees the address it owned, and deleting a reseller unassigns its
// addresses and sets them free.
func TestDeletingAccountsFreesTheirAddresses(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.putAddress(fourthIP, ips.Owned, "hostco", "alice")
	panel.putAddress("203.0.113.14", ips.Shared, "hostco", "hostco")
	boss := panel.visitorAs("boss")

	wantRedirect(t, boss.post("/admin/users/delete", confirmedDelete("alice")), "/admin/users?notice=accounts-deleted")
	if list, want := panel.addressList(), populatedAddresses+"; "+fourthIP+" free of hostco; 203.0.113.14 shared of hostco used by hostco"; list != want {
		t.Errorf("after deleting alice the list is %q, want %q", list, want)
	}
	wantRedirect(t, boss.post("/admin/resellers/delete", confirmedDelete("hostco")), "/admin/resellers?notice=accounts-deleted")
	if list, want := panel.addressList(), serverIP+" server; "+secondIP+" free; "+thirdIP+" free; "+fourthIP+" free; 203.0.113.14 free"; list != want {
		t.Errorf("after deleting hostco the list is %q, want %q", list, want)
	}
	if panel.hasAccount("hostco") {
		t.Error("hostco was not deleted")
	}
}

// The home pages lead to the two pages, and the figure "IP addresses" counts what a reseller has.
func TestHomePagesShowTheAddresses(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.giveHostcoThreeIPs(true)
	wantAll(t, panel.visitorAs("boss").get("/admin").Body.String(), sidebarLink("/admin/ips", "IP manager"))
	home := panel.visitorAs("hostco").get("/reseller").Body.String()
	wantAll(t, home, sidebarGroup("Your reseller account"), sidebarLink("/reseller/ips", "IP assignment"))
	wantInOrder(t, home, tileFigure("IP addresses", "1", "3")...)
}
