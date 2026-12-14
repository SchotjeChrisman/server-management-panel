package rootapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
)

// create_backup is a long job: it can take longer than any page waits, so the web part runs it on
// a connection of its own in the background. It is a conversation:
//
//	the request; the answer {"ok":true} once the root service took it, or a refusal such as busy;
//	then the manifest as {"data":"<base64>"} lines and {"end":true};
//	then {"progress":<BackupProgress>} lines, at least one every 10 seconds while the job runs;
//	last the answer, with a BackupResult and what the root service did, or a refusal.
//
// The web part ends the job by closing the connection. The account-work copy speaks the same
// lines with the root service: after the task it gets the manifest's and then the sealed part's
// data lines, each ended by {"end":true}, and answers with progress lines and the result.

// LongJobLineWait is how long the web part waits for each line of a long job: the copy sends a
// progress line every 10 seconds, and the root service ends a copy that sent none for 120.
const LongJobLineWait = 150 * time.Second

// BackupDatabase is a database of a backup with the user its dump signs in as.
type BackupDatabase struct {
	Name string `json:"name"`
	User string `json:"user"`
}

// CreateBackupFields are the fields of create_backup. Destination is where the file goes: the
// account's folder of backups, or with DestinationRun the folder of Run among the server's runs,
// which the root service writes from what the copy sends. Parts are the form names of backupfile;
// Pasted are the domains whose certificate panel-web names as pasted; MaxHomeBytes, when it is
// not 0, has the copy measure the home first and write nothing at that size or more.
type CreateBackupFields struct {
	Username     string           `json:"username"`
	Destination  string           `json:"destination"`
	Run          string           `json:"run,omitzero"`
	Parts        []string         `json:"parts"`
	Domains      []string         `json:"domains"`
	Pasted       []string         `json:"pasted"`
	Databases    []BackupDatabase `json:"databases"`
	MaxHomeBytes int64            `json:"max_home_bytes"`
}

// Where create_backup writes the file.
const (
	DestinationHome = "home"
	DestinationRun  = "run"
)

// MaxHomeBytes is the most max_home_bytes takes, the largest integer a JSON number holds exactly.
const MaxHomeBytes = 9007199254740991

// BackupProgress is how far a long job came: how many entries and bytes, and which database it
// works on.
type BackupProgress struct {
	Entries  int64  `json:"entries"`
	Bytes    int64  `json:"bytes"`
	Database string `json:"database,omitzero"`
}

// Tally counts what a backup left out for one reason, with the first names.
type Tally struct {
	Count int      `json:"count"`
	Names []string `json:"names"`
}

// NotDumped is a database a backup holds no dump of, and why.
type NotDumped struct {
	Database string `json:"database"`
	Reason   string `json:"reason"`
}

// NoDatabaseUser is the reason of a database that has no user to sign in as.
const NoDatabaseUser = "Create a database user first."

// BackupResult is what create_backup wrote: the file in the folder of backups or of the run, its
// size, what it holds and what it left out.
type BackupResult struct {
	File         string      `json:"file"`
	Size         int64       `json:"size"`
	Files        int         `json:"files"`
	Folders      int         `json:"folders"`
	Links        int         `json:"links"`
	BadNames     Tally       `json:"bad_names"`
	SpecialFiles Tally       `json:"special_files"`
	Unreadable   Tally       `json:"unreadable"`
	Changed      Tally       `json:"changed"`
	NotDumped    []NotDumped `json:"not_dumped"`
}

// What a backup is refused with besides the codes of the home operations. The copy may answer
// the first three; the last is the root service's own.
const (
	// CodeOverThreshold: the home holds max_home_bytes or more.
	CodeOverThreshold = "over_threshold"
	// CodeUnmeasured: a folder of the home could not be read while it was measured.
	CodeUnmeasured = "unmeasured"
	// CodeLowSpace: less than a tenth of the disk was free before or while the file was written.
	CodeLowSpace = "low_space"
	// CodeKeyGone: the key that seals is gone while its mark says it was made.
	CodeKeyGone = "key_gone"
)

// errBackupLine is a line the root service sent where it may not.
var errBackupLine = errors.New("the root service sent a line that does not belong to a long job")

// LongJob is a long job the root service took and that runs on its own connection.
type LongJob struct {
	talk *conversation
}

// StartCreateBackup asks for a backup and returns once the root service took it, or with its
// refusal. The job ends with ctx, so a caller that runs it in the background hands a context that
// does not end with the request of a page.
func (client Client) StartCreateBackup(ctx context.Context, fields CreateBackupFields) (*LongJob, error) {
	if client.answerWait == 0 {
		client.answerWait = LongJobLineWait
	}
	talk, _, err := client.converse(ctx, CreateBackup, fields)
	if err != nil {
		return nil, err
	}
	return &LongJob{talk: talk}, nil
}

// FinishBackup sends the manifest and follows the job to its end. Each progress line goes to
// onProgress; when that fails the connection is closed, which ends the job, and its error is
// returned. Beside a refusal it returns what the root service did.
func (job *LongJob) FinishBackup(ctx context.Context, manifest []byte, onProgress func(BackupProgress) error) (BackupResult, []string, error) {
	defer job.talk.close()
	if err := job.sendManifest(ctx, manifest); err != nil {
		return BackupResult{}, nil, err
	}
	line, err := job.follow(ctx, onProgress)
	if err != nil {
		return BackupResult{}, nil, err
	}
	return resultOfLastLine[BackupResult](line)
}

// follow passes each progress line to onProgress and returns the first line that is none. When
// onProgress fails the caller closes the connection, which ends the job.
func (job *LongJob) follow(ctx context.Context, onProgress func(BackupProgress) error) (Line, error) {
	for {
		line, err := job.talk.read(ctx)
		if err != nil {
			return Line{}, err
		}
		if !line.IsProgress() {
			return line, nil
		}
		if err := onProgress(*line.Progress); err != nil {
			return Line{}, err
		}
	}
}

func (job *LongJob) sendManifest(ctx context.Context, manifest []byte) error {
	for start := 0; start < len(manifest); start += MaxPieceBytes {
		piece := manifest[start:min(start+MaxPieceBytes, len(manifest))]
		if err := job.talk.write(ctx, Line{Data: piece}); err != nil {
			return job.talk.reasonAfter(ctx, err)
		}
	}
	if err := job.talk.write(ctx, Line{End: true}); err != nil {
		return job.talk.reasonAfter(ctx, err)
	}
	return nil
}

// resultOfLastLine reads the answer that ends a long job.
func resultOfLastLine[Result any](line Line) (Result, []string, error) {
	var result Result
	if !line.IsAnswer() || line.End {
		return result, nil, errBackupLine
	}
	if !line.OK {
		return result, line.Output, &RefusedError{Reason: line.Error}
	}
	if err := json.Unmarshal(line.Result, &result); err != nil {
		return result, line.Output, fmt.Errorf("read the root service's result: %w", err)
	}
	return result, line.Output, nil
}

// CloseDatabaseDoors sets every database user of the account at the server itself back to its
// own hash alone. A user whose door was never open, or a server without MariaDB, is fine.
func (client Client) CloseDatabaseDoors(ctx context.Context, fields UserFields) ([]string, error) {
	return client.change(ctx, CloseDatabaseDoors, fields)
}
