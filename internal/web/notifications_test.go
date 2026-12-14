package web

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/notify"
	"serverpanel/internal/rootapi"
)

// received is one POST a webhook receiver got.
type received struct {
	address string
	title   string
	line    string
}

// webhookReceiver stands in for the services the webhooks go to: it keeps what it is sent and
// answers with its status, or not at all.
type webhookReceiver struct {
	lock   sync.Mutex
	got    []received
	status int
	// neverAnswers makes the receiver hold every request until the request gives up.
	neverAnswers bool
	arrived      chan struct{}
}

func newWebhookReceiver(status int) *webhookReceiver {
	return &webhookReceiver{status: status, arrived: make(chan struct{}, 64)}
}

func (receiver *webhookReceiver) RoundTrip(request *http.Request) (*http.Response, error) {
	line, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	receiver.lock.Lock()
	receiver.got = append(receiver.got, received{address: request.URL.String(), title: request.Header.Get("Title"), line: string(line)})
	status, neverAnswers := receiver.status, receiver.neverAnswers
	receiver.lock.Unlock()
	receiver.arrived <- struct{}{}
	if neverAnswers {
		<-request.Context().Done()
		return nil, request.Context().Err()
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Request: request}, nil
}

func (receiver *webhookReceiver) received() []received {
	receiver.lock.Lock()
	defer receiver.lock.Unlock()
	return append([]received(nil), receiver.got...)
}

// waitFor waits until the receiver got this many requests more.
func (receiver *webhookReceiver) waitFor(t *testing.T, count int) {
	t.Helper()
	for range count {
		select {
		case <-receiver.arrived:
		case <-time.After(10 * time.Second):
			t.Fatalf("the webhook receiver got %d requests, and the next did not come", len(receiver.received()))
		}
	}
}

func webhookFields(address string) url.Values {
	return url.Values{"webhook_on": {"on"}, "webhook_address": {address}, "new_device_sign_ins": {"on"}}
}

const (
	bossWebhook   = "https://ntfy.example.net/boss-topic"
	secondWebhook = "https://hooks.example.org:8443/second?key=abc"
)

func TestNotificationsPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss, second := panel.visitorAs("boss"), panel.visitorAs("second")

	// Before an admin saves: e-mail on, the three alert ticks and new devices on, no webhook.
	page := boss.get("/admin/notifications")
	wantStatus(t, page, http.StatusOK)
	wantInOrder(t, page.Body.String(), `id="page-title">Notifications</h1>`,
		`<form class="pf-v6-c-form" method="post" action="/admin/notifications">`,
		// The two cards beside each other from PatternFly's md width on, under each other below it.
		`<div class="pf-v6-l-grid pf-m-all-6-col-on-md pf-m-gutter">`,
		"Where to send them", `role="switch" id="field-email_on" name="email_on" checked`, "Email to boss@example.com",
		`role="switch" id="field-webhook_on" name="webhook_on">`, "Webhook",
		`name="webhook_address" value=""`, "An https address that takes a POST, such as a topic of ntfy.",
		"What to send",
		`name="critical_alerts" checked>`, "Critical alerts", `name="warning_alerts" checked>`, "Warning alerts",
		`name="alert_over" checked>`, "An alert is over", `name="security_updates">`, "Security updates are waiting",
		`name="new_device_sign_ins" checked>`, "Someone signs in from a new device",
		`<a href="/admin/monitoring/rules">Alert rules</a> decides what becomes an alert.`,
		"Save</span>", `formaction="/admin/notifications/test"`, "Send a test</span>")

	typed := url.Values{"webhook_on": {"on"}, "webhook_address": {bossWebhook}, "security_updates": {"on"}, "alert_over": {"on"}}
	wantRedirect(t, boss.post("/admin/notifications", typed), "/admin/notifications?notice=notifications-saved")
	saved := boss.get("/admin/notifications?notice=notifications-saved").Body.String()
	wantAll(t, saved, "Notification settings saved", `name="email_on">`, `name="webhook_on" checked`, `name="webhook_address" value="`+bossWebhook+`"`,
		`name="critical_alerts">`, `name="warning_alerts">`, `name="alert_over" checked>`, `name="security_updates" checked>`, `name="new_device_sign_ins">`)

	// Rule: each admin has its own settings.
	theirs := second.get("/admin/notifications").Body.String()
	wantAll(t, theirs, "Email to second@example.com", `name="webhook_on">`, `name="webhook_address" value=""`, `name="critical_alerts" checked>`)
	wantNone(t, theirs, bossWebhook)
	got, err := panel.notifications.Settings(context.Background(), panel.account("boss"))
	want := notify.Settings{WebhookOn: true, WebhookAddress: bossWebhook, AlertOver: true, SecurityUpdates: true}
	if err != nil || got != want {
		t.Errorf("boss has stored %+v, %v; want %+v", got, err, want)
	}
}

