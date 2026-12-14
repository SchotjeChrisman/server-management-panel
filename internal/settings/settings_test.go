package settings

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/releaserules"
)

func TestCheckHostname(t *testing.T) {
	label63 := strings.Repeat("a", 63)
	// Four labels of 61, 63, 63 and 63 bytes and three dots are 253 bytes.
	name253 := strings.Repeat("a", 61) + "." + label63 + "." + label63 + "." + label63

	tests := []struct {
		name  string
		taken bool
	}{
		{"panel.example.com", true},
		{"a.b", true},
		{"web-01.example.net", true},
		{"1.2.3.x4", true},
		{"xn--bcher-kva.example", true},
		{label63 + ".example", true},
		{name253, true},

		{"", false},
		{"localhost", false},
		{"panel.example.com.", false},
		{".example.com", false},
		{"panel..example.com", false},
		{"Panel.example.com", false},
		{"panel.example.COM", false},
		{"-panel.example.com", false},
		{"panel-.example.com", false},
		{"panel.example.-com", false},
		{"pan_el.example.com", false},
		{"pan el.example.com", false},
		{"panel.example.com:2222", false},
		{"bücher.example", false},
		{"127.0.0.1", false},
		{"panel.example.123", false},
		{"[::1]", false},
		{label63 + "a.example", false},
		{"a" + name253, false},
	}
	for _, test := range tests {
		if err := CheckHostname(test.name); (err == nil) != test.taken {
			t.Errorf("CheckHostname(%q) = %v, want taken %v", test.name, err, test.taken)
		}
	}
}

// validCard returns a form of the card that passes: every field as on a fresh install, and a
// hostname where one must not be empty.
func validCard(card Card) map[Key]string {
	typed := make(map[Key]string)
	for _, field := range fields {
		if field.card != card {
			continue
		}
		if field.isTick() && field.fallback == tickOff {
			continue
		}
		typed[field.key] = field.fallback
	}
	return typed
}

func TestRuleOfEachSetting(t *testing.T) {
	notNumbers := []string{"", " 5", "5 ", "+5", "-5", "05", "5.0", "5e1", "0x5", "five", "٥", "1_0", "99999999999999999999"}
	notHostnames := []string{"localhost", "Panel.example.com", "panel.example.com.", "10.0.0.1"}

	tests := []struct {
		key     Key
		taken   []string
		refused []string
	}{
		{BackupMaxDiskUsagePercent, []string{"0", "60", "100"}, append([]string{"101"}, notNumbers...)},
		{Hostname, []string{"", "panel.example.com"}, notHostnames},
		{NameServer1, []string{"", "ns1.example.net"}, notHostnames},
		{NameServer2, []string{"", "ns2.example.net"}, notHostnames},
		{TimeoutSeconds, []string{"1", "20", "3600"}, append([]string{"0", "3601"}, notNumbers...)},
		{SessionTimeoutMinutes, []string{"5", "60", "1440"}, append([]string{"0", "4", "1441"}, notNumbers...)},
		{MaxUploadBytes, []string{"1", "10485760", "2147483647"}, append([]string{"0", "2147483648"}, notNumbers...)},
		{ApacheLogBackups, []string{"1", "3", "99"}, append([]string{"0", "100"}, notNumbers...)},
		{FailedSignInsBeforeBlock, []string{"3", "10", "100"}, append([]string{"0", "2", "101"}, notNumbers...)},
		{PartitionWarningPercent, []string{"1", "90", "100"}, append([]string{"0", "101"}, notNumbers...)},
		{PartitionCheckEvery, []string{"hour", "day", "week"}, []string{"", "Day", "month", "day "}},
		{ReleaseChannel, []string{"stable", "testing", "rolling"}, []string{"", "Stable", "beta", "stable "}},
		{PHPMemoryLimit, []string{"16M", "256M", "1024M"}, append([]string{"15M", "1025M", "256", "256m", "256MB", "1G"}, notNumbers...)},
		{PHPUploadLimit, []string{"1M", "64M", "1024M"}, append([]string{"0M", "1025M", "64", "64m"}, notNumbers...)},
		{PHPRunSeconds, []string{"1", "60", "300"}, append([]string{"0", "301", "60s", "60 seconds"}, notNumbers...)},
		{BackupHour, []string{"0", "3", "23"}, append([]string{"24"}, notNumbers...)},
		{BackupDailyKept, []string{"1", "14", "90"}, append([]string{"0", "91"}, notNumbers...)},
		{BackupWeeklyKept, []string{"0", "8", "52"}, append([]string{"53"}, notNumbers...)},
		{BackupStorage, []string{"1", "2", "2147483647"}, append([]string{"0", "2147483648"}, notNumbers...)},
	}
	covered := make(map[Key]bool)
	for _, test := range tests {
		covered[test.key] = true
		position := slices.IndexFunc(fields, func(field field) bool { return field.key == test.key })
		card := fields[position].card
		for _, value := range test.taken {
			typed := validCard(card)
			typed[test.key] = value
			if _, err := checkCard(card, typed); err != nil {
				t.Errorf("%s = %q: %v", test.key, value, err)
			}
		}
		for _, value := range test.refused {
			typed := validCard(card)
			typed[test.key] = value
			var fieldError *FieldError
			if _, err := checkCard(card, typed); !errors.As(err, &fieldError) || fieldError.Field != test.key {
				t.Errorf("%s = %q: %v, want a FieldError on that field", test.key, value, err)
			}
		}
	}
	for _, field := range fields {
		if field.card != "" && !field.isTick() && !covered[field.key] {
			t.Errorf("the setting %s has no test of its rule", field.key)
		}
	}
}

