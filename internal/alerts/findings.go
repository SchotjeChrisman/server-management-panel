package alerts

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"serverpanel/internal/monitorrules"
)

// Answer is what a look finds of a rule's condition for one subject.
type Answer int

const (
	// Unknown changes nothing: the look could not tell, or the state has not lasted long enough.
	Unknown Answer = iota
	Holds
	Gone
)

// finding is what a look found of one subject of a rule: the answer, the alert's title, and the
// line the alert's events begin with. A finding that counts its own time, as the figures' rows
// and the services' looks do, is final; any other holds only once its state has been so at every
// look of the rule's "for at least".
type finding struct {
	subject string
	answer  Answer
	title   string
	seen    string
	// saw is a line the alert's events begin with, before the one of the opening, such as the
	// failure a check ran into; empty: none.
	saw           string
	isTimeCounted bool
}

// lookReads are what one look read for its rules, each read once and only when a rule needs it.
type lookReads struct {
	service *Service
	moment  time.Time

	minuteRows    []MinuteRow
	isRowsRead    bool
	fileSystems   []FileSystem
	isSystemsRead bool
}

// longestForAtLeast is the longest "For at least", for which the look reads the minute rows.
const longestForAtLeast = 60 * time.Minute

func (reads *lookReads) rows(ctx context.Context) ([]MinuteRow, error) {
	if !reads.isRowsRead {
		rows, err := reads.service.reach.MinuteRows(ctx, reads.moment.Add(-longestForAtLeast))
		if err != nil {
			return nil, err
		}
		reads.minuteRows, reads.isRowsRead = rows, true
	}
	return reads.minuteRows, nil
}

func (reads *lookReads) systems(ctx context.Context) ([]FileSystem, error) {
	if !reads.isSystemsRead {
		systems, err := reads.service.reach.FileSystems(ctx)
		if err != nil {
			return nil, err
		}
		reads.fileSystems, reads.isSystemsRead = systems, true
	}
	return reads.fileSystems, nil
}

// findingsOf is what the look finds of every subject of a rule. An error means the read behind it
// failed: nothing of the rule is known.
func (reads *lookReads) findingsOf(ctx context.Context, rule Rule) ([]finding, error) {
	reach, moment := reads.service.reach, reads.moment
	switch rule.Watch {
	case monitorrules.WatchLoad, monitorrules.WatchProcessor, monitorrules.WatchMemory, monitorrules.WatchSwap, monitorrules.WatchMailQueue:
		rows, err := reads.rows(ctx)
		if err != nil {
			return nil, err
		}
		return []finding{figureFinding(rule, rows, moment)}, nil
	case monitorrules.WatchFileSystem:
		systems, err := reads.systems(ctx)
		return fullFindings(rule, systems), err
	case monitorrules.WatchDiskFullSoon:
		systems, err := reads.systems(ctx)
		return fullSoonFindings(systems), err
	case monitorrules.WatchFailedSignIns:
		count, err := reach.FailedSignInsSince(ctx, moment.Add(-time.Hour))
		return []finding{failedSignInsFinding(rule, count)}, err
	case monitorrules.WatchService:
		units, err := reach.Units(ctx)
		return unitFindings(rule, units), err
	case monitorrules.WatchBackups:
		backup, err := reach.Backup(ctx)
		return []finding{backupFinding(rule, backup, moment)}, err
	case monitorrules.WatchDiskHealth:
		disks, err := reach.Disks(ctx)
		return diskFindings(disks), err
	case monitorrules.WatchSiteCheck:
		checks, err := reach.Checks(ctx)
		return checkFindings(checks), err
	case monitorrules.WatchCertificate:
		served, err := reach.Certificates(ctx)
		if err != nil {
			return nil, err
		}
		checks, err := reach.Checks(ctx)
		return append(servedCertificateFindings(served, moment), certificateFindings(checks, moment)...), err
	case monitorrules.WatchUpdates:
		return []finding{updatesFinding(reach.SecurityUpdateSince(), moment)}, nil
	}
	return nil, fmt.Errorf("alert rule %d watches %q, which the panel does not know", rule.Number, rule.Watch)
}

