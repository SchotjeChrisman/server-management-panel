package notify

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/monitorrules"
)

// outcomes collects what the notifications of alerts hand back.
type outcomes struct {
	mutex sync.Mutex
	got   []AlertOutcome
}

func (collected *outcomes) report(outcome AlertOutcome) {
	collected.mutex.Lock()
	defer collected.mutex.Unlock()
	collected.got = append(collected.got, outcome)
}

func (collected *outcomes) all() []AlertOutcome {
	collected.mutex.Lock()
	defer collected.mutex.Unlock()
	return append([]AlertOutcome(nil), collected.got...)
}

func alertOf(number int64, kind AlertKind, isCritical, byMail, byWebhook bool, collected *outcomes) AlertNotification {
	return AlertNotification{
		Alert: number, Kind: kind, IsCritical: isCritical, ByMail: byMail, ByWebhook: byWebhook,
		Title: "Critical: proftpd is not running", Line: "panel.example.com, since 14 December 2026 09:12",
		Subject: "[panel.example.com] Critical: proftpd is not running", Report: collected.report,
	}
}

// sendAll sends every notification that waits, in the test's own goroutine.
func (fixture *fixture) sendAll() {
	for fixture.service.sendNextAlert(context.Background()) {
	}
}

// Rule: an admin hears of an alert through a channel only when the rule names the channel, the
// admin switched it on and ticked the alert's severity, or "An alert is over" for an alert that
// is over.
func TestWhoHearsOfAnAlert(t *testing.T) {
	tests := []struct {
		why                     string
		ruleMail, ruleWebhook   bool
		adminMail, adminWebhook bool
		critical, warning, over bool
		kind                    AlertKind
		isCritical              bool
		wantMail, wantWebhook   bool
	}{
		{"everything on, a critical opening", true, true, true, true, true, true, true, AlertOpened, true, true, true},
		{"the rule names mail alone", true, false, true, true, true, true, true, AlertOpened, true, true, false},
		{"the rule names the webhook alone", false, true, true, true, true, true, true, AlertOpened, true, false, true},
		{"the admin switched mail off", true, true, false, true, true, true, true, AlertOpened, true, false, true},
		{"no critical tick, a critical opening", true, true, true, true, false, true, true, AlertOpened, true, false, false},
		{"no critical tick, a warning", true, true, true, true, false, true, true, AlertOpened, false, true, true},
		{"no warning tick, a warning reminder", true, true, true, true, true, false, true, AlertReminder, false, false, false},
		{"no over tick, over", true, true, true, true, true, true, false, AlertOver, true, false, false},
		{"only the over tick, over", true, true, true, true, false, false, true, AlertOver, false, true, true},
	}
	for _, test := range tests {
		receiver := newTestReceiver(t)
		fixture := newFixture(t, receiver.transport())
		mailbox := fixture.mailTo()
		fixture.save("boss", Settings{
			EmailOn: test.adminMail, WebhookOn: test.adminWebhook, WebhookAddress: "https://hooks.example.net/boss",
			CriticalAlerts: test.critical, WarningAlerts: test.warning, AlertOver: test.over,
		})
		for _, other := range []string{"second", "third"} {
			fixture.save(other, Settings{})
		}
		collected := &outcomes{}
		fixture.service.QueueAlert(alertOf(1, test.kind, test.isCritical, test.ruleMail, test.ruleWebhook, collected))
		fixture.sendAll()

		if gotMail := len(mailbox.received()) == 1; gotMail != test.wantMail {
			t.Errorf("%s: mail %v, want %v", test.why, gotMail, test.wantMail)
		}
		if gotWebhook := len(receiver.received()) == 1; gotWebhook != test.wantWebhook {
			t.Errorf("%s: webhook %v, want %v", test.why, gotWebhook, test.wantWebhook)
		}
	}
}

// Rule: a suspended admin hears of no alert, and an admin who never saved Notifications hears by
// mail with the drawn ticks.
func TestAKeptOutAdminHearsNothing(t *testing.T) {
	fixture := newFixture(t, http.DefaultTransport)
	mailbox := fixture.mailTo()
	if _, err := fixture.database.Exec("UPDATE accounts SET suspended = 1 WHERE username = 'second'"); err != nil {
		t.Fatal(err)
	}
	fixture.service.QueueAlert(alertOf(1, AlertOpened, true, true, false, &outcomes{}))
	fixture.sendAll()

	got := mailbox.received()
	want := []string{
		"boss@example.com: [panel.example.com] Critical: proftpd is not running: panel.example.com, since 14 December 2026 09:12\n",
		"third@example.com: [panel.example.com] Critical: proftpd is not running: panel.example.com, since 14 December 2026 09:12\n",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("the mails went %q, want %q", got, want)
	}
}

