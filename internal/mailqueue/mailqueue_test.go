package mailqueue

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

var ctx = context.Background()

// fakeRoot answers as the root service would and records what was asked.
type fakeRoot struct {
	queue    rootapi.MailQueue
	queueErr error
	// logReads are the answers of read_mail_log in turn; logErr answers after them.
	logReads []rootapi.MailLog
	logErr   error
	asked    []rootapi.MailLogFields
	// changeErr answers send_queued_mail, remove_queued_mail and write_mail_holds.
	changeErr error
	sentOn    [][]string
	removed   [][]string
	holds     [][]string
}

func (root *fakeRoot) ReadMailQueue(context.Context) (rootapi.MailQueue, error) {
	return root.queue, root.queueErr
}

func (root *fakeRoot) ReadMailLog(_ context.Context, fields rootapi.MailLogFields) (rootapi.MailLog, error) {
	root.asked = append(root.asked, fields)
	if len(root.logReads) == 0 {
		return rootapi.MailLog{}, root.logErr
	}
	read := root.logReads[0]
	root.logReads = root.logReads[1:]
	return read, nil
}

func (root *fakeRoot) SendQueuedMail(_ context.Context, fields rootapi.QueuedMailFields) ([]string, error) {
	root.sentOn = append(root.sentOn, fields.IDs)
	return nil, root.changeErr
}

func (root *fakeRoot) RemoveQueuedMail(_ context.Context, fields rootapi.QueuedMailFields) ([]string, error) {
	root.removed = append(root.removed, fields.IDs)
	return nil, root.changeErr
}

func (root *fakeRoot) WriteMailHolds(_ context.Context, fields rootapi.MailHoldsFields) ([]string, error) {
	root.holds = append(root.holds, fields.Usernames)
	return nil, root.changeErr
}

// message is a message the fixture's accounts were told.
type message struct {
	receivers     []string
	subject, text string
}

type fixture struct {
	root       *fakeRoot
	sendersErr error
	messages   []message
	service    *Service
}

func newFixture() *fixture {
	fixture := &fixture{root: &fakeRoot{}}
	fixture.service = New(fixture.root, Reach{
		Senders: func(context.Context) (map[string]string, error) {
			return map[string]string{"alice": "alice", "shop.example.org": "alice", "bobby": "bobby"}, fixture.sendersErr
		},
		SendMessage: func(_ context.Context, receivers []string, subject, text string) error {
			fixture.messages = append(fixture.messages, message{receivers: receivers, subject: subject, text: text})
			return nil
		},
	})
	return fixture
}

func want(t *testing.T, what string, got, wanted any) {
	t.Helper()
	if !reflect.DeepEqual(got, wanted) {
		t.Errorf("%s:\n got %#v\nwant %#v", what, got, wanted)
	}
}

var notInstalled = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}

const moment = 1765443600

// Rule: the look takes Exim's own count as waiting and the listed frozen messages as frozen; an
// arrival counts for the account its key names (a username, or the domain of a signed-in mailbox)
// with its recipients, one of no account counts for nobody; bounces come as they are; the log is
// read on from each read's place while more is left.
func TestTheLookReadsTheQueueAndWhatTheAccountsSent(t *testing.T) {
	t.Parallel()
	fixture := newFixture()
	fixture.root.queue = rootapi.MailQueue{
		Messages:       []rootapi.QueuedMessage{{ID: "a", IsFrozen: true}, {ID: "b"}, {ID: "c", IsFrozen: true}},
		MailQueueCount: rootapi.MailQueueCount{Waiting: 2500},
	}
	fixture.root.logReads = []rootapi.MailLog{
		{Inode: 77, Offset: 900, HasMore: true, Arrivals: []rootapi.MailSent{
			{MomentUnix: moment, Message: "1xbrX5-0000000010w-0Xh5", Key: "alice", Recipients: 3},
			{MomentUnix: moment + 1, Message: "1xbrX5-0000000011L-0lHE", Key: "shop.example.org", Recipients: 1},
			{MomentUnix: moment + 2, Message: "1xbrX5-00000000118-0eD0", Key: "stranger.example.net", Recipients: 50},
		}},
		{Inode: 77, Offset: 1800, Arrivals: []rootapi.MailSent{{MomentUnix: moment + 3, Message: "1xbrX5-00000000119-0eD1", Key: "bobby", Recipients: 2}},
			Bounces: []rootapi.MailBounce{{MomentUnix: moment + 4, Message: "1xbrX5-0000000010w-0Xh5"}}},
	}
	look, err := fixture.service.LookAt(ctx, rootapi.MailLogFields{Inode: 77, Offset: 100})
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the look", look, Look{
		IsQueueRead: true, Waiting: 2500, Frozen: 2,
		IsLogRead: true, Position: rootapi.MailLogFields{Inode: 77, Offset: 1800},
		Sent: []Sent{
			{Message: "1xbrX5-0000000010w-0Xh5", Username: "alice", Moment: time.Unix(moment, 0), Recipients: 3},
			{Message: "1xbrX5-0000000011L-0lHE", Username: "alice", Moment: time.Unix(moment+1, 0), Recipients: 1},
			{Message: "1xbrX5-00000000119-0eD1", Username: "bobby", Moment: time.Unix(moment+3, 0), Recipients: 2},
		},
		Bounces: []Bounce{{Message: "1xbrX5-0000000010w-0Xh5", Moment: time.Unix(moment+4, 0)}},
	})
	want(t, "the places read from", fixture.root.asked, []rootapi.MailLogFields{{Inode: 77, Offset: 100}, {Inode: 77, Offset: 900}})
}

