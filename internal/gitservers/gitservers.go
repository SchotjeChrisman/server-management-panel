// Package gitservers holds the git servers of Source control (039), in SQLite: the hosts whose
// host keys the admin pinned, the only ones a deployment fetches from. Every add, edit and delete
// has the root service write known_hosts whole from the rows (write_git_hosts) before the change
// is stored, under the one lock of this package, so two saves at one moment cannot each write a
// file without the other's server.
package gitservers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/deployrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// Schema holds the table of this package, for accounts.UpgradeSchemaTo. A host with a port is
// one git server.
const Schema = `
CREATE TABLE git_servers (
	number    INTEGER PRIMARY KEY,
	host      TEXT NOT NULL,
	port      INTEGER NOT NULL,
	key_lines TEXT NOT NULL,
	added     INTEGER NOT NULL,
	UNIQUE (host, port)
) STRICT;
`

// RootService is the part of the root service the git servers need. Its errors are those of
// rootapi.Client.
type RootService interface {
	WriteGitHosts(ctx context.Context, fields rootapi.GitHostsFields) ([]string, error)
}

// The form fields of a git server, as accounts.FieldError.Field carries them.
const (
	FieldHost = "host"
	FieldPort = "port"
	FieldKeys = "keys"
)

// errServerTwice refuses a second row for a host and port.
var errServerTwice = errors.New("This git server is in the list already.")

// maxTicked is how many servers one delete names at most: no more can be in the list.
const maxTicked = deployrules.MaxGitServers

// Server is a git server as its row holds it.
type Server struct {
	Number int64
	deployrules.Place
	Keys []deployrules.HostKey
}

// Service keeps the git servers. It answers with an *accounts.FieldError to show on the page,
// accounts.ErrNotAllowed, a *sites.FailedError, or anything else, which is a failure of the panel.
type Service struct {
	database    *sql.DB
	rootService RootService
	now         func() time.Time

	// changes is held by every change of the rows and of known_hosts.
	changes sync.Mutex
}

// New works on a database that holds the table of Schema. now is the clock a new row's moment is
// read from.
func New(database *sql.DB, rootService RootService, now func() time.Time) *Service {
	return &Service{database: database, rootService: rootService, now: now}
}

// All lists the git servers in the order they were added.
func (service *Service) All(ctx context.Context) ([]Server, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT number, host, port, key_lines FROM git_servers ORDER BY number")
	if err != nil {
		return nil, fmt.Errorf("read the git servers: %w", err)
	}
	defer rows.Close()

	var servers []Server
	for rows.Next() {
		var server Server
		var keyLines string
		if err := rows.Scan(&server.Number, &server.Host, &server.Port, &keyLines); err != nil {
			return nil, fmt.Errorf("read a git server: %w", err)
		}
		if server.Keys, err = deployrules.ParseHostKeys(keyLines); err != nil {
			return nil, fmt.Errorf("read the host keys of git server %d: %w", server.Number, err)
		}
		servers = append(servers, server)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the git servers: %w", err)
	}
	return servers, nil
}

// Numbered returns the git server whose number is written as text; accounts.ErrNotAllowed when
// there is none.
func (service *Service) Numbered(ctx context.Context, text string) (Server, error) {
	servers, err := service.All(ctx)
	if err != nil {
		return Server{}, err
	}
	position := slices.IndexFunc(servers, func(server Server) bool { return strconv.FormatInt(server.Number, 10) == text })
	if position < 0 {
		return Server{}, accounts.ErrNotAllowed
	}
	return servers[position], nil
}

// IsAdded says whether a deployment may fetch from this place.
func (service *Service) IsAdded(ctx context.Context, place deployrules.Place) (bool, error) {
	var count int
	err := service.database.QueryRowContext(ctx, "SELECT count(*) FROM git_servers WHERE host = ? AND port = ?", place.Host, place.Port).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("look for the git server %s: %w", place.KnownHostsName(), err)
	}
	return count > 0, nil
}