// Rule: an address the webhook may not send to is refused under its field and nothing is stored.
func TestNotificationsRefuseAWebhookAddress(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/notifications", webhookFields(bossWebhook)), "/admin/notifications?notice=notifications-saved")
	before := panel.state()
	for _, address := range []string{
		"", "http://ntfy.example.net/topic", "https://203.0.113.9/topic", "https://[2001:db8::1]/topic", "https://user:secret@ntfy.example.net/topic",
		"https://ntfy.example.net/topic#part", "https://ntfy.example.net/a topic", "https://localhost/topic", "https://" + panelHostname + "/topic",
		"https://" + panelHostname + ":2222/api/v1/accounts", "https://ntfy.example.net:0/topic", "https://ntfy.example.net:65536/topic",
		"https://ntfy.example.net/" + strings.Repeat("a", 2048), markup,
	} {
		answer := boss.post("/admin/notifications", webhookFields(address))
		html := answer.Body.String()
		if answer.Code != statusRefusedForm || !strings.Contains(html, fieldErrorMark("webhook_address")) {
			t.Errorf("the address %q: status %d, want 422 with the error under the address", address, answer.Code)
		}
		if panel.state() != before {
			t.Fatalf("the refused address %q changed what is stored", address)
		}
	}
	refused := boss.post("/admin/notifications", with(webhookFields(markup), "security_updates", "on")).Body.String()
	wantAll(t, refused, markupEscaped, `name="webhook_on" checked`, `name="security_updates" checked>`, `name="critical_alerts">`)
	wantNone(t, refused, markup)
	wantAll(t, boss.post("/admin/notifications", webhookFields("https://"+panelHostname+"/topic")).Body.String(), "This is the panel&#39;s own name.")

	// While the webhook is off its address may be left out, and one that is given is checked.
	wantRedirect(t, boss.post("/admin/notifications", url.Values{"critical_alerts": {"on"}}), "/admin/notifications?notice=notifications-saved")
	wantStatus(t, boss.post("/admin/notifications", url.Values{"webhook_address": {"http://ntfy.example.net/topic"}}), statusRefusedForm)
}

// Rule: the test is sent inside its own request and the answer says whether it was delivered,
// with the status the receiver gave.
func TestSendATestNotification(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	receiver := newWebhookReceiver(http.StatusOK)
	panel.webhooks.goTo(receiver)

	// The boss's own sign-in came from a new device. An admin who never saved the page gets the
	// new-device mails under the drawn defaults, and the queue sends it whenever it gets to it,
	// so the test waits for that mail before it saves anything and checks only what comes after.
	panel.waitForMailTo("boss@example.com")
	mailedBeforeSaving := len(panel.rootService.mailSent())

	// With neither the e-mail nor the webhook saved on there is nothing to test, whatever the
	// form holds.
	wantRedirect(t, boss.post("/admin/notifications", url.Values{}), "/admin/notifications?notice=notifications-saved")
	notSaved := boss.post("/admin/notifications/test", webhookFields(bossWebhook))
	wantStatus(t, notSaved, statusRefusedForm)
	wantAll(t, notSaved.Body.String(), formErrorMark, "Turn the e-mail or the webhook on and save first: a test goes to the saved settings.", `name="webhook_address" value=""`)
	if len(receiver.received()) != 0 {
		t.Fatal("a test was sent to an address that was not saved")
	}

	// Saved without the tick for new devices, the receiver gets the test alone.
	saved := webhookFields(bossWebhook)
	saved.Del("new_device_sign_ins")
	wantRedirect(t, boss.post("/admin/notifications", saved), "/admin/notifications?notice=notifications-saved")
	before := panel.state()
	delivered := boss.post("/admin/notifications/test", webhookFields("https://other.example.net/not-saved"))
	wantStatus(t, delivered, http.StatusOK)
	wantAll(t, delivered.Body.String(), "Test delivered", "The receiver answered 200.", `name="webhook_address" value="`+bossWebhook+`"`)
	want := []received{{address: bossWebhook, title: "Test from the panel", line: "This is a test of the notifications of boss."}}
	if got := receiver.received(); len(got) != 1 || got[0] != want[0] {
		t.Errorf("the receiver got %+v, want %+v", got, want)
	}

	receiver.status = http.StatusForbidden
	refused := boss.post("/admin/notifications/test", nil)
	wantStatus(t, refused, http.StatusOK)
	wantAll(t, refused.Body.String(), "Test not delivered", "The receiver answered 403.")
	wantNone(t, refused.Body.String(), "Test delivered")

	panel.webhooks.goTo(nil)
	notReached := boss.post("/admin/notifications/test", nil)
	wantStatus(t, notReached, http.StatusOK)
	wantAll(t, notReached.Body.String(), "Test not delivered", "The receiver gave no answer. The log on the server says why.")
	wantNone(t, notReached.Body.String(), "this test has no receiver")
	if panel.state() != before {
		t.Error("sending a test changed what is stored")
	}
	for _, mailed := range panel.rootService.mailSent()[mailedBeforeSaving:] {
		if strings.HasPrefix(mailed, "boss@") {
			t.Errorf("mailed %q to boss with the e-mail off", mailed)
		}
	}
}

