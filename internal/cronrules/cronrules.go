// Package cronrules holds the rules of a cron job, five time fields and a command, and writes
// the crontab of an account from its jobs. The web part checks what a person typed with these
// functions, and the root service checks every job of a request with the same ones again before
// it hands the file to crontab. All of them are pure, and the package uses nothing of the panel.
//
// The rules are there so that what is typed stays one job on one line of the file: a time field
// holds digits, "*", ",", "-" and "/" and nothing else, and a command holds printable ASCII and
// no line break. An error is a sentence to show at the field.
package cronrules

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// MaxJobs is how many cron jobs an account has at most.
const MaxJobs = 50

const (
	maxFieldBytes = 100
	// maxItems is how many numbers and ranges a time field joins by commas at most.
	maxItems        = 20
	maxCommandBytes = 500
)

// Job is one cron job: when it runs, in the five fields of a crontab line, and what it runs.
type Job struct {
	Minute  string
	Hour    string
	Day     string
	Month   string
	Weekday string
	Command string
}

var (
	ErrTooManyJobs   = fmt.Errorf("An account has at most %d cron jobs.", MaxJobs)
	ErrInListAlready = errors.New("This job is in the list already.")

	errFieldTooLong      = fmt.Errorf("Use at most %d characters.", maxFieldBytes)
	errNoCommand         = errors.New("Give the command to run.")
	errCommandCharacters = errors.New("Use letters, digits, spaces and punctuation of ASCII only, on one line.")
	errCommandSpaces     = errors.New("Leave out the spaces at the beginning and the end.")
	// cron turns "\%" into "%" and has no way to hand on a "%" behind a backslash.
	errBackslashPercent = errors.New("Write % without a backslash in front of it.")
	errCommandTooLong   = fmt.Errorf("A command is at most %d characters; a %% counts as two.", maxCommandBytes)
)

// timeField is one of the five time fields: the numbers it takes.
type timeField struct {
	lowest, highest int
}

var (
	minute  = timeField{lowest: 0, highest: 59}
	hour    = timeField{lowest: 0, highest: 23}
	day     = timeField{lowest: 1, highest: 31}
	month   = timeField{lowest: 1, highest: 12}
	weekday = timeField{lowest: 0, highest: 7}
)

// The rules of the five time fields, each as check says with the numbers of its field.

func CheckMinute(text string) error  { return minute.check(text) }
func CheckHour(text string) error    { return hour.check(text) }
func CheckDay(text string) error     { return day.check(text) }
func CheckMonth(text string) error   { return month.check(text) }
func CheckWeekday(text string) error { return weekday.check(text) }

// check is the rule of a time field: "*", or "*/<step>", or one to twenty items joined by
// commas, an item being a number, a range "<low>-<high>" with low not above high, or such a
// range with "/<step>". No names of months or days, no "@daily", no spaces.
func (field timeField) check(text string) error {
	if len(text) > maxFieldBytes {
		return errFieldTooLong
	}
	if !field.isValid(text) {
		return fmt.Errorf("Use *, */<step>, or up to %d numbers from %d to %d and ranges such as 1-5 or 1-5/2, separated by commas.",
			maxItems, field.lowest, field.highest)
	}
	return nil
}

func (field timeField) isValid(text string) bool {
	if text == "*" {
		return true
	}
	if step, isStepOfAll := strings.CutPrefix(text, "*/"); isStepOfAll {
		return field.isStep(step)
	}
	items := strings.Split(text, ",")
	if len(items) > maxItems {
		return false
	}
	for _, item := range items {
		if !field.isItem(item) {
			return false
		}
	}
	return true
}

func (field timeField) isItem(item string) bool {
	span, step, hasStep := strings.Cut(item, "/")
	low, high, isRange := strings.Cut(span, "-")
	if !isRange {
		return !hasStep && field.isNumber(low)
	}
	if hasStep && !field.isStep(step) {
		return false
	}
	lowNumber, isLowNumber := field.number(low)
	highNumber, isHighNumber := field.number(high)
	return isLowNumber && isHighNumber && lowNumber <= highNumber
}