// Rule: every outcome goes back: the mail taken or refused for the hour, the webhook's status,
// and a webhook that did not answer.
func TestTheOutcomesOfAnAlertGoBack(t *testing.T) {
	receiver := newTestReceiver(t)
	receiver.status = http.StatusAccepted
	fixture := newFixture(t, receiver.transport())
	mailbox := fixture.mailTo()
	fixture.save("boss", Settings{EmailOn: true, WebhookOn: true, WebhookAddress: "https://hooks.example.net/boss", CriticalAlerts: true})
	fixture.save("second", Settings{EmailOn: true, CriticalAlerts: true})
	fixture.save("third", Settings{})
	collected := &outcomes{}
	fixture.service.QueueAlert(alertOf(7, AlertOpened, true, true, true, collected))
	fixture.sendAll()
	mailbox.refusal = ErrMailsOfHourSent
	fixture.service.QueueAlert(alertOf(7, AlertReminder, true, true, false, collected))
	fixture.sendAll()

	want := []AlertOutcome{
		{Outcome: MailTaken, Admin: "boss", Address: "boss@example.com"},
		{Outcome: WebhookAnswered, Admin: "boss", Status: http.StatusAccepted},
		{Outcome: MailTaken, Admin: "second", Address: "second@example.com"},
		{Outcome: MailRefusedForHour, Admin: "boss"},
		{Outcome: MailRefusedForHour, Admin: "second"},
	}
	if got := collected.all(); !equalOutcomes(got, want) {
		t.Errorf("the outcomes are %+v, want %+v", got, want)
	}

	silent := newFixture(t, neverAnswers{})
	silent.save("boss", Settings{WebhookOn: true, WebhookAddress: "https://hooks.example.net/boss", CriticalAlerts: true})
	collected = &outcomes{}
	silent.service.QueueAlert(alertOf(8, AlertOpened, true, false, true, collected))
	silent.sendAll()
	if got := collected.all(); !equalOutcomes(got, []AlertOutcome{{Outcome: WebhookNotReached, Admin: "boss"}}) {
		t.Errorf("a webhook that does not answer gave %+v", got)
	}
}

// neverAnswers is a transport whose requests fail at once, as an unreachable receiver's do.
type neverAnswers struct{}

func (neverAnswers) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, context.DeadlineExceeded
}

func equalOutcomes(got, want []AlertOutcome) bool {
	if len(got) != len(want) {
		return false
	}
	for position := range got {
		if got[position] != want[position] {
			return false
		}
	}
	return true
}

// Rule: the brake lets 20 notifications an hour through to an admin's channel and holds back the
// 21st; the openings of critical alerts have a count of their own, so 20 reminders do not hold back
// a critical opening, and the 21st critical opening is held back. An hour later there is room again.
func TestTheBrakeHoldsBackThe21stInAnHour(t *testing.T) {
	fixture := newFixture(t, http.DefaultTransport)
	mailbox := fixture.mailTo()
	fixture.save("boss", Settings{EmailOn: true, CriticalAlerts: true, WarningAlerts: true})
	fixture.save("second", Settings{})
	fixture.save("third", Settings{})
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	fixture.service.now = func() time.Time { return now }
	collected := &outcomes{}
	for range monitorrules.MaxNotificationsPerHour {
		fixture.service.QueueAlert(alertOf(1, AlertReminder, true, true, false, collected))
	}
	fixture.sendAll()
	fixture.service.QueueAlert(alertOf(2, AlertOpened, true, true, false, collected))
	fixture.service.QueueAlert(alertOf(3, AlertOpened, false, true, false, collected))
	fixture.sendAll()

	if sent := len(mailbox.received()); sent != monitorrules.MaxNotificationsPerHour+1 {
		t.Errorf("%d mails went out, want the 20 reminders and the critical opening", sent)
	}
	last := collected.all()[len(collected.all())-1]
	if last != (AlertOutcome{Outcome: HeldBack, Admin: "boss", ByMail: true}) {
		t.Errorf("the opening of the warning gave %+v, want held back", last)
	}

	for alert := range monitorrules.MaxCriticalOpeningsPerHour {
		fixture.service.QueueAlert(alertOf(int64(10+alert), AlertOpened, true, true, false, collected))
	}
	fixture.sendAll()
	if sent := len(mailbox.received()); sent != 2*monitorrules.MaxNotificationsPerHour {
		t.Errorf("%d mails went out, want 19 more critical openings and the 21st held back", sent)
	}

	now = now.Add(time.Hour)
	fixture.service.QueueAlert(alertOf(3, AlertReminder, false, true, false, collected))
	fixture.sendAll()
	if sent := len(mailbox.received()); sent != 2*monitorrules.MaxNotificationsPerHour+1 {
		t.Errorf("an hour later the reminder was not sent: %d mails", sent)
	}
}

