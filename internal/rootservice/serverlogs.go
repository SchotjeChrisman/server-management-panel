package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"

	"serverpanel/internal/carerules"
	"serverpanel/internal/logparse"
	"serverpanel/internal/rootapi"
)

// This file holds read_log: the newest lines of one log of carerules.Logs that hold a text. The
// lines hold what visitors, senders and accounts sent; the text an admin searches for is compared
// here and reaches no command line.

const (
	maxLogTailBytes  = 1048576
	journalLogLines  = 2000
	journalLogLimit  = 20 * time.Second
	maxLogLineBytes  = 1000
	maxShownLogLines = 300
	// maxShownLogBytes leaves room in the answer's line for what is around the lines.
	maxShownLogBytes = rootapi.MaxAnswerBytes - 4096
)

// logMomentForms are how the lines of each file log begin with their moment.
var logMomentForms = map[string]logparse.LogMomentForm{
	"web-errors":    logparse.WebErrorMoment,
	"php":           logparse.PHPMoment,
	"mail":          logparse.LeadingMoment,
	"mail-rejected": logparse.LeadingMoment,
	"ftp":           logparse.LeadingMoment,
	"ftp-transfers": logparse.TransferMoment,
	"updates":       logparse.LeadingMoment,
}

var (
	errNoLog      = errors.New("that log is not one of the panel's")
	errNoLogSince = errors.New("since is 0, 3600 or 86400")
	errLogMissing = errors.New("this log does not exist on this server")
)

// prepareLogRead checks the fields and returns the reading of the log.
func (job *job) prepareLogRead(fields rootapi.LogFields) (func() (jsontext.Value, error), error) {
	log, isLog := carerules.LogOf(fields.Log)
	if !isLog {
		return nil, errNoLog
	}
	if !carerules.IsLogSince(fields.Since) {
		return nil, errNoLogSince
	}
	if err := carerules.CheckLogSearch(fields.Contains); err != nil {
		return nil, err
	}
	now := time.Now()
	return func() (jsontext.Value, error) {
		lines, err := job.readLogLines(log, fields.Since, now)
		if err != nil {
			return nil, err
		}
		return marshalResult(newestLinesHolding(lines, fields.Contains))
	}, nil
}

// readLogLines reads the lines of the log within the time choice, oldest first.
func (job *job) readLogLines(log carerules.Log, since int, now time.Time) ([]string, error) {
	if log.File == "" {
		return job.readJournalLog(log, since, now)
	}
	text, err := readTail(job.path(log.File), maxLogTailBytes)
	if isMissing(err) {
		return nil, withCode(rootapi.CodeMissing, errLogMissing)
	}
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	lines := splitLines(text)
	if since == 0 {
		return lines, nil
	}
	start := now.Add(-time.Duration(since) * time.Second)
	var within []string
	for _, line := range lines {
		// A line without a moment counts only with since 0, as on a site's log page.
		if moment, hasMoment := logparse.LineMoment(line, logMomentForms[log.Key], time.Local); hasMoment && !moment.Before(start) {
			within = append(within, line)
		}
	}
	return within, nil
}

// readJournalLog reads the newest lines of the log's unit, or of the whole journal from its
// priority up. A unit the server does not have is missing.
func (job *job) readJournalLog(log carerules.Log, since int, now time.Time) ([]string, error) {
	selection := "--priority=" + log.Priority
	if log.Unit != "" {
		if err := job.checkUnitIsLoaded(log.Unit); err != nil {
			return nil, err
		}
		selection = "--unit=" + log.Unit
	}
	arguments := []string{selection, "--output=short-iso", "--no-pager", "--quiet", "--lines=" + strconv.Itoa(journalLogLines)}
	if since != 0 {
		arguments = append(arguments, "--since=@"+strconv.FormatInt(now.Unix()-int64(since), 10))
	}
	output, err := job.system.Run(Command{Program: journalctlProgram, Arguments: arguments, Timeout: journalLogLimit})
	if err != nil {
		job.sayOutputOf(output)
		return nil, withCode(rootapi.CodeFailed, err)
	}
	return splitLines(lastBytes(output, maxLogTailBytes)), nil
}

// splitLines splits a text into its lines, without their line feeds; an empty text has none.
func splitLines(text string) []string {
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// checkUnitIsLoaded answers missing for a unit systemd does not know.
func (job *job) checkUnitIsLoaded(unit string) error {
	output, err := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{"show", "--property=LoadState", "--", unit}, Timeout: serviceReadLimit})
	if err != nil {
		job.sayOutputOf(output)
		return withCode(rootapi.CodeFailed, err)
	}
	if strings.TrimSpace(string(output)) == "LoadState="+unitNotFound {
		return withCode(rootapi.CodeMissing, errLogMissing)
	}
	return nil
}

// newestLinesHolding makes each line safe to show, keeps those that hold the text, ASCII letters
// without case, cut at 1000 bytes, and answers the newest of them that fit, oldest first.
func newestLinesHolding(lines []string, text string) rootapi.LogLines {
	searched := lowerASCII(text)
	var holding []string
	for _, line := range lines {
		line = safeLogLine(line)
		if strings.Contains(lowerASCII(line), searched) {
			holding = append(holding, cutAfter(line, maxLogLineBytes))
		}
	}
	shown, shownBytes := len(holding), 0
	for shown > 0 && len(holding)-shown < maxShownLogLines {
		encoded, _ := json.Marshal(holding[shown-1])
		// One more byte for the comma between two lines.
		if shownBytes+len(encoded)+1 > maxShownLogBytes {
			break
		}
		shownBytes += len(encoded) + 1
		shown--
	}
	return rootapi.LogLines{Lines: append([]string{}, holding[shown:]...), HasMore: shown > 0}
}

// safeLogLine replaces the bytes that are no UTF-8 and every control character but the tab.
func safeLogLine(line string) string {
	return strings.Map(func(character rune) rune {
		if unicode.IsControl(character) && character != '\t' {
			return '?'
		}
		return character
	}, strings.ToValidUTF8(line, "?"))
}

// lowerASCII lowers the ASCII letters of a text and leaves every other byte as it is.
func lowerASCII(text string) string {
	return strings.Map(func(character rune) rune {
		if character >= 'A' && character <= 'Z' {
			return character + ('a' - 'A')
		}
		return character
	}, text)
}
