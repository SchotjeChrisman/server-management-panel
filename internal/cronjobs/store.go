package cronjobs

import (
	"context"
	"fmt"
)

// Of lists the cron jobs of an account in the order they were added.
func (service *Service) Of(ctx context.Context, username string) ([]Job, error) {
	const query = "SELECT number, minute, hour, day, month, weekday, command FROM cron_jobs WHERE username = ? ORDER BY number"
	rows, err := service.database.QueryContext(ctx, query, username)
	if err != nil {
		return nil, fmt.Errorf("read the cron jobs of %s: %w", username, err)
	}
	defer rows.Close()

	var jobs []Job
	for rows.Next() {
		var job Job
		if err := rows.Scan(&job.Number, &job.Minute, &job.Hour, &job.Day, &job.Month, &job.Weekday, &job.Command); err != nil {
			return nil, fmt.Errorf("read a cron job of %s: %w", username, err)
		}
		jobs = append(jobs, job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the cron jobs of %s: %w", username, err)
	}
	return jobs, nil
}

// withJobs returns the usernames of the accounts that have a cron job.
func (service *Service) withJobs(ctx context.Context) (map[string]bool, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT DISTINCT username FROM cron_jobs")
	if err != nil {
		return nil, fmt.Errorf("read who has cron jobs: %w", err)
	}
	defer rows.Close()

	usernames := map[string]bool{}
	for rows.Next() {
		var username string
		if err := rows.Scan(&username); err != nil {
			return nil, fmt.Errorf("read who has cron jobs: %w", err)
		}
		usernames[username] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read who has cron jobs: %w", err)
	}
	return usernames, nil
}

func (service *Service) insert(ctx context.Context, username string, job Job) error {
	const statement = `INSERT INTO cron_jobs (username, minute, hour, day, month, weekday, command, added)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`
	_, err := service.database.ExecContext(ctx, statement,
		username, job.Minute, job.Hour, job.Day, job.Month, job.Weekday, job.Command, service.now().UnixNano())
	if err != nil {
		return fmt.Errorf("store a cron job of %s: %w", username, err)
	}
	return nil
}

// remove removes the rows of these jobs of an account, all or none.
func (service *Service) remove(ctx context.Context, username string, numbers []int64) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("delete cron jobs of %s: %w", username, err)
	}
	defer transaction.Rollback()
	for _, number := range numbers {
		if _, err := transaction.ExecContext(ctx, "DELETE FROM cron_jobs WHERE number = ? AND username = ?", number, username); err != nil {
			return fmt.Errorf("delete cron jobs of %s: %w", username, err)
		}
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("delete cron jobs of %s: %w", username, err)
	}
	return nil
}
