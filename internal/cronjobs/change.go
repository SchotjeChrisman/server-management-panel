package cronjobs

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/cronrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// maxTicked is how many jobs one delete names at most; an account has no more than
// cronrules.MaxJobs, so a request that names more was not made by the page.
const maxTicked = 100

// Add handles "Add" of Cron jobs: a job of the account, written into its crontab with every job
// it has, and then stored. There is no edit; a job is deleted and added again.
func (service *Service) Add(ctx context.Context, owner accounts.Account, job cronrules.Job) error {
	if err := checkFields(job); err != nil {
		return err
	}
	return service.alone(ctx, func(ctx context.Context) error {
		if err := service.checkNotKeptOut(ctx, owner.Username); err != nil {
			return err
		}
		jobs, err := service.Of(ctx, owner.Username)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(jobs, func(row Job) bool { return row.Job == job }) {
			return refusedAt("", cronrules.ErrInListAlready)
		}
		if len(jobs) >= cronrules.MaxJobs {
			return refusedAt("", cronrules.ErrTooManyJobs)
		}
		if err := run(ctx, nil, service.crontab(owner.Username, append(jobs, Job{Job: job}))); err != nil {
			return err
		}
		return service.insert(ctx, owner.Username, Job{Job: job})
	})
}

// checkFields checks each field of a new job by its rule, and refuses the first that breaks it
// at that field.
func checkFields(job cronrules.Job) error {
	checks := []struct {
		field string
		err   error
	}{
		{FieldMinute, cronrules.CheckMinute(job.Minute)},
		{FieldHour, cronrules.CheckHour(job.Hour)},
		{FieldDay, cronrules.CheckDay(job.Day)},
		{FieldMonth, cronrules.CheckMonth(job.Month)},
		{FieldWeekday, cronrules.CheckWeekday(job.Weekday)},
		{FieldCommand, cronrules.CheckCommand(job.Command)},
	}
	for _, check := range checks {
		if check.err != nil {
			return refusedAt(check.field, check.err)
		}
	}
	return nil
}

func refusedAt(field string, err error) error {
	return &accounts.FieldError{Field: field, Message: err.Error()}
}

// Delete handles "Delete selected" of Cron jobs: ticked are the numbers of the rows. Each must be
// a job of the account, or nothing is deleted. The crontab is written with the jobs that stay,
// or removed when none does, and then the rows go.
func (service *Service) Delete(ctx context.Context, owner accounts.Account, ticked []string) error {
	if len(ticked) > maxTicked {
		return accounts.ErrNotAllowed
	}
	return service.alone(ctx, func(ctx context.Context) error {
		if err := service.checkNotKeptOut(ctx, owner.Username); err != nil {
			return err
		}
		jobs, err := service.Of(ctx, owner.Username)
		if err != nil {
			return err
		}
		numbers, err := numbersOfOwn(jobs, ticked)
		if err != nil {
			return err
		}
		staying := slices.DeleteFunc(jobs, func(job Job) bool { return slices.Contains(numbers, job.Number) })
		if err := run(ctx, nil, service.crontab(owner.Username, staying)); err != nil {
			return err
		}
		return service.remove(ctx, owner.Username, numbers)
	})
}

// numbersOfOwn returns the numbers the ticked rows name, each of which must be written exactly
// as the number of one of these jobs.
func numbersOfOwn(jobs []Job, ticked []string) ([]int64, error) {
	numbers := make([]int64, len(ticked))
	for position, text := range ticked {
		index := slices.IndexFunc(jobs, func(job Job) bool { return strconv.FormatInt(job.Number, 10) == text })
		if index < 0 {
			return nil, accounts.ErrNotAllowed
		}
		numbers[position] = jobs[index].Number
	}
	return numbers, nil
}

// checkNotKeptOut refuses a change for an account that is kept out: it has no crontab, and none
// is written for it until it is let in again.
func (service *Service) checkNotKeptOut(ctx context.Context, username string) error {
	account, found, err := service.accounts.Account(ctx, username)
	if err != nil {
		return err
	}
	if !found {
		return accounts.ErrNotAllowed
	}
	isKeptOut, err := service.isKeptOut(ctx, account)
	if err != nil {
		return err
	}
	if isKeptOut {
		return accounts.ErrNotAllowed
	}
	return nil
}

func (service *Service) isKeptOut(ctx context.Context, account accounts.Account) (bool, error) {
	creator, err := service.accounts.Creator(ctx, account)
	if err != nil {
		return false, err
	}
	return accounts.KeptOut(account, creator), nil
}

// crontab is the step that brings the crontab of an account in step with these jobs: written
// whole from them, or removed when there are none.
func (service *Service) crontab(username string, jobs []Job) steps.Step {
	if len(jobs) == 0 {
		return service.removeCrontab(username)
	}
	fields := rootapi.CrontabFields{Username: username, Jobs: make([]rootapi.CronJob, len(jobs))}
	for position, job := range jobs {
		fields.Jobs[position] = rootapi.CronJob(job.Job)
	}
	return steps.Step{Phrase: "Write cron jobs of " + username, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.WriteCrontab(ctx, fields)
	}}
}

func (service *Service) removeCrontab(username string) steps.Step {
	fields := rootapi.UserFields{Username: username}
	return steps.Step{Phrase: "Remove cron jobs of " + username, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.RemoveCrontab(ctx, fields)
	}}
}

// run runs the steps of one job as sites runs its own. A step the root service refused gets the
// page's sentence for the code it was refused with.
func run(ctx context.Context, watcher steps.Watcher, list ...steps.Step) error {
	err := sites.RunSteps(ctx, watcher, "", list...)
	var failed *sites.FailedError
	var refused *rootapi.RefusedError
	if errors.As(err, &failed) && errors.As(err, &refused) {
		failed.Reason = sentenceFor(refused.Reason)
	}
	return err
}

// sentenceFor is what the page says about a step the root service refused with this code.
func sentenceFor(code string) string {
	switch code {
	case rootapi.CodeUnreachable:
		return "cron is not installed on this server."
	case rootapi.CodeFailed:
		return "cron did not take the list of jobs, and runs the jobs it had before."
	}
	return "The root service did not accept the jobs."
}
