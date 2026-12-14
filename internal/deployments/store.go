package deployments

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/deployrules"
)

// Of returns the deployment of a domain; found is false before its repository is set.
func (service *Service) Of(ctx context.Context, domain string) (deployment Deployment, found bool, err error) {
	const query = "SELECT domain, username, repository, branch, script, public_key FROM deployments WHERE domain = ?"
	err = service.database.QueryRowContext(ctx, query, domain).Scan(
		&deployment.Domain, &deployment.Username, &deployment.Repository, &deployment.Branch, &deployment.Script, &deployment.PublicKey)
	if errors.Is(err, sql.ErrNoRows) {
		return Deployment{}, false, nil
	}
	if err != nil {
		return Deployment{}, false, fmt.Errorf("read the deployment of %s: %w", domain, err)
	}
	return deployment, true, nil
}

// all returns every deployment, in the order of the domains.
func (service *Service) all(ctx context.Context) ([]Deployment, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT domain, username, repository, branch, script, public_key FROM deployments ORDER BY domain")
	if err != nil {
		return nil, fmt.Errorf("read the deployments: %w", err)
	}
	defer rows.Close()

	var deployments []Deployment
	for rows.Next() {
		var deployment Deployment
		if err := rows.Scan(&deployment.Domain, &deployment.Username, &deployment.Repository, &deployment.Branch, &deployment.Script, &deployment.PublicKey); err != nil {
			return nil, fmt.Errorf("read a deployment: %w", err)
		}
		deployments = append(deployments, deployment)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the deployments: %w", err)
	}
	return deployments, nil
}

// Uses counts, for each git server, the sites that deploy from it.
func (service *Service) Uses(ctx context.Context) (map[deployrules.Place]int, error) {
	deployments, err := service.all(ctx)
	if err != nil {
		return nil, err
	}
	uses := map[deployrules.Place]int{}
	for _, deployment := range deployments {
		// The address passed the rule when it was stored.
		address, err := deployrules.ParseAddress(deployment.Repository)
		if err != nil {
			return nil, fmt.Errorf("read the repository of %s: %w", deployment.Domain, err)
		}
		uses[address.Place]++
	}
	return uses, nil
}

// KeyInUse is the deploy key of one domain, for "Deploy keys in use".
type KeyInUse struct {
	Domain      string
	Username    string
	Fingerprint string
}

// KeysInUse lists the deploy key of every domain with a repository, by domain.
func (service *Service) KeysInUse(ctx context.Context) ([]KeyInUse, error) {
	deployments, err := service.all(ctx)
	if err != nil {
		return nil, err
	}
	keys := make([]KeyInUse, len(deployments))
	for position, deployment := range deployments {
		key, err := deployrules.ParseDeployKey(deployment.PublicKey)
		if err != nil {
			return nil, fmt.Errorf("read the deploy key of %s: %w", deployment.Domain, err)
		}
		keys[position] = KeyInUse{Domain: deployment.Domain, Username: deployment.Username, Fingerprint: key.Fingerprint()}
	}
	return keys, nil
}

const runColumns = "number, domain, commit_id, message, started, milliseconds, result, output, started_by"

// Runs lists the history of a domain, newest first.
func (service *Service) Runs(ctx context.Context, domain string) ([]Run, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT "+runColumns+" FROM deployment_runs WHERE domain = ? ORDER BY number DESC", domain)
	if err != nil {
		return nil, fmt.Errorf("read the deployments of %s: %w", domain, err)
	}
	defer rows.Close()

	var runs []Run
	hasLive := false
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, fmt.Errorf("read a deployment of %s: %w", domain, err)
		}
		if run.Result == EndedWell && !hasLive {
			run.IsLive, hasLive = true, true
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the deployments of %s: %w", domain, err)
	}
	return runs, nil
}

// Numbered returns the deployment of a domain whose number is written as text;
// accounts.ErrNotAllowed when the domain has none of that number.
func (service *Service) Numbered(ctx context.Context, domain, text string) (Run, error) {
	runs, err := service.Runs(ctx, domain)
	if err != nil {
		return Run{}, err
	}
	for _, run := range runs {
		if strconv.FormatInt(run.Number, 10) == text {
			return run, nil
		}
	}
	return Run{}, accounts.ErrNotAllowed
}

func scanRun(rows *sql.Rows) (Run, error) {
	var run Run
	var started, milliseconds int64
	err := rows.Scan(&run.Number, &run.Domain, &run.Commit, &run.Message, &started, &milliseconds, &run.Result, &run.Output, &run.StartedBy)
	run.Started = time.Unix(0, started)
	run.Took = time.Duration(milliseconds) * time.Millisecond
	return run, err
}

// runningCounts returns how many deployments run on the server and how many of them are the
// account's.
func (service *Service) runningCounts(ctx context.Context, username string) (ofAccount, onServer int, err error) {
	const query = `SELECT count(*), coalesce(sum(deployments.username = ?), 0)
		FROM deployment_runs JOIN deployments ON deployments.domain = deployment_runs.domain WHERE result = ?`
	if err := service.database.QueryRowContext(ctx, query, username, Running).Scan(&onServer, &ofAccount); err != nil {
		return 0, 0, fmt.Errorf("count the deployments that run: %w", err)
	}
	return ofAccount, onServer, nil
}

// insertRun stores a deployment that starts and removes the oldest of the domain past the ones
// kept, in one transaction.
func (service *Service) insertRun(ctx context.Context, run Run) (int64, error) {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store a deployment of %s: %w", run.Domain, err)
	}
	defer transaction.Rollback()
	const statement = `INSERT INTO deployment_runs (domain, commit_id, message, started, milliseconds, result, output, started_by)
		VALUES (?, ?, '', ?, 0, ?, '', ?)`
	inserted, err := transaction.ExecContext(ctx, statement, run.Domain, run.Commit, run.Started.UnixNano(), Running, run.StartedBy)
	if err != nil {
		return 0, fmt.Errorf("store a deployment of %s: %w", run.Domain, err)
	}
	number, err := inserted.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store a deployment of %s: %w", run.Domain, err)
	}
	const trim = `DELETE FROM deployment_runs WHERE domain = ? AND number NOT IN
		(SELECT number FROM deployment_runs WHERE domain = ? ORDER BY number DESC LIMIT ?)`
	if _, err := transaction.ExecContext(ctx, trim, run.Domain, run.Domain, deployrules.KeptDeployments); err != nil {
		return 0, fmt.Errorf("remove old deployments of %s: %w", run.Domain, err)
	}
	if err := transaction.Commit(); err != nil {
		return 0, fmt.Errorf("store a deployment of %s: %w", run.Domain, err)
	}
	return number, nil
}

// storeEnd stores how a deployment ended. A deployment whose rows were removed meanwhile has no
// row left to change.
func (service *Service) storeEnd(ctx context.Context, run Run) error {
	const statement = "UPDATE deployment_runs SET commit_id = ?, message = ?, milliseconds = ?, result = ?, output = ? WHERE number = ?"
	_, err := service.database.ExecContext(ctx, statement, run.Commit, run.Message, run.Took.Milliseconds(), run.Result, run.Output, run.Number)
	if err != nil {
		return fmt.Errorf("store the end of deployment %d: %w", run.Number, err)
	}
	return nil
}
