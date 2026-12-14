package web

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"serverpanel/internal/activity"
	"serverpanel/internal/firewall"
)

// newSignInsPanel is a populated panel whose clock stands at 13:00 of a day after the accounts
// were made, so that today holds the hour before.
func newSignInsPanel(t *testing.T) (*testPanel, time.Time) {
	t.Helper()
	clock := newTestClock()
	tomorrow := clock.Now().AddDate(0, 0, 1)
	clock.now = time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 13, 0, 0, 0, time.Local)
	return newPopulatedPanelAt(t, clock), clock.now
}

func (panel *testPanel) putSignInFailure(service firewall.Kind, address string, moment time.Time, name string, tries int) {
	panel.t.Helper()
	panel.exec("INSERT INTO sign_in_failures (service, address, moment, name, tries) VALUES (?, ?, ?, ?, ?)", string(service), address, moment.Unix(), name, tries)
}

// Rule: 056 as drawn, with the plan's last line: today's failures with a usual day (the median of
// the whole days), the blocks made after failures, the panel's sign-ins of today; each service's
// failures, addresses and blocks; the addresses with the most failures, the kept names tried,
// "Blocked until" in red or "Watched" in grey, and Block and Unblock for the ticked rows.
func TestTheSignInAttemptsPage(t *testing.T) {
	t.Parallel()
	panel, now := newSignInsPanel(t)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	panel.putSignInFailure(firewall.KindSSH, "192.0.2.9", today.AddDate(0, 0, -8).Add(23*time.Hour), "", 1)
	for day, count := range []int{300, 400, 380, 390, 350, 420, 410} {
		panel.putSignInFailure(firewall.KindFTP, "192.0.2.9", today.AddDate(0, 0, day-7).Add(time.Hour), "", count)
	}
	panel.putSignInFailure(firewall.KindFTP, "203.0.113.200", now.Add(-time.Hour), "example", 200)
	panel.putSignInFailure(firewall.KindFTP, "203.0.113.200", now.Add(-2*time.Minute), "web@example.com", 12)
	panel.putSignInFailure(firewall.KindMailboxes, "2001:db8:7:8::", now.Add(-12*time.Minute), "", 48)
	panel.putSignInFailure(firewall.KindPanel, "198.51.100.77", today.Add(8*time.Hour+12*time.Minute), "boss", 3)
	panel.exec("INSERT INTO blocked_addresses (address, kind, blocked_by, until) VALUES ('203.0.113.200', 'ftp', '', ?), ('192.0.2.150', 'hand', 'boss', ?)",
		now.Add(time.Hour).Unix(), now.Add(time.Hour).Unix())
	panel.exec("INSERT INTO panel_sign_ins (moment, username, second_step) VALUES (?, 'boss', 1), (?, 'boss', 0), (?, 'alice', 0), (?, 'hostco', 1)",
		now.Add(-time.Hour).Unix(), now.Add(-time.Minute).Unix(), now.Add(-time.Minute).Unix(), today.Add(-time.Hour).Unix())

	page := panel.visitorAs("boss").get(signInAttemptsPage.Path)
	wantStatus(t, page, http.StatusOK)
	html := page.Body.String()
	wantInOrder(t, html,
		`<a href="/admin/monitoring" class="pf-v6-c-breadcrumb__link">Monitoring</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Sign-in attempts</h1>`,
		"Wrong passwords on the panel, SSH, FTP and mail, and the addresses they come from.",
		figureCardOf("Failed today", "263", "A usual day has about 390"),
		figureCardOf("Blocked now", "1 address", "For an hour each"),
		figureCardOf("Signed in today", "3", "2 people, 1 of them with two-step sign-in"),
		"By service", "Service", "Failed today", "Addresses", "Blocked",
		cellOf("Service", "Panel"), cellOf("Failed today", "3"), cellOf("Addresses", "1"), cellOf("Blocked", "0"),
		cellOf("Service", "SSH"), cellOf("Failed today", "0"),
		cellOf("Service", "FTP"), cellOf("Failed today", "212"), cellOf("Addresses", "1"), cellOf("Blocked", "1"),
		cellOf("Service", "Mailboxes (IMAP and POP3)"), cellOf("Failed today", "48"),
		cellOf("Service", "Sending mail (SMTP)"), cellOf("Failed today", "0"),
		"Addresses with the most failures",
		`formaction="/admin/monitoring/sign-ins/block"`, "Block", `formaction="/admin/monitoring/sign-ins/unblock"`, "Unblock",
		"Address", "Service", "Tried as", "Failures", "Last tried", "State",
		rowOf("203.0.113.200"), codeCellOf("Address", "203.0.113.200"), cellOf("Service", "FTP"),
		cellOf("Tried as", "example, web@example.com"), cellOf("Failures", "212"), cellOf("Last tried", "2 minutes ago"),
		redLabel("Blocked until 14:00"),
		rowOf("2001:db8:7:8::"), codeCellOf("Address", "2001:db8:7:8::/64"), cellOf("Service", "Mailboxes"),
		cellOf("Tried as", "Names that do not exist"), cellOf("Failures", "48"), cellOf("Last tried", "12 minutes ago"),
		statusLabel("", "Watched"),
		rowOf("198.51.100.77"), cellOf("Service", "Panel"), cellOf("Tried as", "boss"), cellOf("Failures", "3"),
		cellOf("Last tried", "Today 08:12"),
		"An address is blocked for an hour after 10 failed sign-ins on one service within 10 minutes. Administrator settings holds that number; Firewall lists the blocks.",
	)
	wantNone(t, html, rowOf("192.0.2.9"))
}