func TestFreshInstall(t *testing.T) {
	store := newTestStore(t)
	values := store.Current()

	wantOn := map[Key]bool{
		NotifyAdminsOfDownService:    true,
		Overselling:                  false,
		SuspendResellerOverBandwidth: false,
		ResellersBackUpUsers:         true,
		UpdatePanelAutomatically:     false,
		LostPasswordRecovery:         true,
		NeverBlockLoopback:           false,
		PHPOPcache:                   true,
		BackupScheduleOn:             false,
		FirewallOn:                   false,
	}
	for key, want := range wantOn {
		if values.IsOn(key) != want {
			t.Errorf("%s is on: %v, want %v", key, values.IsOn(key), want)
		}
	}
	wantNumber := map[Key]int{
		BackupMaxDiskUsagePercent: 60,
		TimeoutSeconds:            20,
		SessionTimeoutMinutes:     60,
		MaxUploadBytes:            10485760,
		ApacheLogBackups:          3,
		FailedSignInsBeforeBlock:  10,
		PartitionWarningPercent:   90,
		PHPRunSeconds:             60,
		BackupHour:                3,
		BackupDailyKept:           14,
		BackupWeeklyKept:          8,
		BackupStorage:             1,
		HeartbeatEvery:            60,
	}
	for key, want := range wantNumber {
		if values.Number(key) != want {
			t.Errorf("%s = %d, want %d", key, values.Number(key), want)
		}
	}
	wantText := map[Key]string{
		Hostname: "", NameServer1: "", NameServer2: "", PartitionCheckEvery: EveryDay, PreviousHostname: "",
		PHPMemoryLimit: "256M", PHPUploadLimit: "64M", SSHPasswordLogins: "", ReleaseChannel: "stable", MonitoringSince: "",
		HeartbeatAddress: "", SecurityUpdateSince: "",
	}
	for key, want := range wantText {
		if values.Text(key) != want {
			t.Errorf("%s = %q, want %q", key, values.Text(key), want)
		}
	}
	if len(wantOn)+len(wantNumber)+len(wantText) != len(fields) {
		t.Errorf("%d settings were looked at, the program has %d", len(wantOn)+len(wantNumber)+len(wantText), len(fields))
	}
	if names := values.Hostnames(); len(names) != 0 {
		t.Errorf("a fresh install answers under %v", names)
	}
}

func TestNumberOfASettingThatIsNoNumberStopsLoudly(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("the hostname was read as a number")
		}
	}()
	freshInstall().Number(Hostname)
}

