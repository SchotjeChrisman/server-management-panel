package main

import (
	"context"
	"fmt"
	"os"

	"serverpanel/internal/accounts"
	"serverpanel/internal/signin"
)

// twoStepOff is the way back in for someone who lost phone and recovery codes, an admin
// included: it turns off the account's two-step sign-in, so the password alone signs in again.
// It works for whoever can write the database file.
func twoStepOff(ctx context.Context, store *accounts.Store, sessions *signin.Sessions, username string) error {
	_, found, err := store.Account(ctx, username)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("there is no account named %q", username)
	}
	if err := sessions.RemoveTwoStep(ctx, username); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "The two-step sign-in of %s is off.\n", username)
	return nil
}
