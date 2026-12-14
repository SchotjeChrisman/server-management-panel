package alerts

import (
	"errors"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/notify"
)

// ninetyFive is a share of 95 % in hundredths, above the seeded Memory rule's 90 %.
const ninetyFive = 95 * monitorrules.HundredthsPerUnit

// Rule: the seed is the drawn table of 050: name, sentence, severity, channels and state.
func TestTheSeedIsTheDrawnRules(t *testing.T) {
	fixture := newFixture(t)
	rules, err := fixture.service.Rules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, rule := range rules {
		state := "Off"
		if rule.IsOn {
			state = "On"
		}
		got = append(got, rule.Name+": "+rule.Sentence()+": "+SeverityText(rule.Severity)+": "+rule.NotifiesText()+": "+state+": "+rule.RemindsText())
	}
	const hourly = "Every hour while open"
	wantList(t, "the rules", got, []string{
		"Load: Above 4 for 10 minutes: Warning: Mail: On: " + hourly,
		"Memory: Above 90% for 10 minutes: Warning: Mail: On: " + hourly,
		"Swap: More than half in use for 10 minutes: Warning: Mail: Off: " + hourly,
		"Disk full: A file system is above 90%: Critical: Mail and webhook: On: " + hourly,
		"Disk full soon: A file system is full within 14 days at the pace it grows: Warning: Mail: On: " + hourly,
		"Disk health: A disk reports bad sectors: Critical: Mail and webhook: On: " + hourly,
		"Service stops: A service is not running for 1 minute: Critical: Mail and webhook: On: " + hourly,
		"Site check fails: A check fails 2 times in a row: Critical: Mail and webhook: On: " + hourly,
		"Certificate: Less than 14 days left, or a renewal fails: Warning: Mail: On: " + hourly,
		"Mail queue: More than 500 messages for 15 minutes: Warning: Mail: On: " + hourly,
		"Failed sign-ins: More than 1000 in an hour: Warning: Mail: Off: " + hourly,
		"Backup: A backup fails, or the last one is older than 26 hours: Critical: Mail and webhook: On: " + hourly,
		"Updates: A security update has waited for more than 7 days: Warning: Mail: On: " + hourly,
	})
}

// Rule: a figure's rule opens an alert at the look whose minute rows of the "for at least" time
// all pass, not one look sooner, and the notification goes out with it.
func TestAFigureOpensAfterExactlyForAtLeast(t *testing.T) {
	fixture := newFixture(t)
	fixture.putRows(monitorrules.WatchMemory, nine, 10, ninetyFive)
	fixture.lookAt(nine.Add(8 * time.Minute))
	fixture.only()
	fixture.lookAt(nine.Add(9 * time.Minute))
	fixture.only("Memory above 90% Open")
	wantList(t, "the notifications", fixture.queued(), []string{"1 Warning: Memory above 90%"})
	sent := fixture.world.queued[0]
	if sent.Subject != "[panel.example.com] Warning: Memory above 90%" ||
		sent.Line != "panel.example.com, since 14 December 2026 09:09 https://panel.example.com:2222/admin/monitoring/alerts/1" ||
		!sent.ByMail || sent.ByWebhook || sent.IsCritical {
		t.Errorf("the notification is %+v", sent)
	}
}

// Rule: a missing minute row or a row without the figure in the "for at least" time opens nothing.
func TestAMissingRowOpensNothing(t *testing.T) {
	fixture := newFixture(t)
	fixture.putRows(monitorrules.WatchMemory, nine, 4, ninetyFive)
	fixture.putRows(monitorrules.WatchMemory, nine.Add(5*time.Minute), 5, ninetyFive)
	fixture.lookAt(nine.Add(9 * time.Minute))
	fixture.only()

	empty := newFixture(t)
	empty.putRows(monitorrules.WatchMemory, nine, 10, ninetyFive)
	empty.world.rows[4].Values = nil
	empty.lookAt(nine.Add(9 * time.Minute))
	empty.only()
}