func TestSaveStoresACardAndKeepsItOverARestart(t *testing.T) {
	ctx := context.Background()
	database := newTestDatabase(t)
	store := openStore(t, database)

	administrator := map[Key]string{Overselling: "on", BackupMaxDiskUsagePercent: "75", ReleaseChannel: releaserules.Testing}
	if err := store.Save(ctx, CardAdministrator, administrator); err != nil {
		t.Fatal(err)
	}
	server := validCard(CardServer)
	server[SessionTimeoutMinutes] = "15"
	server[FailedSignInsBeforeBlock] = "3"
	server[NeverBlockLoopback] = "on"
	server[PartitionCheckEvery] = EveryWeek
	delete(server, LostPasswordRecovery)
	if err := store.Save(ctx, CardServer, server); err != nil {
		t.Fatal(err)
	}

	for name, values := range map[string]Values{"after the save": store.Current(), "after a restart": openStore(t, database).Current()} {
		if !values.IsOn(Overselling) || values.IsOn(NotifyAdminsOfDownService) || values.IsOn(ResellersBackUpUsers) {
			t.Errorf("%s: the ticks of the first card are not as sent", name)
		}
		if values.Text(ReleaseChannel) != releaserules.Testing {
			t.Errorf("%s: the release channel is %q", name, values.Text(ReleaseChannel))
		}
		if values.Number(BackupMaxDiskUsagePercent) != 75 || values.Number(SessionTimeoutMinutes) != 15 || values.Number(FailedSignInsBeforeBlock) != 3 {
			t.Errorf("%s: the numbers are not as sent", name)
		}
		if !values.IsOn(NeverBlockLoopback) || values.IsOn(LostPasswordRecovery) || values.Text(PartitionCheckEvery) != EveryWeek {
			t.Errorf("%s: the second card is not as sent", name)
		}
		if values.Number(TimeoutSeconds) != 20 {
			t.Errorf("%s: a field sent as it was changed to %d", name, values.Number(TimeoutSeconds))
		}
	}
}

func TestSaveWritesAllFieldsOfACardOrNone(t *testing.T) {
	ctx := context.Background()
	database := newTestDatabase(t)
	store := openStore(t, database)

	server := validCard(CardServer)
	server[Hostname] = "panel.example.com"
	server[SessionTimeoutMinutes] = "30"
	server[NeverBlockLoopback] = "on"
	server[PartitionWarningPercent] = "101"
	var fieldError *FieldError
	if err := store.Save(ctx, CardServer, server); !errors.As(err, &fieldError) || fieldError.Field != PartitionWarningPercent {
		t.Fatalf("a card with one wrong field: %v, want a FieldError on %s", err, PartitionWarningPercent)
	}

	for name, values := range map[string]Values{"after the refusal": store.Current(), "after a restart": openStore(t, database).Current()} {
		if !maps.Equal(values.text, freshInstall().text) {
			t.Errorf("%s the settings are %v, want those of a fresh install", name, values.text)
		}
	}
	if rows := storedRows(t, database); len(rows) != 0 {
		t.Errorf("the refused card left the rows %v", rows)
	}
}

func TestSaveOfOneCardLeavesTheOtherAlone(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	server := validCard(CardServer)
	server[TimeoutSeconds] = "99"
	if err := store.Save(ctx, CardServer, server); err != nil {
		t.Fatal(err)
	}
	// A form of the first card that also carries a field of the second one.
	administrator := map[Key]string{BackupMaxDiskUsagePercent: "10", ReleaseChannel: releaserules.Stable, TimeoutSeconds: "1", PreviousHostname: "evil.example.com"}
	if err := store.Save(ctx, CardAdministrator, administrator); err != nil {
		t.Fatal(err)
	}
	values := store.Current()
	if values.Number(TimeoutSeconds) != 99 || values.Text(PreviousHostname) != "" {
		t.Errorf("the first card changed the timeout to %d and the previous hostname to %q", values.Number(TimeoutSeconds), values.Text(PreviousHostname))
	}
	if values.Number(BackupMaxDiskUsagePercent) != 10 {
		t.Error("the first card was not saved")
	}
}

// Rule: the defaults of PHP versions are four settings of a card of their own; a save of it
// stores them, a switch that is not sent is off, and no other card changes.
func TestSaveOfThePHPDefaults(t *testing.T) {
	ctx := context.Background()
	database := newTestDatabase(t)
	store := openStore(t, database)

	typed := map[Key]string{PHPMemoryLimit: "512M", PHPUploadLimit: "128M", PHPRunSeconds: "120", TimeoutSeconds: "1"}
	if err := store.Save(ctx, CardPHP, typed); err != nil {
		t.Fatal(err)
	}
	for name, values := range map[string]Values{"after the save": store.Current(), "after a restart": openStore(t, database).Current()} {
		if values.Text(PHPMemoryLimit) != "512M" || values.Text(PHPUploadLimit) != "128M" || values.Number(PHPRunSeconds) != 120 || values.IsOn(PHPOPcache) {
			t.Errorf("%s the defaults are %v, want 512M, 128M, 120 and OPcache off", name, values.text)
		}
		if values.Number(TimeoutSeconds) != 20 {
			t.Errorf("%s: the card of the PHP defaults changed the timeout to %d", name, values.Number(TimeoutSeconds))
		}
	}
}