// Rule: with the e-mail on, the test also goes to the admin's own address, and the answer says
// whether the mail server took it.
func TestSendATestNotificationByEmail(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/notifications", url.Values{"email_on": {"on"}}), "/admin/notifications?notice=notifications-saved")

	mailed := boss.post("/admin/notifications/test", nil)
	wantStatus(t, mailed, http.StatusOK)
	wantAll(t, mailed.Body.String(), "Test delivered", "E-mail handed to the mail server.")
	wantNone(t, mailed.Body.String(), "The receiver")
	// The other admins may also have been mailed of boss's sign-in from a new device.
	want := "boss@example.com|Test from the panel|This is a test of the notifications of boss.\n"
	if got := panel.rootService.mailSent(); !slices.Contains(got, want) {
		t.Errorf("mailed %q, want %q among it", got, want)
	}

	panel.rootService.lock.Lock()
	panel.rootService.failSendMail = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	panel.rootService.lock.Unlock()
	notTaken := boss.post("/admin/notifications/test", nil)
	wantStatus(t, notTaken, http.StatusOK)
	wantAll(t, notTaken.Body.String(), "Test not delivered", "The mail server did not take the e-mail.")
}

// Rule: a sign-in of an admin from a new device goes to every admin with that tick and the
// webhook on; the sign-in of anybody else and one from a known device go to nobody.
func TestNewDeviceSignInOfAnAdminIsSentToTheAdminsWhoAskedForIt(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	receiver := newWebhookReceiver(http.StatusOK)
	panel.webhooks.goTo(receiver)
	ctx := context.Background()
	save := func(username string, settings notify.Settings) {
		t.Helper()
		if err := panel.notifications.Save(ctx, panel.account(username), settings); err != nil {
			t.Fatal(err)
		}
	}
	save("boss", notify.Settings{WebhookOn: true, WebhookAddress: bossWebhook, NewDeviceSignIns: true})
	save("second", notify.Settings{WebhookOn: true, WebhookAddress: secondWebhook, NewDeviceSignIns: true})

	laptop := panel.newVisitor()
	laptop.signIn("boss")
	receiver.waitFor(t, 2)
	const line = "The admin boss signed in to the panel from a new device, from 192.0.2.1."
	want := []received{
		{address: bossWebhook, title: "Sign-in from a new device", line: line},
		{address: secondWebhook, title: "Sign-in from a new device", line: line},
	}
	if got := receiver.received(); len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("the receiver got %+v, want %+v", got, want)
	}

	// The same browser again, a reseller, and a user: nobody is told.
	wantRedirect(t, laptop.post("/sign-out", nil), "/signed-out")
	laptop.signIn("boss")
	panel.newVisitor().signIn("hostco")
	panel.newVisitor().signIn("alice")
	// An admin with the webhook off is not told of the next one, and neither is one without
	// the tick. Each sign-in is waited for, so that it is sent by the settings of its time.
	save("second", notify.Settings{WebhookAddress: secondWebhook, NewDeviceSignIns: true})
	panel.newVisitor().signIn("second")
	receiver.waitFor(t, 1)
	save("boss", notify.Settings{WebhookOn: true, WebhookAddress: bossWebhook})
	save("second", notify.Settings{WebhookOn: true, WebhookAddress: secondWebhook, NewDeviceSignIns: true})
	panel.newVisitor().signIn("second")
	receiver.waitFor(t, 1)
	const secondLine = "The admin second signed in to the panel from a new device, from 192.0.2.1."
	want = append(want,
		received{address: bossWebhook, title: "Sign-in from a new device", line: secondLine},
		received{address: secondWebhook, title: "Sign-in from a new device", line: secondLine})
	if got := receiver.received(); !slices.Equal(got, want) {
		t.Errorf("after the other sign-ins the receiver has\n%+v, want\n%+v", got, want)
	}
}

// Rule: no sign-in waits for a webhook. The receiver here never answers, and the sign-ins go
// through while their notifications wait in the queue or are dropped from it.
func TestASignInDoesNotWaitForTheWebhook(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	receiver := newWebhookReceiver(http.StatusOK)
	receiver.neverAnswers = true
	panel.webhooks.goTo(receiver)
	if err := panel.notifications.Save(context.Background(), panel.account("boss"), notify.Settings{WebhookOn: true, WebhookAddress: bossWebhook, NewDeviceSignIns: true}); err != nil {
		t.Fatal(err)
	}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		// More new devices than the queue holds.
		for range 40 {
			panel.newVisitor().signIn("second")
		}
	}()
	select {
	case <-finished:
	case <-time.After(8 * time.Second):
		t.Fatal("sign-ins waited for a webhook receiver that does not answer")
	}
	receiver.waitFor(t, 1)
}
