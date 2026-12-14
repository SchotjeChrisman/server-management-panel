package main

import (
	"context"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/signin"
)

// Rule: once a day the running panel removes the sign-ins whose second step took too long. The
// sign-in form removes them too, but only when the next sign-in begins to wait for its code.
func TestDailyLookRemovesPendingSignInsPastTheirTime(t *testing.T) {
	ctx := context.Background()
	data := openTestData(t, t.TempDir())
	anyUsername := func(string) error { return nil }
	service := accounts.NewService(data.store, noSystemUsers{}, anyUsername, time.Now)
	if _, err := service.CreateFirstAdmin(ctx, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "the password of boss"}); err != nil {
		t.Fatal(err)
	}
	panel := startedPanel(t, data, service)
	now := time.Now()
	const insert = "INSERT INTO pending_sign_ins (token_hash, username, kept, began, wrong_codes) VALUES (?, 'boss', 0, ?, 0)"
	for tokenHash, began := range map[string]time.Time{
		"still waits":   now.Add(-signin.PendingSignInLasts + time.Minute),
		"past its time": now.Add(-signin.PendingSignInLasts - time.Minute),
	} {
		if _, err := data.database.ExecContext(ctx, insert, tokenHash, began.UnixNano()); err != nil {
			t.Fatal(err)
		}
	}

	panel.lookAgain(ctx, data.settings.Current().Hostnames())
	var left int
	var kept string
	const query = "SELECT COUNT(*), COALESCE(MAX(token_hash), '') FROM pending_sign_ins"
	if err := data.database.QueryRowContext(ctx, query).Scan(&left, &kept); err != nil {
		t.Fatal(err)
	}
	if left != 1 || kept != "still waits" {
		t.Errorf("after the daily look %d pending sign-ins are left, the last %q; want the one that still waits alone", left, kept)
	}
}
