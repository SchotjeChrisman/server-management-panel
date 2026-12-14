package figures

import (
	"errors"
	"testing"
	"time"

	"serverpanel/internal/mailqueue"
	"serverpanel/internal/rootapi"
)

// heldLists is what one look handed to be held.
type heldLists struct {
	held, newlyHeld []string
}

// mailLookOf is a read of the log that took these messages and bounces and ended at the offset.
func mailLookOf(offset int64, sent []mailqueue.Sent, bounces ...mailqueue.Bounce) mailqueue.Look {
	return mailqueue.Look{IsLogRead: true, Position: rootapi.MailLogFields{Inode: 77, Offset: offset}, Sent: sent, Bounces: bounces}
}

func sentBy(username, message string, moment time.Time, recipients int) mailqueue.Sent {
	return mailqueue.Sent{Message: message, Username: username, Moment: moment, Recipients: recipients}
}

// Rule: what an account sent counts its recipients in its day and in the server's row, its
// messages' numbers are kept with it, and the queue's two counts stand in the server's row; a
// name that is no account counts nowhere; the place in the log is stored and handed to the next
// look, which begins from nothing.
func TestTheLookWritesWhatTheAccountsSent(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("alice", "bobby")
	fixture.mail = mailLookOf(4096, []mailqueue.Sent{
		sentBy("alice", "1xbrX5-0000000010w-0Xh5", tenOClock.Add(-20*time.Second), 3),
		sentBy("alice", "1xbrX5-0000000011L-0lHE", tenOClock.Add(-10*time.Second), 1),
		sentBy("bobby", "1xbrX5-00000000118-0eD0", tenOClock.Add(-5*time.Second), 2),
		sentBy("gone", "1xbrX5-00000000119-0eD1", tenOClock.Add(-5*time.Second), 9),
	})
	fixture.mail.IsQueueRead, fixture.mail.Waiting, fixture.mail.Frozen = true, 38, 2
	fixture.mustLookAt(tenOClock)
	want(t, "the server's row", fixture.minute(tenOClock), withGauges(map[Figure]any{
		MailWaiting: int64(38), MailFrozen: int64(2), MailSent: int64(15), MailBounced: int64(0),
	}))
	want(t, "the days", fixture.rowsOf("SELECT username, day, mail_sent, mail_bounced FROM account_days ORDER BY username"),
		[]string{"alice 2026-12-11 4 0", "bobby 2026-12-11 2 0"})
	want(t, "the kept numbers", fixture.rowsOf("SELECT message, username FROM mail_arrivals ORDER BY message"),
		[]string{"1xbrX5-0000000010w-0Xh5 alice", "1xbrX5-00000000118-0eD0 bobby", "1xbrX5-0000000011L-0lHE alice"})
	fixture.mail = mailLookOf(5000, nil)
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	want(t, "the places handed", fixture.mailFrom, []rootapi.MailLogFields{{}, {Inode: 77, Offset: 4096}})
}

// Rule: a bounce of a kept number adds one to the account whose message it was, on the day of the
// bounce, and to the server's row; a bounce of an unknown number counts for nobody.
func TestABounceCountsForTheAccountWhoseMessageItWas(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("alice")
	fixture.mail = mailLookOf(100, []mailqueue.Sent{sentBy("alice", "1xbrX5-0000000010w-0Xh5", tenOClock.Add(-time.Hour*24), 2)})
	fixture.mustLookAt(tenOClock)
	next := tenOClock.Add(time.Minute)
	fixture.mail = mailLookOf(200, nil,
		mailqueue.Bounce{Message: "1xbrX5-0000000010w-0Xh5", Moment: next.Add(-30 * time.Second)},
		mailqueue.Bounce{Message: "1xbrX5-0000000099z-0ZZZ", Moment: next.Add(-20 * time.Second)},
	)
	fixture.mustLookAt(next)
	want(t, "the days", fixture.rowsOf("SELECT username, day, mail_sent, mail_bounced FROM account_days ORDER BY day"),
		[]string{"alice 2026-12-10 2 0", "alice 2026-12-11 0 1"})
	want(t, "the server's bounces", fixture.minute(next)[MailBounced], int64(1))
}

// Rule: a look that could not read the log stores no place and leaves the mail sent empty; one
// whose read failed still writes the rest of its row and says so.
func TestALookWithoutTheMailLogKeepsItsPlace(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.mail = mailLookOf(4096, nil)
	fixture.mustLookAt(tenOClock)
	fixture.mail, fixture.mailErr = mailqueue.Look{}, errors.New("the root service did not answer")
	next := tenOClock.Add(time.Minute)
	if err := fixture.lookAt(next); err == nil {
		t.Error("a look whose mail read failed answered no error")
	}
	row := fixture.minute(next)
	for _, figure := range []Figure{MailWaiting, MailFrozen, MailSent, MailBounced} {
		if value, isMeasured := row[figure]; isMeasured {
			t.Errorf("figure %d of the row without the mail is %v, want empty", figure, value)
		}
	}
	want(t, "the stored place", fixture.rowsOf("SELECT inode, position FROM log_positions WHERE log = '/var/log/exim4/mainlog'"), []string{"77 4096"})
}

