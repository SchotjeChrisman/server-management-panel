package sites

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// follower is the watcher of these tests: it writes down what the jobs tell it, and before one
// step, the one named in stopBefore, it answers that the job is not to go on.
type follower struct {
	told []string
	// stopBefore is "<subject> <position>" of the step no job may start; empty: none.
	stopBefore string
	subject    string
}

func (follower *follower) Begin(ctx context.Context, subject string, steps []string) {
	follower.subject = subject
	follower.told = append(follower.told, "begin "+subject+": "+strings.Join(steps, ", "))
}

func (follower *follower) StepStarts(ctx context.Context, position int) bool {
	return fmt.Sprintf("%s %d", follower.subject, position) != follower.stopBefore
}

func (follower *follower) StepEnded(ctx context.Context, position int, output []string, hasFailed bool) {
	follower.told = append(follower.told, fmt.Sprintf("step %d ended, failed %t: %s", position, hasFailed, strings.Join(output, " | ")))
}

func (follower *follower) End(ctx context.Context, hasFailed bool) {
	follower.told = append(follower.told, fmt.Sprintf("end %s, failed %t", follower.subject, hasFailed))
}

func (follower *follower) want(t *testing.T, want ...string) {
	t.Helper()
	if got := strings.Join(follower.told, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("the watcher was told\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}

const stoppedSays = "An administrator stopped this before it was finished."

// Rule: the steps of a job are the root operations it asks, each a fixed phrase with checked
// names, and the watcher is told of the job under the domain's name.
func TestAddTellsTheWatcherItsSteps(t *testing.T) {
	fixture := newFixture(t)
	watcher := &follower{}
	if err := fixture.service.Add(ctx, fixture.account("alice"), "alice.example.org", watcher); err != nil {
		t.Fatal(err)
	}
	watcher.want(t,
		"begin alice.example.org: Create folder /home/alice/domains/alice.example.org, Create DNS zone alice.example.org, Reload name server, "+
			"Write PHP configuration of alice.example.org, Reload PHP, Write web server configuration of alice.example.org, Reload web server",
		"step 0 ended, failed false: ", "step 1 ended, failed false: ", "step 2 ended, failed false: ",
		"step 3 ended, failed false: ", "step 4 ended, failed false: ", "step 5 ended, failed false: ", "step 6 ended, failed false: ",
		"end alice.example.org, failed false",
	)
}

// takenOff is what the root service is asked after an add or a delete of alice.example.org
// failed or was stopped: the domain's site and pool go and both services are reloaded, so a
// domain that is not finished is never served.
var takenOff = []string{"remove-site alice.example.org of alice", "reload-php", "reload-web"}

// Rule: Stop works between steps. A job that is stopped starts no further step; the domain
// stays not finished, as after a failed step, and is taken off the server again; its folder
// stays.
func TestAddStoppedBetweenSteps(t *testing.T) {
	asked := []string{
		"folders alice.example.org of alice",
		"zones alice.example.org",
		"reload-names",
		"pool alice.example.org of alice 256/64/60 opcache=true errors=false",
		"reload-php",
		"site alice.example.org of alice on " + sharedAddress,
		"reload-web",
	}
	for position := range asked {
		fixture := newFixture(t)
		watcher := &follower{stopBefore: fmt.Sprintf("alice.example.org %d", position)}
		err := fixture.service.Add(ctx, fixture.account("alice"), "alice.example.org", watcher)
		wantFailed(t, err, stoppedSays)
		fixture.wantAsked(slices.Concat(asked[:position], takenOff)...)
		fixture.wantRows("alice.example.org of alice not finished")
		if last := watcher.told[len(watcher.told)-1]; last != "end alice.example.org, failed true" {
			t.Errorf("stopped before step %d, the watcher was told last %q", position, last)
		}
	}
}

// Rule: a failed test shows the fixed sentence, and its output, which names files of other
// accounts, goes to the watcher, for the Activity entry, and to the error for the log.
func TestTheOutputOfAFailedTestGoesToTheWatcherOnly(t *testing.T) {
	fixture := newFixture(t)
	fixture.rootService.failures[reloadWebServer] = refusal
	fixture.rootService.output = []string{outputOfTest}
	watcher := &follower{}

	err := fixture.service.Add(ctx, fixture.account("alice"), "alice.example.org", watcher)
	wantFailed(t, err, "The web server did not accept the change.")
	if told := watcher.told[len(watcher.told)-2]; told != "step 6 ended, failed true: "+outputOfTest+" | the root service says no" {
		t.Errorf("the watcher was told of the failed step %q, want the output and the root service's reason", told)
	}
	if last := watcher.told[len(watcher.told)-1]; last != "end alice.example.org, failed true" {
		t.Errorf("the watcher was told last %q", last)
	}
}

// Rule: each ticked domain is a job of its own. When one is stopped, its row is undone, the
// domains before it stay changed and the ones after it are not touched.
func TestSuspendStoppedBetweenSteps(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("webhaus", "one.example.org", "second.example.org", "third.example.org")
	watcher := &follower{stopBefore: "second.example.org 1"}

	err := fixture.service.Suspend(ctx, fixture.account("webhaus"), []string{"third.example.org", "second.example.org", "one.example.org"}, watcher)
	wantFailed(t, err, stoppedSays+" Nothing was changed.")
	fixture.wantRows("one.example.org of webhaus suspended; second.example.org of webhaus; third.example.org of webhaus")
	fixture.wantAsked(
		"site one.example.org of webhaus on "+serverAddress+" suspended", "reload-web",
		"site second.example.org of webhaus on "+serverAddress+" suspended",
	)
	watcher.want(t,
		"begin one.example.org: Write web server configuration of one.example.org, Reload web server",
		"step 0 ended, failed false: ", "step 1 ended, failed false: ",
		"end one.example.org, failed false",
		"begin second.example.org: Write web server configuration of second.example.org, Reload web server",
		"step 0 ended, failed false: ",
		"end second.example.org, failed true",
	)
}

// Rule: a delete that is stopped leaves the domain not finished, to be deleted again, and takes
// its site off the server all the same, so that it is not served and nothing of it is kept for
// putting back; a delete that goes through tells the watcher of its four steps and ends once the
// row is gone.
func TestDeleteTellsTheWatcherAndStops(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "one.example.org")
	alice := fixture.account("alice")

	stopped := &follower{stopBefore: "one.example.org 1"}
	wantFailed(t, fixture.service.Delete(ctx, alice, []string{"one.example.org"}, stopped), stoppedSays)
	fixture.wantRows("one.example.org of alice not finished")
	fixture.wantAsked("remove-site one.example.org of alice", "remove-site one.example.org of alice", "reload-php", "reload-web")

	watcher := &follower{}
	if err := fixture.service.Delete(ctx, alice, []string{"one.example.org"}, watcher); err != nil {
		t.Fatal(err)
	}
	fixture.wantRows("")
	watcher.want(t,
		"begin one.example.org: Remove web server and PHP configuration of one.example.org, Reload PHP, Reload web server, "+
			"Remove DNS zones of one.example.org, Reload name server, Remove folder /home/alice/domains/one.example.org, "+
			"Remove certificates of one.example.org",
		"step 0 ended, failed false: ", "step 1 ended, failed false: ", "step 2 ended, failed false: ", "step 3 ended, failed false: ",
		"step 4 ended, failed false: ", "step 5 ended, failed false: ", "step 6 ended, failed false: ",
		"end one.example.org, failed false",
	)
}

// Rule: the start-up run is one job about the whole server, with a step for each thing it sends.
func TestBringInStepTellsTheWatcher(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "one.example.org")
	watcher := &follower{}
	if err := fixture.service.BringInStep(ctx, watcher); err != nil {
		t.Fatal(err)
	}
	watcher.want(t,
		"begin : Write default sites, Write PHP configuration of one.example.org, Write web server configuration of one.example.org, "+
			"Write log rotation, Reload PHP, Reload web server",
		"step 0 ended, failed false: ", "step 1 ended, failed false: ", "step 2 ended, failed false: ",
		"step 3 ended, failed false: ", "step 4 ended, failed false: ", "step 5 ended, failed false: ",
		"end , failed false",
	)
}

// The jobs that follow a change of an account are followed by nobody, and a request that is
// refused begins no job.
func TestARefusedRequestBeginsNoJob(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "one.example.org")
	watcher := &follower{}
	if err := fixture.service.Add(ctx, fixture.account("alice"), "www.example.org", watcher); err == nil {
		t.Error("a name that begins with www was added")
	}
	if err := fixture.service.Delete(ctx, fixture.account("alice"), []string{"nobody.example.org"}, watcher); err == nil {
		t.Error("a domain that is not there was deleted")
	}
	watcher.want(t)
}
