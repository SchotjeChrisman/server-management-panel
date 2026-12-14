// Package settings holds what Administrator settings and the defaults of PHP versions store: each
// setting with its rule and its value on a fresh install, the hostname rule, and the store that
// keeps them in the database and in memory.
package settings

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Schema is the table of this package, for the step that brings a database file up to date.
const Schema = `
CREATE TABLE settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
) STRICT;
`

// LogBackupsAtLeastOneStep is a statement of milestone 10's step: "Apache log backups to keep"
// was 0 to 99 and is 1 to 99, since logrotate throws a log away when it rotates it with 0.
const LogBackupsAtLeastOneStep = "UPDATE settings SET value = '1' WHERE key = 'apache_log_backups' AND value = '0'"

// MonitoringSinceStep is a statement of milestone 11's step: it stores the moment the step ran as
// MonitoringSince.
const MonitoringSinceStep = "INSERT INTO settings (key, value) VALUES ('monitoring_since', CAST(unixepoch() AS TEXT)) ON CONFLICT DO NOTHING"

// FieldError is a refusal the person at the form can do something about: Field is the setting
// that is wrong and Message a sentence to show under it.
type FieldError struct {
	Field   Key
	Message string
}

func (e *FieldError) Error() string {
	return e.Message
}

// Store keeps the settings: in the database, and in memory for every request to read.
type Store struct {
	database *sql.DB

	// lock lets one change run at a time and guards current.
	lock    sync.RWMutex
	current Values
}

// Open reads the settings from the database. A setting nobody saved yet has its value of a fresh
// install; a row this program does not know is left alone.
func Open(ctx context.Context, database *sql.DB) (*Store, error) {
	rows, err := database.QueryContext(ctx, "SELECT key, value FROM settings")
	if err != nil {
		return nil, fmt.Errorf("read the settings: %w", err)
	}
	defer rows.Close()

	stored := make(map[Key]string)
	for rows.Next() {
		var key Key
		var value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, fmt.Errorf("read a setting: %w", err)
		}
		position := slices.IndexFunc(fields, func(field field) bool { return field.key == key })
		if position < 0 {
			continue
		}
		// Checked here once, so that nothing that reads a setting has to doubt it.
		if err := fields[position].checkStored(value); err != nil {
			return nil, fmt.Errorf("the setting %s in the database holds %q: %w", key, value, err)
		}
		stored[key] = value
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the settings: %w", err)
	}
	return &Store{database: database, current: freshInstall().with(stored)}, nil
}

// Current returns the settings as they are now.
func (store *Store) Current() Values {
	store.lock.RLock()
	defer store.lock.RUnlock()
	return store.current
}

// Save checks the form of one card and stores it: all fields of the card or none. typed holds the
// form's fields by key as they were sent; a tick is on when its key is there at all. The first
// field outside its rule is returned as a *FieldError.
//
// A new hostname does not take the old one away at once: see previousHostnameAfter.
func (store *Store) Save(ctx context.Context, card Card, typed map[Key]string) error {
	checked, err := checkCard(card, typed)
	if err != nil {
		return err
	}
	store.lock.Lock()
	defer store.lock.Unlock()
	if card == CardServer {
		if err := checkNameServerPair(checked[NameServer1], checked[NameServer2]); err != nil {
			return err
		}
		previous, err := previousHostnameAfter(store.current, checked[Hostname])
		if err != nil {
			return err
		}
		checked[PreviousHostname] = previous
	}
	return store.write(ctx, checked)
}

// checkCard returns the fields of a card as they are to be stored.
func checkCard(card Card, typed map[Key]string) (map[Key]string, error) {
	checked := make(map[Key]string)
	for _, field := range fields {
		if field.card != card {
			continue
		}
		value, wasSent := typed[field.key]
		if field.isTick() {
			checked[field.key] = tickText(wasSent)
			continue
		}
		if err := field.check(value); err != nil {
			return nil, &FieldError{Field: field.key, Message: err.Error()}
		}
		checked[field.key] = value
	}
	return checked, nil
}

// checkNameServerPair is the rule of NS1 and NS2 together: a new zone names both or neither, so
// both are set or both are empty, and two name servers are two different names.
func checkNameServerPair(first, second string) error {
	switch {
	case first == "" && second != "":
		return &FieldError{Field: NameServer1, Message: "Give NS1 as well, or leave both empty."}
	case first != "" && second == "":
		return &FieldError{Field: NameServer2, Message: "Give NS2 as well, or leave both empty."}
	case first != "" && first == second:
		return &FieldError{Field: NameServer2, Message: "NS2 must be another name than NS1."}
	}
	return nil
}

