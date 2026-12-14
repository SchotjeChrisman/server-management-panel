package steps

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// notes is a watcher that writes down what it is told and says before one step, stopBefore,
// that the job is not to go on.
type notes struct {
	told       []string
	stopBefore int
}

func newNotes() *notes {
	return &notes{stopBefore: -1}
}

func (notes *notes) Begin(ctx context.Context, subject string, steps []string) {
	notes.told = append(notes.told, "begin "+subject+": "+strings.Join(steps, ", "))
}

func (notes *notes) StepStarts(ctx context.Context, position int) bool {
	notes.told = append(notes.told, fmt.Sprintf("step %d starts", position))
	return position != notes.stopBefore
}

func (notes *notes) StepEnded(ctx context.Context, position int, output []string, hasFailed bool) {
	notes.told = append(notes.told, fmt.Sprintf("step %d ended, failed %t: %s", position, hasFailed, strings.Join(output, " | ")))
}

func (notes *notes) End(ctx context.Context, hasFailed bool) {
	notes.told = append(notes.told, fmt.Sprintf("end, failed %t", hasFailed))
}

func (notes *notes) want(t *testing.T, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(notes.told, want) {
		t.Errorf("the watcher was told\n%q, want\n%q", notes.told, want)
	}
}

// job is three steps that write down that they ran; the one named in fails answers with that
// error beside its output.
type job struct {
	ran   []string
	fails map[string]error
}

func (job *job) steps() []Step {
	var list []Step
	for _, phrase := range []string{"Write", "Test", "Reload"} {
		list = append(list, Step{Phrase: phrase, Run: func(context.Context) ([]string, error) {
			job.ran = append(job.ran, phrase)
			return []string{strings.ToLower(phrase) + " said this"}, job.fails[phrase]
		}})
	}
	return list
}

func (job *job) finish(context.Context) error {
	job.ran = append(job.ran, "finish")
	return job.fails["finish"]
}

func (job *job) wantRan(t *testing.T, want string) {
	t.Helper()
	if got := strings.Join(job.ran, ", "); got != want {
		t.Errorf("the job ran %q, want %q", got, want)
	}
}

// Rule: the steps run in order, and the watcher is told of the job, of each step before and
// after it with what the root service answered, and of the end.
func TestRunTellsTheWatcherOfEveryStep(t *testing.T) {
	watcher, job := newNotes(), &job{}
	if err := Run(context.Background(), watcher, "example.org", job.steps(), job.finish); err != nil {
		t.Fatal(err)
	}
	job.wantRan(t, "Write, Test, Reload, finish")
	watcher.want(t,
		"begin example.org: Write, Test, Reload",
		"step 0 starts", "step 0 ended, failed false: write said this",
		"step 1 starts", "step 1 ended, failed false: test said this",
		"step 2 starts", "step 2 ended, failed false: reload said this",
		"end, failed false",
	)
}

// Rule: a job stops at the first step that fails. The watcher gets that step's output with the
// reason behind it; the error names the step and carries the output for the server's log.
func TestRunStopsAtTheStepThatFails(t *testing.T) {
	refusal := errors.New("the web server did not accept its configuration")
	watcher, job := newNotes(), &job{fails: map[string]error{"Test": refusal}}
	err := Run(context.Background(), watcher, "example.org", job.steps(), job.finish)

	var failed *FailedError
	if !errors.As(err, &failed) || failed.Position != 1 || failed.Phrase != "Test" || !errors.Is(err, refusal) {
		t.Fatalf("the answer is %v, want the failure of the second step", err)
	}
	if len(failed.Output) != 1 || failed.Output[0] != "test said this" {
		t.Errorf("the failure carries the output %q, want what the step said and nothing else", failed.Output)
	}
	if text := err.Error(); text != "Test: the web server did not accept its configuration; the root service's output: test said this" {
		t.Errorf("the error for the log reads %q", text)
	}
	job.wantRan(t, "Write, Test")
	watcher.want(t,
		"begin example.org: Write, Test, Reload",
		"step 0 starts", "step 0 ended, failed false: write said this",
		"step 1 starts", "step 1 ended, failed true: test said this | the web server did not accept its configuration",
		"end, failed true",
	)
}

// Rule: a step that goes on when failed lets the later steps run, and the job still fails with
// that step's failure and without its finish.
func TestRunGoesOnAfterAStepThatGoesOnWhenFailed(t *testing.T) {
	refusal := errors.New("one home was too large to walk")
	watcher, job := newNotes(), &job{fails: map[string]error{"Test": refusal}}
	list := job.steps()
	list[1].GoesOnWhenFailed = true
	err := Run(context.Background(), watcher, "", list, job.finish)

	var failed *FailedError
	if !errors.As(err, &failed) || failed.Position != 1 || !errors.Is(err, refusal) {
		t.Fatalf("the answer is %v, want the failure of the second step", err)
	}
	job.wantRan(t, "Write, Test, Reload")
	watcher.want(t,
		"begin : Write, Test, Reload",
		"step 0 starts", "step 0 ended, failed false: write said this",
		"step 1 starts", "step 1 ended, failed true: test said this | one home was too large to walk",
		"step 2 starts", "step 2 ended, failed false: reload said this",
		"end, failed true",
	)
}

// Rule: the job looks to the watcher before it starts each step. When the watcher says not to
// go on, neither that step nor one after it runs, and what was done stays done.
func TestRunStopsBeforeTheStepTheWatcherRefuses(t *testing.T) {
	for stopBefore, ran := range map[int]string{0: "", 1: "Write", 2: "Write, Test"} {
		watcher, job := newNotes(), &job{}
		watcher.stopBefore = stopBefore
		err := Run(context.Background(), watcher, "", job.steps(), job.finish)
		if !errors.Is(err, ErrStopped) {
			t.Errorf("stopped before step %d: the answer is %v, want ErrStopped", stopBefore, err)
		}
		job.wantRan(t, ran)
		if last := watcher.told[len(watcher.told)-1]; last != "end, failed true" || len(watcher.told) != 3+2*stopBefore {
			t.Errorf("stopped before step %d: the watcher was told %q", stopBefore, watcher.told)
		}
	}
}

// Rule: a job whose last write fails has failed, and the watcher is told so.
func TestRunFailsWhenTheFinishFails(t *testing.T) {
	broken := errors.New("the disk is full")
	watcher, job := newNotes(), &job{fails: map[string]error{"finish": broken}}
	if err := Run(context.Background(), watcher, "", job.steps(), job.finish); !errors.Is(err, broken) {
		t.Errorf("the answer is %v, want the failure of the finish", err)
	}
	if last := watcher.told[len(watcher.told)-1]; last != "end, failed true" {
		t.Errorf("the watcher was told last %q, want that the job failed", last)
	}
}

// A job nobody follows, and one that writes nothing down at its end, runs all the same.
func TestRunWithoutWatcherAndFinish(t *testing.T) {
	job := &job{}
	if err := Run(context.Background(), nil, "", job.steps(), nil); err != nil {
		t.Fatal(err)
	}
	job.wantRan(t, "Write, Test, Reload")
}
