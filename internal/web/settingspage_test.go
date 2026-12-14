package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/activity"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

func TestSettingsPageShowsBothCardsAsStored(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	page := panel.visitorAs("boss").get("/admin/settings")
	wantStatus(t, page, http.StatusOK)
	html := page.Body.String()
	wantInOrder(t, html,
		`id="page-title">Administrator settings</h1>`,
		`<h2 class="pf-v6-c-card__title-text">Administrator settings</h2>`,
		`<form class="pf-v6-c-form" method="post" action="/admin/settings/administrator">`,
		`name="notify_admins_of_down_service" checked>`, "Notify all admins through the message system when a service goes down",
		`name="overselling">`, "Overselling: allow resellers to sell more than they are allowed",
		`name="suspend_reseller_over_bandwidth">`, "Suspend a reseller and his users when the reseller goes over his bandwidth limit",
		`name="resellers_back_up_users" checked>`, "Allow a reseller to back up and restore his users",
		`name="update_panel_automatically" aria-describedby="field-update_panel_automatically-help">`, "Update the panel automatically", noReleaseKeyHelp,
		"Release channel", `name="release_channel"`, `<option value="stable" selected>Stable</option><option value="testing">Testing</option><option value="rolling">Rolling</option>`, releaseChannelHelp,
		"Allow users with less than", `name="backup_max_disk_usage_percent" value="60"`, "% disk usage to create backups (0 is off, 100 is always)",
		"Save</span>",
		`<h2 class="pf-v6-c-card__title-text">Server settings</h2>`,
		`<form class="pf-v6-c-form" method="post" action="/admin/settings/server">`,
		// Three and four fields beside each other from PatternFly's md width on, stacked below it.
		`<div class="pf-v6-l-grid pf-m-gutter pf-m-all-4-col-on-md">`,
		"Server&#39;s hostname", `name="hostname" value="example.com"`, "the old name keeps answering until an admin has signed in under the new one",
		"NS1", `name="ns1" value=""`, "NS2", `name="ns2" value=""`,
		`<div class="pf-v6-l-grid pf-m-gutter pf-m-all-3-col-on-md">`,
		"Timeout (seconds)", `name="timeout_seconds" value="20"`,
		"Session timeout (minutes)", `name="session_timeout_minutes" value="60"`,
		"Max file upload size (bytes)", `name="max_upload_bytes" value="10485760"`,
		"Apache log backups to keep", `name="apache_log_backups" value="3"`,
		`name="lost_password_recovery" checked>`, "Automatic lost password recovery",
		"Blacklist IPs after", `name="failed_sign_ins_before_block" value="10"`, "failed sign-in attempts",
		`name="never_block_loopback">`, "Prevent 127.0.0.1 from being blacklisted",
		"Warn admins at", `name="partition_warning_percent" value="90"`, "% partition usage,",
		"checked every", `<select id="field-partition_check_every" name="partition_check_every">`,
		`<option value="hour">Hour</option><option value="day" selected>Day</option><option value="week">Week</option>`,
		"Save</span>",
	)
	wantNone(t, html, "saving restarts the panel", "not confirmed", "pf-m-error")
}

func settingsOf(panel *testPanel, keys ...settings.Key) string {
	var texts []string
	for _, key := range keys {
		texts = append(texts, panel.settings.Current().Text(key))
	}
	return strings.Join(texts, " ")
}