// Rule: two looks that find the condition open one alert, for a rule without a subject too (the
// critic's 4).
func TestTwoLooksOpenOneAlert(t *testing.T) {
	fixture := newFixture(t)
	fixture.putRows(monitorrules.WatchMemory, nine, 11, ninetyFive)
	fixture.lookAt(nine.Add(9 * time.Minute))
	fixture.lookAt(nine.Add(9 * time.Minute))
	fixture.restart()
	fixture.lookAt(nine.Add(10 * time.Minute))
	fixture.only("Memory above 90% Open")
	if _, err := fixture.database.Exec("INSERT INTO alerts (rule, subject, title, severity, began, last_notified) SELECT rule, subject, title, severity, began, 0 FROM alerts"); err == nil {
		t.Error("the database took a second open alert of the rule")
	}
}

// Rule: an open alert stays open, and nothing is sent, through a missing minute row, an empty
// figure, a skipped look, a read that fails and a restart of the panel; the first row that fails
// the comparison closes it, and the notification that it is over goes out (the critic's 3).
func TestAnOpenAlertStaysUntilTheConditionIsGone(t *testing.T) {
	fixture := newFixture(t)
	fixture.putRows(monitorrules.WatchMemory, nine, 10, ninetyFive)
	fixture.lookAt(nine.Add(9 * time.Minute))
	fixture.lookAt(nine.Add(10 * time.Minute))
	fixture.world.rows = append(fixture.world.rows, MinuteRow{Moment: nine.Add(11 * time.Minute)})
	fixture.lookAt(nine.Add(11 * time.Minute))
	fixture.world.failing = true
	fixture.lookAt(nine.Add(13 * time.Minute))
	fixture.world.failing = false
	fixture.restart()
	fixture.lookAt(nine.Add(14 * time.Minute))
	fixture.only("Memory above 90% Open")
	wantList(t, "the notifications while open", fixture.queued(), []string{"1 Warning: Memory above 90%"})

	fixture.putRows(monitorrules.WatchMemory, nine.Add(15*time.Minute), 1, 9000)
	fixture.lookAt(nine.Add(15 * time.Minute))
	fixture.only("Memory above 90% Resolved")
	wantList(t, "the notifications", fixture.queued(), []string{"1 Warning: Memory above 90%", "3 Resolved: Memory above 90%"})
	wantList(t, "the events", fixture.events(1), []string{"Memory above 90% at each of 10 looks in a row: the alert opened", "The alert closed"})
}

// Rule: switching a rule off closes its open alerts at the next look.
func TestARuleSwitchedOffClosesItsAlerts(t *testing.T) {
	fixture := newFixture(t)
	fixture.putRows(monitorrules.WatchMemory, nine, 12, ninetyFive)
	fixture.lookAt(nine.Add(9 * time.Minute))
	if _, err := fixture.service.Switch(ctx, fixture.rule("memory")); err != nil {
		t.Fatal(err)
	}
	fixture.lookAt(nine.Add(10 * time.Minute))
	fixture.lookAt(nine.Add(11 * time.Minute))
	fixture.only("Memory above 90% Resolved")
}

// Rule: an alert whose subject no longer exists closes; a read that fails closes nothing.
func TestAnAlertWhoseSubjectGoesCloses(t *testing.T) {
	fixture := newFixture(t)
	fixture.world.systems = []FileSystem{{MountPoint: "/var", UsedBytes: 95, AvailableBytes: 5}, {MountPoint: "/", UsedBytes: 10, AvailableBytes: 90}}
	fixture.lookAt(nine)
	fixture.only("/var is above 90% Open")
	fixture.world.systems = fixture.world.systems[1:]
	fixture.world.failing = true
	fixture.lookAt(nine.Add(time.Minute))
	fixture.only("/var is above 90% Open")
	fixture.world.failing = false
	fixture.lookAt(nine.Add(2 * time.Minute))
	fixture.only("/var is above 90% Resolved")
}

