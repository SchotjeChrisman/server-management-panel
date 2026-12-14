package figures

import (
	"context"
	"errors"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

func failureAt(moment time.Time, address string) rootapi.SignInFailure {
	return rootapi.SignInFailure{MomentMicro: moment.UnixMicro(), Address: address, Tries: 1}
}

// Rule: without a stored moment a journal is read from 600 seconds before the look; the reads go
// on while more is left; the moment of the last line taken is stored and the next look asks from
// it; the failures of each journal and of sending mail go to the program under their service, and
// the mailboxes' sign-ins with them.
func TestTheLookReadsTheSignIns(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	first, second := tenOClock.Add(-50*time.Second), tenOClock.Add(-20*time.Second)
	fixture.journal[rootapi.SignInsOfSSH] = []rootapi.SignIns{
		{Failures: []rootapi.SignInFailure{failureAt(first, "192.0.2.1")}, HasMore: true, LastMomentMicro: first.UnixMicro()},
		{Failures: []rootapi.SignInFailure{failureAt(second, "192.0.2.2")}, LastMomentMicro: second.UnixMicro()},
	}
	signedIn := []rootapi.SignedIn{{MomentMicro: second.UnixMicro(), Name: "info@example.com"}}
	fixture.journal[rootapi.SignInsOfMailboxes] = []rootapi.SignIns{
		{Failures: []rootapi.SignInFailure{failureAt(first, "192.0.2.3")}, SignedIn: signedIn, LastMomentMicro: second.UnixMicro()},
	}
	smtp := []rootapi.SignInFailure{failureAt(second, "192.0.2.4")}
	fixture.mail = mailLookOf(100, nil)
	fixture.mail.SignInFailures = smtp
	fixture.mustLookAt(tenOClock)

	windowStart := tenOClock.Add(-600 * time.Second).UnixMicro()
	want(t, "the moments the SSH reads asked from", fixture.sinces[rootapi.SignInsOfSSH], []int64{windowStart, first.UnixMicro()})
	want(t, "the moments the mailbox reads asked from", fixture.sinces[rootapi.SignInsOfMailboxes], []int64{windowStart})
	want(t, "the SSH failures handed over", fixture.noted[rootapi.SignInsOfSSH], []rootapi.SignInFailure{failureAt(first, "192.0.2.1"), failureAt(second, "192.0.2.2")})
	want(t, "the mailbox failures handed over", fixture.noted[rootapi.SignInsOfMailboxes], []rootapi.SignInFailure{failureAt(first, "192.0.2.3")})
	want(t, "the failures to send handed over", fixture.noted[SignInsOfSMTP], smtp)
	want(t, "the mailboxes' sign-ins handed over", fixture.signedIn, signedIn)

	fixture.mail = mailLookOf(100, nil)
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	want(t, "the moment the next SSH read asked from", fixture.sinces[rootapi.SignInsOfSSH][2], second.UnixMicro())
	want(t, "the moment the next mailbox read asked from", fixture.sinces[rootapi.SignInsOfMailboxes][1], second.UnixMicro())
	want(t, "the SSH failures after the next look", len(fixture.noted[rootapi.SignInsOfSSH]), 2)
}

// Rule: the moment stored for a journal never goes back: an answer that names an earlier moment, as
// one of an empty read does, leaves the next read asking from the one before.
func TestTheMomentOfAJournalNeverGoesBack(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	first := tenOClock.Add(-50 * time.Second)
	fixture.journal[rootapi.SignInsOfSSH] = []rootapi.SignIns{
		{Failures: []rootapi.SignInFailure{failureAt(first, "192.0.2.1")}, LastMomentMicro: first.UnixMicro()},
		{LastMomentMicro: 0},
	}
	fixture.mustLookAt(tenOClock)
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	fixture.mustLookAt(tenOClock.Add(2 * time.Minute))
	want(t, "the moment the third read asked from", fixture.sinces[rootapi.SignInsOfSSH][2], first.UnixMicro())
}

// Rule: a service that is not installed is read as nothing: no moment is stored, nothing is
// handed over and the look fails nothing.
func TestSignInsOfAServiceThatIsNotInstalled(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.journalErr[rootapi.SignInsOfSSH] = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	fixture.mustLookAt(tenOClock)
	want(t, "the moments stored", fixture.rowsOf("SELECT log FROM log_positions WHERE log LIKE 'journal %' ORDER BY log"), []string{"journal dovecot.service"})
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	want(t, "the moments the SSH reads asked from", fixture.sinces[rootapi.SignInsOfSSH],
		[]int64{tenOClock.Add(-600 * time.Second).UnixMicro(), tenOClock.Add(time.Minute - 600*time.Second).UnixMicro()})
}

// Rule: a read that fails ends that journal's reads; what the reads before it took is handed over
// with its moment, and the look reports the failure.
func TestASignInReadThatFails(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	first := tenOClock.Add(-50 * time.Second)
	fixture.journal[rootapi.SignInsOfSSH] = []rootapi.SignIns{
		{Failures: []rootapi.SignInFailure{failureAt(first, "192.0.2.1")}, HasMore: true, LastMomentMicro: first.UnixMicro()},
	}
	broken := errors.New("journalctl printed a line that is not JSON")
	fixture.service.reach.ReadSignIns = func(ctx context.Context, fields rootapi.SignInsFields) (rootapi.SignIns, error) {
		if len(fixture.sinces[fields.Service]) == 1 && fields.Service == rootapi.SignInsOfSSH {
			fixture.sinces[fields.Service] = append(fixture.sinces[fields.Service], fields.SinceMicro)
			return rootapi.SignIns{}, broken
		}
		return fixture.readSignIns(ctx, fields)
	}
	if err := fixture.lookAt(tenOClock); !errors.Is(err, broken) {
		t.Fatalf("the look answered %v", err)
	}
	want(t, "the SSH failures handed over", fixture.noted[rootapi.SignInsOfSSH], []rootapi.SignInFailure{failureAt(first, "192.0.2.1")})
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	want(t, "the moment the next SSH read asked from", fixture.sinces[rootapi.SignInsOfSSH][2], first.UnixMicro())
}

// Rule: a look reads a journal at most 10 times; the next look goes on from the last line taken.
func TestALookReadsAJournalTenTimesAtMost(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	for second := range 11 {
		moment := tenOClock.Add(time.Duration(second-60) * time.Second)
		fixture.journal[rootapi.SignInsOfMailboxes] = append(fixture.journal[rootapi.SignInsOfMailboxes], rootapi.SignIns{
			Failures: []rootapi.SignInFailure{failureAt(moment, "192.0.2.1")}, HasMore: true, LastMomentMicro: moment.UnixMicro(),
		})
	}
	fixture.mustLookAt(tenOClock)
	want(t, "the reads of the look", len(fixture.sinces[rootapi.SignInsOfMailboxes]), 10)
	want(t, "the failures handed over", len(fixture.noted[rootapi.SignInsOfMailboxes]), 10)
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	want(t, "the moment the next look asked from", fixture.sinces[rootapi.SignInsOfMailboxes][10], tenOClock.Add(-51*time.Second).UnixMicro())
	want(t, "the failures handed over after the next look", len(fixture.noted[rootapi.SignInsOfMailboxes]), 11)
}