// Rule: a save writes all fields of its card and none of the other card.
func TestEachSettingsCardSavesItsOwnFields(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	first := url.Values{
		"overselling": {"on"}, "update_panel_automatically": {"on"}, "backup_max_disk_usage_percent": {"0"}, "release_channel": {"testing"},
		// A field of the other card that came along is not looked at.
		"timeout_seconds": {"999"},
	}
	wantRedirect(t, boss.post("/admin/settings/administrator", first), "/admin/settings?notice=settings-saved")
	if got := settingsOf(panel, settings.NotifyAdminsOfDownService, settings.Overselling, settings.SuspendResellerOverBandwidth,
		settings.ResellersBackUpUsers, settings.UpdatePanelAutomatically, settings.BackupMaxDiskUsagePercent, settings.TimeoutSeconds); got != "off on off off on 0 20" {
		t.Errorf("after the first card was saved the settings are %q", got)
	}
	if len(panel.certificates.keptFor) != 0 {
		t.Error("saving the first card looked at the certificate")
	}

	second := url.Values{
		"hostname": {panelHostname}, "ns1": {"ns1.example.net"}, "ns2": {"ns2.example.net"},
		"timeout_seconds": {"3600"}, "session_timeout_minutes": {"5"}, "max_upload_bytes": {"2147483647"}, "apache_log_backups": {"1"},
		"failed_sign_ins_before_block": {"3"}, "never_block_loopback": {"on"}, "partition_warning_percent": {"100"}, "partition_check_every": {"week"},
		"overselling": {""},
	}
	wantRedirect(t, boss.post("/admin/settings/server", second), "/admin/settings?notice=settings-saved")
	if got := settingsOf(panel, settings.Hostname, settings.NameServer1, settings.NameServer2, settings.TimeoutSeconds, settings.SessionTimeoutMinutes,
		settings.MaxUploadBytes, settings.ApacheLogBackups, settings.LostPasswordRecovery, settings.FailedSignInsBeforeBlock, settings.NeverBlockLoopback,
		settings.PartitionWarningPercent, settings.PartitionCheckEvery, settings.Overselling); got != "example.com ns1.example.net ns2.example.net 3600 5 2147483647 1 off 3 on 100 week on" {
		t.Errorf("after the second card was saved the settings are %q", got)
	}

	// Any admin may save, and the page shows what is stored.
	html := panel.visitorAs("second").get("/admin/settings?notice=settings-saved").Body.String()
	wantAll(t, html, "Settings saved", `name="overselling" checked>`, `name="ns1" value="ns1.example.net"`, `name="never_block_loopback" checked>`,
		`<option value="week" selected>Week</option>`, `name="lost_password_recovery">`)
}