// saveHostname saves the second card as it is with another hostname, the way the page does.
func saveHostname(store *Store, hostname string) error {
	server := validCard(CardServer)
	server[Hostname] = hostname
	return store.Save(context.Background(), CardServer, server)
}

func wantHostnames(t *testing.T, store *Store, when, hostname, previous string) {
	t.Helper()
	values := store.Current()
	if values.Text(Hostname) != hostname || values.Text(PreviousHostname) != previous {
		t.Fatalf("%s: hostname %q and previous hostname %q, want %q and %q", when, values.Text(Hostname), values.Text(PreviousHostname), hostname, previous)
	}
}

func TestHostnameSavedOnThePageKeepsThePreviousOne(t *testing.T) {
	ctx := context.Background()
	database := newTestDatabase(t)
	store := openStore(t, database)
	mustSave := func(hostname string) {
		t.Helper()
		if err := saveHostname(store, hostname); err != nil {
			t.Fatal(err)
		}
	}

	mustSave("first.example.com")
	wantHostnames(t, store, "the first hostname", "first.example.com", "")

	mustSave("first.example.com")
	wantHostnames(t, store, "the same hostname again", "first.example.com", "")

	mustSave("second.example.com")
	wantHostnames(t, store, "a new hostname", "second.example.com", "first.example.com")
	if names := store.Current().Hostnames(); !slices.Equal(names, []string{"second.example.com", "first.example.com"}) {
		t.Errorf("the panel answers under %v, want both names", names)
	}

	mustSave("third.example.com")
	wantHostnames(t, store, "another change before an admin signed in", "third.example.com", "first.example.com")
	wantHostnames(t, openStore(t, database), "after a restart", "third.example.com", "first.example.com")

	var fieldError *FieldError
	if err := saveHostname(store, ""); !errors.As(err, &fieldError) || fieldError.Field != Hostname {
		t.Errorf("an empty hostname once one is set: %v, want a FieldError on the hostname", err)
	}
	wantHostnames(t, store, "after the empty one was refused", "third.example.com", "first.example.com")

	for _, name := range []string{"first.example.com", "second.example.com", "localhost", ""} {
		if err := store.HostnameReached(ctx, name); err != nil {
			t.Fatal(err)
		}
		wantHostnames(t, store, "an admin signed in under "+name, "third.example.com", "first.example.com")
	}
	if err := store.HostnameReached(ctx, "third.example.com"); err != nil {
		t.Fatal(err)
	}
	wantHostnames(t, store, "an admin signed in under the new name", "third.example.com", "")
	wantHostnames(t, openStore(t, database), "after a restart", "third.example.com", "")

	mustSave("fourth.example.com")
	mustSave("third.example.com")
	wantHostnames(t, store, "changed back to the name that answered all along", "third.example.com", "")
}

func TestSetHostnameSetsTheNameOutright(t *testing.T) {
	ctx := context.Background()
	database := newTestDatabase(t)
	store := openStore(t, database)

	for _, name := range []string{"", "localhost", "Panel.example.com", "panel.example.com.", "192.0.2.1"} {
		if err := store.SetHostname(ctx, name); err == nil {
			t.Errorf("the hostname %q was taken", name)
		}
	}
	wantHostnames(t, store, "after names outside the rule", "", "")

	if err := saveHostname(store, "first.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := saveHostname(store, "second.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetHostname(ctx, "third.example.com"); err != nil {
		t.Fatal(err)
	}
	wantHostnames(t, store, "set on the server", "third.example.com", "")
	wantHostnames(t, openStore(t, database), "after a restart", "third.example.com", "")
}

func TestSetFirewallOnIsKept(t *testing.T) {
	ctx := context.Background()
	database := newTestDatabase(t)
	if err := openStore(t, database).SetFirewallOn(ctx, true); err != nil {
		t.Fatal(err)
	}
	if !openStore(t, database).Current().IsOn(FirewallOn) {
		t.Error("the firewall is off after a restart")
	}
}

// Rule: the heartbeat's address and pace are kept, and Open refuses an address with a control
// character and a pace outside the three choices.
func TestTheHeartbeatIsKept(t *testing.T) {
	ctx := context.Background()
	database := newTestDatabase(t)
	if err := openStore(t, database).SetHeartbeat(ctx, "https://hc.example.net/ping/3f9a61c2", 300); err != nil {
		t.Fatal(err)
	}
	current := openStore(t, database).Current()
	if current.Text(HeartbeatAddress) != "https://hc.example.net/ping/3f9a61c2" || current.Number(HeartbeatEvery) != 300 {
		t.Errorf("after a restart the heartbeat is %q every %d", current.Text(HeartbeatAddress), current.Number(HeartbeatEvery))
	}
	for key, stored := range map[Key]string{HeartbeatAddress: "https://hc.example.net/\nping", HeartbeatEvery: "120"} {
		if _, err := database.ExecContext(ctx, "UPDATE settings SET value = ? WHERE key = ?", stored, string(key)); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(ctx, database); err == nil {
			t.Errorf("Open took %s = %q", key, stored)
		}
		if _, err := database.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", string(key)); err != nil {
			t.Fatal(err)
		}
	}
}

