package web

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"

	"serverpanel/internal/activity"
	"serverpanel/internal/rootapi"
)

// testPanelPort is the port the firewall of every test panel keeps open for the panel.
const testPanelPort = 2222

// testRequester is the address httptest.NewRequest gives every request.
const testRequester = "192.0.2.1"

// addressesOfTheServer stands in for the addresses the server carries.
func addressesOfTheServer(context.Context) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr(serverIP), netip.MustParseAddr(secondIP)}, nil
}

// fakeFirewallRoot stands in for the root service's firewall operations: it keeps the firewalls
// written, answers with failWrite when set, and reports sshPorts.
type fakeFirewallRoot struct {
	lock      sync.Mutex
	written   []rootapi.FirewallFields
	failWrite error
	sshPorts  []int
}

func (fake *fakeFirewallRoot) WriteFirewall(_ context.Context, fields rootapi.FirewallFields) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	if fake.failWrite != nil {
		return []string{"ruleset.nft:20:1-5: Error: syntax error"}, fake.failWrite
	}
	fake.written = append(fake.written, fields)
	return nil, nil
}

func (fake *fakeFirewallRoot) ReadFTPSignInFailures(context.Context, rootapi.FTPSignInFailuresFields) (rootapi.FTPSignInFailures, error) {
	return rootapi.FTPSignInFailures{}, nil
}

func (fake *fakeFirewallRoot) ReadSSH(context.Context) (rootapi.SSHServer, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return rootapi.SSHServer{Ports: fake.sshPorts}, nil
}

func (fake *fakeFirewallRoot) failWith(err error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.failWrite = err
}

func (fake *fakeFirewallRoot) writes() int {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return len(fake.written)
}

func (fake *fakeFirewallRoot) last() rootapi.FirewallFields {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.written[len(fake.written)-1]
}

var (
	turnOn        = url.Values{"on": {"on"}}
	turnOff       = url.Values{}
	rule8080      = url.Values{"ports": {"8080"}, "protocol": {"tcp"}, "source": {""}, "note": {"Reporting"}}
	deleteRuleOne = url.Values{"ticked": {"1"}}
)

const firewallDialogOpen = `id="firewall-dialog" open data-modal`

// Rule: 028 lists the seeded rules by their lowest port, then the panel's port and the default
// rule without menus; while the firewall is off it blocks nothing.
func TestTheFirewallPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	answer := panel.visitorAs("boss").get("/admin/firewall")
	wantStatus(t, answer, http.StatusOK)
	page := answer.Body.String()
	wantAll(t, page,
		"Firewall is off", "Everything not allowed below is refused.", `href="/admin/firewall/rules/add"`, `href="/admin/firewall/blocked/add"`,
		`data-label="Port">21, 49152-65534</td>`, `data-label="Protocol">TCP and UDP</td>`, `data-label="From">Anywhere</td>`,
		statusLabel("pf-m-green", "Allow"), statusLabel("pf-m-red", "Deny"),
		`data-label="Port">2222</td>`, `data-label="Note">This panel</td>`, `data-label="Port">All other</td>`, `data-label="Note">Default rule</td>`,
		`<input type="hidden" name="ticked" value="1">`, "The firewall is off, so no address is blocked here.",
	)
	if first, last := strings.Index(page, "21, 49152-65534"), strings.Index(page, "80, 443"); first > last {
		t.Error("the rules are not in the order of their lowest port")
	}
	if menus := strings.Count(page, `popovertarget="row-menu-rule-`); menus != 5 {
		t.Errorf("%d rules have a menu, want the 5 stored ones", menus)
	}
	wantNone(t, page, firewallDialogOpen)
	wantAll(t, panel.visitorAs("boss").get("/admin").Body.String(), sidebarLink("/admin/firewall", "Firewall"))
}

