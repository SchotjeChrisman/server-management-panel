// Package monitorrules holds the rules of monitoring that both programs use: a process's two
// numbers, a queued message's number, a sign-in name that may be kept, the fields of a site check
// and of an alert rule, the periods of a chart, and the numbers that act. The web part checks
// what a person typed with these functions, and the root service checks every field of a request
// with the same ones again before it touches anything. All of them are pure, and the package uses
// nothing of the panel but the earlier rule packages. An error is a sentence to show at the
// field.
package monitorrules

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

// LookSeconds is the time from one look to the next; a look starts at the start of a minute.
const LookSeconds = 60

// How long rows are kept. Older rows go with the count at 00:10.
const (
	ServerMinutesKeptDays = 7
	ServerHoursKeptDays   = 400
	// AccountMinutesKeptHours also holds for a check's runs: their pages show 24 hours.
	AccountMinutesKeptHours = 24
	// DayRowsKeptDays holds for the day rows of accounts, sites and file systems, ended outages,
	// and resolved alerts with their events.
	DayRowsKeptDays = 400
	// EventsKeptDays holds for the rows of events and of the panel's sign-ins.
	EventsKeptDays       = 30
	MailArrivalsKeptDays = 5
)

// Caps.
const (
	MaxAdminChecks             = 100
	MaxChecksPerDomain         = 5
	MaxRunningChecks           = 20
	MaxRunningUserChecks       = 10
	MaxRunningChecksPerAccount = 2
	// MaxTestsPerAccount "Test now" runs are allowed to one account in TestWindowSeconds, one at
	// a moment.
	MaxTestsPerAccount = 10
	TestWindowSeconds  = 600
	MaxAlertRules      = 50
	// MaxTickedRows is the most rows one "Send now", "Delete selected", "Renew selected", "Block"
	// or "Unblock" takes.
	MaxTickedRows = 20
	// MaxListedProcesses is the most processes one read lists; all are counted.
	MaxListedProcesses = 5000
	MaxListedMessages  = 2000
	MaxDisks           = 16
)

// The numbers that act.
const (
	// SlowQuerySeconds is what MariaDB's long_query_time is set to.
	SlowQuerySeconds = 2
	// MaxMailsPerDay counts the recipients an account sent to since midnight.
	MaxMailsPerDay = 1000
	// MaxServiceStarts starts by the panel are allowed to one unit in ServiceStartWindowSeconds.
	MaxServiceStarts          = 3
	ServiceStartWindowSeconds = 3600
	// A busy process used BusyProcessPercent or more of one core in each of BusyProcessLooks
	// looks in a row.
	BusyProcessPercent = 90
	BusyProcessLooks   = 10
	// LittleTimeLeftDays is the number of days below which a certificate has little time left.
	LittleTimeLeftDays = 14
	// FullSoonDays is the number of days below which a file system is full soon at the pace it
	// grows.
	FullSoonDays = 14
	// A day of a check or a service is yellow with less than RedDaySecondsDown seconds down and
	// red with that many or more.
	RedDaySecondsDown = 300
	// An admin gets at most MaxNotificationsPerHour notifications an hour through one channel,
	// and beside them at most MaxCriticalOpeningsPerHour openings of critical alerts.
	MaxNotificationsPerHour    = 20
	MaxCriticalOpeningsPerHour = 20
	// MaxWaitingAlertNotifications is the most alert notifications that wait to be sent and are
	// not the opening of a critical alert.
	MaxWaitingAlertNotifications = 64
	// MaxUserCheckMailsPerHour is for all users together.
	MaxUserCheckMailsPerHour = 100
	// MaxCheckMailsPerDay is for one check of a user.
	MaxCheckMailsPerDay = 6
	// QuietSecondsAfterStart is the time after panel-web started in which the look starts no
	// service and begins no outage.
	QuietSecondsAfterStart = 120
	// ClockTicksPerSecond is the kernel's clock tick (getconf CLK_TCK).
	ClockTicksPerSecond = 100
	// PHPWorkersPerPool is the pm.max_children of every domain's PHP pool (milestone 3's pool
	// file).
	PHPWorkersPerPool = 5
)

const (
	digits           = "0123456789"
	lowerCaseLetters = "abcdefghijklmnopqrstuvwxyz"
	upperCaseLetters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
)

var errNotOffered = errors.New("Choose one of the choices offered.")

func hasOnly(text, allowed string) bool {
	return !strings.ContainsFunc(text, func(character rune) bool { return !strings.ContainsRune(allowed, character) })
}

// parseWhole reads a whole number in decimal digits without sign, space or leading zero that
// fits an int64.
func parseWhole(text string) (int64, bool) {
	if text == "" || !hasOnly(text, digits) || (len(text) > 1 && text[0] == '0') {
		return 0, false
	}
	number, err := strconv.ParseInt(text, 10, 64)
	return number, err == nil
}

// parseOffered reads a whole number that must be one of a fixed list, as a select offers them.
func parseOffered(text string, offered []int) (int, error) {
	number, isWhole := parseWhole(text)
	if !isWhole || !slices.Contains(offered, int(number)) {
		return 0, errNotOffered
	}
	return int(number), nil
}

// parseInRange reads a whole number from lowest to highest.
func parseInRange(text string, lowest, highest int, refusal error) (int, error) {
	number, isWhole := parseWhole(text)
	if !isWhole || number < int64(lowest) || number > int64(highest) {
		return 0, refusal
	}
	return int(number), nil
}
