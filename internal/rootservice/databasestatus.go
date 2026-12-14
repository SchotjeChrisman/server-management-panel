package rootservice

import (
	"cmp"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"

	"serverpanel/internal/dbrules"
	"serverpanel/internal/mariadb"
	"serverpanel/internal/rootapi"
)

// This file holds read_database_status, MariaDB's figures with its running queries or its
// databases' sizes, and stop_database_query. A query's text is what an account's program wrote and
// can hold what its visitors typed: it is cut, made printable and passed on, and kept nowhere.

var (
	errQueryNotListed = errors.New("This statement is no longer running.")
	errNoQueryID      = errors.New("the ID of a statement is a whole number from 1")
)

const (
	// unknownThreadError is how MariaDB answers KILL QUERY for an ID that ended in between.
	unknownThreadError = "Unknown thread id"
	// maxQueryNameBytes is MariaDB's longest user name, 80 characters of up to four bytes; a
	// database's name is shorter.
	maxQueryNameBytes = 320
)

// prepareDatabaseStatus has no fields to check beyond their form.
func (job *job) prepareDatabaseStatus(fields rootapi.DatabaseStatusFields) (func() (jsontext.Value, error), error) {
	return func() (jsontext.Value, error) { return job.readDatabaseStatus(fields.Sizes) }, nil
}

// readDatabaseStatus runs the client once with the fixed statements.
func (job *job) readDatabaseStatus(withSizes bool) (jsontext.Value, error) {
	if err := job.checkDatabaseServerIsInstalled(); err != nil {
		return nil, err
	}
	output, err := job.runStatements(mariadb.StatusStatements(withSizes))
	if err != nil {
		return nil, err
	}
	status, err := mariadb.ReadStatus(output)
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	return marshalResult(databaseStatusOf(status))
}

func (job *job) checkDatabaseServerIsInstalled() error {
	isInstalled, err := job.isDatabaseServerInstalled()
	if err != nil {
		return err
	}
	if !isInstalled {
		return withCode(rootapi.CodeUnreachable, errDatabaseServerNotInstalled)
	}
	return nil
}

// databaseStatusOf keeps the queries that run longest and the largest databases whose names pass
// the name rule, each list up to its cap and both together up to the bytes of one line.
func databaseStatusOf(status mariadb.Status) rootapi.DatabaseStatus {
	result := rootapi.DatabaseStatus{
		ThreadsConnected: status.ThreadsConnected, Questions: status.Questions, SlowQueries: status.SlowQueries,
		UptimeSeconds: status.UptimeSeconds, MaxConnections: status.MaxConnections, LongQueryMicroseconds: status.LongQueryMicroseconds,
		Queries: []rootapi.RunningQuery{}, QueriesRunning: len(status.Queries), Sizes: []rootapi.SchemaSize{},
	}
	room := newListRoom()
	queries := slices.Clone(status.Queries)
	slices.SortStableFunc(queries, func(one, other mariadb.Query) int { return cmp.Compare(other.Seconds, one.Seconds) })
	for _, query := range queries {
		entry := rootapi.RunningQuery{
			ID: query.ID, User: printableASCII(query.User, maxQueryNameBytes), Database: printableASCII(query.Database, maxQueryNameBytes),
			Seconds: query.Seconds, Query: printableASCII(query.Text, rootapi.MaxQueryTextBytes),
		}
		if len(result.Queries) == rootapi.MaxRunningQueries || !room.take(entry) {
			break
		}
		result.Queries = append(result.Queries, entry)
	}
	sizes := slices.DeleteFunc(slices.Clone(status.Sizes), func(size mariadb.SchemaSize) bool { return !isPanelDatabaseName(size.Name) })
	slices.SortStableFunc(sizes, func(one, other mariadb.SchemaSize) int { return cmp.Compare(other.Bytes, one.Bytes) })
	for _, size := range sizes {
		entry := rootapi.SchemaSize{Name: size.Name, Tables: size.Tables, Bytes: size.Bytes}
		if len(result.Sizes) == rootapi.MaxDatabaseSizes || !room.take(entry) {
			break
		}
		result.Sizes = append(result.Sizes, entry)
	}
	return result
}

// ownerOf is the part of a database's or database user's name before its first "_", the one
// account it can belong to by the name rule.
func ownerOf(name string) string {
	owner, _, _ := strings.Cut(name, "_")
	return owner
}

func isPanelDatabaseName(name string) bool {
	_, err := dbrules.CheckDatabaseName(ownerOf(name), name)
	return err == nil
}

func isPanelDatabaseUser(name string) bool {
	_, err := dbrules.CheckUserName(ownerOf(name), name)
	return err == nil
}

// stopDatabaseQuery ends a running statement of a database user the panel made: never one of
// MariaDB's own threads or of root. The name rule alone also passes a user made by plain SQL and
// MariaDB's event_scheduler, so the part before "_" must be a panel account as well.
func (job *job) stopDatabaseQuery(fields rootapi.StopDatabaseQueryFields) error {
	if fields.ID < 1 {
		return errNoQueryID
	}
	if err := job.checkDatabaseServerIsInstalled(); err != nil {
		return err
	}
	output, err := job.runStatements(mariadb.QueriesStatement)
	if err != nil {
		return err
	}
	queries, err := mariadb.ReadQueries(output)
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	position := slices.IndexFunc(queries, func(query mariadb.Query) bool { return query.ID == fields.ID && isPanelDatabaseUser(query.User) })
	if position < 0 {
		return withCode(rootapi.CodeMissing, errQueryNotListed)
	}
	if _, err := job.panelAccount(ownerOf(queries[position].User)); err != nil {
		return err
	}
	if _, err := mariadb.Run(job.system, mariadb.KillQuery(fields.ID)); err != nil {
		var failed *mariadb.FailedRun
		if errors.As(err, &failed) && strings.Contains(failed.ErrorLines, unknownThreadError) {
			return withCode(rootapi.CodeMissing, errQueryNotListed)
		}
		return withCode(rootapi.CodeFailed, err)
	}
	job.say("stopped query %d", fields.ID)
	return nil
}
