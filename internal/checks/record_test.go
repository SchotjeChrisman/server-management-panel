package checks

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/monitorrules"
)

// failingUserCheck is a user's check of its site that goes down after the failures given, while
// the fixture's dials fail.
func (fixture *fixture) failingUserCheck(failures string) Check {
	fixture.t.Helper()
	fixture.addSite("alice", "alice.test")
	typed := webForm("Home", "http://alice.test/")
	typed.Set(FieldFailures, failures)
	check := fixture.add(Owner{Username: "alice", Domain: "alice.test"}, monitorrules.KindWeb, typed)
	fixture.serve(func(w http.ResponseWriter, r *http.Request) {})
	return check
}

// Rule: a check counts as down after exactly its number of failures in a row, with an outage and
// its reason; the first run that passes ends it. The owner gets one mail each way.
func TestDownAfterTheFailuresAndUpAtTheFirstPass(t *testing.T) {
	fixture := newFixture(t)
	check := fixture.failingUserCheck("3")
	fixture.network.dialErr = errors.New("connection reset")
	for run := 1; run <= 2; run++ {
		fixture.run(fixture.reread(check))
		if fixture.reread(check).IsDown() {
			t.Fatalf("down after %d failures, want after 3", run)
		}
	}
	fixture.run(fixture.reread(check))
	if !fixture.reread(check).IsDown() {
		t.Fatal("not down after 3 failures")
	}
	fixture.network.dialErr = nil
	fixture.run(fixture.reread(check))
	if fixture.reread(check).IsDown() {
		t.Error("still down after a run passed")
	}
	if outages := fixture.rowsOf("SELECT reason, ended - began FROM check_outages"); strings.Join(outages, ";") != "connection,60" {
		t.Errorf("outages %v, want one of 60 seconds, from the run it counted as down with its reason", outages)
	}
	mails := fixture.sentMails()
	if len(mails) != 2 || mails[0].subject != "Home is down" || mails[1].subject != "Home answers again" || mails[0].username != "alice" {
		t.Errorf("mails %+v, want one at down and one at up to alice", mails)
	}
}

// Rule: a check sends at most 6 mails a day; the 7th is dropped.
func TestAtMostSixMailsOfACheckADay(t *testing.T) {
	fixture := newFixture(t)
	check := fixture.failingUserCheck("1")
	for flip := range monitorrules.MaxCheckMailsPerDay + 2 {
		fixture.network.dialErr = map[bool]error{true: errors.New("reset")}[flip%2 == 0]
		fixture.run(fixture.reread(check))
	}
	if mails := fixture.sentMails(); len(mails) != monitorrules.MaxCheckMailsPerDay {
		t.Errorf("%d mails sent, want %d", len(mails), monitorrules.MaxCheckMailsPerDay)
	}
}

// Rule: all users' checks send at most 100 mails an hour; one held back shows on its check until
// a later mail of it is sent.
func TestTheHourlyBrakeHoldsMailsBack(t *testing.T) {
	fixture := newFixture(t)
	check := fixture.failingUserCheck("1")
	counts := newMailCounts()
	for number := range monitorrules.MaxUserCheckMailsPerHour {
		if room := counts.take(int64(1000+number/monitorrules.MaxCheckMailsPerDay), fixture.clock.now()); room != mayBeSent {
			t.Fatalf("mail %d found no room", number+1)
		}
	}
	fixture.service.mails = counts

	fixture.network.dialErr = errors.New("reset")
	fixture.run(fixture.reread(check))
	held := fixture.reread(check)
	if len(fixture.sentMails()) != 0 || held.State.MailHeldAt.IsZero() || !held.State.IsHeldMailAboutDown {
		t.Fatalf("the 101st mail: sent %v, held %+v, want it held back as about down", fixture.sentMails(), held.State)
	}

	fixture.clock.advance(time.Hour)
	fixture.network.dialErr = nil
	fixture.run(held)
	if mails := fixture.sentMails(); len(mails) != 1 || !fixture.reread(check).State.MailHeldAt.IsZero() {
		t.Errorf("after the hour: sent %+v, held at %v, want the mail sent and nothing held", mails, fixture.reread(check).State.MailHeldAt)
	}
}

// Rule: an account that turned its check mail off gets none.
func TestMailOffSendsNothing(t *testing.T) {
	fixture := newFixture(t)
	check := fixture.failingUserCheck("1")
	if err := fixture.service.SetMail(ctx, "alice", false); err != nil {
		t.Fatal(err)
	}
	fixture.network.dialErr = errors.New("reset")
	fixture.run(check)
	if mails := fixture.sentMails(); len(mails) != 0 {
		t.Errorf("mails %+v with mail off", mails)
	}
	if isOn, _ := fixture.service.IsMailOn(ctx, "alice"); isOn {
		t.Error("mail reads as on")
	}
}

// Rule: a check with the certificate box ticked mails once when the certificate first has less
// than 14 days left.
func TestTheCertificateMailGoesOnce(t *testing.T) {
	fixture := newFixture(t)
	fixture.addSite("alice", "alice.test")
	typed := webForm("Home", "https://alice.test/")
	typed.Set(FieldCertificate, TickedValue)
	check := fixture.add(Owner{Username: "alice", Domain: "alice.test"}, monitorrules.KindWeb, typed)
	for _, daysLeft := range []int{20, 12, 11} {
		ends := fixture.clock.now().Add(time.Duration(daysLeft) * 24 * time.Hour).Unix()
		if err := fixture.service.record(ctx, check.Number, fixture.clock.now(), Result{Milliseconds: 80, CertificateEnds: ends}); err != nil {
			t.Fatal(err)
		}
		fixture.clock.advance(time.Minute)
	}
	if mails := fixture.sentMails(); len(mails) != 1 || mails[0].subject != "The certificate of alice.test has 12 days left" {
		t.Errorf("mails %+v, want one certificate mail", mails)
	}
}

// Rule: a run of a check that was paused or deleted meanwhile changes nothing.
func TestARunOfAPausedCheckChangesNothing(t *testing.T) {
	fixture := newFixture(t)
	check := fixture.failingUserCheck("1")
	if _, err := fixture.service.SwitchPause(ctx, check); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.record(ctx, check.Number, fixture.clock.now(), Result{Failure: Failure{Reason: ReasonRefused}}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.record(ctx, check.Number+1, fixture.clock.now(), Result{}); err != nil {
		t.Fatal(err)
	}
	if runs := fixture.countOf("SELECT COUNT(*) FROM check_runs"); runs != 0 || fixture.reread(check).IsDown() {
		t.Errorf("%d runs noted of a paused check", runs)
	}
}