// Add handles "Add a git server": a host, a port (22 when empty) and the pasted host key lines.
func (service *Service) Add(ctx context.Context, host, port, pastedKeys string) error {
	place, err := checkPlace(host, port)
	if err != nil {
		return err
	}
	keys, err := deployrules.ParseHostKeys(pastedKeys)
	if err != nil {
		return refusedAt(FieldKeys, err)
	}
	return service.alone(ctx, func(ctx context.Context) error {
		servers, err := service.All(ctx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(servers, func(server Server) bool { return server.Place == place }) {
			return refusedAt(FieldHost, errServerTwice)
		}
		if len(servers) >= deployrules.MaxGitServers {
			return refusedAt("", deployrules.ErrTooManyServers)
		}
		if err := service.writeKnownHosts(ctx, append(servers, Server{Place: place, Keys: keys})); err != nil {
			return err
		}
		const statement = "INSERT INTO git_servers (host, port, key_lines, added) VALUES (?, ?, ?, ?)"
		if _, err := service.database.ExecContext(ctx, statement, place.Host, place.Port, keyLines(keys), service.now().UnixNano()); err != nil {
			return fmt.Errorf("store the git server %s: %w", place.KnownHostsName(), err)
		}
		return nil
	})
}

// EditKeys handles the edit of a git server: its host key lines and nothing else. The host, the
// port and the number stay, so the sites that deploy from it are not touched.
func (service *Service) EditKeys(ctx context.Context, number int64, pastedKeys string) error {
	keys, err := deployrules.ParseHostKeys(pastedKeys)
	if err != nil {
		return refusedAt(FieldKeys, err)
	}
	return service.alone(ctx, func(ctx context.Context) error {
		servers, err := service.All(ctx)
		if err != nil {
			return err
		}
		position := slices.IndexFunc(servers, func(server Server) bool { return server.Number == number })
		if position < 0 {
			return accounts.ErrNotAllowed
		}
		servers[position].Keys = keys
		if err := service.writeKnownHosts(ctx, servers); err != nil {
			return err
		}
		if _, err := service.database.ExecContext(ctx, "UPDATE git_servers SET key_lines = ? WHERE number = ?", keyLines(keys), number); err != nil {
			return fmt.Errorf("store the host keys of git server %d: %w", number, err)
		}
		return nil
	})
}

// Delete handles "Delete selected": ticked are the numbers of the rows, each of which must be a
// git server, or nothing is deleted. uses counts the sites that deploy from each place; a server
// that one uses is not deleted.
func (service *Service) Delete(ctx context.Context, ticked []string, uses map[deployrules.Place]int) error {
	if len(ticked) > maxTicked {
		return accounts.ErrNotAllowed
	}
	return service.alone(ctx, func(ctx context.Context) error {
		servers, err := service.All(ctx)
		if err != nil {
			return err
		}
		var numbers []int64
		for _, text := range ticked {
			position := slices.IndexFunc(servers, func(server Server) bool { return strconv.FormatInt(server.Number, 10) == text })
			if position < 0 {
				return accounts.ErrNotAllowed
			}
			if count := uses[servers[position].Place]; count > 0 {
				return refusedAt("", usedError(count))
			}
			numbers = append(numbers, servers[position].Number)
		}
		staying := slices.DeleteFunc(servers, func(server Server) bool { return slices.Contains(numbers, server.Number) })
		if err := service.writeKnownHosts(ctx, staying); err != nil {
			return err
		}
		return service.remove(ctx, numbers)
	})
}

// usedError is the refusal to delete a server that count sites deploy from.
func usedError(count int) error {
	if count == 1 {
		return errors.New("1 site deploys from this server.")
	}
	return fmt.Errorf("%d sites deploy from this server.", count)
}

// remove removes the rows of these servers, all or none.
func (service *Service) remove(ctx context.Context, numbers []int64) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("delete git servers: %w", err)
	}
	defer transaction.Rollback()
	for _, number := range numbers {
		if _, err := transaction.ExecContext(ctx, "DELETE FROM git_servers WHERE number = ?", number); err != nil {
			return fmt.Errorf("delete git servers: %w", err)
		}
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("delete git servers: %w", err)
	}
	return nil
}

// checkPlace checks the host and the port of a new server by their rules.
func checkPlace(host, port string) (deployrules.Place, error) {
	if err := deployrules.CheckHost(host); err != nil {
		return deployrules.Place{}, refusedAt(FieldHost, err)
	}
	place := deployrules.Place{Host: host, Port: deployrules.DefaultPort}
	if port == "" {
		return place, nil
	}
	number, err := deployrules.ParsePort(port)
	if err != nil {
		return deployrules.Place{}, refusedAt(FieldPort, err)
	}
	place.Port = number
	return place, nil
}

func keyLines(keys []deployrules.HostKey) string {
	lines := make([]string, len(keys))
	for position, key := range keys {
		lines[position] = key.Line()
	}
	return strings.Join(lines, "\n")
}

func refusedAt(field string, err error) error {
	return &accounts.FieldError{Field: field, Message: err.Error()}
}

// alone runs a change under the lock. The context it hands on does not end with the browser's
// request: a known_hosts that is written has its rows stored.
func (service *Service) alone(ctx context.Context, change func(ctx context.Context) error) error {
	service.changes.Lock()
	defer service.changes.Unlock()
	return change(context.WithoutCancel(ctx))
}

// writeKnownHosts has the root service write known_hosts whole from these servers.
func (service *Service) writeKnownHosts(ctx context.Context, servers []Server) error {
	fields := rootapi.GitHostsFields{Hosts: make([]rootapi.GitHost, len(servers))}
	for position, server := range servers {
		fields.Hosts[position] = rootapi.GitHost{Host: server.Host, Port: server.Port, Keys: strings.Split(keyLines(server.Keys), "\n")}
	}
	step := steps.Step{Phrase: "Write the host keys of the git servers", Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.WriteGitHosts(ctx, fields)
	}}
	err := sites.RunSteps(ctx, nil, "", step)
	var failed *sites.FailedError
	if errors.As(err, &failed) {
		failed.Reason = "The root service did not write the host keys; the list stays as it was."
	}
	return err
}
