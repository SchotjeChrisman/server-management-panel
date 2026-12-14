package main

import (
	"context"
	"path/filepath"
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

	panel := startedPanel(t, data, service)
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