// Rule: security_update_since is set to the count's moment when security updates wait and it is
// empty, is not moved by the next count that finds them, and is emptied by a count that finds none.
func TestSecurityUpdateSinceMovesOnlyWhenTheUpdatesBeginOrEnd(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	first := time.Date(2026, 12, 1, 0, 10, 0, 0, time.UTC)
	if err := store.NoteSecurityUpdates(ctx, true, first); err != nil {
		t.Fatal(err)
	}
	if err := store.NoteSecurityUpdates(ctx, true, first.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	if since := store.Current().SecurityUpdateSince(); !since.Equal(first) {
		t.Errorf("after two counts with updates the setting is %v, want %v", since, first)
	}
	if err := store.NoteSecurityUpdates(ctx, false, first.AddDate(0, 0, 2)); err != nil {
		t.Fatal(err)
	}
	if since := store.Current().SecurityUpdateSince(); !since.IsZero() {
		t.Errorf("after a count without updates the setting is %v, want empty", since)
	}
}

// Rule: ssh_password_logins is empty on a fresh install, keeps the word it was given, and Open
// refuses a stored word that is not empty, on or off.
func TestSSHPasswordLoginsIsKept(t *testing.T) {
	ctx := context.Background()
	database := newTestDatabase(t)
	if word := openStore(t, database).Current().Text(SSHPasswordLogins); word != "" {
		t.Fatalf("a fresh install has %q, want nothing", word)
	}
	if err := openStore(t, database).SetSSHPasswordLogins(ctx, "off"); err != nil {
		t.Fatal(err)
	}
	if word := openStore(t, database).Current().Text(SSHPasswordLogins); word != "off" {
		t.Errorf("after a restart the word is %q, want off", word)
	}
	if _, err := database.ExecContext(ctx, "UPDATE settings SET value = 'yes' WHERE key = ?", string(SSHPasswordLogins)); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, database); err == nil {
		t.Error("Open took the word yes")
	}
}

// Rule: the step of milestone 10 makes a stored 0 of "Apache log backups to keep" a 1 and leaves
// every other value, and every other setting, as it was; Open takes the result.
func TestTheStepOfMilestoneTenMakesAStoredZeroLogBackupAOne(t *testing.T) {
	ctx := context.Background()
	for stored, want := range map[string]string{"0": "1", "7": "7"} {
		database := newTestDatabase(t)
		if _, err := database.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES ('apache_log_backups', ?), ('backup_hour', '0')", stored); err != nil {
			t.Fatal(err)
		}
		if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, LogBackupsAtLeastOneStep); err != nil {
			t.Fatal(err)
		}
		if got := openStore(t, database).Current().Number(ApacheLogBackups); strconv.Itoa(got) != want {
			t.Errorf("a stored %s reads %d after the step, want %s", stored, got, want)
		}
		var hour string
		if err := database.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'backup_hour'").Scan(&hour); err != nil || hour != "0" {
			t.Errorf("the step changed another setting: %q, %v", hour, err)
		}
	}
}

