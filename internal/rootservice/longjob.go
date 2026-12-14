package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"time"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/rootapi"
)

// A long job is a home operation with other limits: it can run for hours, so its copy says how far
// it came every 10 seconds from a timer, and that is what keeps it alive. A copy that sent no line
// for 120 seconds hangs or is gone and is ended, and so is one that has run for 6 hours, the only
// bound on a program that works without moving bytes. panel-web ends a job by closing its
// connection, which the next progress line finds. Long jobs have a room of their own: one per
// account and four on the server.

const (
	maxLongJobsPerAccount = 1
	maxLongJobs           = 4
	longJobSilence        = 120 * time.Second
	longJobLimit          = 21600 * time.Second
)

var (
	errCopySilent     = withCode(rootapi.CodeStopped, errors.New("the copy sent no line for 120 seconds"))
	errJobTooLong     = withCode(rootapi.CodeStopped, errors.New("the job ran longer than 6 hours"))
	errClientGone     = withCode(rootapi.CodeStopped, errors.New("panel-web closed the connection"))
	errCopyProgress   = withCode(rootapi.CodeFailed, errors.New("the copy sent progress that does not fit the request"))
	errCopyBackupLine = withCode(rootapi.CodeFailed, errCopyLine)
)

// longJobTalk is the conversation of a long job with panel-web and, once it is started, with the
// copy. Every line in either direction must move within the silence.
type longJobTalk struct {
	conn    *net.UnixConn
	client  *rootapi.Lines
	silence time.Duration
	// limit is how long the copy may work in all.
	limit time.Duration
}

func newLongJobTalk(conn *net.UnixConn, silence, limit time.Duration) *longJobTalk {
	return &longJobTalk{conn: conn, client: rootapi.NewLines(conn, conn), silence: silence, limit: limit}
}

func (talk *longJobTalk) writeClient(value any) error {
	talk.conn.SetWriteDeadline(time.Now().Add(talk.silence))
	if err := talk.client.Write(value); err != nil {
		return errClientGone
	}
	return nil
}

// receiveFromClient reads panel-web's data lines up to its end line, at most maxBytes of them.
func (talk *longJobTalk) receiveFromClient(maxBytes int) ([]byte, error) {
	var whole []byte
	for {
		var line rootapi.Line
		talk.conn.SetReadDeadline(time.Now().Add(talk.silence))
		if err := talk.client.Read(&line); err != nil {
			return nil, err
		}
		if line.IsEnd() {
			return whole, nil
		}
		if !line.IsPiece() || len(line.Data) > rootapi.MaxPieceBytes {
			return nil, errNoPiece
		}
		if len(whole)+len(line.Data) > maxBytes {
			return nil, withCode(rootapi.CodeTooLarge, fmt.Errorf("more than %d bytes", maxBytes))
		}
		whole = append(whole, line.Data...)
	}
}

// copyTalk is the copy's side of a long job.
type copyTalk struct {
	homeCopy *HomeCopy
	lines    *rootapi.Lines
	silence  time.Duration
	ends     time.Time
}

func (talk *copyTalk) write(value any) error {
	talk.homeCopy.Input.SetWriteDeadline(talk.nextDeadline())
	return talk.lines.Write(value)
}

// sendWhole sends content as data lines and the end line.
func (talk *copyTalk) sendWhole(content []byte) error {
	for start := 0; start < len(content); start += rootapi.MaxPieceBytes {
		if err := talk.write(rootapi.Line{Data: content[start:min(start+rootapi.MaxPieceBytes, len(content))]}); err != nil {
			return err
		}
	}
	return talk.write(rootapi.Line{End: true})
}

// read reads the copy's next line. A copy that is silent, or works past its limit, is ended.
func (talk *copyTalk) read() (rootapi.Line, error) {
	var line rootapi.Line
	talk.homeCopy.Output.SetReadDeadline(talk.nextDeadline())
	err := talk.lines.Read(&line)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		if !time.Now().Before(talk.ends) {
			return line, errJobTooLong
		}
		return line, errCopySilent
	}
	if err != nil {
		return line, withCode(rootapi.CodeFailed, err)
	}
	return line, nil
}

func (talk *copyTalk) nextDeadline() time.Time {
	afterSilence := time.Now().Add(talk.silence)
	if afterSilence.After(talk.ends) {
		return talk.ends
	}
	return afterSilence
}

// relayBackup gives the copy its task, the manifest and the sealed part, passes its progress on
// to panel-web and returns its result, checked against the request.
func (talk *longJobTalk) relayBackup(started startedBackup, manifest []byte) (rootapi.BackupResult, error) {
	copyLines := talk.copyTalkOf(started.homeCopy)
	if err := copyLines.write(started.task); err != nil {
		return rootapi.BackupResult{}, withCode(rootapi.CodeFailed, err)
	}
	if err := errors.Join(copyLines.sendWhole(manifest), copyLines.sendWhole(started.sealed)); err != nil {
		return rootapi.BackupResult{}, withCode(rootapi.CodeFailed, err)
	}
	databases := databaseNamesOf(started.usable)
	var pieces func([]byte) error
	if started.runFile != nil {
		pieces = started.runFile.write
	}
	line, err := talk.relayProgress(copyLines, databases, pieces)
	if err != nil {
		return rootapi.BackupResult{}, err
	}
	return backupResultOf(line, databases, started.runFile != nil)
}