// Rule: at most 10 reads of the log in one look; the next look goes on from the last place.
func TestTheLookReadsTheLogAtMostTenTimes(t *testing.T) {
	t.Parallel()
	fixture := newFixture()
	for read := range 12 {
		fixture.root.logReads = append(fixture.root.logReads, rootapi.MailLog{Inode: 77, Offset: int64(read+1) * 100, HasMore: true})
	}
	look, err := fixture.service.LookAt(ctx, rootapi.MailLogFields{Inode: 77})
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the reads", len(fixture.root.asked), 10)
	want(t, "the place", look.Position, rootapi.MailLogFields{Inode: 77, Offset: 1000})
}

// Rule: a server without the mail server reads as nothing and fails nothing; a read of the log
// that fails keeps what the reads before it took with their place; without the list of who may
// send the log is not read, so nothing it holds is lost.
func TestTheLookWhenAReadFails(t *testing.T) {
	t.Parallel()
	fixture := newFixture()
	fixture.root.queueErr, fixture.root.logErr = notInstalled, notInstalled
	look, err := fixture.service.LookAt(ctx, rootapi.MailLogFields{Inode: 77, Offset: 100})
	if err != nil || look.IsQueueRead || look.IsLogRead {
		t.Errorf("without the mail server the look is %+v, %v; want nothing read and no error", look, err)
	}

	fixture = newFixture()
	fixture.root.logReads = []rootapi.MailLog{{Inode: 77, Offset: 900, HasMore: true, Arrivals: []rootapi.MailSent{{MomentUnix: moment, Message: "m", Key: "alice", Recipients: 1}}}}
	fixture.root.logErr = errors.New("the root service did not answer")
	look, err = fixture.service.LookAt(ctx, rootapi.MailLogFields{Inode: 77, Offset: 100})
	if err == nil {
		t.Error("a failed read of the log answered no error")
	}
	if !look.IsLogRead || look.Position.Offset != 900 || len(look.Sent) != 1 {
		t.Errorf("after a failed second read the look is %+v, want the first read's", look)
	}

	fixture = newFixture()
	fixture.sendersErr = errors.New("the database is gone")
	look, err = fixture.service.LookAt(ctx, rootapi.MailLogFields{Inode: 77, Offset: 100})
	if err == nil || look.IsLogRead || len(fixture.root.asked) > 0 {
		t.Errorf("without the senders the look read the log (%+v, %v)", look, err)
	}
}

// Rule: Why is one of seven fixed phrases, chosen by the root service's code.
func TestThePhrasesOfWhy(t *testing.T) {
	t.Parallel()
	for code, phrase := range map[string]string{
		rootapi.WhyFrozenBounce: "Frozen: the bounce has nowhere to go",
		rootapi.WhyFrozen:       "Frozen",
		rootapi.WhyNoAnswer:     "Their server does not answer",
		rootapi.WhyTryLater:     "Their server asks to try later",
		rootapi.WhyWaiting:      "Waiting for the next try",
		rootapi.WhyNotTried:     "Not tried yet",
		rootapi.WhyOther:        "Not delivered yet",
		"<b>remote text</b>":    "Not delivered yet",
	} {
		want(t, "the phrase of "+code, WhyText(code), phrase)
	}
}