// Rule: 64 notifications that are not the opening of a critical alert may wait; a 65th drops the
// oldest, which says so through its outcome and the server's log. The opening of a critical
// alert drops nothing, is sent first, and the sign-ins' queue is not touched.
func TestTheQueueOfAlertsHolds64AndDropsTheOldest(t *testing.T) {
	fixture := newFixture(t, http.DefaultTransport)
	mailbox := fixture.mailTo()
	fixture.save("boss", Settings{EmailOn: true, CriticalAlerts: true, WarningAlerts: true})
	fixture.save("second", Settings{})
	fixture.save("third", Settings{})
	var logged bytes.Buffer
	writerOfTheLog := log.Writer()
	log.SetOutput(&logged)
	defer log.SetOutput(writerOfTheLog)

	dropped := &outcomes{}
	kept := &outcomes{}
	fixture.service.QueueAlert(alertOf(1, AlertOpened, false, true, false, dropped))
	for alert := 2; alert <= monitorrules.MaxWaitingAlertNotifications; alert++ {
		fixture.service.QueueAlert(alertOf(int64(alert), AlertOpened, false, true, false, kept))
	}
	critical := alertOf(100, AlertOpened, true, true, false, kept)
	critical.Subject = "the critical one"
	fixture.service.QueueAlert(critical)
	if got := dropped.all(); len(got) != 0 {
		t.Fatalf("the opening of a critical alert dropped %+v", got)
	}
	fixture.service.QueueAlert(alertOf(65, AlertOpened, false, true, false, kept))

	if got := dropped.all(); !equalOutcomes(got, []AlertOutcome{{Outcome: Dropped}}) {
		t.Errorf("the oldest gave %+v, want dropped", got)
	}
	if want := "a notification of alert 1 was not sent: 64 notifications were waiting"; !strings.Contains(logged.String(), want) {
		t.Errorf("the log got %q, want a line with %q", logged.String(), want)
	}
	if len(fixture.service.queue) != 0 {
		t.Errorf("the sign-ins' queue holds %d", len(fixture.service.queue))
	}
	fixture.sendAll()
	if sent := len(kept.all()); sent != monitorrules.MaxWaitingAlertNotifications+1 {
		t.Errorf("%d notifications were sent or held back, want the 63 kept, the critical opening and the 65th", sent)
	}
	if got := mailbox.received(); !strings.Contains(got[0], "the critical one") {
		t.Errorf("the first mail was %q, want the critical opening", got[0])
	}
}

// Rule: RunAlerts sends what is queued without being asked again.
func TestRunAlertsSendsWhatWaits(t *testing.T) {
	receiver := newTestReceiver(t)
	fixture := newFixture(t, receiver.transport())
	fixture.save("boss", Settings{WebhookOn: true, WebhookAddress: "https://hooks.example.net/boss", CriticalAlerts: true})
	ctx, stop := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		fixture.service.RunAlerts(ctx)
	}()
	defer func() {
		stop()
		<-finished
	}()
	fixture.service.QueueAlert(alertOf(1, AlertOpened, true, false, true, &outcomes{}))
	got := receiver.waitFor(t, 1)
	if got[0].title != "Critical: proftpd is not running" || got[0].line != "panel.example.com, since 14 December 2026 09:12" {
		t.Errorf("the webhook got %+v", got[0])
	}
}
