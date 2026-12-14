package checks

import (
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/monitorrules"
)

// runningOf reads how many checks run now, and of them those of each account.
func (fixture *fixture) runningOf() (all int, ofOwners map[string]int) {
	fixture.service.runLock.Lock()
	defer fixture.service.runLock.Unlock()
	ofOwners = map[string]int{}
	for username, count := range fixture.service.runningOfOwners {
		ofOwners[username] = count
	}
	return len(fixture.service.running), ofOwners
}

func (fixture *fixture) startDue() {
	fixture.t.Helper()
	if err := fixture.service.startDue(ctx); err != nil {
		fixture.t.Fatal(err)
	}
}

func (fixture *fixture) countOf(query string) int {
	fixture.t.Helper()
	var count int
	if err := fixture.service.database.QueryRow(query).Scan(&count); err != nil {
		fixture.t.Fatal(err)
	}
	return count
}

// Rule: the runner starts at most 20 checks at a moment, those of Admin level first, of them at
// most 10 of users and 2 of one account, and never a check twice.
func TestTheRunnerKeepsItsRoom(t *testing.T) {
	fixture := newFixture(t)
	fixture.serve(func(w http.ResponseWriter, r *http.Request) {})
	fixture.network.answers["shop.example.org"] = [][]netip.Addr{{publicAddress}}
	fixture.network.hold = make(chan struct{})
	accounts := []string{"anna", "bert", "cora", "dirk", "eva", "finn"}
	for _, username := range accounts {
		fixture.addSite(username, username+".test")
		for number := range 3 {
			fixture.add(Owner{Username: username, Domain: username + ".test"}, monitorrules.KindWeb, webForm(numbered("Page ", number), "https://"+username+".test/"))
		}
	}
	fixture.startDue()
	all, ofOwners := fixture.runningOf()
	if all != monitorrules.MaxRunningUserChecks {
		t.Errorf("%d users' checks run, want %d", all, monitorrules.MaxRunningUserChecks)
	}
	for username, count := range ofOwners {
		if count > monitorrules.MaxRunningChecksPerAccount {
			t.Errorf("%s runs %d checks", username, count)
		}
	}

	for number := range 15 {
		fixture.add(Owner{}, monitorrules.KindWeb, webForm(numbered("Shop ", number), "http://shop.example.org/"))
	}
	fixture.startDue()
	if all, _ := fixture.runningOf(); all != monitorrules.MaxRunningChecks {
		t.Errorf("%d checks run, want %d", all, monitorrules.MaxRunningChecks)
	}
	fixture.clock.advance(2 * time.Minute)
	fixture.startDue()
	if all, _ := fixture.runningOf(); all != monitorrules.MaxRunningChecks {
		t.Errorf("after another look %d checks run, want still %d", all, monitorrules.MaxRunningChecks)
	}
	close(fixture.network.hold)
	fixture.service.Wait()
	if runs := fixture.countOf("SELECT COUNT(*) FROM check_runs"); runs != monitorrules.MaxRunningChecks {
		t.Errorf("%d runs were noted, want one of each check started", runs)
	}
	if admins := fixture.countOf("SELECT COUNT(*) FROM check_runs JOIN checks ON number = check_number WHERE username IS NULL"); admins != 10 {
		t.Errorf("%d checks of Admin level ran, want the 10 there was room for", admins)
	}
}

// Rule: when all are due at one look and there is no room for all, the checks of Admin level are
// started before those of users, even though the users' were made first.
func TestTheRunnerStartsAdminChecksBeforeUsersChecks(t *testing.T) {
	fixture := newFixture(t)
	fixture.serve(func(w http.ResponseWriter, r *http.Request) {})
	fixture.network.answers["shop.example.org"] = [][]netip.Addr{{publicAddress}}
	fixture.network.hold = make(chan struct{})
	for _, username := range []string{"anna", "bert", "cora", "dirk", "eva", "finn"} {
		fixture.addSite(username, username+".test")
		for number := range monitorrules.MaxRunningChecksPerAccount {
			fixture.add(Owner{Username: username, Domain: username + ".test"}, monitorrules.KindWeb, webForm(numbered("Page ", number), "https://"+username+".test/"))
		}
	}
	const adminChecks = 15
	for number := range adminChecks {
		fixture.add(Owner{}, monitorrules.KindWeb, webForm(numbered("Shop ", number), "http://shop.example.org/"))
	}

	fixture.startDue()
	close(fixture.network.hold)
	fixture.service.Wait()

	if admins := fixture.countOf("SELECT COUNT(*) FROM check_runs JOIN checks ON number = check_number WHERE username IS NULL"); admins != adminChecks {
		t.Errorf("%d checks of Admin level ran, want all %d before any user's check takes their room", admins, adminChecks)
	}
}

// Rule: a paused check, a check of a suspended site and one whose site is gone are not run; a
// check that ran is not due again before its "Every".
func TestTheRunnerSkipsWhatMayNotRun(t *testing.T) {
	fixture := newFixture(t)
	fixture.serve(func(w http.ResponseWriter, r *http.Request) {})
	for _, username := range []string{"anna", "bert", "cora", "dirk"} {
		fixture.addSite(username, username+".test")
	}
	paused := fixture.add(Owner{Username: "anna", Domain: "anna.test"}, monitorrules.KindWeb, webForm("Paused", "https://anna.test/"))
	if _, err := fixture.service.SwitchPause(ctx, paused); err != nil {
		t.Fatal(err)
	}
	fixture.add(Owner{Username: "bert", Domain: "bert.test"}, monitorrules.KindWeb, webForm("Suspended", "https://bert.test/"))
	fixture.sites["bert.test"] = Site{Domain: "bert.test", Username: "bert", Address: siteAddress, IsSuspended: true}
	fixture.add(Owner{Username: "cora", Domain: "cora.test"}, monitorrules.KindWeb, webForm("Gone", "https://cora.test/"))
	delete(fixture.sites, "cora.test")
	running := fixture.add(Owner{Username: "dirk", Domain: "dirk.test"}, monitorrules.KindWeb, webForm("Runs", "http://dirk.test/"))

	fixture.startDue()
	fixture.service.Wait()
	fixture.clock.advance(30 * time.Second)
	fixture.startDue()
	fixture.service.Wait()
	if runs := fixture.rowsOf("SELECT check_number FROM check_runs"); strings.Join(runs, ",") != numbered("", int(running.Number)) {
		t.Errorf("runs of checks %v, want one of check %d alone", runs, running.Number)
	}
}

// Rule: a check keeps its pace when it starts within one "Every" of being due, and the starts it
// missed beyond that are counted as skipped.
func TestAStartKeepsThePace(t *testing.T) {
	lastStart := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)
	check := Check{Every: 60, State: State{LastStart: lastStart}}
	for _, example := range []struct {
		now       time.Time
		missed    int
		wantStart time.Time
	}{
		{lastStart.Add(70 * time.Second), 0, lastStart.Add(time.Minute)},
		{lastStart.Add(185 * time.Second), 2, lastStart.Add(185 * time.Second)},
	} {
		missed, start := startOf(check, example.now)
		if missed != example.missed || !start.Equal(example.wantStart) {
			t.Errorf("at %v: %d missed, start %v; want %d, %v", example.now, missed, start, example.missed, example.wantStart)
		}
	}
	if missed, start := startOf(Check{Every: 60}, lastStart); missed != 0 || !start.Equal(lastStart) {
		t.Errorf("a check that never ran: %d missed, start %v", missed, start)
	}
}