// Rule: the switch turns the firewall on and off as Activity entries; turning it on while SSH
// would be closed asks for the tick.
func TestTheFirewallSwitch(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	panel.firewallRoot.sshPorts = []int{2200}

	answer := boss.post("/admin/firewall/switch", turnOn)
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), "Firewall is on", `name="ssh_closed"`, "Turn on although SSH is closed to some or all addresses", "SSH listens on port 2200")
	if panel.firewallRoot.writes() != 0 {
		t.Fatal("a refused switch wrote the firewall")
	}

	ticked := url.Values{"on": {"on"}, "ssh_closed": {"on"}}
	wantRedirect(t, boss.post("/admin/firewall/switch", ticked), "/admin/firewall?notice=firewall-on")
	if !panel.firewallRoot.last().Enabled {
		t.Fatal("the firewall written is off")
	}
	page := boss.get("/admin/firewall?notice=firewall-on").Body.String()
	wantAll(t, page, "Firewall on", "Firewall is on", `aria-label="Blocked addresses"`)
	wantNone(t, page, "The firewall is off, so no address is blocked here.")

	wantRedirect(t, boss.post("/admin/firewall/switch", turnOff), "/admin/firewall?notice=firewall-off")
	wantLogged(t, panel, "the switch",
		did("Turn the firewall on", activity.ForServer, "boss"), did("Turn the firewall off", activity.ForServer, "boss"))
}

// Rule: Add rule opens 149; a refused field shows it again open with the reason at the field; a
// rule that works is an Activity entry and a row.
func TestAddAFirewallRule(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	dialog := boss.get("/admin/firewall/rules/add").Body.String()
	wantAll(t, dialog, firewallDialogOpen, "Add firewall rule", "Port or range", "Protocol", "Allow from", `placeholder="Anywhere"`,
		"Or one address, or a range such as 10.0.0.0/24.", `placeholder="What this rule is for"`, `<option value="both">TCP and UDP</option>`)

	refused := url.Values{"ports": {"80; flush ruleset"}, "protocol": {"tcp"}, "source": {""}, "note": {""}}
	answer := boss.post("/admin/firewall/rules/add", refused)
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), firewallDialogOpen, `value="80; flush ruleset"`, "Give 1 to 15 ports or ranges")

	wantRedirect(t, boss.post("/admin/firewall/rules/add", rule8080), "/admin/firewall?notice=rule-added")
	wantAll(t, boss.get("/admin/firewall").Body.String(), `data-label="Port">8080</td>`, `data-label="Note">Reporting</td>`)
	wantLogged(t, panel, "the rule", did("Add a firewall rule for 8080", activity.ForServer, "boss"))
}

// Rule: a firewall the root service does not take changes nothing and shows the form again with
// the drawn sentence; its words go to the Activity entry.
func TestAFirewallThatIsNotTakenChangesNothing(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	panel.firewallRoot.failWith(&rootapi.RefusedError{Reason: rootapi.CodeFailed})

	answer := boss.post("/admin/firewall/rules/add", rule8080)
	wantStatus(t, answer, http.StatusInternalServerError)
	wantAll(t, answer.Body.String(), firewallDialogOpen, "The firewall did not accept the change. Nothing was changed.")
	entry := panel.newestEntry()
	if entry.What != "Add a firewall rule for 8080" || entry.Result != activity.Failed {
		t.Fatalf("the newest entry is %q, %s", entry.What, entry.Result)
	}
	wantAll(t, boss.get(entryPath(entry)).Body.String(), "syntax error")

	answer = boss.post("/admin/firewall/rules/delete", deleteRuleOne)
	wantStatus(t, answer, http.StatusInternalServerError)
	wantAll(t, answer.Body.String(), "The firewall did not accept the change. Nothing was changed.")
	panel.firewallRoot.failWith(nil)
	page := boss.get("/admin/firewall").Body.String()
	wantNone(t, page, `data-label="Port">8080</td>`)
	wantAll(t, page, `<input type="hidden" name="ticked" value="1">`)
}

// Rule: a delete takes the rule by its number, and one that names no rule refuses the request.
func TestDeleteAFirewallRule(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantStatus(t, boss.post("/admin/firewall/rules/delete", url.Values{"ticked": {"1", "99"}}), statusOfLevelGuard)
	wantRedirect(t, boss.post("/admin/firewall/rules/delete", deleteRuleOne), "/admin/firewall?notice=rule-deleted")
	wantNone(t, boss.get("/admin/firewall").Body.String(), `<input type="hidden" name="ticked" value="1">`)
	wantLogged(t, panel, "the delete", did("Delete the firewall rule for 22", activity.ForServer, "boss"))
}

