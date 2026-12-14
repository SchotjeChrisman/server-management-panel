package rootapi

import "context"

// export_database and import_database are long jobs as restore_backup is, each with the door of
// one database user: the request; the answer {"ok":true} once the root service took it, or a
// refusal such as busy; then progress lines; last the answer with a DatabaseJobResult and what
// the root service did, or a refusal. The account-work copy gets the checked fields as its task
// and answers with progress lines and its DatabaseJobResult.

// DatabaseJobFields are the fields of export_database and import_database: the database, the user
// its dump or import signs in as, and for an import alone the file in the home, counted from it.
type DatabaseJobFields struct {
	Username string `json:"username"`
	Database string `json:"database"`
	User     string `json:"user"`
	Path     string `json:"path,omitzero"`
}

// DatabaseJobResult is what a database job did: the export file in the folder of backups with its
// size, or why the dump or the import stopped, the program's last line. An import that ended
// well has neither. Every member is always sent: an answer's result is never an empty object,
// which the answer would leave out.
type DatabaseJobResult struct {
	File    string `json:"file"`
	Size    int64  `json:"size"`
	Problem string `json:"problem"`
}

// StartExportDatabase asks for an export and returns once the root service took it, or with its
// refusal. Like a backup it ends with ctx.
func (client Client) StartExportDatabase(ctx context.Context, fields DatabaseJobFields) (*LongJob, error) {
	return client.startDatabaseJob(ctx, ExportDatabase, fields)
}

// StartImportDatabase asks for an import, as StartExportDatabase asks for an export.
func (client Client) StartImportDatabase(ctx context.Context, fields DatabaseJobFields) (*LongJob, error) {
	return client.startDatabaseJob(ctx, ImportDatabase, fields)
}

func (client Client) startDatabaseJob(ctx context.Context, operation Operation, fields DatabaseJobFields) (*LongJob, error) {
	if client.answerWait == 0 {
		client.answerWait = LongJobLineWait
	}
	talk, _, err := client.converse(ctx, operation, fields)
	if err != nil {
		return nil, err
	}
	return &LongJob{talk: talk}, nil
}

// FinishDatabaseJob follows an export or an import to its end, as FinishBackup follows a backup.
func (job *LongJob) FinishDatabaseJob(ctx context.Context, onProgress func(BackupProgress) error) (DatabaseJobResult, []string, error) {
	defer job.talk.close()
	line, err := job.follow(ctx, onProgress)
	if err != nil {
		return DatabaseJobResult{}, nil, err
	}
	return resultOfLastLine[DatabaseJobResult](line)
}
