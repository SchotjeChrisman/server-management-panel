package backups

import (
	"fmt"
	"slices"
	"strings"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/rootapi"
)

// partLabels are the parts as 111 and 112 name them.
var partLabels = map[string]string{
	backupfile.PartDomainsDirectory: "Domains directory",
	backupfile.PartSubdomainLists:   "Subdomain lists",
	backupfile.PartPOPAccounts:      "POP accounts",
	backupfile.PartForwarders:       "Forwarders",
	backupfile.PartAutoresponders:   "Autoresponders",
	backupfile.PartVacationMessages: "Vacation messages",
	backupfile.PartEmailSettings:    "E-mail settings",
	backupfile.PartFTPAccounts:      "FTP accounts",
	backupfile.PartFTPSettings:      "FTP settings",
	backupfile.PartDatabases:        "All user databases",
}

// PartLabel is a part as the pages name it.
func PartLabel(part string) string {
	return partLabels[part]
}

// restoreLines are what 111's card says of a restore: why it did not end well, if so, and what it
// did as far as it came.
func (job Job) restoreLines() []string {
	var lines []string
	switch job.State {
	case Running:
		return nil
	case Done:
		lines = append(lines, fmt.Sprintf("Restored from %s.", job.File))
	default:
		lines = append(lines, job.Result.Problem)
	}
	summary := job.Result.Restore
	if len(summary.SkippedDomains) > 0 {
		lines = append(lines, "Skipped, since they are not finished domains of this account now: "+strings.Join(summary.SkippedDomains, ", ")+".")
	}
	lines = append(lines, settingsLines(summary.Settings)...)
	if summary.Written != nil {
		lines = append(lines, writtenLines(*summary.Written)...)
		lines = append(lines, secretsLines(summary.Secrets, summary.NotServed)...)
	}
	return lines
}

// settingsLines say per part how many rows were set, created and left out, and why.
func settingsLines(outcomes []PartOutcome) []string {
	var lines []string
	for _, outcome := range outcomes {
		lines = append(lines, fmt.Sprintf("%s: %d set, %d created, %d left out.", PartLabel(outcome.Part), outcome.Set, outcome.Created, outcome.LeftOut))
		for _, problem := range outcome.Reasons {
			lines = append(lines, fmt.Sprintf("%s was left out: %s", problem.Row, problem.Reason))
		}
	}
	return lines
}

var endingSentences = map[string]string{
	rootapi.EndedAtEntryCap: fmt.Sprintf("The restore stopped at %d entries; what came before stays.", backupfile.MaxEntries),
	rootapi.EndedAtByteCap:  "The restore stopped after writing 100 GiB; what came before stays.",
	rootapi.EndedBroken:     "The backup file broke off; what was restored before that stays.",
}

// writtenLines say how many files, folders and links were written, what was skipped and why, how
// far the archive came, and how each database's import ended.
func writtenLines(written rootapi.RestoredFiles) []string {
	lines := []string{fmt.Sprintf("Written: %d files, %d folders and %d links.", written.Files, written.Folders, written.Links)}
	for _, skipped := range []struct {
		phrase string
		tally  rootapi.Tally
	}{
		{"Skipped as a kind of entry that is not restored", written.WrongTypes},
		{"Skipped for their name", written.BadNames},
		{"Skipped as outside the chosen parts", written.Outside},
		{"Left as they are, a folder against a file or the other way round", written.Clashes},
		{"Could not be written", written.Refused},
	} {
		if skipped.tally.Count > 0 {
			lines = append(lines, tallyLine(skipped.phrase, skipped.tally))
		}
	}
	if sentence, isEarly := endingSentences[written.Ending]; isEarly {
		lines = append(lines, sentence)
	}
	for _, database := range written.Databases {
		if database.Problem == "" {
			lines = append(lines, fmt.Sprintf("The database %s was imported.", database.Database))
			continue
		}
		lines = append(lines, fmt.Sprintf("The import of the database %s stopped: %s", database.Database, database.Problem))
	}
	return lines
}

// secretsLines say which passwords and certificates were put back and which were not.
func secretsLines(secrets rootapi.RestoredSecrets, notServed []string) []string {
	switch secrets.State {
	case rootapi.SecretsNotOpened:
		return []string{rootapi.SecretsNotOpenedSentence}
	case rootapi.SecretsOpened:
	default:
		return nil
	}
	var lines []string
	for _, kind := range []struct {
		name string
		put  rootapi.PutBack
	}{{"FTP", secrets.FTP}, {"Mail", secrets.Mail}, {"Database", secrets.Databases}} {
		if len(kind.put.Set) > 0 {
			lines = append(lines, fmt.Sprintf("%s passwords put back: %s.", kind.name, strings.Join(kind.put.Set, ", ")))
		}
		if len(kind.put.NotSet) > 0 {
			lines = append(lines, fmt.Sprintf("%s passwords not put back, since the names are not on this server: %s.", kind.name, strings.Join(kind.put.NotSet, ", ")))
		}
	}
	var served []string
	for _, certificate := range secrets.Certificates {
		if !slices.Contains(notServed, certificate.Domain) {
			served = append(served, certificate.Domain)
		}
	}
	if len(served) > 0 {
		lines = append(lines, "Certificates put back: "+strings.Join(served, ", ")+".")
	}
	if notPut := slices.Concat(secrets.NotStored, notServed); len(notPut) > 0 {
		lines = append(lines, "Certificates not put back: "+strings.Join(notPut, ", ")+".")
	}
	return lines
}
