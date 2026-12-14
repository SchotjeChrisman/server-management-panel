package accounts

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// What two packages would hand the step: one replaces a table of milestone 1, one brings a new one.
const (
	sessionsOfMilestoneOne = "CREATE TABLE sessions (token_hash TEXT PRIMARY KEY, username TEXT NOT NULL) STRICT"
	sessionsAnew           = "DROP TABLE IF EXISTS sessions; CREATE TABLE sessions (token_hash TEXT PRIMARY KEY, kept INTEGER NOT NULL) STRICT;"
	settingsTable          = "CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL) STRICT;"
	brokenStatement        = "CREATE TABLE broken ("
)

func userVersion(t *testing.T, database *sql.DB) int {
	t.Helper()
	var version int
	if err := database.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	return version
}

func countRows(t *testing.T, database *sql.DB, table string) int {
	t.Helper()
	var count int
	if err := database.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func hasTable(t *testing.T, database *sql.DB, table string) bool {
	t.Helper()
	var count int
	if err := database.QueryRow("SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = ?", table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count == 1
}

// newMilestoneOneFile returns a database as milestone 1 left it: no version, an account, and a
// session in the sessions table of that milestone.
func newMilestoneOneFile(t *testing.T) (*sql.DB, *Store) {
	t.Helper()
	database, err := OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store, err := NewStore(context.Background(), database)
	if err != nil {
		t.Fatal(err)
	}
	put(t, store, boss)
	if _, err := database.Exec(sessionsOfMilestoneOne + "; INSERT INTO sessions VALUES ('a hash', 'boss')"); err != nil {
		t.Fatal(err)
	}
	return database, store
}

func TestUpgradeSchemaFromAMilestoneOneFile(t *testing.T) {
	ctx := context.Background()
	database, store := newMilestoneOneFile(t)
	if version := userVersion(t, database); version != 0 {
		t.Fatalf("a milestone 1 file reads version %d, want 0", version)
	}

	if err := UpgradeSchema(ctx, database, sessionsAnew, settingsTable); err != nil {
		t.Fatal(err)
	}
	if version := userVersion(t, database); version != milestoneTwoVersion {
		t.Errorf("the file reads version %d, want %d", version, milestoneTwoVersion)
	}
	if count := countRows(t, database, "sessions"); count != 0 {
		t.Errorf("%d sessions of milestone 1 are left", count)
	}
	if _, err := database.Exec("INSERT INTO sessions (token_hash, kept) VALUES ('another hash', 1)"); err != nil {
		t.Errorf("the sessions table is not the new one: %v", err)
	}
	if !hasTable(t, database, "settings") {
		t.Error("the new table was not made")
	}
	if !exists(t, store, "boss") {
		t.Error("the account of milestone 1 is gone")
	}

	// A file that is up to date is not touched: these statements would fail or empty a table.
	if err := UpgradeSchema(ctx, database, sessionsAnew, settingsTable, brokenStatement); err != nil {
		t.Fatalf("the step on a file that is up to date: %v", err)
	}
	if count := countRows(t, database, "sessions"); count != 1 {
		t.Errorf("the step ran again on a file that is up to date: %d sessions, want 1", count)
	}
}

func TestUpgradeSchemaBrokenOffLeavesTheFileAsItWas(t *testing.T) {
	ctx := context.Background()
	database, store := newMilestoneOneFile(t)

	if err := UpgradeSchema(ctx, database, sessionsAnew, settingsTable, brokenStatement); err == nil {
		t.Fatal("a step with a broken statement reported no error")
	}
	if version := userVersion(t, database); version != 0 {
		t.Errorf("the file reads version %d after a step that broke off, want 0", version)
	}
	var username string
	if err := database.QueryRow("SELECT username FROM sessions WHERE token_hash = 'a hash'").Scan(&username); err != nil || username != "boss" {
		t.Errorf("the old sessions table is not as it was: %q, %v", username, err)
	}
	if hasTable(t, database, "settings") {
		t.Error("a table of the step that broke off is there")
	}

	// The next start finishes it.
	if err := UpgradeSchema(ctx, database, sessionsAnew, settingsTable); err != nil {
		t.Fatal(err)
	}
	if version := userVersion(t, database); version != milestoneTwoVersion {
		t.Errorf("the file reads version %d, want %d", version, milestoneTwoVersion)
	}
	if count := countRows(t, database, "sessions"); count != 0 || !hasTable(t, database, "settings") {
		t.Errorf("the second try left %d old sessions, and has the new table: %v", count, hasTable(t, database, "settings"))
	}
	if !exists(t, store, "boss") {
		t.Error("the account of milestone 1 is gone")
	}
}

func TestUpgradeSchemaOfANewFile(t *testing.T) {
	database, err := OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := UpgradeSchema(context.Background(), database, sessionsAnew, settingsTable); err != nil {
		t.Fatal(err)
	}
	if version := userVersion(t, database); version != milestoneTwoVersion || !hasTable(t, database, "sessions") || !hasTable(t, database, "settings") {
		t.Errorf("a new file reads version %d and lacks a table", version)
	}
}

// The step of a later milestone runs on a file of the milestone before it, once.
func TestUpgradeSchemaToTheNextMilestone(t *testing.T) {
	ctx := context.Background()
	database, _ := newMilestoneOneFile(t)
	const domainsTable = "CREATE TABLE domains (name TEXT PRIMARY KEY) STRICT; INSERT INTO domains VALUES ('example.com');"

	if err := UpgradeSchema(ctx, database, sessionsAnew, settingsTable); err != nil {
		t.Fatal(err)
	}
	if err := UpgradeSchemaTo(ctx, database, SchemaVersion, domainsTable); err != nil {
		t.Fatal(err)
	}
	if version := userVersion(t, database); version != SchemaVersion || countRows(t, database, "domains") != 1 {
		t.Fatalf("the file reads version %d, want %d and the new table", version, SchemaVersion)
	}

	// At the next start both steps find their work done: the first would empty a table, the
	// second would fail on the table that is there.
	if _, err := database.Exec("INSERT INTO sessions (token_hash, kept) VALUES ('another hash', 1)"); err != nil {
		t.Fatal(err)
	}
	if err := UpgradeSchema(ctx, database, sessionsAnew, settingsTable); err != nil {
		t.Fatal(err)
	}
	if err := UpgradeSchemaTo(ctx, database, SchemaVersion, domainsTable); err != nil {
		t.Fatalf("the step on a file that is up to date: %v", err)
	}
	if version := userVersion(t, database); version != SchemaVersion || countRows(t, database, "sessions") != 1 {
		t.Errorf("a second start changed the file: version %d, %d sessions", version, countRows(t, database, "sessions"))
	}
}

func TestUpgradeSchemaToBrokenOffLeavesTheFileAsItWas(t *testing.T) {
	ctx := context.Background()
	database, _ := newMilestoneOneFile(t)
	if err := UpgradeSchema(ctx, database, sessionsAnew, settingsTable); err != nil {
		t.Fatal(err)
	}
	if err := UpgradeSchemaTo(ctx, database, SchemaVersion, "CREATE TABLE domains (name TEXT PRIMARY KEY) STRICT;", brokenStatement); err == nil {
		t.Fatal("a step with a broken statement reported no error")
	}
	if version := userVersion(t, database); version != milestoneTwoVersion || hasTable(t, database, "domains") {
		t.Errorf("the file reads version %d after a step that broke off, and has its table: %v", version, hasTable(t, database, "domains"))
	}
}

func TestAFileOfANewerSchemaIsRefusedAndLeftAsItWas(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "panel.db")
	database, err := OpenDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	newer := fmt.Sprintf("CREATE TABLE of_a_newer_panel (name TEXT) STRICT; PRAGMA user_version = %d", SchemaVersion+1)
	if _, err := database.Exec(newer); err != nil {
		t.Fatal(err)
	}
	database.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	database, err = OpenDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	want := fmt.Sprintf("The database is of schema %d, newer than this panel's %d: the panel that wrote it is newer than this one.", SchemaVersion+1, SchemaVersion)
	if err := CheckSchemaNotNewer(ctx, database); err == nil || err.Error() != want {
		t.Fatalf("a newer file: %v", err)
	}
	database.Close()
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the check changed the file")
	}
}

func TestAFileOfThisSchemaOrOlderIsTaken(t *testing.T) {
	database, _ := newMilestoneOneFile(t)
	if err := CheckSchemaNotNewer(context.Background(), database); err != nil {
		t.Error(err)
	}
	if _, err := database.Exec(fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion)); err != nil {
		t.Fatal(err)
	}
	if err := CheckSchemaNotNewer(context.Background(), database); err != nil {
		t.Error(err)
	}
}
