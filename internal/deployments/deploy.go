package deployments

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/deployrules"
	"serverpanel/internal/rootapi"
)

// restartedLine is the output line of a deployment that read "running" when the panel started.
const restartedLine = "The panel was restarted."

// Deploy handles "Deploy now": the branch is fetched and its newest commit deployed, in the
// background. It returns the number of the deployment, which reads "running" until it ends.
// startedBy names who started it, as the Activity log names a session or a token.
func (service *Service) Deploy(ctx context.Context, owner accounts.Account, domain, startedBy string) (int64, error) {
	return service.start(ctx, owner, domain, startedBy, func(context.Context) (string, error) { return "", nil })
}

// DeployAgain handles "Deploy this commit again" on a row of the history: its commit is checked
// out again without a fetch. A row without a commit, whose fetch failed, has nothing to deploy.
func (service *Service) DeployAgain(ctx context.Context, owner accounts.Account, domain, number, startedBy string) (int64, error) {
	return service.start(ctx, owner, domain, startedBy, func(ctx context.Context) (string, error) {
		run, err := service.Numbered(ctx, domain, number)
		if err != nil {
			return "", err
		}
		if run.Commit == "" {
			return "", accounts.ErrNotAllowed
		}
		return run.Commit, nil
	})
}

// start starts a deployment of the commit that commitOf returns, "" for the branch's newest, when
// the account is not kept out and neither it nor the server has its most deployments running.
func (service *Service) start(ctx context.Context, owner accounts.Account, domain, startedBy string, commitOf func(context.Context) (string, error)) (int64, error) {
	var number int64
	err := service.alone(ctx, func(ctx context.Context) error {
		deployment, found, err := service.Of(ctx, domain)
		if err != nil {
			return err
		}
		if !found || deployment.Username != owner.Username {
			return accounts.ErrNotAllowed
		}
		commit, err := commitOf(ctx)
		if err != nil {
			return err
		}
		if err := service.CheckNotKeptOut(ctx, owner.Username); err != nil {
			return err
		}
		ofAccount, onServer, err := service.runningCounts(ctx, owner.Username)
		if err != nil {
			return err
		}
		if ofAccount >= maxRunningPerAccount || onServer >= maxRunning {
			return ErrBusy
		}
		run := Run{Domain: domain, Commit: commit, Started: service.now(), StartedBy: startedBy, Result: Running}
		if run.Number, err = service.insertRun(ctx, run); err != nil {
			return err
		}
		number = run.Number
		service.running.Add(1)
		go service.runInBackground(ctx, deployment, run)
		return nil
	})
	return number, err
}

// runInBackground has the root service run the deployment and stores how it ended.
func (service *Service) runInBackground(ctx context.Context, deployment Deployment, run Run) {
	defer service.running.Done()
	fields := rootapi.DeployFields{
		Username: deployment.Username, Domain: deployment.Domain, Repository: deployment.Repository,
		Branch: deployment.Branch, Commit: run.Commit, Script: deployment.Script,
	}
	result, output, err := service.rootService.Deploy(ctx, fields)
	if err != nil {
		log.Printf("deployment %d of %s: %v", run.Number, run.Domain, err)
	}
	run = endOf(run, result, output, err)
	run.Took = service.now().Sub(run.Started)
	if err := service.storeEnd(ctx, run); err != nil {
		log.Print(err)
	}
}

// endOf is how a deployment ended, from the root service's answer: its result, or the root
// service's output and a sentence about a refusal.
func endOf(run Run, result rootapi.DeployResult, output []string, err error) Run {
	if err != nil {
		run.Result = Failed
		run.Output = deployrules.KeepOutput(strings.Join(append(output, sentenceFor(err)), "\n") + "\n")
		return run
	}
	run.Result = Failed
	if result.EndedWell {
		run.Result = EndedWell
	}
	if result.Commit != "" {
		run.Commit = result.Commit
	}
	run.Message = result.Message
	run.Output = result.Output
	return run
}

// sentenceFor is what the output says about a deployment the root service did not run.
func sentenceFor(err error) string {
	var refused *rootapi.RefusedError
	if !errors.As(err, &refused) {
		return "The panel did not hear back from the root service."
	}
	switch refused.Reason {
	case rootapi.CodeBusy:
		return "Another deployment of this account was still running."
	case rootapi.CodeMissing:
		return "The git server is not in Source control any more, or the deploy key is gone; make a new key."
	case rootapi.CodeUnreachable:
		return "git is not installed on this server."
	}
	return "The root service did not accept the deployment."
}

// FailRunning is for the start of the panel: every deployment that still reads "running" lost
// the panel that waited for it, and reads "failed".
func (service *Service) FailRunning(ctx context.Context) error {
	const statement = "UPDATE deployment_runs SET result = ?, output = output || ? WHERE result = ?"
	if _, err := service.database.ExecContext(ctx, statement, Failed, restartedLine+"\n", Running); err != nil {
		return fmt.Errorf("end the deployments that ran when the panel stopped: %w", err)
	}
	return nil
}

// Wait returns when every deployment that was started has its end stored.
func (service *Service) Wait() {
	service.running.Wait()
}

// CheckNotKeptOut refuses, with accounts.ErrNotAllowed, a deployment of an account that is kept
// out.
func (service *Service) CheckNotKeptOut(ctx context.Context, username string) error {
	account, found, err := service.accounts.Account(ctx, username)
	if err != nil {
		return err
	}
	if !found {
		return accounts.ErrNotAllowed
	}
	creator, err := service.accounts.Creator(ctx, account)
	if err != nil {
		return err
	}
	if accounts.KeptOut(account, creator) {
		return accounts.ErrNotAllowed
	}
	return nil
}