// figureNames are what an alert's title calls the figures of the minute rows.
var figureNames = map[monitorrules.Watch]string{
	monitorrules.WatchLoad: "Load", monitorrules.WatchProcessor: "Processor", monitorrules.WatchMemory: "Memory",
	monitorrules.WatchSwap: "Swap", monitorrules.WatchMailQueue: "Mail queue",
}

// figureFinding is the answer of a figure of the minute rows at the look's moment: it holds when
// every minute row of the "for at least" time is there with its figure and passes the comparison;
// it is gone when the newest row is there with its figure and fails it; anything else is not
// known. At once looks at the newest row alone.
func figureFinding(rule Rule, rows []MinuteRow, moment time.Time) finding {
	title := figureNames[rule.Watch] + " " + lowerFirst(comparisonWord(rule.Comparison)) + " " + ValueText(rule.Watch, rule.Value)
	found := finding{title: title, isTimeCounted: true}
	valueAt := map[int64]int64{}
	for _, row := range rows {
		if value, isMeasured := row.Values[rule.Watch]; isMeasured {
			valueAt[row.Moment.Unix()] = value
		}
	}
	passes := func(value int64) bool {
		if rule.Comparison == monitorrules.ComparisonBelow {
			return value < rule.Value
		}
		return value > rule.Value
	}
	if newest, isThere := valueAt[moment.Unix()]; isThere && !passes(newest) {
		found.answer = Gone
		return found
	}
	looks := max(rule.Minutes, 1)
	for look := range looks {
		value, isThere := valueAt[moment.Unix()-int64(look*monitorrules.LookSeconds)]
		if !isThere || !passes(value) {
			return found
		}
	}
	found.answer = Holds
	found.seen = title + " at " + looksText(looks)
	return found
}

func looksText(looks int) string {
	if looks == 1 {
		return "the look"
	}
	return "each of " + strconv.Itoa(looks) + " looks in a row"
}

func lowerFirst(word string) string {
	return string(word[0]+('a'-'A')) + word[1:]
}

// shareInUse is how full a file system is as df counts it, in hundredths of a per cent: its used
// bytes of used plus available, so the part root keeps for itself counts as neither.
func shareInUse(system FileSystem) int64 {
	usable := system.UsedBytes + system.AvailableBytes
	if usable == 0 {
		return 0
	}
	return int64(system.UsedBytes * 100 * monitorrules.HundredthsPerUnit / usable)
}

// fullFindings are the file systems against a rule's share.
func fullFindings(rule Rule, systems []FileSystem) []finding {
	var found []finding
	for _, system := range systems {
		share := shareInUse(system)
		found = append(found, finding{
			subject: system.MountPoint, answer: answerOf(share > rule.Value),
			title: system.MountPoint + " is above " + ValueText(rule.Watch, rule.Value),
			seen:  system.MountPoint + " is " + ValueText(rule.Watch, share) + " full",
		})
	}
	return found
}

// fullSoonFindings are the file systems that are full within FullSoonDays at the pace they grow.
func fullSoonFindings(systems []FileSystem) []finding {
	var found []finding
	for _, system := range systems {
		isFullSoon, days := false, int64(0)
		if system.HasGrowth && system.GrowthPerDay > 0 {
			days = int64(system.AvailableBytes) / system.GrowthPerDay
			isFullSoon = days < monitorrules.FullSoonDays
		}
		found = append(found, finding{
			subject: system.MountPoint, answer: answerOf(isFullSoon),
			title: system.MountPoint + " is full in " + daysText(days),
		})
	}
	return found
}

func daysText(days int64) string {
	if days == 1 {
		return "1 day"
	}
	return strconv.FormatInt(days, 10) + " days"
}

func failedSignInsFinding(rule Rule, count int64) finding {
	return finding{
		answer: answerOf(count > rule.Value),
		title:  "More than " + ValueText(rule.Watch, rule.Value) + " failed sign-ins in an hour",
		seen:   strconv.FormatInt(count, 10) + " failed sign-ins in the last hour",
	}
}

// unitFindings are the watched units against the services' count of looks down: a unit holds once
// as many looks in a row found it down as one more than "for at least" in minutes, and at least
// one; it is gone when it runs, and not known while it starts or was found down too few times.
func unitFindings(rule Rule, units []Unit) []finding {
	looksNeeded := max(rule.Minutes+1, 1)
	var found []finding
	for _, unit := range units {
		answer := Unknown
		switch {
		case !unit.IsKnown:
		case unit.LooksDown == 0:
			answer = Gone
		case unit.LooksDown >= looksNeeded:
			answer = Holds
		}
		found = append(found, finding{
			subject: unit.Unit, answer: answer, title: unit.Name + " is not running", isTimeCounted: true,
			seen: unit.Name + " was not running at " + looksText(unit.LooksDown),
		})
	}
	return found
}