// Rule: the queue's figures: the listed frozen ones, and the oldest listed.
func TestTheQueuesFigures(t *testing.T) {
	t.Parallel()
	fixture := newFixture()
	fixture.root.queue = rootapi.MailQueue{Messages: []rootapi.QueuedMessage{{AgeMinutes: 42}, {AgeMinutes: 4320, IsFrozen: true}, {AgeMinutes: 9}}}
	queue, err := fixture.service.Queue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	oldest, isThere := queue.OldestMinutes()
	want(t, "the figures", []any{queue.IsInstalled, queue.Frozen(), oldest, isThere}, []any{true, 1, int64(4320), true})
	if _, isThere := (Queue{}).OldestMinutes(); isThere {
		t.Error("an empty queue has an oldest message")
	}
}

// Rule: send on and delete take 1 to 20 numbers of Exim's form, none twice, or ask nothing of the
// root service; a message that left the queue answers ErrNotQueued; the phrases count them.
func TestSendingOnAndDeletingQueuedMail(t *testing.T) {
	t.Parallel()
	fixture := newFixture()
	twentyOne := make([]string, 21)
	for position := range twentyOne {
		twentyOne[position] = "1xbrX5-00000000" + strconv.Itoa(100+position) + "-0Xh5"
	}
	for what, ids := range map[string][]string{
		"none": nil, "21": twentyOne, "the old form": {"1tKx3f-0003Ab-2Q"}, "a path": {"../../etc/passwd"},
		"twice": {"1xbrX5-0000000010w-0Xh5", "1xbrX5-0000000010w-0Xh5"}, "an option": {"-Mrm"},
	} {
		if err := fixture.service.SendOn(ctx, ids, nil); !errors.Is(err, ErrNotTickable) {
			t.Errorf("%s: send on answered %v, want ErrNotTickable", what, err)
		}
		if err := fixture.service.Delete(ctx, ids, nil); !errors.Is(err, ErrNotTickable) {
			t.Errorf("%s: delete answered %v, want ErrNotTickable", what, err)
		}
	}
	if fixture.root.sentOn != nil || fixture.root.removed != nil {
		t.Errorf("refused ticks reached the root service: %v %v", fixture.root.sentOn, fixture.root.removed)
	}
	ids := twentyOne[:20]
	if err := fixture.service.SendOn(ctx, ids, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Delete(ctx, ids[:1], nil); err != nil {
		t.Fatal(err)
	}
	want(t, "sent on", fixture.root.sentOn, [][]string{ids})
	want(t, "removed", fixture.root.removed, [][]string{ids[:1]})
	fixture.root.changeErr = &rootapi.RefusedError{Reason: rootapi.CodeMissing}
	if err := fixture.service.Delete(ctx, ids[:1], nil); !errors.Is(err, ErrNotQueued) {
		t.Errorf("a message no longer queued answered %v, want ErrNotQueued", err)
	}
	want(t, "the phrases", []string{SendOnPhrase(3), DeletePhrase(1)}, []string{"Send on 3 queued messages", "Delete 1 queued message"})
}

// Rule: the held list goes to the root service at the first look, empty or not, and again only
// when it changed; a list that could not be written is written at the next look; each newly held
// account gets the message once; a server without the mail server holds nobody and fails nothing.
func TestHoldingTheAccounts(t *testing.T) {
	t.Parallel()
	fixture := newFixture()
	hold := func(held, newlyHeld []string) {
		t.Helper()
		if err := fixture.service.Hold(ctx, held, newlyHeld); err != nil {
			t.Fatal(err)
		}
	}
	hold([]string{}, nil)
	hold([]string{}, nil)
	hold([]string{"bobby"}, []string{"bobby"})
	hold([]string{"bobby"}, nil)
	fixture.root.changeErr = errors.New("the root service did not answer")
	if err := fixture.service.Hold(ctx, []string{"alice", "bobby"}, []string{"alice"}); err == nil {
		t.Error("a held list that was not written answered no error")
	}
	fixture.root.changeErr = nil
	hold([]string{"alice", "bobby"}, nil)
	hold([]string{"alice", "bobby"}, nil)
	hold([]string{}, nil)
	want(t, "the lists written", fixture.root.holds, [][]string{{}, {"bobby"}, {"alice", "bobby"}, {"alice", "bobby"}, {}})
	told := message{subject: heldSubject, text: "Your account has sent 1000 mails today. Sending starts again at midnight."}
	want(t, "the messages", fixture.messages, []message{
		{receivers: []string{"bobby"}, subject: told.subject, text: told.text},
		{receivers: []string{"alice"}, subject: told.subject, text: told.text},
	})

	fixture = newFixture()
	fixture.root.changeErr = notInstalled
	hold([]string{}, nil)
	hold([]string{}, nil)
	want(t, "the lists asked without the mail server", len(fixture.root.holds), 1)
}
