package databases

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/dbrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// This file holds what Database server status (054) and the monitoring's look read of MariaDB
// itself: its figures with the statements that run, read anew for every showing and kept nowhere;
// the sizes of the databases, kept for keepServerSizesFor; and the stop of one statement. The root
// service answers a second read of the same kind busy, so every read_database_status of the
// service waits for the one before.

// keepServerSizesFor is how long 054 shows the sizes of one read.
const keepServerSizesFor = 60 * time.Second

// ErrQueryNotRunning says the statement ended, or was never one the read listed.
var ErrQueryNotRunning = errors.New("This query is no longer running.")

// serverReads holds the lock of read_database_status and the sizes kept.
type serverReads struct {
	lock    sync.Mutex
	sizes   []rootapi.SchemaSize
	sizesAt time.Time
}

// ServerStatus is the database server as 054 shows it: IsInstalled is false without MariaDB, and
// then nothing else is set; Sizes are those of the kept read.
type ServerStatus struct {
	IsInstalled bool
	rootapi.DatabaseStatus
}

// ReadServerFigures reads MariaDB's figures with the statements that run, as the look does. A
// *rootapi.RefusedError of rootapi.CodeUnreachable says MariaDB is not installed.
func (service *Service) ReadServerFigures(ctx context.Context) (rootapi.DatabaseStatus, error) {
	service.server.lock.Lock()
	defer service.server.lock.Unlock()
	return service.rootService.ReadDatabaseStatus(ctx, rootapi.DatabaseStatusFields{})
}

// ServerStatus reads MariaDB's figures with the statements that run, and the sizes of its
// databases from a read of the last keepServerSizesFor or a new one.
func (service *Service) ServerStatus(ctx context.Context) (ServerStatus, error) {
	service.server.lock.Lock()
	defer service.server.lock.Unlock()
	status, err := service.rootService.ReadDatabaseStatus(ctx, rootapi.DatabaseStatusFields{})
	var refused *rootapi.RefusedError
	if errors.As(err, &refused) && refused.Reason == rootapi.CodeUnreachable {
		return ServerStatus{}, nil
	}
	if err != nil {
		return ServerStatus{}, err
	}
	if now := service.now(); service.server.sizesAt.IsZero() || now.Sub(service.server.sizesAt) >= keepServerSizesFor {
		sized, err := service.rootService.ReadDatabaseStatus(ctx, rootapi.DatabaseStatusFields{Sizes: true})
		if err != nil {
			return ServerStatus{}, err
		}
		service.server.sizes, service.server.sizesAt = sized.Sizes, now
	}
	status.Sizes = service.server.sizes
	return ServerStatus{IsInstalled: true, DatabaseStatus: status}, nil
}

// OwnerOf is the account a database or a database user of the panel belongs to by the name rule:
// the part of its name before the first "_". isPanelMade is false for a name the rule refuses,
// such as root's or one of MariaDB's own.
func OwnerOf(name string) (username string, isPanelMade bool) {
	owner, _, _ := strings.Cut(name, "_")
	if _, err := dbrules.CheckUserName(owner, name); err != nil {
		return "", false
	}
	return owner, true
}

// StopQueryPhrase is what stopping a statement is called in Activity: "Stop query 88121 of
// shopco_shop".
func StopQueryPhrase(id int64, user string) string {
	return "Stop query " + strconv.FormatInt(id, 10) + " of " + user
}

// StopQuery has the root service end a statement of a database user the panel made, as one step
// the watcher follows. It ends the statement and not its connection. A user the panel's own rows
// do not hold is accounts.ErrNotAllowed before the root service is asked: the name rule alone
// also passes a user made by plain SQL and MariaDB's own event_scheduler. The root service checks
// again that the statement runs and is such a user's; one that ended by then is
// ErrQueryNotRunning.
func (service *Service) StopQuery(ctx context.Context, id int64, user string, watcher steps.Watcher) error {
	isPanelMade, err := service.hasRow(ctx, usersTable, user)
	if err != nil {
		return err
	}
	if !isPanelMade {
		return accounts.ErrNotAllowed
	}
	stop := steps.Step{Phrase: StopQueryPhrase(id, user), Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.StopDatabaseQuery(ctx, rootapi.StopDatabaseQueryFields{ID: id})
	}}
	err = steps.Run(ctx, watcher, user, []steps.Step{stop}, nil)
	var refused *rootapi.RefusedError
	if errors.As(err, &refused) && refused.Reason == rootapi.CodeMissing {
		return ErrQueryNotRunning
	}
	return err
}