func (field timeField) isNumber(text string) bool {
	_, isNumber := field.number(text)
	return isNumber
}

// number reads decimal digits without a sign that make a number of the field.
func (field timeField) number(text string) (int, bool) {
	value, isNumber := digits(text)
	return value, isNumber && value >= field.lowest && value <= field.highest
}

// isStep says whether the text is a step of the field: 1 up to its highest number.
func (field timeField) isStep(text string) bool {
	value, isNumber := digits(text)
	return isNumber && value >= 1 && value <= field.highest
}

// digits reads one or more decimal digits and nothing else; one too large for an int is none.
func digits(text string) (int, bool) {
	if text == "" || strings.ContainsFunc(text, func(character rune) bool { return character < '0' || character > '9' }) {
		return 0, false
	}
	value, err := strconv.Atoi(text)
	return value, err == nil
}

// CheckCommand is the rule of a command: 1 to 500 bytes as it is written into the file, each
// from 0x20 to 0x7E, neither beginning nor ending with a space, and no "%" directly after a "\".
// What is typed is what /bin/sh gets.
func CheckCommand(command string) error {
	if command == "" {
		return errNoCommand
	}
	if strings.ContainsFunc(command, func(character rune) bool { return character < 0x20 || character > 0x7e }) {
		return errCommandCharacters
	}
	if strings.HasPrefix(command, " ") || strings.HasSuffix(command, " ") {
		return errCommandSpaces
	}
	if strings.Contains(command, `\%`) {
		return errBackslashPercent
	}
	if len(written(command)) > maxCommandBytes {
		return errCommandTooLong
	}
	return nil
}

// written is the command as the crontab holds it. cron ends a command at its first "%" and
// hands the rest to it as input, so every "%" is written as "\%", which cron turns back into "%".
func written(command string) string {
	return strings.ReplaceAll(command, "%", `\%`)
}

// CheckJob checks every field of a job by its rule. The error names the field.
func CheckJob(job Job) error {
	checks := []struct {
		name string
		err  error
	}{
		{"minute", CheckMinute(job.Minute)},
		{"hour", CheckHour(job.Hour)},
		{"day", CheckDay(job.Day)},
		{"month", CheckMonth(job.Month)},
		{"weekday", CheckWeekday(job.Weekday)},
		{"command", CheckCommand(job.Command)},
	}
	for _, check := range checks {
		if check.err != nil {
			return fmt.Errorf("%s: %w", check.name, check.err)
		}
	}
	return nil
}

// CheckJobs checks the jobs of one crontab: 1 to MaxJobs, each by its rules, none twice.
func CheckJobs(jobs []Job) error {
	if len(jobs) == 0 {
		return errors.New("a crontab has at least one job")
	}
	if len(jobs) > MaxJobs {
		return ErrTooManyJobs
	}
	for position, job := range jobs {
		if err := CheckJob(job); err != nil {
			return err
		}
		if slices.Contains(jobs[:position], job) {
			return ErrInListAlready
		}
	}
	return nil
}

// crontabHeader is what every crontab the panel writes begins with. MAILTO="" has cron mail
// nothing; a job that wants a log writes one.
const crontabHeader = "# Written by the server panel. A change made by hand is overwritten.\nMAILTO=\"\"\n"

// Crontab is the file of an account with these jobs, which passed CheckJobs: the header, then a
// line per job with single spaces between the five fields and the command.
func Crontab(jobs []Job) string {
	var file strings.Builder
	file.WriteString(crontabHeader)
	for _, job := range jobs {
		fields := []string{job.Minute, job.Hour, job.Day, job.Month, job.Weekday, written(job.Command)}
		file.WriteString(strings.Join(fields, " ") + "\n")
	}
	return file.String()
}
