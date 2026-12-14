package main

import (
	"context"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/signin"
)

type noSystemUsers struct{}

func (noSystemUsers) CreateUser(context.Context, string) error { return nil }
func (noSystemUsers) DeleteUser(context.Context, string) error { return nil }

func TestTwoStepOff(t *testing.T) {
	ctx := context.Background()
	data := openTestData(t, t.TempDir())
	anyUsername := func(string) error { return nil }
	service := accounts.NewService(data.store, noSystemUsers{}, anyUsername, time.Now)
	const password = "the password of boss"
	if _, err := service.CreateFirstAdmin(ctx, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: password}); err != nil {
		t.Fatal(err)
	}
	// The setup is finished by hand: the command is for someone who has no code to give.
	sessions := signin.NewSessions(data.database, data.store, data.settings, time.Now)
	if err := sessions.StartTwoStep(ctx, "boss"); err != nil {
		t.Fatal(err)
	}
	if _, err := data.database.ExecContext(ctx, "UPDATE two_step SET is_on = 1 WHERE username = 'boss'"); err != nil {
		t.Fatal(err)
	}
	_, pendingToken, err := sessions.SignIn(ctx, "boss", password, false, signin.Browser{})
	if err != nil || pendingToken == "" {
		t.Fatalf("the admin does not ask for a second step before the command: %v", err)
	}

	if err := twoStepOff(ctx, data.store, sessions, "nobody"); err == nil {
		t.Error("the command took a name without an account")
	}
	if err := twoStepOff(ctx, data.store, sessions, "boss"); err != nil {
		t.Fatal(err)
	}
	signedIn, pendingToken, err := sessions.SignIn(ctx, "boss", password, false, signin.Browser{})
	if err != nil || pendingToken != "" || signedIn.SessionToken == "" {
		t.Errorf("after the command the password alone does not sign in: %v", err)
	}
}
