package rootapi

import "context"

// The cron operations write and remove the crontab of an account. Every rule of a job is package
// cronrules'. One of them that is not done answers with a code alone in Error and the reason in
// Output, as the database operations do: CodeInvalid, CodeUnreachable when cron is not
// installed, and CodeFailed when crontab did not take the file, which then leaves the crontab
// that was installed.

// CronJob is one job of a crontab. It has the fields of cronrules.Job, so either converts to the
// other.
type CronJob struct {
	Minute  string `json:"minute"`
	Hour    string `json:"hour"`
	Day     string `json:"day"`
	Month   string `json:"month"`
	Weekday string `json:"weekday"`
	Command string `json:"command"`
}

// CrontabFields are the fields of write_crontab: every job of the account.
type CrontabFields struct {
	Username string    `json:"username"`
	Jobs     []CronJob `json:"jobs"`
}

// WriteCrontab writes the crontab of an account whole from its jobs.
func (client Client) WriteCrontab(ctx context.Context, fields CrontabFields) ([]string, error) {
	return client.change(ctx, WriteCrontab, fields)
}

// RemoveCrontab removes the crontab of an account; one that is not there is no error, and
// neither is a cron that is not installed.
func (client Client) RemoveCrontab(ctx context.Context, fields UserFields) ([]string, error) {
	return client.change(ctx, RemoveCrontab, fields)
}
