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

// Rule: a failed panel sign-in reaches the firewall, which stores it for the reason of a block.
func TestAFailedPanelSignInIsNotedByTheFirewall(t *testing.T) {
	ctx := context.Background()
	data := openTestData(t, t.TempDir())
	anyUsername := func(string) error { return nil }
	service := accounts.NewService(data.store, noSystemUsers{}, anyUsername, time.Now)
	if _, err := service.CreateFirstAdmin(ctx, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "the password of boss"}); err != nil {
		t.Fatal(err)
	}
	panel := startedPanel(t, data, service)
	if _, _, err := panel.sessions.SignIn(ctx, "boss", "not the password", false, signin.Browser{RemoteAddr: "[2001:db8:1:2::9]:4000"}); err == nil {
		t.Fatal("the wrong password signed in")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var address string
		err := data.database.QueryRowContext(ctx, "SELECT address FROM sign_in_failures WHERE service = 'panel'").Scan(&address)
		if err == nil {
			if address != "2001:db8:1:2::" {
				t.Errorf("the failure is stored from %s, want the /64's first address", address)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no failure was stored: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