// Rule: the accounts at or above 1000 mails of the day are handed to be held after every look,
// by name; one is newly held only at the look it reached the limit; the first look of a new day
// hands the empty list.
func TestTheAccountsAtTheDailyLimitAreHeld(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("alice", "bobby", "carol")
	fixture.mail = mailLookOf(100, []mailqueue.Sent{
		sentBy("alice", "1xbrX5-0000000010a-0aaa", tenOClock, 999),
		sentBy("bobby", "1xbrX5-0000000010b-0bbb", tenOClock, 1000),
		sentBy("carol", "1xbrX5-0000000010c-0ccc", tenOClock, 1001),
	})
	fixture.mustLookAt(tenOClock)
	fixture.mail = mailLookOf(200, []mailqueue.Sent{sentBy("alice", "1xbrX5-0000000011a-0aaa", tenOClock.Add(time.Minute), 1)})
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	fixture.mail = mailLookOf(200, nil)
	fixture.mustLookAt(tenOClock.Add(2 * time.Minute))
	nextDay := time.Date(2026, 12, 12, 0, 0, 0, 0, zone)
	fixture.mustLookAt(nextDay)
	want(t, "the lists handed", fixture.holds, []heldLists{
		{held: []string{"bobby", "carol"}, newlyHeld: []string{"bobby", "carol"}},
		{held: []string{"alice", "bobby", "carol"}, newlyHeld: []string{"alice"}},
		{held: []string{"alice", "bobby", "carol"}},
		{held: []string{}},
	})
}

// Rule: 055's figures of a day: the accounts that sent or had a bounce, the most first, and the
// hour of the clock with the most mail from the minute rows.
func TestTheMailOfADay(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("alice", "bobby", "carol")
	for _, statement := range []string{
		"INSERT INTO account_days (username, day, mail_sent, mail_bounced) VALUES ('alice', '2026-12-11', 251, 3), ('bobby', '2026-12-11', 912, 14), ('carol', '2026-12-11', 0, 0), ('carol', '2026-12-10', 40, 0)",
	} {
		if _, err := fixture.database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	mail, err := fixture.service.MailOfDay(ctx, tenOClock)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the mail of the day", mail, []AccountMail{{Username: "bobby", Sent: 912, Bounced: 14}, {Username: "alice", Sent: 251, Bounced: 3}})

	if _, isThere, err := fixture.service.BusiestMailHour(ctx, tenOClock); err != nil || isThere {
		t.Errorf("a day without mail has a busiest hour (%v)", err)
	}
	for moment, sent := range map[time.Time]int64{
		tenOClock.Add(-61 * time.Minute): 100, tenOClock.Add(-59 * time.Minute): 50, tenOClock.Add(-time.Minute): 120,
		tenOClock: 200, tenOClock.Add(59 * time.Minute): 12, tenOClock.Add(-11 * time.Hour): 999,
	} {
		if _, err := fixture.database.Exec("INSERT INTO server_minutes (moment, mail_sent) VALUES (?, ?)", moment.Unix(), sent); err != nil {
			t.Fatal(err)
		}
	}
	busiest, isThere, err := fixture.service.BusiestMailHour(ctx, tenOClock)
	if err != nil || !isThere {
		t.Fatalf("no busiest hour (%v)", err)
	}
	want(t, "the busiest hour", busiest, MailHour{Start: tenOClock, Sent: 212})
}

// Rule: the numbers of the accounts' messages are kept 5 days.
func TestOldNumbersOfMessagesAreRemoved(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("alice")
	now := fixture.clock.Now()
	for message, moment := range map[string]time.Time{
		"1xbrX5-0000000010a-0old": now.Add(-5*24*time.Hour - time.Second),
		"1xbrX5-0000000010a-0new": now.Add(-5*24*time.Hour + time.Second),
	} {
		if _, err := fixture.database.Exec("INSERT INTO mail_arrivals VALUES (?, 'alice', ?)", message, moment.Unix()); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.service.RemoveOld(ctx); err != nil {
		t.Fatal(err)
	}
	want(t, "the kept numbers", fixture.rowsOf("SELECT message FROM mail_arrivals"), []string{"1xbrX5-0000000010a-0new"})
}
