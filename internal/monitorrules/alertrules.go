package monitorrules

import (
	"errors"
	"slices"
	"strings"
)

// Watch is what an alert rule watches.
type Watch string

// The watches an admin's rule may have, in the order the form offers them.
const (
	WatchLoad          Watch = "load"
	WatchProcessor     Watch = "processor"
	WatchMemory        Watch = "memory"
	WatchSwap          Watch = "swap"
	WatchFileSystem    Watch = "file_system"
	WatchMailQueue     Watch = "mail_queue"
	WatchFailedSignIns Watch = "failed_sign_ins"
	WatchService       Watch = "service"
	WatchBackups       Watch = "backups"
)

// The watches only seeded rules have; their sentence is fixed and their numbers are constants.
const (
	WatchDiskFullSoon Watch = "disk_full_soon"
	WatchDiskHealth   Watch = "disk_health"
	WatchSiteCheck    Watch = "site_check"
	WatchCertificate  Watch = "certificate"
	WatchUpdates      Watch = "updates"
)

// FormWatches are the watches of an admin's rule, in the order the form offers them.
var FormWatches = []Watch{
	WatchLoad, WatchProcessor, WatchMemory, WatchSwap, WatchFileSystem, WatchMailQueue,
	WatchFailedSignIns, WatchService, WatchBackups,
}

// Comparison is how a rule compares its watch with its value.
type Comparison string

const (
	ComparisonAbove      Comparison = "above"
	ComparisonBelow      Comparison = "below"
	ComparisonNotRunning Comparison = "not_running"
)

// Severity is how bad an alert of a rule is.
type Severity string

const (
	SeverityWarning  Severity = "warning"
	SeverityCritical Severity = "critical"
)

// IsKnown says whether a severity is one of the two.
func (severity Severity) IsKnown() bool {
	return severity == SeverityWarning || severity == SeverityCritical
}

// The offered choices of a rule's form and of the heartbeat.
var (
	// ForAtLeastMinutes are "At once" and the minutes of "For at least".
	ForAtLeastMinutes = []int{0, 1, 5, 10, 15, 30, 60}
	// RemindSeconds are Never, Every hour, Every 6 hours and Every day.
	RemindSeconds = []int{0, 3600, 21600, 86400}
	// HeartbeatEverySeconds are Minute, 5 minutes and 15 minutes.
	HeartbeatEverySeconds = []int{60, 300, 900}
)

// HundredthsPerUnit is the scale a share and the load are stored at: a share in hundredths of a
// per cent, the load in hundredths.
const HundredthsPerUnit = 100

// valueRule is what one watch compares with: its comparisons, and its value as typed (whole, or
// with up to that many decimals), how many stored units one typed unit is (0 for no value), and
// its range in the stored unit.
type valueRule struct {
	comparisons []Comparison
	decimals    int
	scale       int64
	lowest      int64
	highest     int64
	refusal     error
}

var (
	aboveOrBelow = []Comparison{ComparisonAbove, ComparisonBelow}
	aboveOnly    = []Comparison{ComparisonAbove}
	errNoPercent = errors.New("Give a whole per cent from 1 to 100.")
	percentValue = valueRule{
		comparisons: aboveOrBelow, scale: HundredthsPerUnit,
		lowest: 1 * HundredthsPerUnit, highest: 100 * HundredthsPerUnit, refusal: errNoPercent,
	}
)

var valueRules = map[Watch]valueRule{
	WatchLoad: {
		comparisons: aboveOrBelow, decimals: 2, scale: HundredthsPerUnit, lowest: 0, highest: 1000 * HundredthsPerUnit,
		refusal: errors.New("Give a load from 0 to 1000, with at most two decimals."),
	},
	WatchProcessor: percentValue,
	WatchMemory:    percentValue,
	WatchSwap:      percentValue,
	WatchFileSystem: {
		comparisons: aboveOnly, scale: HundredthsPerUnit,
		lowest: 1 * HundredthsPerUnit, highest: 100 * HundredthsPerUnit, refusal: errNoPercent,
	},
	WatchMailQueue: {
		comparisons: aboveOnly, scale: 1, lowest: 0, highest: 1000000,
		refusal: errors.New("Give a number of messages from 0 to 1000000."),
	},
	WatchFailedSignIns: {
		comparisons: aboveOnly, scale: 1, lowest: 1, highest: 1000000,
		refusal: errors.New("Give a number of failed sign-ins from 1 to 1000000."),
	},
	WatchService: {
		comparisons: []Comparison{ComparisonNotRunning},
		refusal:     errors.New("A service has no value to compare with."),
	},
	WatchBackups: {
		comparisons: aboveOnly, scale: 1, lowest: 1, highest: 720,
		refusal: errors.New("Give a number of hours from 1 to 720."),
	},
}

// CheckWatch is the rule of an admin's rule's watch: one of FormWatches.
func CheckWatch(watch Watch) error {
	if _, isFormWatch := valueRules[watch]; !isFormWatch {
		return errNotOffered
	}
	return nil
}

// CheckComparison is the rule of the comparison: one that the watch has.
func CheckComparison(watch Watch, comparison Comparison) error {
	rule, isFormWatch := valueRules[watch]
	if !isFormWatch || !slices.Contains(rule.comparisons, comparison) {
		return errNotOffered
	}
	return nil
}

// ParseRuleValue reads the value a watch is compared with, in the unit its figure is stored in:
// a load of 0 to 1000 with up to two decimals and a whole per cent from 1 to 100 come back in
// hundredths; messages, failed sign-ins and hours as typed. A service takes no value, so its
// field must be empty, and it comes back as 0.
func ParseRuleValue(watch Watch, typed string) (int64, error) {
	rule, isFormWatch := valueRules[watch]
	if !isFormWatch {
		return 0, errNotOffered
	}
	if rule.scale == 0 {
		if typed != "" {
			return 0, rule.refusal
		}
		return 0, nil
	}
	value, isNumber := parseDecimal(typed, rule.decimals, rule.scale, rule.highest)
	if !isNumber || value < rule.lowest {
		return 0, rule.refusal
	}
	return value, nil
}

// parseDecimal reads digits with at most that many decimals after a ".", times scale, which is a
// power of ten with at least as many zeros; a value above highest is refused.
func parseDecimal(typed string, decimals int, scale, highest int64) (int64, bool) {
	wholeText, fractionText, hasFraction := strings.Cut(typed, ".")
	whole, isWhole := parseWhole(wholeText)
	if !isWhole || whole > highest/scale {
		return 0, false
	}
	value := whole * scale
	if !hasFraction {
		return value, value <= highest
	}
	if fractionText == "" || len(fractionText) > decimals || !hasOnly(fractionText, digits) {
		return 0, false
	}
	fractionScale := scale
	for _, digit := range fractionText {
		fractionScale /= 10
		value += int64(digit-'0') * fractionScale
	}
	return value, value <= highest
}

// ParseForAtLeastMinutes reads "For at least": one of ForAtLeastMinutes.
func ParseForAtLeastMinutes(chosen string) (int, error) {
	return parseOffered(chosen, ForAtLeastMinutes)
}

// ParseRemindSeconds reads "Remind while open": one of RemindSeconds.
func ParseRemindSeconds(chosen string) (int, error) {
	return parseOffered(chosen, RemindSeconds)
}

// ParseHeartbeatEverySeconds reads the heartbeat's "Every": one of HeartbeatEverySeconds.
func ParseHeartbeatEverySeconds(chosen string) (int, error) {
	return parseOffered(chosen, HeartbeatEverySeconds)
}