// Rule: a rule an admin adds on a state holds once the state was so at every look of its "for at
// least", counted in memory: a look without it, and a restart of the panel, begin the time anew.
func TestAStateHoldsAfterEveryLookOfItsTime(t *testing.T) {
	fixture := newFixture(t)
	if _, err := fixture.service.Switch(ctx, fixture.rule("disk_full")); err != nil {
		t.Fatal(err)
	}
	added, err := fixture.service.Add(ctx, url.Values{
		FieldName: {"Var"}, FieldWatch: {"file_system"}, FieldComparison: {"above"}, FieldValue: {"80"},
		FieldMinutes: {"5"}, FieldSeverity: {"critical"}, FieldRemind: {"0"}, FieldMail: {"on"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if added.Sentence() != "A file system is above 80% for 5 minutes" {
		t.Errorf("the sentence is %q", added.Sentence())
	}
	full := []FileSystem{{MountPoint: "/var", UsedBytes: 85, AvailableBytes: 15}}
	fixture.world.systems = full
	for look := range 3 {
		fixture.lookAt(nine.Add(time.Duration(look) * time.Minute))
	}
	fixture.restart()
	for look := 3; look < 7; look++ {
		fixture.lookAt(nine.Add(time.Duration(look) * time.Minute))
	}
	fixture.only()
	fixture.lookAt(nine.Add(7 * time.Minute))
	fixture.only("/var is above 80% Open")
	wantList(t, "the notifications", fixture.queued(), []string{"1 Critical: /var is above 80%"})
}

// Rule: "Service stops" opens at the second look in a row that found a unit down, stays while the
// unit starts, and closes when it runs.
func TestAServiceThatStops(t *testing.T) {
	fixture := newFixture(t)
	fixture.world.units = []Unit{{Unit: "proftpd.service", Name: "proftpd", LooksDown: 1, IsKnown: true}}
	fixture.lookAt(nine)
	fixture.only()
	fixture.world.units[0].LooksDown = 2
	fixture.lookAt(nine.Add(time.Minute))
	fixture.only("proftpd is not running Open")
	fixture.world.units[0].IsKnown = false
	fixture.lookAt(nine.Add(2 * time.Minute))
	fixture.only("proftpd is not running Open")
	fixture.world.units[0] = Unit{Unit: "proftpd.service", Name: "proftpd", IsKnown: true}
	fixture.lookAt(nine.Add(3 * time.Minute))
	fixture.only("proftpd is not running Resolved")
	wantList(t, "the notifications", fixture.queued(), []string{"1 Critical: proftpd is not running", "3 Resolved: proftpd is not running"})
}

// Rule: a site check's alert begins with what the last run saw and the failures in a row, as the
// drawing of 049 does.
func TestASiteCheckAlertBeginsWithWhatTheLookSaw(t *testing.T) {
	fixture := newFixture(t)
	fixture.world.checks = []Check{{Number: 3, Name: "API", IsDown: true, FailuresInRow: 2, LastFailure: "No answer within 10 seconds"}}
	fixture.lookAt(nine)
	wantList(t, "the events", fixture.events(1), []string{"No answer within 10 seconds", "2 failures in a row: the alert opened"})
}

// Rule: each seeded rule opens its alert from what is handed in, with the drawn title.
func TestEachSeededRuleFromWhatItWatches(t *testing.T) {
	fixture := newFixture(t)
	fixture.switchOn("swap")
	fixture.switchOn("failed_sign_ins")
	moment := nine.Add(time.Hour)
	fixture.putRows(monitorrules.WatchLoad, moment.Add(-9*time.Minute), 10, 450)
	fixture.putRows(monitorrules.WatchSwap, moment.Add(-9*time.Minute), 10, 6000)
	fixture.putRows(monitorrules.WatchMailQueue, moment.Add(-14*time.Minute), 15, 501)
	fixture.world.systems = []FileSystem{{MountPoint: "/var", UsedBytes: 50, AvailableBytes: 1100, GrowthPerDay: 100, HasGrowth: true}}
	fixture.world.disks = []Disk{{Name: "sda", IsGood: true, BadSectors: 8}, {Name: "sdb", IsGood: true}}
	fixture.world.checks = []Check{
		{Number: 3, Name: "API answers", Host: "api.example.org", IsDown: true},
		{Number: 4, Name: "Shop", Host: "shop.example.org", WarnsOfCertificate: true, CertificateEnds: moment.Add(12*24*time.Hour + time.Hour)},
		{Number: 5, Name: "Blog", Host: "blog.example.org", WarnsOfCertificate: false, CertificateEnds: moment.Add(time.Hour)},
	}
	fixture.world.failures = 1001
	fixture.world.backup = Backup{HasComplete: true, LastCompleteEnd: moment.Add(-30 * time.Hour)}
	fixture.world.since = moment.Add(-8*24*time.Hour - time.Hour)
	fixture.lookAt(moment)
	// Alerts that opened at the same look are listed the last opened first.
	fixture.only(
		"Security updates have waited for 8 days Open", "The last backup is 30 hours old Open",
		"More than 1000 failed sign-ins in an hour Open", "Mail queue above 500 Open",
		"The certificate of shop.example.org has 12 days left Open", "API answers is down Open",
		"/dev/sda reports bad sectors Open", "/var is full in 11 days Open", "Swap above 50% Open", "Load above 4 Open",
	)

	failed := newFixture(t)
	failed.world.backup = Backup{HasLastFailed: true, HasComplete: true, LastCompleteEnd: nine}
	failed.lookAt(nine)
	failed.only("Backup failed Open")
}

// Rule: the Certificate rule watches every certificate the server serves: one with less than 14
// days left, one that has run out and one whose renewal failed open alerts, one with 14 days does
// not, a read that fails changes nothing, and a renewal that works resolves its alert.
func TestTheCertificateRuleWatchesTheServedCertificates(t *testing.T) {
	fixture := newFixture(t)
	day := 24 * time.Hour
	fixture.world.served = []Certificate{
		{Name: "api.shop.example.org", Ends: nine.Add(13*day + time.Hour)},
		{Name: "old.example.org", Ends: nine.Add(-time.Hour)},
		{Name: "shop.example.org", Ends: nine.Add(30 * day), HasRenewalFailed: true},
		{Name: "example.com", Ends: nine.Add(14*day + time.Hour)},
	}
	fixture.lookAt(nine)
	fixture.only("Renewal failed for shop.example.org Open", "The certificate of old.example.org has run out Open",
		"The certificate of api.shop.example.org has 13 days left Open")

	fixture.world.served[2].HasRenewalFailed = false
	fixture.world.failing = true
	fixture.lookAt(nine.Add(time.Minute))
	fixture.only("Renewal failed for shop.example.org Open", "The certificate of old.example.org has run out Open",
		"The certificate of api.shop.example.org has 13 days left Open")

	fixture.world.failing = false
	fixture.lookAt(nine.Add(2 * time.Minute))
	fixture.only("The certificate of old.example.org has run out Open", "The certificate of api.shop.example.org has 13 days left Open",
		"Renewal failed for shop.example.org Resolved")
}

// Rule: a reminder goes out each time the rule's pace has passed since the last notification;
// acknowledging stops them, and muting stops them and the notification that it is over.
func TestRemindersAcknowledgeAndMute(t *testing.T) {
	fixture := newFixture(t)
	fixture.world.checks = []Check{{Number: 3, Name: "API", IsDown: true}, {Number: 4, Name: "Shop", IsDown: true}}
	fixture.lookAt(nine)
	for _, minutes := range []int{59, 60, 119, 120} {
		fixture.lookAt(nine.Add(time.Duration(minutes) * time.Minute))
	}
	reminder := strconv.Itoa(int(notify.AlertReminder))
	wantList(t, "the notifications", fixture.queued(), []string{
		"1 Critical: API is down", "1 Critical: Shop is down",
		reminder + " Critical: API is down", reminder + " Critical: Shop is down",
		reminder + " Critical: API is down", reminder + " Critical: Shop is down",
	})

	fixture.world.queued = nil
	fixture.now = nine.Add(121 * time.Minute)
	if marked, err := fixture.service.Acknowledge(ctx, []int64{1, 1, 99}, "boss"); err != nil || marked != 1 {
		t.Fatalf("acknowledge: %d, %v", marked, err)
	}
	shop, err := fixture.service.AlertNumbered(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Mute(ctx, shop, "boss"); err != nil {
		t.Fatal(err)
	}
	fixture.lookAt(nine.Add(180 * time.Minute))
	fixture.world.checks = nil
	fixture.lookAt(nine.Add(181 * time.Minute))
	wantList(t, "the notifications after acknowledging and muting", fixture.queued(), []string{"3 Resolved: API is down"})
	fixture.only("Shop is down Resolved", "API is down Resolved")
	wantList(t, "the events of the muted one", fixture.events(2), []string{"The alert opened", "Muted for a day by boss", "The alert closed"})
}

// Rule: the reminders follow each pace the form offers, and "Never" sends none.
func TestRemindersAtEachPace(t *testing.T) {
	for _, seconds := range monitorrules.RemindSeconds {
		fixture := newFixture(t)
		rule := fixture.rule("site_check_fails")
		form := url.Values{FieldSeverity: {"critical"}, FieldRemind: {strconv.Itoa(seconds)}, FieldMail: {"on"}, FieldOn: {"on"}}
		if _, err := fixture.service.Save(ctx, rule, form); err != nil {
			t.Fatal(err)
		}
		fixture.world.checks = []Check{{Number: 3, Name: "API", IsDown: true}}
		fixture.lookAt(nine)
		pace := time.Duration(seconds) * time.Second
		if seconds == 0 {
			pace = 24 * time.Hour
		}
		fixture.lookAt(nine.Add(pace - time.Minute))
		fixture.lookAt(nine.Add(pace))
		want := 2
		if seconds == 0 {
			want = 1
		}
		if got := len(fixture.queued()); got != want {
			t.Errorf("every %d seconds: %d notifications, want %d", seconds, got, want)
		}
	}
}

// Rule: an alert keeps 200 events; after that only its closing is added.
func TestTheTwoHundredthEvent(t *testing.T) {
	fixture := newFixture(t)
	fixture.world.checks = []Check{{Number: 3, Name: "API", IsDown: true}}
	fixture.lookAt(nine)
	for range MaxEvents {
		fixture.service.noteOutcome(1, notify.AlertOutcome{Outcome: notify.WebhookNotReached, Admin: "boss"})
	}
	fixture.world.checks[0].IsDown = false
	fixture.lookAt(nine.Add(time.Minute))
	events := fixture.events(1)
	if len(events) != MaxEvents+1 || events[MaxEvents-1] != "Webhook of boss did not answer" || events[MaxEvents] != closingEvent {
		t.Errorf("%d events, the last %q", len(events), events[len(events)-1])
	}
}

// Rule: each outcome of a notification is a fixed phrase with the admin, the address or the status.
func TestTheOutcomesAreEvents(t *testing.T) {
	tests := []struct {
		outcome notify.AlertOutcome
		want    string
	}{
		{notify.AlertOutcome{Outcome: notify.MailTaken, Admin: "boss", Address: "chris@example.net"}, "Mail sent to chris@example.net"},
		{notify.AlertOutcome{Outcome: notify.MailRefusedForHour, Admin: "boss"}, "Mail to boss refused: the panel has sent its mails for this hour"},
		{notify.AlertOutcome{Outcome: notify.MailFailed, Admin: "boss"}, "Mail to boss was not taken"},
		{notify.AlertOutcome{Outcome: notify.WebhookAnswered, Admin: "boss", Status: 200}, "Webhook of boss called, answered 200"},
		{notify.AlertOutcome{Outcome: notify.WebhookNotReached, Admin: "boss"}, "Webhook of boss did not answer"},
		{notify.AlertOutcome{Outcome: notify.HeldBack, Admin: "boss", ByMail: true}, "Mail to boss held back: 20 notifications went out in the last hour"},
		{notify.AlertOutcome{Outcome: notify.HeldBack, Admin: "boss"}, "Webhook of boss held back: 20 notifications went out in the last hour"},
		{notify.AlertOutcome{Outcome: notify.Dropped}, "Not sent: 64 notifications were waiting"},
	}
	for _, test := range tests {
		if got := OutcomeText(test.outcome); got != test.want {
			t.Errorf("%+v: %q, want %q", test.outcome, got, test.want)
		}
	}
}

// Rule: without a hostname the notification names the server and no address.
func TestANotificationWithoutAHostname(t *testing.T) {
	fixture := newFixture(t)
	fixture.world.hostname = ""
	fixture.world.checks = []Check{{Number: 3, Name: "API", IsDown: true}}
	fixture.lookAt(nine)
	if sent := fixture.world.queued[0]; sent.Subject != "Critical: API is down" || sent.Line != "The server, since 14 December 2026 09:00" {
		t.Errorf("the notification is %+v", sent)
	}
}

// Rule: the form takes what monitorrules allows and refuses the rest field by field; a rule with a
// fixed sentence keeps its condition; a seeded rule is not deleted; there are at most 50 rules.
func TestTheFormOfARule(t *testing.T) {
	fixture := newFixture(t)
	valid := url.Values{
		FieldName: {"Busy"}, FieldWatch: {"processor"}, FieldComparison: {"above"}, FieldValue: {"80"},
		FieldMinutes: {"15"}, FieldSeverity: {"warning"}, FieldRemind: {"3600"},
	}
	tests := []struct {
		field, value string
	}{
		{FieldName, ""}, {FieldWatch, "disk_health"}, {FieldComparison, "not_running"}, {FieldValue, "101"},
		{FieldMinutes, "7"}, {FieldSeverity, "info"}, {FieldRemind, "60"},
	}
	for _, test := range tests {
		typed := url.Values{}
		for key, values := range valid {
			typed[key] = values
		}
		typed.Set(test.field, test.value)
		var refused *accounts.FieldError
		if _, err := fixture.service.Add(ctx, typed); !errors.As(err, &refused) || refused.Field != test.field {
			t.Errorf("%s = %q: %v, want a refusal of that field", test.field, test.value, err)
		}
	}

	certificate := fixture.rule("certificate")
	offered := url.Values{FieldSeverity: {"critical"}, FieldRemind: {"0"}, FieldWebhook: {"on"}}
	if _, err := fixture.service.Save(ctx, certificate, url.Values{
		FieldName: {"Other"}, FieldWatch: {"memory"}, FieldSeverity: {"critical"}, FieldRemind: {"0"}, FieldWebhook: {"on"},
	}); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a fixed rule's name and watch: %v, want a refusal", err)
	}
	if kept := fixture.rule("certificate"); kept != certificate {
		t.Errorf("the refused save stored %+v", kept)
	}
	saved, err := fixture.service.Save(ctx, certificate, offered)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Name != "Certificate" || saved.Watch != monitorrules.WatchCertificate || !saved.IsCritical() || saved.ByMail || !saved.ByWebhook || saved.IsOn {
		t.Errorf("the saved certificate rule is %+v", saved)
	}
	if err := fixture.service.Delete(ctx, certificate); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("deleting a seeded rule: %v", err)
	}

	for count := 13; count < monitorrules.MaxAlertRules; count++ {
		if _, err := fixture.service.Add(ctx, valid); err != nil {
			t.Fatal(err)
		}
	}
	var refused *accounts.FieldError
	if _, err := fixture.service.Add(ctx, valid); !errors.As(err, &refused) || refused.Message != ErrTooManyRules.Error() {
		t.Errorf("the 51st rule: %v", err)
	}
}

// Rule: acknowledging an alert that is resolved marks nothing and adds no event.
func TestAResolvedAlertIsNotAcknowledged(t *testing.T) {
	fixture := newFixture(t)
	fixture.world.checks = []Check{{Number: 3, Name: "API", IsDown: true}}
	fixture.lookAt(nine)
	fixture.world.checks[0].IsDown = false
	fixture.lookAt(nine.Add(time.Minute))
	fixture.only("API is down Resolved")

	if marked, err := fixture.service.Acknowledge(ctx, []int64{1}, "boss"); err != nil || marked != 0 {
		t.Errorf("acknowledging a resolved alert marked %d (%v), want none", marked, err)
	}
	wantList(t, "the events", fixture.events(1), []string{"The alert opened", closingEvent})
}

// Rule: the switch "on" belongs to the form of a rule with a fixed sentence; a rule of the other
// kind refuses it, on add and on save, and stores nothing.
func TestARuleWithoutAFixedSentenceRefusesTheSwitch(t *testing.T) {
	fixture := newFixture(t)
	typed := url.Values{
		FieldName: {"Busy"}, FieldWatch: {"processor"}, FieldComparison: {"above"}, FieldValue: {"80"},
		FieldMinutes: {"15"}, FieldSeverity: {"warning"}, FieldRemind: {"3600"}, FieldOn: {"on"},
	}
	if _, err := fixture.service.Add(ctx, typed); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("adding a rule with the switch: %v, want a refusal", err)
	}
	typed.Del(FieldOn)
	added, err := fixture.service.Add(ctx, typed)
	if err != nil {
		t.Fatal(err)
	}
	typed.Set(FieldOn, "on")
	if _, err := fixture.service.Save(ctx, added, typed); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("saving a rule with the switch: %v, want a refusal", err)
	}
}

