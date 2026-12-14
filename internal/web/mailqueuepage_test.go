package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

// fakeMailQueueRoot answers the queue as the root service would and records the two actions.
type fakeMailQueueRoot struct {
	lock      sync.Mutex
	queue     rootapi.MailQueue
	queueErr  error
	changeErr error
	sentOn    [][]string
	removed   [][]string
}

func (fake *fakeMailQueueRoot) ReadMailQueue(context.Context) (rootapi.MailQueue, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.queue, fake.queueErr
}

func (fake *fakeMailQueueRoot) SendQueuedMail(_ context.Context, fields rootapi.QueuedMailFields) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.sentOn = append(fake.sentOn, fields.IDs)
	return nil, fake.changeErr
}

func (fake *fakeMailQueueRoot) RemoveQueuedMail(_ context.Context, fields rootapi.QueuedMailFields) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.removed = append(fake.removed, fields.IDs)
	return nil, fake.changeErr
}

func (fake *fakeMailQueueRoot) WriteMailHolds(context.Context, rootapi.MailHoldsFields) ([]string, error) {
	return nil, nil
}

func (fake *fakeMailQueueRoot) ReadMailLog(context.Context, rootapi.MailLogFields) (rootapi.MailLog, error) {
	return rootapi.MailLog{}, nil
}

func (fake *fakeMailQueueRoot) asked() (sentOn, removed [][]string) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.sentOn, fake.removed
}

// putMailDay stores an account's mail of a day as the look writes it.
func (panel *testPanel) putMailDay(username string, day time.Time, sent, bounced int64) {
	panel.t.Helper()
	const statement = "INSERT INTO account_days (username, day, mail_sent, mail_bounced) VALUES (?, ?, ?, ?)"
	if _, err := panel.database.Exec(statement, username, day.Format(time.DateOnly), sent, bounced); err != nil {
		panel.t.Fatal(err)
	}
}

const (
	queuedShop   = "1xbrX5-0000000010w-0Xh5"
	queuedInfo   = "1xbrX5-0000000011L-0lHE"
	queuedBounce = "1xbrX5-00000000118-0eD0"
)

var drawnQueue = rootapi.MailQueue{
	Messages: []rootapi.QueuedMessage{
		{ID: queuedShop, AgeMinutes: 42, SizeBytes: 12 * 1024, Sender: "shop@shop.example.org", Recipients: []string{"anna@example.org", "ben@example.org", "cleo@example.org"}, RecipientCount: 3, Why: rootapi.WhyTryLater},
		{ID: queuedInfo, AgeMinutes: 18, SizeBytes: 3 * 1024, Sender: "<b>info@example.com", Recipients: []string{"bob@example.net"}, RecipientCount: 1, Why: rootapi.WhyNoAnswer},
		{ID: queuedBounce, AgeMinutes: 3 * 24 * 60, SizeBytes: 2048, IsFrozen: true, Recipients: []string{"news@shop.example.org"}, RecipientCount: 1, Why: rootapi.WhyFrozenBounce},
	},
	MailQueueCount: rootapi.MailQueueCount{Waiting: 38},
}

// figureCardOf is a card of 055 with its figure and its line.
func figureCardOf(title, figure, line string) string {
	return `<h2 class="pf-v6-c-card__title-text">` + title + `</h2></div>
          <div class="pf-v6-c-card__body">
            <p class="panel-chart-figure">` + figure + `</p>
            <p class="panel-chart-peak">` + line + `</p>`
}

