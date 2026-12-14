package rootapi

import "context"

// read_log reads the newest lines of one log of carerules.Logs. Not done, it answers with a code
// alone in Error and the reason in Output: CodeInvalid, CodeMissing when the server has no such
// file or unit, CodeBusy when two reads of logs run already, and CodeFailed.

// LogFields are the fields of read_log: a log's key, the seconds back from now (0 for every line)
// and the text the lines must hold, ASCII letters without case.
type LogFields struct {
	Log      string `json:"log"`
	Since    int    `json:"since"`
	Contains string `json:"contains"`
}

// LogLines is the result of read_log: the newest lines that hold the text, oldest first, made
// safe to show as text, and whether more lines held it.
type LogLines struct {
	Lines   []string `json:"lines"`
	HasMore bool     `json:"has_more"`
}

// ReadLog reads the newest lines of a log that hold the text.
func (client Client) ReadLog(ctx context.Context, fields LogFields) (LogLines, error) {
	return read[LogLines](ctx, client, ReadLog, fields)
}