// backupFinding holds when the last nightly run failed, or the last complete one ended more hours
// ago than the rule's value; without any run there is nothing to warn of.
func backupFinding(rule Rule, backup Backup, moment time.Time) finding {
	if backup.HasLastFailed {
		return finding{answer: Holds, title: "Backup failed", seen: "The last nightly backup failed"}
	}
	if !backup.HasComplete {
		return finding{answer: Gone}
	}
	hours := int64(moment.Sub(backup.LastCompleteEnd) / time.Hour)
	title := "The last backup is " + strconv.FormatInt(hours, 10) + " hours old"
	return finding{answer: answerOf(hours > rule.Value), title: title, seen: title}
}

func diskFindings(disks []Disk) []finding {
	var found []finding
	for _, disk := range disks {
		device := "/dev/" + disk.Name
		title := device + " reports bad sectors"
		if disk.BadSectors == 0 {
			title = device + " is failing"
		}
		found = append(found, finding{subject: disk.Name, answer: answerOf(!disk.IsGood || disk.BadSectors > 0), title: title})
	}
	return found
}

// failuresInRowText is "2 failures in a row"; empty when the check counts none.
func failuresInRowText(count int) string {
	if count == 0 {
		return ""
	}
	if count == 1 {
		return "1 failure in a row"
	}
	return strconv.Itoa(count) + " failures in a row"
}

func checkFindings(checks []Check) []finding {
	var found []finding
	for _, check := range checks {
		found = append(found, finding{
			subject: strconv.FormatInt(check.Number, 10), answer: answerOf(check.IsDown), title: check.Name + " is down",
			saw: check.LastFailure, seen: failuresInRowText(check.FailuresInRow),
		})
	}
	return found
}

// servedCertificateFindings are the certificates the server serves, each its own subject by its
// name: it holds with less than LittleTimeLeftDays left or after a failed renewal.
func servedCertificateFindings(served []Certificate, moment time.Time) []finding {
	var found []finding
	for _, certificate := range served {
		title, days := certificateEndTitle(certificate.Name, certificate.Ends, moment)
		if certificate.HasRenewalFailed {
			title = "Renewal failed for " + certificate.Name
		}
		found = append(found, finding{
			subject: certificate.Name, answer: answerOf(days < monitorrules.LittleTimeLeftDays || certificate.HasRenewalFailed), title: title,
		})
	}
	return found
}

// certificateFindings are the certificates the Admin level's checks with the tick saw, against
// LittleTimeLeftDays.
func certificateFindings(checks []Check, moment time.Time) []finding {
	var found []finding
	for _, check := range checks {
		if !check.WarnsOfCertificate || check.CertificateEnds.IsZero() {
			continue
		}
		title, days := certificateEndTitle(check.Host, check.CertificateEnds, moment)
		found = append(found, finding{
			subject: "check " + strconv.FormatInt(check.Number, 10), answer: answerOf(days < monitorrules.LittleTimeLeftDays), title: title,
		})
	}
	return found
}

// certificateEndTitle is the title of a certificate of name that ends at ends, with its whole
// days left at the moment.
func certificateEndTitle(name string, ends, moment time.Time) (title string, days int64) {
	days = int64(ends.Sub(moment) / (24 * time.Hour))
	if !ends.After(moment) {
		return "The certificate of " + name + " has run out", days
	}
	return "The certificate of " + name + " has " + daysText(days) + " left", days
}

// updatesFinding holds while security updates have waited for more than securityUpdateDays.
func updatesFinding(since, moment time.Time) finding {
	if since.IsZero() {
		return finding{answer: Gone}
	}
	waited := moment.Sub(since)
	days := int64(waited / (24 * time.Hour))
	return finding{
		answer: answerOf(waited > securityUpdateDays*24*time.Hour),
		title:  "Security updates have waited for " + daysText(days),
	}
}

func answerOf(isSo bool) Answer {
	if isSo {
		return Holds
	}
	return Gone
}