// Rule: parallel adds at the cap store no more than 50 rules; the count and the insert are one
// statement.
func TestParallelAddsAtTheCapStoreOneRuleOnly(t *testing.T) {
	fixture := newFixture(t)
	valid := url.Values{
		FieldName: {"Busy"}, FieldWatch: {"processor"}, FieldComparison: {"above"}, FieldValue: {"80"},
		FieldMinutes: {"15"}, FieldSeverity: {"warning"}, FieldRemind: {"3600"},
	}
	const seeded = 13
	for count := seeded; count < monitorrules.MaxAlertRules-1; count++ {
		if _, err := fixture.service.Add(ctx, valid); err != nil {
			t.Fatal(err)
		}
	}
	const parallel = 30
	var added atomic.Int32
	var group sync.WaitGroup
	for range parallel {
		group.Add(1)
		go func() {
			defer group.Done()
			if _, err := fixture.service.Add(ctx, valid); err == nil {
				added.Add(1)
			}
		}()
	}
	group.Wait()
	var stored int
	if err := fixture.database.QueryRow("SELECT count(*) FROM alert_rules").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if added.Load() != 1 || stored != monitorrules.MaxAlertRules {
		t.Errorf("%d parallel adds passed the cap, %d rules are stored, want 1 and %d", added.Load(), stored, monitorrules.MaxAlertRules)
	}
}