// Rule: without failures today the list says so and the figures read 0, without a usual day.
func TestTheSignInAttemptsPageWithoutFailures(t *testing.T) {
	t.Parallel()
	panel, _ := newSignInsPanel(t)
	html := panel.visitorAs("boss").get(signInAttemptsPage.Path).Body.String()
	wantAll(t, html, "No failed sign-ins today.", `<p class="panel-chart-figure">0 addresses</p>`)
	wantNone(t, html, "A usual day", "of them with two-step sign-in", `formaction="/admin/monitoring/sign-ins/block"`)
}

// Rule: Block blocks the ticked addresses for an hour with the Firewall's refusals (the firewall
// off, the requester's own address), keeping the rows ticked; Unblock lets them go; both are
// written to Activity about the server and answered with the Firewall's notices.
func TestBlockAndUnblockFromSignInAttempts(t *testing.T) {
	t.Parallel()
	panel, now := newSignInsPanel(t)
	panel.putSignInFailure(firewall.KindSSH, "198.51.100.77", now.Add(-time.Minute), "", 3)
	panel.putSignInFailure(firewall.KindSSH, testRequester, now.Add(-time.Minute), "", 3)
	boss := panel.visitorAs("boss")
	watched := url.Values{"ticked": {"198.51.100.77"}}

	answer := boss.post(blockSignInAddressesPath, watched)
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), "Turn the firewall on first.", tickedRow("198.51.100.77"))

	wantRedirect(t, boss.post("/admin/firewall/switch", turnOn), "/admin/firewall?notice=firewall-on")
	answer = boss.post(blockSignInAddressesPath, url.Values{"ticked": {testRequester}})
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), "You are connected from this address.")

	wantRedirect(t, boss.post(blockSignInAddressesPath, watched), signInAttemptsPage.Path+"?notice=address-blocked")
	page := boss.get(signInAttemptsPage.Path).Body.String()
	wantAll(t, page, redLabel("Blocked until 14:00"), figureCardOf("Blocked now", "0 addresses", "For an hour each"))
	if blocked := panel.firewallRoot.last().Blocked; len(blocked) != 1 || blocked[0].Address != "198.51.100.77" || blocked[0].Seconds != 3600 {
		t.Errorf("the firewall written blocks %+v", blocked)
	}

	wantRedirect(t, boss.post(unblockSignInAddressesPath, watched), signInAttemptsPage.Path+"?notice=address-unblocked")
	wantNone(t, boss.get(signInAttemptsPage.Path).Body.String(), "Blocked until")
	wantStatus(t, boss.post(unblockSignInAddressesPath, watched), statusOfLevelGuard)
	wantLogged(t, panel, "the block and the unblock",
		did("Turn the firewall on", activity.ForServer, "boss"), did("Block 198.51.100.77", activity.ForServer, "boss"),
		did("Unblock 198.51.100.77", activity.ForServer, "boss"))
}

// Rule: the Firewall names the reason of a block after failed sign-ins on each of the new
// services.
func TestTheFirewallNamesTheNewServicesInItsReasons(t *testing.T) {
	t.Parallel()
	panel, now := newSignInsPanel(t)
	until := now.Add(time.Hour).Unix()
	for _, block := range []struct {
		kind    firewall.Kind
		address string
		tries   int
	}{{firewall.KindSSH, "198.51.100.1", 12}, {firewall.KindMailboxes, "198.51.100.2", 48}, {firewall.KindSMTP, "198.51.100.3", 1}} {
		panel.putSignInFailure(block.kind, block.address, now.Add(-time.Minute), "", block.tries)
		panel.exec("INSERT INTO blocked_addresses (address, kind, blocked_by, until) VALUES (?, ?, '', ?)", block.address, string(block.kind), until)
	}
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/firewall/switch", turnOn), "/admin/firewall?notice=firewall-on")
	page := boss.get("/admin/firewall").Body.String()
	wantAll(t, page, cellOf("Reason", "12 failed SSH sign-ins today"), cellOf("Reason", "48 failed mailbox sign-ins today"),
		cellOf("Reason", "1 failed sign-in to send mail today"))
}
