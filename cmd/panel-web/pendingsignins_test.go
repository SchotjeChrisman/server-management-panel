package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/figures"
	"serverpanel/internal/rootapi"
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

// Rule: a failed panel sign-in reaches the firewall, which stores it for the reason of a block
// with the name typed when it is an account's.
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
		var address, name string
		err := data.database.QueryRowContext(ctx, "SELECT address, name FROM sign_in_failures WHERE service = 'panel'").Scan(&address, &name)
		if err == nil {
			if address != "2001:db8:1:2::" || name != "boss" {
				t.Errorf("the failure is stored from %s as %q, want the /64's first address as boss", address, name)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no failure was stored: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Rule: a panel sign-in that succeeded reaches the firewall's sign-ins of today.
func TestAPanelSignInIsNoted(t *testing.T) {
	ctx := context.Background()
	data := openTestData(t, t.TempDir())
	anyUsername := func(string) error { return nil }
	service := accounts.NewService(data.store, noSystemUsers{}, anyUsername, time.Now)
	if _, err := service.CreateFirstAdmin(ctx, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "the password of boss"}); err != nil {
		t.Fatal(err)
	}
	panel := startedPanel(t, data, service)
	if _, _, err := panel.sessions.SignIn(ctx, "boss", "the password of boss", false, signin.Browser{RemoteAddr: "192.0.2.9:4000"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var username string
		var secondStep bool
		err := data.database.QueryRowContext(ctx, "SELECT username, second_step FROM panel_sign_ins").Scan(&username, &secondStep)
		if err == nil {
			if username != "boss" || secondStep {
				t.Errorf("the sign-in is stored as %s with the second step %v", username, secondStep)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no sign-in was stored: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Rule: the look's failed sign-ins go to the firewall under their service, a username kept as the
// name; the mailboxes' sign-ins go to their rows; a service the look does not name is refused.
func TestTheLooksSignInsAreHandedOver(t *testing.T) {
	ctx := context.Background()
	data := openTestData(t, t.TempDir())
	anyUsername := func(string) error { return nil }
	service := accounts.NewService(data.store, noSystemUsers{}, anyUsername, time.Now)
	if _, err := service.CreateFirstAdmin(ctx, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "the password of boss"}); err != nil {
		t.Fatal(err)
	}
	panel := startedPanel(t, data, service)
	receiver := signInsReceiver{firewall: panel.firewall, mail: panel.mail, watch: panel.watchedAsPanelForServer}
	moment := time.Now().Truncate(time.Second)
	failures := []rootapi.SignInFailure{
		{MomentMicro: moment.UnixMicro(), Address: "192.0.2.9", Tries: 2, Name: "boss"},
		{MomentMicro: moment.UnixMicro(), Address: "192.0.2.9", Tries: 1, Name: "nobody@example.com"},
	}
	for _, service := range []string{rootapi.SignInsOfSSH, rootapi.SignInsOfMailboxes, figures.SignInsOfSMTP} {
		if err := receiver.noteFailures(ctx, service, failures); err != nil {
			t.Fatal(err)
		}
	}
	if err := receiver.noteFailures(ctx, "imap", failures); err == nil {
		t.Error("failures of an unknown service were taken")
	}
	rows, err := data.database.QueryContext(ctx, "SELECT service || ' ' || name || ' ' || tries FROM sign_in_failures ORDER BY rowid")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var stored []string
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			t.Fatal(err)
		}
		stored = append(stored, row)
	}
	want := []string{"ssh boss 2", "ssh  1", "mailboxes boss 2", "mailboxes  1", "smtp boss 2", "smtp  1"}
	if !slices.Equal(stored, want) {
		t.Errorf("the failures stored are %q, want %q", stored, want)
	}
	if err := receiver.noteMailboxSignIns(ctx, []rootapi.SignedIn{{MomentMicro: moment.UnixMicro(), Name: "boss"}}); err != nil {
		t.Fatal(err)
	}
	var lastSignIn int64
	if err := data.database.QueryRowContext(ctx, "SELECT last_sign_in FROM main_mailbox_sign_ins WHERE username = 'boss'").Scan(&lastSignIn); err != nil || lastSignIn != moment.Unix() {
		t.Errorf("the own mailbox's last sign-in is %d (%v), want %d", lastSignIn, err, moment.Unix())
	}
}
