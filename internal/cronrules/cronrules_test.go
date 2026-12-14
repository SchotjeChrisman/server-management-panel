package cronrules

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// fieldRule is one time field with its check and its two ends.
type fieldRule struct {
	name            string
	check           func(string) error
	lowest, highest string
	belowLowest     string
	aboveHighest    string
}

var fieldRules = []fieldRule{
	{"minute", CheckMinute, "0", "59", "", "60"},
	{"hour", CheckHour, "0", "23", "", "24"},
	{"day", CheckDay, "1", "31", "0", "32"},
	{"month", CheckMonth, "1", "12", "0", "13"},
	{"weekday", CheckWeekday, "0", "7", "", "8"},
}

// Rule: a field is *, */<step>, or 1 to 20 numbers and ranges joined by commas, each number
// within the field's ends, a range not backwards, a step from 1 to the field's highest number,
// and at most 100 bytes.
func TestTimeFields(t *testing.T) {
	for _, rule := range fieldRules {
		taken := []string{
			"*", rule.lowest, rule.highest, "*/1", "*/" + rule.highest,
			rule.lowest + "-" + rule.highest, rule.lowest + "-" + rule.highest + "/2", rule.highest + "-" + rule.highest,
			strings.Repeat(rule.highest+",", 19) + rule.highest,
		}
		for _, text := range taken {
			if err := rule.check(text); err != nil {
				t.Errorf("%s %q: got %v, want it taken", rule.name, text, err)
			}
		}
		refused := map[string]string{
			"one past the highest":            rule.aboveHighest,
			"a step of 0":                     "*/0",
			"a step above the range":          "*/" + rule.aboveHighest,
			"a step of 0 on a range":          rule.lowest + "-" + rule.highest + "/0",
			"a range that runs backwards":     rule.highest + "-" + rule.lowest,
			"21 items":                        strings.Repeat(rule.highest+",", 20) + rule.highest,
			"a number with a step":            rule.highest + "/2",
			"* in a list":                     "*," + rule.highest,
			"a name":                          "jan",
			"@daily":                          "@daily",
			"a space":                         "1, 2",
			"a tab":                           "1\t2",
			"a sign":                          "+" + rule.highest,
			"a minus":                         "-" + rule.highest,
			"nothing":                         "",
			"an empty item":                   rule.highest + ",",
			"a range without its end":         rule.lowest + "-",
			"a number too large for anything": "99999999999999999999999",
			"101 bytes":                       strings.Repeat("1", 101),
		}
		if rule.belowLowest != "" {
			refused["one below the lowest"] = rule.belowLowest
		}
		for reason, text := range refused {
			if err := rule.check(text); err == nil {
				t.Errorf("%s %q (%s): taken, want it refused", rule.name, text, reason)
			}
		}
	}
}

// Rule: a command is 1 to 500 bytes of 0x20 to 0x7E, a % counted as two, without a space at
// either end and without a % directly after a backslash.
func TestCommand(t *testing.T) {
	taken := []string{
		"a",
		strings.Repeat("a", 500),
		"wp cron event run --due-now",
		"date +%F > /home/alice1/date.log",
		`echo "a\b" 'c\\d'`,
		strings.Repeat("%", 250),
	}
	for _, command := range taken {
		if err := CheckCommand(command); err != nil {
			t.Errorf("CheckCommand(%q): got %v, want it taken", command, err)
		}
	}
	refused := map[string]string{
		"nothing":                        "",
		"501 bytes":                      strings.Repeat("a", 501),
		"251 %":                          strings.Repeat("%", 251),
		"a line feed":                    "echo a\necho b",
		"a tab":                          "echo\ta",
		"a byte of 0x7F":                 "echo a\x7f",
		"a letter outside ASCII":         "echo é",
		"a space in front":               " echo a",
		"a space at the end":             "echo a ",
		`\%`:                             `echo a\%b`,
		`\\%`:                            `echo a\\%b`,
		"a zero byte":                    "echo a\x00",
		"a carriage return":              "echo a\r",
		"a byte that is no UTF-8 at all": "echo \xff",
	}
	for reason, command := range refused {
		if err := CheckCommand(command); err == nil {
			t.Errorf("CheckCommand(%q) (%s): taken, want it refused", command, reason)
		}
	}
}

// Rule: the jobs of one crontab are 1 to 50, each by its rules, none twice.
func TestJobs(t *testing.T) {
	job := Job{Minute: "0", Hour: "4", Day: "*", Month: "*", Weekday: "0", Command: "wp db optimize"}
	fifty := make([]Job, MaxJobs)
	for position := range fifty {
		fifty[position] = job
		fifty[position].Command = strings.Repeat("a", position+1)
	}
	if err := CheckJobs(fifty); err != nil {
		t.Errorf("50 jobs: got %v, want them taken", err)
	}
	if err := CheckJobs(append(fifty, job)); !errors.Is(err, ErrTooManyJobs) {
		t.Errorf("51 jobs: got %v, want ErrTooManyJobs", err)
	}
	if err := CheckJobs(nil); err == nil {
		t.Error("no job: taken, want it refused")
	}
	if err := CheckJobs([]Job{job, job}); !errors.Is(err, ErrInListAlready) {
		t.Errorf("a job twice: got %v, want ErrInListAlready", err)
	}
	broken := job
	broken.Weekday = "8"
	if err := CheckJobs([]Job{job, broken}); err == nil || !strings.HasPrefix(err.Error(), "weekday: ") {
		t.Errorf("a job with weekday 8: got %v, want it refused at the weekday", err)
	}
}

// The file holds the header, MAILTO="", and a line per job with each % written as \%.
func TestCrontab(t *testing.T) {
	file := Crontab([]Job{
		{Minute: "*/5", Hour: "*", Day: "*", Month: "*", Weekday: "*", Command: "wp cron event run --due-now"},
		{Minute: "0", Hour: "4", Day: "*", Month: "*", Weekday: "0", Command: "wp db optimize"},
		{Minute: "30", Hour: "2", Day: "1,15", Month: "1-12/3", Weekday: "1-5", Command: "date +%F > /home/alice1/backup-%Y.log"},
	})
	want, err := os.ReadFile("testdata/crontab.golden")
	if err != nil {
		t.Fatal(err)
	}
	if file != string(want) {
		t.Errorf("the crontab is\n%s\nwant\n%s", file, want)
	}
}