// previousHostnameAfter returns the previous hostname to keep when the page saves a hostname.
// A hostname saved on the page cannot shut the admin out: the name the panel answered on until
// then keeps answering until an admin has signed in under the new one (HostnameReached). Another
// change before that keeps the same previous name, and once a hostname is set no empty one is taken.
func previousHostnameAfter(current Values, newHostname string) (string, error) {
	oldHostname := current.Text(Hostname)
	previous := current.Text(PreviousHostname)
	if newHostname == "" && oldHostname != "" {
		const message = "Give a hostname. Once the panel has one it answers under no other name, so it cannot be left empty."
		return "", &FieldError{Field: Hostname, Message: message}
	}
	if newHostname == oldHostname {
		return previous, nil
	}
	if previous == "" {
		previous = oldHostname
	}
	if previous == newHostname {
		// Changed back to the name that answered all along: there is no second name to keep.
		return "", nil
	}
	return previous, nil
}

// SetHostname sets the hostname outright and removes the previous one. It is for the command on
// the server, whose user cannot be shut out of the panel by a wrong name.
func (store *Store) SetHostname(ctx context.Context, hostname string) error {
	if err := CheckHostname(hostname); err != nil {
		return err
	}
	store.lock.Lock()
	defer store.lock.Unlock()
	return store.write(ctx, map[Key]string{Hostname: hostname, PreviousHostname: ""})
}

// SetFirewallOn stores whether the firewall is on.
func (store *Store) SetFirewallOn(ctx context.Context, isOn bool) error {
	store.lock.Lock()
	defer store.lock.Unlock()
	return store.write(ctx, map[Key]string{FirewallOn: tickText(isOn)})
}

// SetSSHPasswordLogins stores the word of the SSH switch: empty, "on" or "off".
func (store *Store) SetSSHPasswordLogins(ctx context.Context, word string) error {
	store.lock.Lock()
	defer store.lock.Unlock()
	return store.write(ctx, map[Key]string{SSHPasswordLogins: word})
}

// SetHeartbeat stores the heartbeat's address, empty for no calls, and its seconds between two
// calls. Package notify checks both before.
func (store *Store) SetHeartbeat(ctx context.Context, address string, everySeconds int) error {
	store.lock.Lock()
	defer store.lock.Unlock()
	return store.write(ctx, map[Key]string{HeartbeatAddress: address, HeartbeatEvery: strconv.Itoa(everySeconds)})
}

// NoteSecurityUpdates is told by the count at 00:10 whether security updates wait. The first
// count that finds some stores its moment, later counts leave that moment as it is, and a count
// that finds none empties it.
func (store *Store) NoteSecurityUpdates(ctx context.Context, areWaiting bool, moment time.Time) error {
	store.lock.Lock()
	defer store.lock.Unlock()
	stored := store.current.Text(SecurityUpdateSince)
	switch {
	case areWaiting && stored == "":
		return store.write(ctx, map[Key]string{SecurityUpdateSince: strconv.FormatInt(moment.Unix(), 10)})
	case !areWaiting && stored != "":
		return store.write(ctx, map[Key]string{SecurityUpdateSince: ""})
	}
	return nil
}

// HostnameReached is told the name an admin has just signed in under. When that is the hostname,
// the name is proven to reach the panel and the previous hostname is removed.
func (store *Store) HostnameReached(ctx context.Context, name string) error {
	store.lock.Lock()
	defer store.lock.Unlock()
	if name != store.current.Text(Hostname) || store.current.Text(PreviousHostname) == "" {
		return nil
	}
	return store.write(ctx, map[Key]string{PreviousHostname: ""})
}

// write stores the changed settings in one transaction and only then lets the program see them.
// The caller holds the lock.
func (store *Store) write(ctx context.Context, changed map[Key]string) error {
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("save the settings: %w", err)
	}
	defer transaction.Rollback()

	const statement = "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value"
	for key, value := range changed {
		if _, err := transaction.ExecContext(ctx, statement, string(key), value); err != nil {
			return fmt.Errorf("save the setting %s: %w", key, err)
		}
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("save the settings: %w", err)
	}
	store.current = store.current.with(changed)
	return nil
}
