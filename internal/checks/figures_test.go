package checks

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"serverpanel/internal/monitorrules"
)

// Rule: uptime counts from the later of 30 days ago and when the check was made, less its
// outages; the outages come newest first with their reasons.
func TestFiguresCountFromWhenTheCheckWasMade(t *testing.T) {
	fixture := newFixture(t)
	fixture.addSite("alice", "alice.test")
	typed := webForm("Home", "http://alice.test/")
	typed.Set(FieldFailures, "1")
	check := fixture.add(Owner{Username: "alice", Domain: "alice.test"}, monitorrules.KindWeb, typed)
	fixture.serve(func(http.ResponseWriter, *http.Request) {})
	fixture.network.dialErr = errors.New("reset")
	fixture.run(check)
	fixture.network.dialErr = nil
	fixture.clock.advance(4 * time.Minute)
	fixture.run(fixture.reread(check))
	fixture.clock.advance(time.Hour - 6*time.Minute)

	figures, err := fixture.service.FiguresOf(ctx, []Check{fixture.reread(check)})
	if err != nil {
		t.Fatal(err)
	}
	uptime := figures[0].Uptime
	if uptime.SecondsWatched != 3600 || uptime.SecondsDown != 300 {
		t.Errorf("watched %d seconds, down %d, want 3600 and 300", uptime.SecondsWatched, uptime.SecondsDown)
	}
	if outages := figures[0].Outages; len(outages) != 1 || outages[0].Failure.Reason != ReasonConnection || outages[0].IsOpen() {
		t.Errorf("outages %+v", outages)
	}
}

// Rule: "Usually" is the median of the runs that passed; the chart reaches 24 hours back.
func TestUsuallyIsTheMedianOfThePassingRuns(t *testing.T) {
	runs := []Run{{Milliseconds: 300, HasPassed: true}, {HasPassed: false}, {Milliseconds: 100, HasPassed: true}, {Milliseconds: 200, HasPassed: true}}
	if milliseconds, isThere := Usually(runs); milliseconds != 200 || !isThere {
		t.Errorf("the median of 100, 200 and 300: %d, %v", milliseconds, isThere)
	}
	if milliseconds, _ := Usually(runs[:3]); milliseconds != 200 {
		t.Errorf("the median of 300 and 100: %d, want 200", milliseconds)
	}
	if _, isThere := Usually([]Run{{}}); isThere {
		t.Error("a median of no passing run")
	}

	fixture := newFixture(t)
	check := fixture.add(Owner{}, monitorrules.KindWeb, webForm("Shop", "https://shop.example.org/"))
	for _, result := range []Result{{Milliseconds: 90}, {Failure: Failure{Reason: ReasonRefused}}} {
		if err := fixture.service.record(ctx, check.Number, fixture.clock.now(), result); err != nil {
			t.Fatal(err)
		}
		fixture.clock.advance(13 * time.Hour)
	}
	runs, err := fixture.service.Runs(ctx, check)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].HasPassed {
		t.Errorf("the runs of the last 24 hours: %+v, want the failed one alone", runs)
	}
}

// Rule: runs older than 24 hours and outages that ended over 400 days ago are removed; an open
// outage stays.
func TestRemoveOldKeepsWhatThePagesShow(t *testing.T) {
	fixture := newFixture(t)
	check := fixture.add(Owner{}, monitorrules.KindWeb, webForm("Shop", "https://shop.example.org/"))
	now := fixture.clock.now()
	dayAgo, longAgo := now.Add(-25*time.Hour).Unix(), now.Add(-401*24*time.Hour).Unix()
	fixture.exec("INSERT INTO check_runs VALUES (?, ?, 80, ''), (?, ?, 80, '')", check.Number, dayAgo, check.Number, now.Unix())
	fixture.exec("INSERT INTO check_outages VALUES (?, ?, ?, 'refused', 0, 0), (?, ?, NULL, 'refused', 0, 0)", check.Number, longAgo, longAgo+60, check.Number, longAgo+120)
	if err := fixture.service.RemoveOld(ctx); err != nil {
		t.Fatal(err)
	}
	if runs := fixture.countOf("SELECT COUNT(*) FROM check_runs"); runs != 1 {
		t.Errorf("%d runs left, want the recent one", runs)
	}
	if open := fixture.countOf("SELECT COUNT(*) FROM check_outages WHERE ended IS NULL"); open != 1 || fixture.countOf("SELECT COUNT(*) FROM check_outages") != 1 {
		t.Error("want the open outage alone left")
	}
}