// Rule: while the firewall is on, deleting the rule that opens SSH is refused with 422 and the
// switch's sentence, and 028 shows the tick in the switch's place, posting the same delete.
func TestDeletingTheSSHRuleWhileOnAsksForTheTick(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/firewall/switch", turnOn), "/admin/firewall?notice=firewall-on")
	writes := panel.firewallRoot.writes()

	answer := boss.post("/admin/firewall/rules/delete", deleteRuleOne)
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), `action="/admin/firewall/rules/delete"`, `<input type="hidden" name="ticked" value="1">`,
		`name="ssh_closed"`, "Delete although SSH is closed to some or all addresses", "SSH listens on port 22")
	if panel.firewallRoot.writes() != writes {
		t.Fatal("a refused delete wrote the firewall")
	}

	ticked := url.Values{"ticked": {"1"}, "ssh_closed": {"on"}}
	wantRedirect(t, boss.post("/admin/firewall/rules/delete", ticked), "/admin/firewall?notice=rule-deleted")
}

// Rule: Block an address is refused while the firewall is off and for the requester's own
// address; a block is a row with its reason and an Unblock in its menu.
func TestBlockAndUnblockAnAddress(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	block := url.Values{"address": {"203.0.113.200"}, "seconds": {"3600"}}

	wantAll(t, boss.get("/admin/firewall/blocked/add").Body.String(), firewallDialogOpen, "Block an address", "For how long",
		`<option value="2592000">30 days</option>`, "An IPv6 address blocks its /64.")
	answer := boss.post("/admin/firewall/blocked/add", block)
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), firewallDialogOpen, "Turn the firewall on first.")

	wantRedirect(t, boss.post("/admin/firewall/switch", turnOn), "/admin/firewall?notice=firewall-on")
	answer = boss.post("/admin/firewall/blocked/add", url.Values{"address": {testRequester}, "seconds": {"3600"}})
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), "You are connected from this address.")
	wantStatus(t, boss.post("/admin/firewall/blocked/add", url.Values{"address": {serverIP}, "seconds": {"3600"}}), statusRefusedForm)

	wantRedirect(t, boss.post("/admin/firewall/blocked/add", block), "/admin/firewall?notice=address-blocked")
	page := boss.get("/admin/firewall").Body.String()
	wantAll(t, page, `data-label="Address">203.0.113.200</td>`, `data-label="Reason">Blocked by boss</td>`, "Unblock")
	if blocked := panel.firewallRoot.last().Blocked; len(blocked) != 1 || blocked[0].Address != "203.0.113.200" {
		t.Errorf("the firewall written blocks %+v", blocked)
	}

	wantStatus(t, boss.post("/admin/firewall/blocked/remove", url.Values{"ticked": {"203.0.113.201"}}), statusOfLevelGuard)
	wantRedirect(t, boss.post("/admin/firewall/blocked/remove", url.Values{"ticked": {"203.0.113.200"}}), "/admin/firewall?notice=address-unblocked")
	wantNone(t, boss.get("/admin/firewall").Body.String(), `data-label="Address">203.0.113.200</td>`)
	wantLogged(t, panel, "the block",
		did("Turn the firewall on", activity.ForServer, "boss"), did("Block 203.0.113.200", activity.ForServer, "boss"),
		did("Unblock 203.0.113.200", activity.ForServer, "boss"))
}

// Rule: without the firewall's program or unit the page says so and has no form.
func TestTheFirewallNotInstalled(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.firewallRoot.failWith(&rootapi.RefusedError{Reason: rootapi.CodeUnreachable})
	if err := panel.firewall.BringInStep(context.Background(), nil); err == nil {
		t.Fatal("the write worked")
	}
	page := panel.visitorAs("boss").get("/admin/firewall").Body.String()
	wantAll(t, page, "The firewall is not installed on this server.")
	wantNone(t, page, `action="/admin/firewall/switch"`, "Add rule")
}

// Rule: only an admin changes the firewall.
func TestOnlyAdminsChangeTheFirewall(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	for _, session := range []string{"hostco", "alice"} {
		visitor := panel.visitorAs(session)
		for path, fields := range map[string]url.Values{
			"/admin/firewall/switch":         turnOn,
			"/admin/firewall/rules/add":      rule8080,
			"/admin/firewall/rules/delete":   deleteRuleOne,
			"/admin/firewall/blocked/add":    {"address": {"203.0.113.200"}, "seconds": {"3600"}},
			"/admin/firewall/blocked/remove": {"ticked": {"203.0.113.200"}},
		} {
			wantStatus(t, visitor.post(path, fields), statusOfLevelGuard)
		}
	}
	if writes := panel.firewallRoot.writes(); writes != 0 {
		t.Errorf("the firewall was written %d times", writes)
	}
}
