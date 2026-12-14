package backups

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
)

// Job returns the last long job of the account; found is false before its first.
func (service *Service) Job(ctx context.Context, username string) (job Job, found bool, err error) {
	const query = "SELECT kind, state, started, ended, file, result FROM account_jobs WHERE username = ?"
	var started, ended int64
	var result string
	err = service.database.QueryRowContext(ctx, query, username).Scan(&job.Kind, &job.State, &started, &ended, &job.File, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, fmt.Errorf("read the last long job of %s: %w", username, err)
	}
	if err := json.Unmarshal([]byte(result), &job.Result); err != nil {
		return Job{}, false, fmt.Errorf("read the result of the last long job of %s: %w", username, err)
	}
	job.Started, job.Ended = time.Unix(0, started), time.Unix(0, ended)
	return job, true, nil
}

// storeJob writes the account's row, in place of the one it had.
func (service *Service) storeJob(ctx context.Context, username string, job Job) error {
	result, err := json.Marshal(job.Result)
	if err != nil {
		return err
	}
	const statement = `INSERT INTO account_jobs (username, kind, state, started, ended, file, result) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (username) DO UPDATE SET kind = excluded.kind, state = excluded.state, started = excluded.started,
		ended = excluded.ended, file = excluded.file, result = excluded.result`
	_, err = service.database.ExecContext(context.WithoutCancel(ctx), statement,
		username, job.Kind, job.State, job.Started.UnixNano(), job.Ended.UnixNano(), job.File, string(result))
	if err != nil {
		return fmt.Errorf("write the last long job of %s: %w", username, err)
	}
	return nil
}

// restartedProblem is the problem of a job that read "running" when the panel started.
const restartedProblem = "The panel was restarted."

// FailRunning is for the start of the panel: a job that still reads "running" lost the panel
// that waited for it, and reads "failed".
func (service *Service) FailRunning(ctx context.Context) error {
	result, err := json.Marshal(Result{Problem: restartedProblem})
	if err != nil {
		return err
	}
	const statement = "UPDATE account_jobs SET state = ?, ended = ?, result = ? WHERE state = ?"
	if _, err := service.database.ExecContext(ctx, statement, Failed, service.now().UnixNano(), string(result), Running); err != nil {
		return fmt.Errorf("end the long jobs that ran when the panel stopped: %w", err)
	}
	return nil
}
