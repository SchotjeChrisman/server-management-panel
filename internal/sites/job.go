package sites

import (
	"context"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// This file holds how a job runs. Everything that changes the web server or PHP is a job, and
// the whole server runs one job at a time. A job is a list of steps, each one operation of the
// root service; it stops at the first step that fails, and before the step at which whoever
// watches it says not to go on.

// begin waits for the job that runs, at most lockWait, and then holds the server for the
// caller's job until end is called. The context it returns does not end with the browser's
// request: a job that has begun runs to its end, and a browser that gave up finds the result
// in the list.
func (service *Service) begin(ctx context.Context) (job context.Context, end func(), err error) {
	wait := time.NewTimer(service.lockWait)
	defer wait.Stop()
	select {
	case service.running <- struct{}{}:
		return context.WithoutCancel(ctx), func() { <-service.running }, nil
	case <-wait.C:
		return nil, nil, ErrBusy
	}
}

// step is one operation of the root service inside a job.
type step struct {
	steps.Step
	// refusalMeans is the sentence the page shows when the root service refuses this step;
	// empty: the root service's own reason. A failed test has one, because the root service's
	// words about it are about files of every account.
	refusalMeans string
}

// run does the steps of one job in order and stops at the first that fails. The watcher, the
// one that the caller of this package handed in or nil, is told of each step under subject:
// the domain the job is for, or nothing for a job about the whole server. finish, when given,
// is what the job writes to the table after its last step.
func run(ctx context.Context, watcher steps.Watcher, subject string, finish func(ctx context.Context) error, list ...step) error {
	operations := make([]steps.Step, len(list))
	for position, step := range list {
		operations[position] = step.Step
	}
	err := steps.Run(ctx, watcher, subject, operations, finish)
	var failed *steps.FailedError
	switch {
	case errors.Is(err, steps.ErrStopped):
		return &FailedError{Reason: stoppedByAdmin, cause: err}
	case errors.As(err, &failed):
		return &FailedError{Reason: list[failed.Position].reasonFor(failed.Err), cause: err}
	}
	return err
}

// RunSteps runs the steps of a job of another package, inside a job RunAlone runs, as this
// package runs its own: the watcher is told of each step under subject, the job stops at the
// first step that fails or before the one it is told not to start, and that ends it with a
// *FailedError whose Reason the page shows.
func RunSteps(ctx context.Context, watcher steps.Watcher, subject string, list ...steps.Step) error {
	jobSteps := make([]step, len(list))
	for position, operation := range list {
		jobSteps[position] = step{Step: operation}
	}
	return run(ctx, watcher, subject, nil, jobSteps...)
}

// withRefusal returns steps of another package as steps of a job of this package, each of which
// the page explains with refusalMeans when the root service refuses it.
func withRefusal(list []steps.Step, refusalMeans string) []step {
	jobSteps := make([]step, len(list))
	for position, operation := range list {
		jobSteps[position] = step{Step: operation, refusalMeans: refusalMeans}
	}
	return jobSteps
}

// runOnNotFinished runs the job of an add or a delete, on a domain that is marked not finished
// until finish clears the mark or removes the row. When the job fails or is stopped, the domain
// stays not finished, and such a domain is never served: its site and pool are taken off the
// server and both services reloaded, however far the job got, so nothing it wrote is loaded
// with the next reload. Nobody watches that and no Stop holds it back. The folder stays, because
// it may hold files.
func (service *Service) runOnNotFinished(ctx context.Context, watcher steps.Watcher, domain Domain, finish func(ctx context.Context) error, list ...step) error {
	err := run(ctx, watcher, domain.Name, finish, list...)
	if err == nil {
		return nil
	}
	if takeOffErr := service.takeOff(ctx, domain); takeOffErr != nil {
		return errors.Join(err, fmt.Errorf("take %s off the server: %w", domain.Name, takeOffErr))
	}
	return err
}

// takeOff removes the site and the pool of a domain and reloads both services. Each reload is
// tried on its own: a PHP that does not take its files must not keep the site loaded. A removal
// that failed reloads nothing, since a reload would load what it was to remove.
func (service *Service) takeOff(ctx context.Context, domain Domain) error {
	if err := run(ctx, nil, "", nil, service.removeSite(domain)); err != nil {
		return err
	}
	return errors.Join(run(ctx, nil, "", nil, service.reloadPHP()), run(ctx, nil, "", nil, service.reloadWebServer()))
}

const (
	noAnswer = "The server gave no answer."
	// stillBusy is what the page says about a job that waited for the server in one of its
	// steps, longer than a change waits.
	stillBusy = "The server was busy with another change. Try again."
	// stoppedByAdmin is what the page says about a job that Stop of Activity ended.
	stoppedByAdmin = "An administrator stopped this before it was finished."
)

// reasonFor is the sentence the page shows about a job that stopped at this step.
func (step step) reasonFor(err error) string {
	var refused *rootapi.RefusedError
	switch {
	case errors.Is(err, ErrBusy):
		return stillBusy
	case !errors.As(err, &refused):
		return noAnswer
	case step.refusalMeans != "":
		return step.refusalMeans
	}
	return "The server refused: " + refused.Reason + "."
}

// failedToAsk is the error of something the root service was asked outside the steps of a job,
// such as what a folder holds: what names it for the server's log.
func failedToAsk(what string, err error) error {
	return &FailedError{Reason: step{}.reasonFor(err), cause: fmt.Errorf("%s: %w", what, err)}
}

// beginOn begins a job on a finished domain of an account: it waits for the job that runs as
// begin does, and returns the domain as it stands once the server is the caller's.
func (service *Service) beginOn(ctx context.Context, owner accounts.Account, name string) (job context.Context, domain Domain, end func(), err error) {
	job, end, err = service.begin(ctx)
	if err != nil {
		return nil, Domain{}, nil, err
	}
	domain, err = service.finished(job, owner, name)
	if err != nil {
		end()
		return nil, Domain{}, nil, err
	}
	return job, domain, end, nil
}

// operation is a step that asks the root service one thing.
func operation(phrase string, run func(ctx context.Context) ([]string, error)) step {
	return step{Step: steps.Step{Phrase: phrase, Run: run}}
}

func (service *Service) makeFolders(domain Domain) step {
	return operation("Create folder "+folderOf(domain), func(ctx context.Context) ([]string, error) {
		return service.rootService.MakeSiteFolders(ctx, domainFields(domain))
	})
}

func (service *Service) removeFolders(domain Domain) step {
	return operation("Remove folder "+folderOf(domain), func(ctx context.Context) ([]string, error) {
		return service.rootService.RemoveSiteFolders(ctx, domainFields(domain))
	})
}

// folderOf is the folder of a domain in its account's home, as a step names it.
func folderOf(domain Domain) string {
	return "/home/" + domain.Username + "/domains/" + domain.Name
}

// writePool writes the PHP pool of the domain as it stands in domain, with these extra php.ini
// lines.
func (service *Service) writePool(domain Domain, extra []ExtraSetting) step {
	return operation("Write PHP configuration of "+domain.Name, func(ctx context.Context) ([]string, error) {
		return service.rootService.WritePHPPool(ctx, poolFields(domain, extra))
	})
}

func (service *Service) reloadPHP() step {
	reload := operation("Reload PHP", service.rootService.ReloadPHP)
	reload.refusalMeans = "PHP did not accept the change."
	return reload
}

// writeSite describes the domain as it stands in domain, which the caller may have changed
// beside the row, and as its account stands now.
func (service *Service) writeSite(ctx context.Context, domain Domain) (step, error) {
	fields, err := service.siteFields(ctx, domain)
	if err != nil {
		return step{}, err
	}
	return operation("Write web server configuration of "+domain.Name, func(ctx context.Context) ([]string, error) {
		return service.rootService.WriteSite(ctx, fields)
	}), nil
}

func (service *Service) removeSite(domain Domain) step {
	return operation("Remove web server and PHP configuration of "+domain.Name, func(ctx context.Context) ([]string, error) {
		return service.rootService.RemoveSite(ctx, domainFields(domain))
	})
}

func (service *Service) reloadWebServer() step {
	reload := operation("Reload web server", service.rootService.ReloadWebServer)
	reload.refusalMeans = "The web server did not accept the change."
	return reload
}
