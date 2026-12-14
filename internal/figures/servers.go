package figures

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/rootapi"
)

// This file holds what the look reads of the web server and the database server: the web
// server's busy and idle workers from its status page, and the database server's connections and
// the growth of its counters of queries and slow queries; and the web server's limit of workers.

// webServerLimitFile is Apache's configuration of its worker module, below Reach.Machine.
const webServerLimitFile = "etc/apache2/mods-enabled/mpm_event.conf"

// readWebWorkers sets the web server's workers; they stay empty when its status page did not
// answer.
func (service *Service) readWebWorkers(ctx context.Context, figures *Figures) error {
	workers, err := service.reach.WebWorkers(ctx)
	if err != nil {
		return fmt.Errorf("read the web server's workers: %w", err)
	}
	figures[BusyWorkers] = measured(workers.Busy)
	figures[IdleWorkers] = measured(workers.Idle)
	return nil
}

// databaseReading is what a look read of the database server.
type databaseReading struct {
	moment time.Time
	status rootapi.DatabaseStatus
}

// readDatabase sets the database server's figures. A database server that is not installed
// leaves them empty and is no failure. A read that failed keeps the reading before, so that the
// next look's growth covers the minute missed.
func (service *Service) readDatabase(ctx context.Context, moment time.Time, figures *Figures) error {
	status, err := service.reach.ReadDatabaseStatus(ctx)
	var refused *rootapi.RefusedError
	if errors.As(err, &refused) && refused.Reason == rootapi.CodeUnreachable {
		service.lastDatabase = nil
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the database server's figures: %w", err)
	}
	now := databaseReading{moment: moment, status: status}
	figures[DatabaseConnections], figures[Queries], figures[SlowQueries] = databaseFigures(service.lastDatabase, now)
	service.lastDatabase = &now
	return nil
}

// databaseFigures are the connections now, and the queries per minute and the slow queries since
// the reading before. The counters count from the database server's start: when its uptime fell
// it started again and they count from zero. Without a reading before both stay empty.
func databaseFigures(before *databaseReading, now databaseReading) (connections, queries, slowQueries sql.NullInt64) {
	connections = measured(now.status.ThreadsConnected)
	if before == nil {
		return connections, sql.NullInt64{}, sql.NullInt64{}
	}
	seconds := int64(now.moment.Sub(before.moment) / time.Second)
	if seconds <= 0 {
		return connections, sql.NullInt64{}, sql.NullInt64{}
	}
	earlier := before.status
	if now.status.UptimeSeconds < earlier.UptimeSeconds {
		earlier = rootapi.DatabaseStatus{}
	}
	queries = perMinute(growth(earlier.Questions, now.status.Questions), seconds)
	slowQueries = measured(growth(earlier.SlowQueries, now.status.SlowQueries))
	return connections, queries, slowQueries
}

// WebServerWorkerLimit is the most workers the web server runs, as its worker module's
// configuration names them; isKnown is false without the file or the line.
func (service *Service) WebServerWorkerLimit() (workers int64, isKnown bool) {
	content, err := fs.ReadFile(service.reach.Machine, webServerLimitFile)
	if err != nil {
		return 0, false
	}
	return logparse.ParseMaxRequestWorkers(string(content))
}
