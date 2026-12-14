package web

import (
	"context"
	"net/url"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/cronjobs"
	"serverpanel/internal/cronrules"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds Cron jobs of User level (135). The drawing puts the page under a domain, but a
// system user has one list of cron jobs, so the page shows the account's one list under each of
// its domains.

// cronTimeFields are the five boxes of a job's time in the order of a crontab line, each with
// what the form holds on its first view.
var cronTimeFields = []struct {
	name, label, first string
}{
	{cronjobs.FieldMinute, "Minute", "0"},
	{cronjobs.FieldHour, "Hour", "0"},
	{cronjobs.FieldDay, "Day", "*"},
	{cronjobs.FieldMonth, "Month", "*"},
	{cronjobs.FieldWeekday, "Weekday", "*"},
}

// The add form is one row of nine parts: the five time boxes one part each, the command three,
// the button one.
const (
	cronFormColumns = 9
	cronCommandSpan = 3
)

var cronJobsPage = rowsPage{
	name:       "Cron jobs",
	segment:    "cron-jobs",
	addSegment: "add",
	describe: func(domain sites.Domain) string {
		return "An asterisk means every one, commas separate several values, and weekday 0 or 7 is Sunday. Jobs run as " + domain.Username + "."
	},
	form: func(actor accounts.Account, domain sites.Domain, typed url.Values) SiteRows {
		var fields []Field
		for _, timeField := range cronTimeFields {
			value := typed.Get(timeField.name)
			if typed == nil {
				value = timeField.first
			}
			fields = append(fields, Field{
				Kind: Text, Name: timeField.name, Label: timeField.label, Value: value, Required: true, IsCode: true, Autocomplete: "off",
			})
		}
		fields = append(fields, Field{
			Kind: Text, Name: cronjobs.FieldCommand, Label: "Command", Value: typed.Get(cronjobs.FieldCommand),
			Placeholder: "/home/" + domain.Username + "/cgi-bin/updater.cgi", Required: true, IsCode: true, Autocomplete: "off", Span: cronCommandSpan,
		})
		return SiteRows{HasLabels: true, Add: Form{Columns: cronFormColumns, Submit: "Add", Fields: fields}}
	},
	table: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain) (Table, error) {
		jobs, err := site.cronJobs.Of(ctx, domain.Username)
		if err != nil {
			return Table{}, err
		}
		table := Table{Columns: []Column{{Title: "Minute"}, {Title: "Hour"}, {Title: "Day"}, {Title: "Month"}, {Title: "Weekday"}, {Title: "Command"}}}
		for _, job := range jobs {
			table.Rows = append(table.Rows, Row{Key: strconv.FormatInt(job.Number, 10), Cells: []Cell{
				{Text: job.Minute}, {Text: job.Hour}, {Text: job.Day}, {Text: job.Month}, {Text: job.Weekday}, {Text: job.Command},
			}})
		}
		return table, nil
	},
	add: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, form url.Values, watcher steps.Watcher) (notice string, err error) {
		job := cronrules.Job{
			Minute: form.Get(cronjobs.FieldMinute), Hour: form.Get(cronjobs.FieldHour), Day: form.Get(cronjobs.FieldDay),
			Month: form.Get(cronjobs.FieldMonth), Weekday: form.Get(cronjobs.FieldWeekday), Command: form.Get(cronjobs.FieldCommand),
		}
		return "", site.cronJobs.Add(ctx, actor, job)
	},
	remove: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, ticked []string, form url.Values, watcher steps.Watcher) (notice string, err error) {
		return "", site.cronJobs.Delete(ctx, actor, ticked)
	},
	noticeAdded:   noticeCronJobAdded,
	noticeDeleted: noticeCronJobsDeleted,
}
