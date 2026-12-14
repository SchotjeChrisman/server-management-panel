package backups

import (
	"cmp"
	"errors"
	"fmt"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/files"
	"serverpanel/internal/rootapi"
)

// What a page and an entry say of a job that did not end well.
const (
	stoppedSentence     = "The backup was stopped."
	keyGoneSentence     = "Backups are not possible until the administrator has repaired this server's key file."
	unmeasuredSentence  = "The disk usage could not be measured."
	lowSpaceSentence    = "Less than 10 % of the disk is free."
	diskFullSentence    = "The disk is full."
	noAnswerSentence    = "The panel did not hear back from the root service."
	notTakenSentence    = "The root service did not accept the backup."
	backupsNotAFolder   = "/backups is not a folder. Rename it in the file manager."
	tooManyNamesOfToday = "There are 99 backups of today already. Delete one or rename it."
	endedSentence       = "The backup was ended: it sent no progress for 120 seconds, or ran longer than 6 hours."
)

// tooManyEntriesSentence is the sentence of a home with more entries than a backup holds.
var tooManyEntriesSentence = fmt.Sprintf("The home holds more than %d entries, more than one backup holds.", backupfile.MaxEntries)

// sentenceFor is what a page and an entry say of err.
func sentenceFor(err error) string {
	var refused *rootapi.RefusedError
	var overThreshold *OverThresholdError
	var fieldError *accounts.FieldError
	switch {
	case errors.Is(err, errStopped):
		return stoppedSentence
	case errors.Is(err, ErrBusy), errors.Is(err, ErrManifestTooLarge), errors.As(err, &overThreshold), errors.As(err, &fieldError):
		return err.Error()
	case errors.As(err, &refused):
		return sentenceForCode(refused.Reason)
	}
	return noAnswerSentence
}

func sentenceForCode(code string) string {
	switch code {
	case rootapi.CodeBusy:
		return ErrBusy.Error()
	case rootapi.CodeKeyGone:
		return keyGoneSentence
	case rootapi.CodeUnmeasured:
		return unmeasuredSentence
	case rootapi.CodeLowSpace:
		return lowSpaceSentence
	case rootapi.CodeDiskFull:
		return diskFullSentence
	case rootapi.CodeNotFolder:
		return backupsNotAFolder
	case rootapi.CodeExists:
		return tooManyNamesOfToday
	case rootapi.CodeTooMany:
		return tooManyEntriesSentence
	case rootapi.CodeStopped:
		return endedSentence
	}
	return notTakenSentence
}

// withThreshold turns the copy's over_threshold into the sentence with the percent of 023 the
// job was started with.
func withThreshold(err error, percent int) error {
	var refused *rootapi.RefusedError
	if errors.As(err, &refused) && refused.Reason == rootapi.CodeOverThreshold {
		return &OverThresholdError{Percent: percent}
	}
	return err
}

// outputOf is the line an entry's output gets for a step that ended with err.
func outputOf(err error) []string {
	return []string{sentenceFor(err)}
}

// ResultLines are what 111's card "Last result" says of a job that ended: what the backup holds
// and what it left out, or why there is no backup; for a restore, what it put back; for an export
// or an import, what it wrote or why it stopped.
func (job Job) ResultLines() []string {
	switch job.Kind {
	case KindRestore:
		return job.restoreLines()
	case KindExport, KindImport:
		return job.databaseJobLines()
	}
	switch job.State {
	case Running:
		return nil
	case Stopped:
		return []string{cmp.Or(job.Result.Problem, stoppedSentence)}
	case Failed:
		return []string{job.Result.Problem}
	}
	backup := job.Result.Backup
	lines := []string{fmt.Sprintf("%s was written, %s: %d files, %d folders and %d links.",
		backup.File, files.SizeText(backup.Size), backup.Files, backup.Folders, backup.Links)}
	for _, left := range []struct {
		phrase string
		tally  rootapi.Tally
	}{
		{"Left out for their name", backup.BadNames},
		{"Special files left out", backup.SpecialFiles},
		{"Could not be read", backup.Unreadable},
		{"Changed while they were read", backup.Changed},
	} {
		if left.tally.Count > 0 {
			lines = append(lines, tallyLine(left.phrase, left.tally))
		}
	}
	for _, database := range backup.NotDumped {
		lines = append(lines, fmt.Sprintf("The database %s was not backed up: %s", database.Database, database.Reason))
	}
	return lines
}

// tallyLine is a count with the names a result keeps of it.
func tallyLine(phrase string, tally rootapi.Tally) string {
	if len(tally.Names) == 0 {
		return fmt.Sprintf("%s: %d.", phrase, tally.Count)
	}
	return fmt.Sprintf("%s: %d, among them %s.", phrase, tally.Count, strings.Join(tally.Names, ", "))
}