// Rule: the step of milestone 11 stores the moment it ran as MonitoringSince, once, and Open takes
// it; a file without it reads the zero time.
func TestTheStepOfMilestoneElevenStoresWhenMonitoringBegan(t *testing.T) {
	ctx := context.Background()
	database := newTestDatabase(t)
	if !openStore(t, database).Current().MonitoringSince().IsZero() {
		t.Error("a file without the step has a moment")
	}
	before := time.Now().Truncate(time.Second)
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, MonitoringSinceStep); err != nil {
		t.Fatal(err)
	}
	since := openStore(t, database).Current().MonitoringSince()
	if since.Before(before) || since.After(time.Now()) {
		t.Errorf("MonitoringSince = %v, want the moment of the step, after %v", since, before)
	}
	if _, err := database.ExecContext(ctx, MonitoringSinceStep); err != nil {
		t.Fatal(err)
	}
	if again := openStore(t, database).Current().MonitoringSince(); !again.Equal(since) {
		t.Errorf("the statement run again moved the moment from %v to %v", since, again)
	}
}

func TestOpenRefusesAStoredValueOutsideItsRule(t *testing.T) {
	ctx := context.Background()
	for key, value := range map[Key]string{
		SessionTimeoutMinutes: "soon", Overselling: "maybe", Hostname: "Not A Name", MonitoringSince: "-5",
	} {
		database := newTestDatabase(t)
		if _, err := database.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES (?, ?)", string(key), value); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(ctx, database); err == nil {
			t.Errorf("the settings were opened with %s = %q", key, value)
		}
	}

	database := newTestDatabase(t)
	if _, err := database.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES ('of_a_later_panel', 'x')"); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, database); err != nil {
		t.Errorf("a row this program does not know: %v", err)
	}
}

func newTestStore(t *testing.T) *Store {
	t.Helper()
	return openStore(t, newTestDatabase(t))
}

func newTestDatabase(t *testing.T) *sql.DB {
	t.Helper()
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := accounts.UpgradeSchema(context.Background(), database, Schema); err != nil {
		t.Fatal(err)
	}
	return database
}

func openStore(t *testing.T, database *sql.DB) *Store {
	t.Helper()
	store, err := Open(context.Background(), database)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func storedRows(t *testing.T, database *sql.DB) map[string]string {
	t.Helper()
	rows, err := database.Query("SELECT key, value FROM settings")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	stored := make(map[string]string)
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			t.Fatal(err)
		}
		stored[key] = value
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return stored
}

// Rule: NS1 and NS2 are saved as a pair: both set or both empty, and two different names. A
// refused pair changes nothing.
func TestNameServersAreSavedAsAPair(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	tests := []struct {
		first, second string
		refusedAt     Key
	}{
		{"ns1.example.net", "", NameServer2},
		{"", "ns2.example.net", NameServer1},
		{"ns1.example.net", "ns1.example.net", NameServer2},
	}
	for _, test := range tests {
		server := validCard(CardServer)
		server[NameServer1], server[NameServer2] = test.first, test.second
		var fieldError *FieldError
		if err := store.Save(ctx, CardServer, server); !errors.As(err, &fieldError) || fieldError.Field != test.refusedAt {
			t.Errorf("NS1 %q and NS2 %q: %v, want a FieldError on %s", test.first, test.second, err, test.refusedAt)
		}
	}
	if names := store.Current().ServerNames(); len(names) != 0 {
		t.Errorf("a refused pair left the server names %v", names)
	}

	for _, pair := range [][2]string{{"ns1.example.net", "ns2.example.net"}, {"", ""}} {
		server := validCard(CardServer)
		server[NameServer1], server[NameServer2] = pair[0], pair[1]
		if err := store.Save(ctx, CardServer, server); err != nil {
			t.Errorf("NS1 %q and NS2 %q: %v", pair[0], pair[1], err)
		}
	}
}

// Rule: the server's own names are the hostname, the previous hostname while it is kept, NS1
// and NS2.
func TestServerNames(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	if err := store.SetHostname(ctx, "old.example.net"); err != nil {
		t.Fatal(err)
	}
	server := validCard(CardServer)
	server[Hostname], server[NameServer1], server[NameServer2] = "panel.example.net", "ns1.example.org", "ns2.example.org"
	if err := store.Save(ctx, CardServer, server); err != nil {
		t.Fatal(err)
	}
	want := []string{"panel.example.net", "old.example.net", "ns1.example.org", "ns2.example.org"}
	if got := store.Current().ServerNames(); !slices.Equal(got, want) {
		t.Errorf("the server's names are %v, want %v", got, want)
	}
}
