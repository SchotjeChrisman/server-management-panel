// Package steps runs a job of the panel step by step and tells a watcher of each step, so that
// the packages that change the server know neither each other nor who follows their jobs. A
// step is one operation of the root service; a job is the steps the panel does for one thing,
// such as a domain, and stops at the first step that fails.
//
// It uses nothing else of the panel.
package steps

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Watcher follows jobs, one after the other. For each job the calls come in this order: Begin,
// then StepStarts and StepEnded for each step that is started, then End. The Activity log has
// one that writes an entry for each job.
type Watcher interface {
	// Begin says a job is about to do these steps. subject is what the job is about, such as
	// the name of a domain, checked by the package that runs the job; a job about the whole
	// server has none.
	Begin(ctx context.Context, subject string, steps []string)
	// StepStarts says the step at this position is about to start, and answers whether the job
	// goes on. When it does not, neither that step nor one after it is started.
	StepStarts(ctx context.Context, position int) (goesOn bool)
	// StepEnded says how the step ended. output is what the root service answered, and after
	// that, for a failed step, why it failed.
	StepEnded(ctx context.Context, position int, output []string, hasFailed bool)
	// End says the job is over: all of its steps are done, or it failed or was not to go on.
	End(ctx context.Context, hasFailed bool)
}

// Step is one operation of the root service inside a job.
type Step struct {
	// Phrase says what the step does, as Activity shows it and the server's log names it: a
	// fixed phrase with checked names, such as "Write web server configuration of example.org".
	Phrase string
	Run    func(ctx context.Context) (output []string, err error)
	// GoesOnWhenFailed says the steps after this one are started also when it fails, because
	// they stand on what it did for the most part. The job still ends as failed, with this step's
	// failure.
	GoesOnWhenFailed bool
}

// ErrStopped means the watcher answered before a step that the job is not to go on. What the
// steps before it did stays done.
var ErrStopped = errors.New("the job was stopped before its next step")

// FailedError is a step the root service refused or did not answer.
type FailedError struct {
	// Position is the place of the step among the steps of its job.
	Position int
	Phrase   string
	// Output is what the root service said beside its answer. It can name files of any
	// account, so it is for the Activity log and the server's log and never for a page.
	Output []string
	// Err is the root service's refusal, or why no answer came.
	Err error
}

func (failed *FailedError) Error() string {
	if len(failed.Output) == 0 {
		return fmt.Sprintf("%s: %v", failed.Phrase, failed.Err)
	}
	return fmt.Sprintf("%s: %v; the root service's output: %s", failed.Phrase, failed.Err, strings.Join(failed.Output, " | "))
}

func (failed *FailedError) Unwrap() error {
	return failed.Err
}

// Run does the steps of one job in order and tells the watcher of each; a nil watcher means
// nobody follows the job. It stops at the first step that fails, with a *FailedError, unless
// that step goes on when failed, and
// before the step at which the watcher says not to go on, with ErrStopped. finish, when given,
// is what the job writes down after its last step; the job has failed when that fails.
func Run(ctx context.Context, watcher Watcher, subject string, list []Step, finish func(ctx context.Context) error) error {
	if watcher == nil {
		watcher = nobody{}
	}
	phrases := make([]string, len(list))
	for position, step := range list {
		phrases[position] = step.Phrase
	}
	watcher.Begin(ctx, subject, phrases)
	err := runEach(ctx, watcher, list)
	if err == nil && finish != nil {
		err = finish(ctx)
	}
	watcher.End(ctx, err != nil)
	return err
}

func runEach(ctx context.Context, watcher Watcher, list []Step) error {
	var firstFailure *FailedError
	for position, step := range list {
		if !watcher.StepStarts(ctx, position) {
			if firstFailure != nil {
				return firstFailure
			}
			return ErrStopped
		}
		output, err := step.Run(ctx)
		if err == nil {
			watcher.StepEnded(ctx, position, output, false)
			continue
		}
		watcher.StepEnded(ctx, position, slices.Concat(output, []string{err.Error()}), true)
		if firstFailure == nil {
			firstFailure = &FailedError{Position: position, Phrase: step.Phrase, Output: output, Err: err}
		}
		if !step.GoesOnWhenFailed {
			return firstFailure
		}
	}
	if firstFailure != nil {
		return firstFailure
	}
	return nil
}

// nobody is the watcher of a job that nobody follows.
type nobody struct{}

func (nobody) Begin(context.Context, string, []string)        {}
func (nobody) StepStarts(context.Context, int) bool           { return true }
func (nobody) StepEnded(context.Context, int, []string, bool) {}
func (nobody) End(context.Context, bool)                      {}