// relayProgress passes the copy's progress lines on to panel-web, each checked against the
// databases the copy was given, hands each data line to pieces when it takes them, and returns
// the copy's first line that is neither.
func (talk *longJobTalk) relayProgress(copyLines *copyTalk, databases []string, pieces func([]byte) error) (rootapi.Line, error) {
	for {
		line, err := copyLines.read()
		if err != nil {
			return rootapi.Line{}, err
		}
		if pieces != nil && line.IsPiece() && len(line.Data) <= rootapi.MaxPieceBytes {
			if err := pieces(line.Data); err != nil {
				return rootapi.Line{}, err
			}
			continue
		}
		if !line.IsProgress() {
			return line, nil
		}
		if !fitsRequest(*line.Progress, databases) {
			return rootapi.Line{}, errCopyProgress
		}
		if err := talk.writeClient(rootapi.Line{Progress: line.Progress}); err != nil {
			return rootapi.Line{}, err
		}
	}
}

// copyTalkOf is the copy's side of the job, which may work for the job's limit from now on.
func (talk *longJobTalk) copyTalkOf(homeCopy *HomeCopy) *copyTalk {
	return &copyTalk{
		homeCopy: homeCopy, lines: rootapi.NewLines(homeCopy.Output, homeCopy.Input),
		silence: talk.silence, ends: time.Now().Add(talk.limit),
	}
}

func databaseNamesOf(users []doorUser) []string {
	names := make([]string, len(users))
	for index, door := range users {
		names[index] = door.database.String()
	}
	return names
}

func fitsRequest(progress rootapi.BackupProgress, databases []string) bool {
	return progress.Entries >= 0 && progress.Bytes >= 0 && (progress.Database == "" || slices.Contains(databases, progress.Database))
}

// backupResultOf reads the copy's last line. Its result is taken only in its form: a backup name,
// or none for a run, whose file the root service names; counts that are not negative, at most 20
// names to a tally, each name and reason as a page shows text from outside, and only databases
// the copy was given, each once.
func backupResultOf(line rootapi.Line, databases []string, isForRun bool) (rootapi.BackupResult, error) {
	answer, err := copyAnswerOf(line)
	if err != nil {
		return rootapi.BackupResult{}, errCopyBackupLine
	}
	if !answer.OK {
		return rootapi.BackupResult{}, withCode(answer.Error, fmt.Errorf("the copy answered %s", answer.Error))
	}
	if answer.End {
		return rootapi.BackupResult{}, errCopyBackupLine
	}
	result, err := readBackupResult(answer.Result, databases, isForRun)
	if err != nil {
		return rootapi.BackupResult{}, withCode(rootapi.CodeFailed, err)
	}
	return result, nil
}

func readBackupResult(raw jsontext.Value, databases []string, isForRun bool) (rootapi.BackupResult, error) {
	var result rootapi.BackupResult
	if err := json.Unmarshal(raw, &result, json.RejectUnknownMembers(true)); err != nil {
		return rootapi.BackupResult{}, err
	}
	hasFileOfItsForm := backuprules.IsBackupFileName(result.File)
	if isForRun {
		hasFileOfItsForm = result.File == ""
	}
	if !hasFileOfItsForm || result.Size < 0 || result.Files < 0 || result.Folders < 0 || result.Links < 0 {
		return rootapi.BackupResult{}, errCopyResult
	}
	if err := checkTallies(&result.BadNames, &result.SpecialFiles, &result.Unreadable, &result.Changed); err != nil {
		return rootapi.BackupResult{}, err
	}
	var dumped []string
	for index, notDumped := range result.NotDumped {
		if !slices.Contains(databases, notDumped.Database) || slices.Contains(dumped, notDumped.Database) {
			return rootapi.BackupResult{}, errCopyResult
		}
		dumped = append(dumped, notDumped.Database)
		result.NotDumped[index].Reason = backuprules.ShownLine(notDumped.Reason)
	}
	return result, nil
}

// checkTallies holds each tally of the copy to its form, at most 20 names and not more than it
// counts, and writes each name as a page shows text from outside.
func checkTallies(tallies ...*rootapi.Tally) error {
	for _, tally := range tallies {
		if tally.Count < 0 || len(tally.Names) > tally.Count || len(tally.Names) > backupfile.MaxTalliedNames {
			return errCopyResult
		}
		for index, name := range tally.Names {
			tally.Names[index] = backuprules.ShownLine(name)
		}
	}
	return nil
}
