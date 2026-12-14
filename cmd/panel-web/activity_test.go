package main

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
)

// startedPanel brings a panel up as serve does, without listening.
func startedPanel(t *testing.T, data testData, service *accounts.Service) *panel {
	t.Helper()
	where := places{setupCodePath: filepath.Join(data.folder, "setup-code"), tlsFolder: filepath.Join(data.folder, "tls")}
	panel, err := newServer(context.Background(), data.database, data.store, service, data.settings, where)
	if err != nil {
		t.Fatal(err)
	}
	return panel
}

func entriesOf(t *testing.T, log *activity.Log) map[string]activity.Entry {
	t.Helper()
	entries, err := log.Entries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byWhat := map[string]activity.Entry{}
	for _, entry := range entries {
		byWhat[entry.What] = entry
	}
	return byWhat
}

// Rule: at the start of the panel what was still running is set to failed and entries older
// than 365 days go; the account that was not finished is removed with an entry of the panel's own.
func TestStartOfThePanelTidiesActivity(t *testing.T) {
	ctx := context.Background()
	data := openTestData(t, t.TempDir())
	anyUsername := func(string) error { return nil }
	service := accounts.NewService(data.store, noSystemUsers{}, anyUsername, time.Now)
	boss, err := service.CreateFirstAdmin(ctx, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "the password of boss"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateAdmin(ctx, boss, accounts.NewAccount{Username: "halfmade", Email: "halfmade@example.com", Password: "the password of halfmade"}); err != nil {
		t.Fatal(err)
	}
	if _, err := data.database.ExecContext(ctx, "UPDATE accounts SET not_finished = 1 WHERE username = 'halfmade'"); err != nil {
		t.Fatal(err)
	}
	log := activity.New(data.database, time.Now)
	now := time.Now()
	for _, entry := range []activity.Entry{
		{What: "left running", Started: now.Add(-time.Hour), Result: activity.Running},
		{What: "done before", Started: now.Add(-time.Hour), Result: activity.Done},
		{What: "kept for a year", Started: now.Add(-activity.EntriesKept + time.Hour), Result: activity.Done},
		{What: "older than a year", Started: now.Add(-activity.EntriesKept - time.Hour), Result: activity.Done},
		{What: "old and left running", Started: now.Add(-activity.EntriesKept - time.Hour), Result: activity.Running},
	} {
		entry.For, entry.StartedBy = "boss", "boss"
		if err := log.Record(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}

	// The account is let go of as a deleted one is, which asks the root service.
	socketPath := filepath.Join(data.folder, "root.sock")
	listenAsRoot(t, socketPath)
	where := places{socketPath: socketPath, setupCodePath: filepath.Join(data.folder, "setup-code"), tlsFolder: filepath.Join(data.folder, "tls")}
	panel, err := newServer(ctx, data.database, data.store, service, data.settings, where)
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesOf(t, log)
	const cleared = "Delete the account halfmade, which was not finished"
	if len(entries) != 4 || entries["left running"].Result != activity.Failed || entries["done before"].Result != activity.Done ||
		entries["kept for a year"].Result != activity.Done {
		t.Errorf("after the start Activity holds %+v", entries)
	}
	if entry := entries[cleared]; entry.For != "halfmade" || entry.StartedBy != activity.StartedByPanel || entry.Result != activity.Done || entry.Started.Before(now) {
		t.Errorf("the account that was not finished left the entry %+v", entry)
	}

	// Rule: once a day the running panel removes what has grown older than 365 days, and
	// nothing else.
	if err := log.Record(ctx, activity.Entry{What: "grown old", For: "boss", StartedBy: "boss", Started: now.Add(-activity.EntriesKept - time.Minute), Result: activity.Running}); err != nil {
		t.Fatal(err)
	}
	panel.lookAgain(ctx, data.settings.Current().Hostnames())
	entries = entriesOf(t, log)
	if _, isKept := entries["grown old"]; isKept || len(entries) != 4 || entries["left running"].Result != activity.Failed {
		t.Errorf("after the daily look Activity holds %+v", entries)
	}
}

// Rule: the start-up run is written to Activity as "Bring the web server in step", started by
// the panel. A run that fails is logged as failed and the panel serves all the same: here no
// root service listens.
func TestStartUpRunIsWrittenToActivity(t *testing.T) {
	data := openTestData(t, t.TempDir())
	anyUsername := func(string) error { return nil }
	panel := startedPanel(t, data, accounts.NewService(data.store, noSystemUsers{}, anyUsername, time.Now))

	panel.bringInStep(context.Background(), whatBringsWebServerInStep, panel.sites.BringInStep)

	entry, found := entriesOf(t, panel.activity)[whatBringsWebServerInStep]
	if !found || entry.What != "Bring the web server in step" || entry.For != activity.ForServer || entry.StartedBy != activity.StartedByPanel {
		t.Fatalf("the entry of the start-up run is %+v, want it for the server and started by the panel", entry)
	}
	if entry.Result != activity.Failed {
		t.Errorf("a run without a root service ended as %s, want failed", entry.Result)
	}
	// Rule: the run is written with its steps: the one that failed, and those not done after it.
	steps, err := panel.activity.Steps(context.Background(), entry.Number)
	if err != nil || len(steps) != 4 || steps[0].Phrase != "Write default sites" || steps[0].State != activity.StepFailed || steps[3].State != activity.StepNotDone {
		t.Errorf("the steps of the run are %+v, %v, want the default sites failed and the three steps after it not done", steps, err)
	}
	output, err := panel.activity.Output(context.Background(), entry.Number)
	if err != nil || len(output) != 1 {
		t.Errorf("the output of the run is %+v, %v, want the one line that says why the step failed", output, err)
	}
}

// Rule: before the web server's, the start-up run of the certificates is written to Activity as
// "Bring the certificates in step", started by the panel, with its one step. Here no root service
// listens, so it fails.
func TestStartUpRunOfTheCertificatesIsWrittenToActivity(t *testing.T) {
	data := openTestData(t, t.TempDir())
	anyUsername := func(string) error { return nil }
	panel := startedPanel(t, data, accounts.NewService(data.store, noSystemUsers{}, anyUsername, time.Now))

	panel.bringInStep(context.Background(), whatBringsCertificatesInStep, panel.serverCertificates.BringInStep)

	entry, found := entriesOf(t, panel.activity)[whatBringsCertificatesInStep]
	if !found || entry.What != "Bring the certificates in step" || entry.For != activity.ForServer || entry.StartedBy != activity.StartedByPanel || entry.Result != activity.Failed {
		t.Fatalf("the entry of the start-up run is %+v, want it for the server, started by the panel and failed", entry)
	}
	steps, err := panel.activity.Steps(context.Background(), entry.Number)
	if err != nil || len(steps) != 1 || steps[0].Phrase != "Keep the certificates of the server and the panel" || steps[0].State != activity.StepFailed {
		t.Errorf("the steps of the run are %+v, %v, want the one step failed", steps, err)
	}
}

// Rule: a job the hourly look starts is an entry started by the panel, for the account it names
// or, without one, for the server.
func TestJobsOfTheLookAreWrittenAsThePanels(t *testing.T) {
	data := openTestData(t, t.TempDir())
	anyUsername := func(string) error { return nil }
	panel := startedPanel(t, data, accounts.NewService(data.store, noSystemUsers{}, anyUsername, time.Now))
	ctx := context.Background()

	for what, username := range map[string]string{"Request certificate for web-01.example.net": "", "Renew certificate for example.org": "alice"} {
		watcher := panel.watchedAsPanel(what, username)
		watcher.Begin(ctx, "", []string{"a step"})
		watcher.End(ctx, false)
	}

	entries := entriesOf(t, panel.activity)
	if entry := entries["Request certificate for web-01.example.net"]; entry.For != activity.ForServer || entry.StartedBy != activity.StartedByPanel {
		t.Errorf("the hostname's entry is %+v", entry)
	}
	if entry := entries["Renew certificate for example.org"]; entry.For != "alice" || entry.StartedBy != activity.StartedByPanel {
		t.Errorf("the domain's entry is %+v", entry)
	}
}

// Rule: a start-up run that fails before its first step is written to Activity as failed all
// the same.
func TestStartUpRunThatDoesNotBeginIsWrittenToActivity(t *testing.T) {
	data := openTestData(t, t.TempDir())
	anyUsername := func(string) error { return nil }
	panel := startedPanel(t, data, accounts.NewService(data.store, noSystemUsers{}, anyUsername, time.Now))
	if _, err := data.database.Exec("DROP TABLE domains"); err != nil {
		t.Fatal(err)
	}

	panel.bringInStep(context.Background(), whatBringsWebServerInStep, panel.sites.BringInStep)

	entries, err := panel.activity.Entries(context.Background())
	if err != nil || len(entries) != 1 || entries[0].What != whatBringsWebServerInStep || entries[0].Result != activity.Failed {
		t.Fatalf("Activity holds %+v, %v, want the one failed entry of the run", entries, err)
	}
	if steps, err := panel.activity.Steps(context.Background(), entries[0].Number); err != nil || len(steps) != 0 {
		t.Errorf("a run that did not begin has the steps %+v, %v", steps, err)
	}
}

// Rule: after the web server's, the start-up run of the name server is written to Activity as
// "Bring the name server in step", started by the panel, with its steps. One that fails is
// logged as failed and the panel serves all the same: here no root service listens.
func TestNameServerStartUpRunIsWrittenToActivity(t *testing.T) {
	data := openTestData(t, t.TempDir())
	anyUsername := func(string) error { return nil }
	panel := startedPanel(t, data, accounts.NewService(data.store, noSystemUsers{}, anyUsername, time.Now))

	panel.bringInStep(context.Background(), whatBringsNameServerInStep, panel.zones.BringInStep)

	entry, found := entriesOf(t, panel.activity)[whatBringsNameServerInStep]
	if !found || entry.What != "Bring the name server in step" || entry.For != activity.ForServer || entry.StartedBy != activity.StartedByPanel || entry.Result != activity.Failed {
		t.Fatalf("the entry of the name server's run is %+v, want it failed, for the server and started by the panel", entry)
	}
	steps, err := panel.activity.Steps(context.Background(), entry.Number)
	if err != nil || len(steps) != 1 || steps[0].Phrase != "Reload name server" || steps[0].State != activity.StepFailed {
		t.Errorf("the steps of the run are %+v, %v, want the reload of a server without domains, failed", steps, err)
	}
}

// Rule: after the name server's, the start-up run of the FTP server is written to Activity as
// "Bring the FTP server in step", started by the panel, with a lock step for every account and
// the FTP server written last. One that fails is logged as failed and the panel serves all the
// same: here no root service listens.
func TestFTPServerStartUpRunIsWrittenToActivity(t *testing.T) {
	data := openTestData(t, t.TempDir())
	anyUsername := func(string) error { return nil }
	service := accounts.NewService(data.store, noSystemUsers{}, anyUsername, time.Now)
	panel := startedPanel(t, data, service)
	if _, err := service.CreateFirstAdmin(context.Background(), accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "the password of boss"}); err != nil {
		t.Fatal(err)
	}

	panel.bringInStep(context.Background(), whatBringsFTPServerInStep, panel.ftp.BringInStep)

	entry, found := entriesOf(t, panel.activity)[whatBringsFTPServerInStep]
	if !found || entry.What != "Bring the FTP server in step" || entry.For != activity.ForServer || entry.StartedBy != activity.StartedByPanel || entry.Result != activity.Failed {
		t.Fatalf("the entry of the FTP server's run is %+v, want it failed, for the server and started by the panel", entry)
	}
	steps, err := panel.activity.Steps(context.Background(), entry.Number)
	if err != nil || len(steps) != 2 || steps[0].Phrase != "Unlock the FTP accounts of boss" || steps[0].State != activity.StepFailed ||
		steps[1].Phrase != "Write the FTP server configuration" || steps[1].State != activity.StepNotDone {
		t.Errorf("the steps of the run are %+v, %v, want the lock of boss failed and the FTP server after it not done", steps, err)
	}
}

// Rule: after the FTP server's, the start-up run of the database server is written to Activity
// as "Bring the database server in step", started by the panel, with a step that closes the doors
// of each account that has a database row, then a lock step for each of those that is kept out,
// and none for any other. One that fails is logged as failed and the panel serves all the same:
// here no root service listens.
func TestDatabaseServerStartUpRunIsWrittenToActivity(t *testing.T) {
	ctx := context.Background()
	data := openTestData(t, t.TempDir())
	anyUsername := func(string) error { return nil }
	service := accounts.NewService(data.store, noSystemUsers{}, anyUsername, time.Now)
	panel := startedPanel(t, data, service)
	boss, err := service.CreateFirstAdmin(ctx, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "the password of boss"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateAdmin(ctx, boss, accounts.NewAccount{Username: "second", Email: "second@example.com", Password: "the password of second"}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"UPDATE accounts SET suspended = 1 WHERE username = 'second'",
		"INSERT INTO databases (name, username, not_finished) VALUES ('second_shop', 'second', 0), ('boss_tools', 'boss', 0)",
	} {
		if _, err := data.database.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}

	panel.bringInStep(ctx, whatBringsDatabaseServerInStep, panel.databases.BringInStep)

	entry, found := entriesOf(t, panel.activity)[whatBringsDatabaseServerInStep]
	if !found || entry.What != "Bring the database server in step" || entry.For != activity.ForServer || entry.StartedBy != activity.StartedByPanel || entry.Result != activity.Failed {
		t.Fatalf("the entry of the database server's run is %+v, want it failed, for the server and started by the panel", entry)
	}
	steps, err := panel.activity.Steps(ctx, entry.Number)
	want := []activity.Step{
		{Phrase: "Close the doors of the database users of boss", State: activity.StepFailed},
		{Phrase: "Close the doors of the database users of second", State: activity.StepNotDone},
		{Phrase: "Lock database users of second", State: activity.StepNotDone},
	}
	if err != nil || !slices.Equal(steps, want) {
		t.Errorf("the steps of the run are %+v, %v, want %+v", steps, err, want)
	}
}