// Rule: 055 as drawn, with the plan's differences: Waiting is Exim's count with the oldest
// listed, Frozen the listed frozen ones, Sent and Bounced today the accounts' mail with the
// busiest hour and the share bounced; the list with "Mail system" for the empty sender, the first
// recipient "and N more", the size, the wait and one of the fixed phrases of Why, the sender shown
// as text; the 20 accounts that sent the most today with "Of its daily limit", yellow from 750 and
// red "held until midnight" from 1000.
func TestTheMailQueuePage(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	panel.mailQueueRoot.queue = drawnQueue
	now := clock.Now().In(time.Local)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	panel.putServerMinute(today.Add(10*time.Hour), map[string]int64{"mail_sent": 200})
	panel.putServerMinute(today.Add(10*time.Hour+time.Minute), map[string]int64{"mail_sent": 12})
	panel.putServerMinute(today.Add(11*time.Hour), map[string]int64{"mail_sent": 150})
	panel.putMailDay("hostco", today, 912, 14)
	panel.putMailDay("alice", today, 1000, 3)
	panel.putMailDay("boss", today, 41, 0)
	panel.putMailDay("boss", today.AddDate(0, 0, -1), 500, 0)
	page := panel.visitorAs("boss").get("/admin/monitoring/mail-queue")
	wantStatus(t, page, http.StatusOK)
	html := page.Body.String()
	wantInOrder(t, html,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Mail queue</h1>`,
		"Mail the server still has to deliver. A queue that grows fast usually means a hacked site or mailbox is sending spam.",
		figureCardOf("Waiting", "38", "The oldest for 3 days"),
		figureCardOf("Frozen", "1", "Given up on, kept for 7 days"),
		figureCardOf("Sent today", "1953", "Peak 212 an hour at 10:00"),
		figureCardOf("Bounced today", "17", "0.9% of what was sent"),
		`placeholder="Find by sender or recipient"`, "Send now", "Delete selected", "1 - 3 of 3",
		"Message", "From", "To", "Size", "Waiting", "Why",
		`value="`+queuedShop+`"`, codeCellOf("Message", queuedShop), "shop@shop.example.org", "anna@example.org and 2 more", "12 KB", "42 minutes", "Their server asks to try later",
		"&lt;b&gt;info@example.com", "bob@example.net", "3 KB", "18 minutes", "Their server does not answer",
		"Mail system", "news@shop.example.org", "2 KB", "3 days", "Frozen: the bounce has nowhere to go",
		"Most mail sent today", "Account", "Sent today", "Bounced", "Of its daily limit",
		`<a href="/admin/users?q=alice">alice</a>`, "1000", redLabel("1000 of 1000, held until midnight"),
		`<a href="/admin/resellers/hostco">hostco</a>`, "912", "14", yellowLabel("912 of 1000"),
		`<a href="/admin/admins?q=boss">boss</a>`, "41", "41 of 1000",
		"Delete the ticked messages?", `action="/admin/monitoring/mail-queue/delete"`,
	)
	wantNone(t, html, "<b>info", "500 of 1000")

	found := panel.visitorAs("boss").get("/admin/monitoring/mail-queue?q=BOB%40example").Body.String()
	wantAll(t, found, "bob@example.net", "1 - 1 of 1")
	wantNone(t, found, "anna@example.org", "news@shop.example.org")
}

// Rule: without the mail server the page says so and has no list to tick; with nothing sent
// today the cards and the senders' list say so.
func TestTheMailQueuePageWithoutTheMailServer(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.mailQueueRoot.queueErr = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	page := panel.visitorAs("boss").get("/admin/monitoring/mail-queue")
	wantStatus(t, page, http.StatusOK)
	wantAll(t, page.Body.String(), "The mail server is not installed.", figureCardOf("Waiting", "0", "Nothing waits"),
		figureCardOf("Sent today", "0", "Nothing sent yet today"), "No account sent mail today.")
	wantNone(t, page.Body.String(), "Send now", "Delete the ticked messages?")
}

// Rule: Send now and Delete selected hand the ticked messages to the root service as one Activity
// entry about the server ("Send on 2 queued messages", "Delete 1 queued message") and come back
// with the notice.
func TestSendingOnAndDeletingQueuedMail(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.mailQueueRoot.queue = drawnQueue
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/monitoring/mail-queue/send", url.Values{TickedField: {queuedShop, queuedInfo}}),
		"/admin/monitoring/mail-queue?notice=mail-sent-on")
	wantRedirect(t, boss.post("/admin/monitoring/mail-queue/delete", url.Values{TickedField: {queuedBounce}}),
		"/admin/monitoring/mail-queue?notice=mail-deleted")
	sentOn, removed := panel.mailQueueRoot.asked()
	if len(sentOn) != 1 || len(sentOn[0]) != 2 || len(removed) != 1 || removed[0][0] != queuedBounce {
		t.Errorf("the root service was asked to send on %v and remove %v", sentOn, removed)
	}
	wantLogged(t, panel, "the two actions", did("Send on 2 queued messages", "Server", "boss"), did("Delete 1 queued message", "Server", "boss"))
	wantAll(t, boss.get("/admin/monitoring/mail-queue?notice=mail-deleted").Body.String(), "Messages deleted")
}

// Rule: ticked rows that are no numbers of Exim's form, none, more than 20 or one twice are
// refused before the root service is asked; a message that left the queue leaves every ticked one
// untouched and says so; only an admin may do any of it.
func TestQueuedMailThatMayNotBeChangedIsRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.mailQueueRoot.queue = drawnQueue
	boss := panel.visitorAs("boss")
	var twentyOne []string
	for position := range 21 {
		twentyOne = append(twentyOne, "1xbrX5-00000000"+strconv.Itoa(100+position)+"-0Xh5")
	}
	for _, form := range []url.Values{
		{TickedField: {"1tKx3f-0003Ab-2Q"}}, {TickedField: {"-Mrm"}}, {TickedField: {queuedShop, queuedShop}}, {TickedField: twentyOne},
		{}, {TickedField + "[]": {queuedShop}},
	} {
		wantStatus(t, boss.post("/admin/monitoring/mail-queue/send", form), http.StatusForbidden)
		wantStatus(t, boss.post("/admin/monitoring/mail-queue/delete", form), http.StatusForbidden)
	}
	if sentOn, removed := panel.mailQueueRoot.asked(); sentOn != nil || removed != nil {
		t.Errorf("refused ticks reached the root service: %v %v", sentOn, removed)
	}

	panel.mailQueueRoot.changeErr = &rootapi.RefusedError{Reason: rootapi.CodeMissing}
	answer := boss.post("/admin/monitoring/mail-queue/delete", url.Values{TickedField: {queuedShop}})
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), "A ticked message is no longer in the queue.", `value="`+queuedShop+`" aria-label="Select `+queuedShop+`" checked`)

	for _, session := range []string{"hostco", "alice"} {
		visitor := panel.visitorAs(session)
		wantStatus(t, visitor.get("/admin/monitoring/mail-queue"), http.StatusForbidden)
		wantStatus(t, visitor.post("/admin/monitoring/mail-queue/send", url.Values{TickedField: {queuedShop}}), http.StatusForbidden)
		wantStatus(t, visitor.post("/admin/monitoring/mail-queue/delete", url.Values{TickedField: {queuedShop}}), http.StatusForbidden)
	}
}
