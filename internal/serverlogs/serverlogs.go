// Package serverlogs reads the server's logs that Logs (033) shows, those of carerules.Logs,
// through the root service: the files and the journal are root's to read. The panel keeps
// nothing of them.
package serverlogs

import (
	"context"
	"errors"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

// ErrMissing is the answer for a log whose file or unit the server does not have.
var ErrMissing = errors.New("the server does not have this log")

// RootService is what this package asks of the root service. Its errors are those of
// rootapi.Client.
type RootService interface {
	ReadLog(ctx context.Context, fields rootapi.LogFields) (rootapi.LogLines, error)
}

// Reader reads the logs.
type Reader struct {
	rootService RootService
}

// New builds the reader.
func New(rootService RootService) *Reader {
	return &Reader{rootService: rootService}
}

// Read returns the newest lines of a log that hold the text, oldest first. The fields are the
// caller's to check against carerules first; the root service checks them again. It answers
// ErrMissing for a log the server does not have, and sites.ErrBusy while the root service reads
// as many logs as it reads at once.
func (reader *Reader) Read(ctx context.Context, fields rootapi.LogFields) (rootapi.LogLines, error) {
	lines, err := reader.rootService.ReadLog(ctx, fields)
	var refused *rootapi.RefusedError
	if errors.As(err, &refused) {
		switch refused.Reason {
		case rootapi.CodeMissing:
			return rootapi.LogLines{}, ErrMissing
		case rootapi.CodeBusy:
			return rootapi.LogLines{}, sites.ErrBusy
		}
	}
	return lines, err
}