// Rule: a save of the administrator card that turns "Suspend a reseller ..." off lets in at once
// each reseller the count suspended for bandwidth; a save that keeps it on lets none in.
func TestTurningResellerSuspensionsOffLetsTheCountsResellersIn(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	on := administratorCardFields()
	on.Set("suspend_reseller_over_bandwidth", "on")
	wantRedirect(t, boss.post("/admin/settings/administrator", on), "/admin/settings?notice=settings-saved")
	for _, statement := range []string{
		"UPDATE accounts SET suspended = 1 WHERE username = 'hostco'",
		"INSERT INTO bandwidth_suspensions (username, month, lifted) VALUES ('hostco', '2026-12', 0)",
	} {
		if _, err := panel.database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	isSuspended := func() bool {
		t.Helper()
		account, _, err := panel.store.Account(context.Background(), "hostco")
		if err != nil {
			t.Fatal(err)
		}
		return account.Suspended
	}

	wantRedirect(t, boss.post("/admin/settings/administrator", on), "/admin/settings?notice=settings-saved")
	if !isSuspended() {
		t.Fatal("a save that kept the setting on let hostco in")
	}
	wantRedirect(t, boss.post("/admin/settings/administrator", administratorCardFields()), "/admin/settings?notice=settings-saved")
	if isSuspended() {
		t.Error("hostco is still suspended after the setting was turned off")
	}
}

// Rule: "Apache log backups to keep" takes effect: saving the server card has the root service
// write the log rotation with the number that was saved. The other card, and a card that is
// refused, write nothing. When the root service fails, the setting stays stored and the
// request is a failure in Activity.
func TestSavingTheServerCardWritesTheLogRotation(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	wantStatus(t, boss.post("/admin/settings/administrator", administratorCardFields()), http.StatusSeeOther)
	wantStatus(t, boss.post("/admin/settings/server", with(serverCardFields(panelHostname), "apache_log_backups", "100")), statusRefusedForm)
	if asked := panel.rootService.requests(); asked != "" {
		t.Errorf("the first card and a refused card asked the root service %q", asked)
	}

	wantRedirect(t, boss.post("/admin/settings/server", with(serverCardFields(panelHostname), "apache_log_backups", "7")), "/admin/settings?notice=settings-saved")
	wantRedirect(t, boss.post("/admin/settings/server", with(serverCardFields(panelHostname), "apache_log_backups", "1")), "/admin/settings?notice=settings-saved")
	if asked := panel.rootService.requests(); asked != "log rotation keeping 7, log rotation keeping 1" {
		t.Errorf("the root service was asked %q, want the log rotation of each save", asked)
	}

	panel.rootService.failLogRotation = errors.New("no answer")
	wantStatus(t, boss.post("/admin/settings/server", with(serverCardFields(panelHostname), "apache_log_backups", "5")), http.StatusInternalServerError)
	if got := settingsOf(panel, settings.ApacheLogBackups); got != "5" {
		t.Errorf("after the root service failed the setting is %q, want it stored: the next start writes the rotation", got)
	}
	entries := panel.logged()
	if last := entries[len(entries)-1]; last != (logged{What: "Save Server settings", For: activity.ForServer, StartedBy: "boss", Result: activity.Failed}) {
		t.Errorf("the failed save is in Activity as %+v", last)
	}
}

// Rule: saving the server card with another Timeout or Max file upload size sends the FTP server
// both, as the save's one Activity entry with its step; a save that changes neither does not.
// When the FTP server does not take them the settings stay saved and the page says so.
func TestSavingTimeoutOrUploadSizeWritesTheFTPServer(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	wantRedirect(t, boss.post("/admin/settings/server", serverCardFields(panelHostname)), "/admin/settings?notice=settings-saved")
	wantRedirect(t, boss.post("/admin/settings/server", with(serverCardFields(panelHostname), "timeout_seconds", "61")), "/admin/settings?notice=settings-saved")
	wantRedirect(t, boss.post("/admin/settings/server", with(with(serverCardFields(panelHostname), "timeout_seconds", "61"), "max_upload_bytes", "1000")),
		"/admin/settings?notice=settings-saved")
	if asked, want := panel.rootService.requests(), "log rotation keeping 3, log rotation keeping 3, ftp server stall=61 upload=10485760, "+
		"log rotation keeping 3, ftp server stall=61 upload=1000"; asked != want {
		t.Errorf("the root service was asked\n%s, want\n%s", asked, want)
	}
	saved := did("Save Server settings", activity.ForServer, "boss")
	if entries := panel.logged(); !slices.Equal(entries[len(entries)-3:], []logged{saved, saved, saved}) {
		t.Errorf("the three saves are in Activity as %+v, want one entry each", entries[len(entries)-3:])
	}

	panel.rootService.failFTPServer = &rootapi.RefusedError{Reason: "the FTP server did not accept its configuration"}
	wantRedirect(t, boss.post("/admin/settings/server", with(serverCardFields(panelHostname), "timeout_seconds", "3600")),
		"/admin/settings?notice=settings-saved-ftp-not")
	if got := settingsOf(panel, settings.TimeoutSeconds, settings.MaxUploadBytes); got != "3600 10485760" {
		t.Errorf("after the FTP server did not take them the settings are %q, want them saved", got)
	}
	if entries := panel.logged(); entries[len(entries)-1] != (logged{What: "Save Server settings", For: activity.ForServer, StartedBy: "boss", Result: activity.Failed}) {
		t.Errorf("the save the FTP server did not take is in Activity as %+v", entries[len(entries)-1])
	}
	wantAll(t, boss.get("/admin/settings?notice=settings-saved-ftp-not").Body.String(), "Saved. The FTP server did not take the change; see Activity.")
}

// Rule: saving the server card with another hostname sends keep_server_certificate and then the
// mail servers write_mail_server with it, as the save's one Activity entry with its steps; a save
// that keeps the hostname does neither. When the root service does not keep the certificates or
// the mail server does not take it, the hostname stays saved and the page says so.
func TestSavingAnotherHostnameWritesTheMailServer(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	wantRedirect(t, boss.post("/admin/settings/server", serverCardFields(panelHostname)), "/admin/settings?notice=settings-saved")
	wantRedirect(t, boss.post("/admin/settings/server", serverCardFields("panel.example.net")), "/admin/settings?notice=settings-saved")
	if asked, want := panel.rootService.requests(), "log rotation keeping 3, log rotation keeping 3, server certificate panel.example.net, mail server panel.example.net"; asked != want {
		t.Errorf("the root service was asked\n%s, want\n%s", asked, want)
	}
	if entries := panel.logged(); entries[len(entries)-1] != did("Save Server settings", activity.ForServer, "boss") {
		t.Errorf("the save is in Activity as %+v", entries[len(entries)-1])
	}

	panel.rootService.failMailServer = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	wantRedirect(t, boss.post("/admin/settings/server", serverCardFields("mail.example.net")), "/admin/settings?notice=settings-saved-mail-not")
	if got := settingsOf(panel, settings.Hostname); got != "mail.example.net" {
		t.Errorf("after the mail server did not take it the hostname is %q, want it saved", got)
	}
	wantAll(t, boss.get("/admin/settings?notice=settings-saved-mail-not").Body.String(), "Saved. The mail server did not take the new hostname; see Activity.")

	panel.rootService.failServerCertificate = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	wantRedirect(t, boss.post("/admin/settings/server", serverCardFields("web-01.example.net")), "/admin/settings?notice=settings-saved-certificate-not")
	if got := settingsOf(panel, settings.Hostname); got != "web-01.example.net" {
		t.Errorf("after the certificates were not kept the hostname is %q, want it saved", got)
	}
	wantAll(t, boss.get("/admin/settings?notice=settings-saved-certificate-not").Body.String(),
		"Saved. The certificates for the new hostname were not made; see Activity.")
}

// Rule: a card with one field outside its rule is shown again with the reason under that field,
// and none of its fields is stored.
func TestRefusedSettingsCardStoresNothing(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	before := panel.state()
	tests := []struct {
		card   string
		fields url.Values
		field  string
	}{
		{"administrator", with(with(administratorCardFields(), "overselling", "on"), "backup_max_disk_usage_percent", "101"), "backup_max_disk_usage_percent"},
		{"administrator", with(administratorCardFields(), "backup_max_disk_usage_percent", "06"), "backup_max_disk_usage_percent"},
		{"administrator", url.Values{"release_channel": {"stable"}}, "backup_max_disk_usage_percent"},
		{"server", with(with(serverCardFields(panelHostname), "ns1", "ns1.example.net"), "ns2", "Not_A_Name"), "ns2"},
		{"server", serverCardFields("panel"), "hostname"},
		{"server", serverCardFields(""), "hostname"},
		{"server", with(serverCardFields(panelHostname), "timeout_seconds", "0"), "timeout_seconds"},
		{"server", with(serverCardFields(panelHostname), "session_timeout_minutes", "4"), "session_timeout_minutes"},
		{"server", with(serverCardFields(panelHostname), "max_upload_bytes", "2147483648"), "max_upload_bytes"},
		{"server", with(serverCardFields(panelHostname), "apache_log_backups", "+3"), "apache_log_backups"},
		{"server", with(serverCardFields(panelHostname), "failed_sign_ins_before_block", "2"), "failed_sign_ins_before_block"},
		{"server", with(serverCardFields(panelHostname), "partition_warning_percent", " 90"), "partition_warning_percent"},
		{"server", with(serverCardFields(panelHostname), "partition_check_every", "month"), "partition_check_every"},
	}
	for _, test := range tests {
		answer := boss.post("/admin/settings/"+test.card, test.fields)
		html := answer.Body.String()
		if answer.Code != statusRefusedForm || !strings.Contains(html, fieldErrorMark(test.field)) {
			t.Errorf("%s with a wrong %s: status %d, want 422 with the error under that field", test.card, test.field, answer.Code)
		}
		// One field in error: marked on its box and on the line under it.
		if marks := strings.Count(html, "pf-m-error"); marks != 2 {
			t.Errorf("%s with a wrong %s: %d error marks, want those of one field", test.card, test.field, marks)
		}
		if panel.state() != before {
			t.Fatalf("%s with a wrong %s was refused, but changed what is stored", test.card, test.field)
		}
	}
	if len(panel.certificates.keptFor) != 0 {
		t.Error("a refused card looked at the certificate")
	}

	// The refused card comes back as typed, the other as stored.
	refused := boss.post("/admin/settings/server", with(with(serverCardFields(panelHostname), "ns1", "typed.example.net"), "timeout_seconds", "abc")).Body.String()
	wantAll(t, refused, `name="ns1" value="typed.example.net"`, `name="timeout_seconds" value="abc"`, "Give a whole number from 1 to 3600.",
		`name="backup_max_disk_usage_percent" value="60"`, `name="notify_admins_of_down_service" checked>`)
}

func TestSettingsFieldsAsDrawn(t *testing.T) {
	sentence := renderPart(t, "field", Field{Kind: Sentence, Inputs: []Field{
		{Kind: Text, Name: "percent", Label: "Warn admins at", After: "% partition usage,", Value: "90", Required: true, Error: "Give a whole number from 1 to 100."},
		{Kind: Select, Name: "every", Label: "checked every", Value: "day", Options: []Option{{Value: "hour", Label: "Hour"}, {Value: "day", Label: "Day"}}},
	}})
	wantInOrder(t, sentence,
		`<label class="panel-sentence__part" for="field-percent">`, "Warn admins at",
		`<input type="text" inputmode="numeric" id="field-percent" name="percent" value="90" autocomplete="off" required aria-invalid="true" aria-describedby="field-percent-help">`,
		"% partition usage,",
		`<label class="panel-sentence__part" for="field-every">`, "checked every",
		`<select id="field-every" name="every">`, `<option value="hour">Hour</option><option value="day" selected>Day</option>`,
		fieldErrorMark("percent"), "Give a whole number from 1 to 100.",
	)

	number := renderPart(t, "field", Field{Kind: Text, Name: "timeout_seconds", Label: "Timeout (seconds)", Value: "20", Numeric: true})
	wantAll(t, number, `<label class="pf-v6-c-form__label" for="field-timeout_seconds">`, `id="field-timeout_seconds" name="timeout_seconds" value="20" inputmode="numeric">`)
	wantNone(t, renderPart(t, "field", Field{Kind: Text, Name: "ns1", Label: "NS1"}), "inputmode")

	switchOn := renderPart(t, "field", Field{Kind: Switch, Name: "webhook_on", Label: "Webhook", Checked: true, Help: "Sends a POST."})
	wantAll(t, switchOn,
		`<label class="pf-v6-c-switch" for="field-webhook_on">`,
		`<input class="pf-v6-c-switch__input" type="checkbox" switch role="switch" id="field-webhook_on" name="webhook_on" checked aria-describedby="field-webhook_on-help">`,
		`<span class="pf-v6-c-switch__label">Webhook</span>`, `id="field-webhook_on-help"`, "Sends a POST.")
	wantNone(t, renderPart(t, "field", Field{Kind: Switch, Name: "webhook_on", Label: "Webhook"}), "checked", "aria-describedby")
}