// Rule: deleting a rule an admin added takes its alerts.
func TestDeletingARuleTakesItsAlerts(t *testing.T) {
	fixture := newFixture(t)
	added, err := fixture.service.Add(ctx, url.Values{
		FieldName: {"Low"}, FieldWatch: {"file_system"}, FieldComparison: {"above"}, FieldValue: {"10"},
		FieldMinutes: {"0"}, FieldSeverity: {"warning"}, FieldRemind: {"0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	fixture.world.systems = []FileSystem{{MountPoint: "/", UsedBytes: 20, AvailableBytes: 80}}
	fixture.lookAt(nine)
	fixture.only("/ is above 10% Open")
	if err := fixture.service.Delete(ctx, added); err != nil {
		t.Fatal(err)
	}
	fixture.only()
}

// Rule: the bell counts the open alerts, acknowledged ones included, and lists the five newest.
func TestTheBell(t *testing.T) {
	fixture := newFixture(t)
	for number := range 7 {
		fixture.world.checks = append(fixture.world.checks, Check{Number: int64(number), Name: "Check " + strconv.Itoa(number), IsDown: true})
		fixture.lookAt(nine.Add(time.Duration(number) * time.Minute))
	}
	if _, err := fixture.service.Acknowledge(ctx, []int64{7}, "boss"); err != nil {
		t.Fatal(err)
	}
	fixture.world.checks = fixture.world.checks[1:]
	fixture.lookAt(nine.Add(10 * time.Minute))
	bell, err := fixture.service.Bell(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if bell.OpenCount != 6 || len(bell.Newest) != BellShown || bell.Newest[0].Title != "Check 6 is down" {
		t.Errorf("the bell is %d open with %+v", bell.OpenCount, bell.Newest)
	}
}

// Rule: the count at 00:10 removes alerts resolved more than 400 days ago, with their events.
func TestOldAlertsAreRemoved(t *testing.T) {
	fixture := newFixture(t)
	fixture.world.checks = []Check{{Number: 3, Name: "API", IsDown: true}, {Number: 4, Name: "Shop", IsDown: true}}
	fixture.lookAt(nine)
	fixture.world.checks = fixture.world.checks[1:]
	fixture.lookAt(nine.Add(time.Minute))
	fixture.now = nine.AddDate(0, 0, monitorrules.DayRowsKeptDays).Add(2 * time.Minute)
	if err := fixture.service.RemoveOld(ctx); err != nil {
		t.Fatal(err)
	}
	fixture.only("Shop is down Open")
	var events int
	if err := fixture.database.QueryRow("SELECT count(*) FROM alert_events WHERE alert = 1").Scan(&events); err != nil || events != 0 {
		t.Errorf("the removed alert keeps %d events, %v", events, err)
	}
}
