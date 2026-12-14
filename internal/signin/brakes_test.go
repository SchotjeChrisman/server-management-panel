package signin

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
)

// Wrong codes of the second step count against the account, wherever they come from, and
// against the address they come from, whichever account they are for.
func TestWrongCodesCountForBothBrakes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	boss := panel.addFirstAdmin("boss")
	panel.addReseller(boss, "hostco")
	bossKey, bossRecoveryCodes := panel.turnOnTwoStep("boss", panel.signIn("boss"))
	hostcoKey, _ := panel.turnOnTwoStep("hostco", panel.signIn("hostco"))
	limit := panel.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	fromAddress := func(number int) Browser {
		return Browser{RemoteAddr: fmt.Sprintf("198.51.100.%d:1000", number)}
	}

	// Every wrong code for boss comes from another address; half of them are recovery codes.
	for attempt := range limit {
		pendingToken := panel.pendingSignInOf("boss")
		var err error
		if attempt%2 == 0 {
			_, err = panel.sessions.EnterCode(ctx, pendingToken, wrongCode(panel.codeNow(bossKey)), false, fromAddress(attempt))
		} else {
			_, err = panel.sessions.EnterRecoveryCode(ctx, pendingToken, "aaaaa-aaaaa", fromAddress(attempt))
		}
		if err != ErrWrongCode {
			t.Fatalf("wrong code %d: %v, want ErrWrongCode", attempt+1, err)
		}
	}
	elsewhere := fromAddress(200)
	pendingToken := panel.pendingSignInOf("boss")
	if _, err := panel.sessions.EnterCode(ctx, pendingToken, panel.nextCode(bossKey), false, elsewhere); err != ErrAccountBlocked {
		t.Fatalf("the right code after %d wrong ones for the account: %v, want ErrAccountBlocked", limit, err)
	}
	if _, err := panel.sessions.EnterRecoveryCode(ctx, pendingToken, bossRecoveryCodes[0], elsewhere); err != ErrAccountBlocked {
		t.Fatalf("a recovery code while the account's brake holds: %v, want ErrAccountBlocked", err)
	}
	ran := false
	err := panel.sessions.Attempt("boss", func(time.Time) (bool, error) {
		ran = true
		return false, nil
	})
	if err != ErrAccountBlocked || ran {
		t.Fatalf("a form that asks for the current password while the brake holds: %v, ran %v", err, ran)
	}
	// The brake is the account's: another account signs in from the same address.
	if _, err := panel.sessions.EnterCode(ctx, panel.pendingSignInOf("hostco"), panel.nextCode(hostcoKey), false, elsewhere); err != nil {
		t.Fatalf("another account while the brake of boss holds: %v", err)
	}

	panel.clock.advance(blockTime)
	if _, err := panel.sessions.EnterCode(ctx, panel.pendingSignInOf("boss"), panel.nextCode(bossKey), false, elsewhere); err != nil {
		t.Fatalf("the right code an hour later: %v", err)
	}

	// Five wrong codes for each of two accounts from one address block that address.
	oneAddress := fromAddress(77)
	for attempt := range limit {
		username, key := "boss", bossKey
		if attempt%2 == 1 {
			username, key = "hostco", hostcoKey
		}
		if _, err := panel.sessions.EnterCode(ctx, panel.pendingSignInOf(username), wrongCode(panel.codeNow(key)), false, oneAddress); err != ErrWrongCode {
			t.Fatalf("wrong code %d from one address: %v, want ErrWrongCode", attempt+1, err)
		}
	}
	if _, err := panel.sessions.EnterCode(ctx, panel.pendingSignInOf("boss"), panel.nextCode(bossKey), false, oneAddress); err != ErrBlocked {
		t.Fatalf("the right code from an address with %d wrong ones: %v, want ErrBlocked", limit, err)
	}
	if _, err := panel.signInFrom("hostco", passwordOf("hostco"), oneAddress.RemoteAddr); err != ErrBlocked {
		t.Fatalf("the right password from that address: %v, want ErrBlocked", err)
	}
	if _, err := panel.sessions.EnterCode(ctx, panel.pendingSignInOf("boss"), panel.nextCode(bossKey), false, elsewhere); err != nil {
		t.Fatalf("the right code from another address: %v", err)
	}
}

func TestAttemptCountsWrongSecretsOnly(t *testing.T) {
	t.Parallel()
	panel := newPanel(t)
	limit := panel.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	otherRefusal := errors.New("the new password is too short")
	attempt := func(secretWasWrong bool, err error) error {
		return panel.sessions.Attempt("alice", func(time.Time) (bool, error) { return secretWasWrong, err })
	}

	for range 3 * limit {
		if err := attempt(false, otherRefusal); err != otherRefusal {
			t.Fatalf("a form refused for another reason: %v", err)
		}
	}
	wrongPassword := errors.New("this is not your current password")
	for count := 1; count <= limit; count++ {
		if err := attempt(true, wrongPassword); err != wrongPassword {
			t.Fatalf("wrong password %d: %v", count, err)
		}
	}
	if err := attempt(false, nil); err != ErrAccountBlocked {
		t.Fatalf("after %d wrong passwords: %v, want ErrAccountBlocked", limit, err)
	}
	if err := panel.sessions.Attempt("bob", func(time.Time) (bool, error) { return false, nil }); err != nil {
		t.Errorf("another account: %v", err)
	}
	panel.clock.advance(blockTime)
	if err := attempt(false, nil); err != nil {
		t.Errorf("an hour later: %v", err)
	}
}

func TestBrakeCountIsTheSetting(t *testing.T) {
	t.Parallel()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	panel.setServerSettings(map[settings.Key]string{settings.FailedSignInsBeforeBlock: "3"})

	for attempt := 1; attempt <= 3; attempt++ {
		if _, err := panel.signInFrom("boss", "not the password", testAddress); err != ErrWrongNameOrPassword {
			t.Fatalf("wrong password %d: %v, want ErrWrongNameOrPassword", attempt, err)
		}
	}
	if _, err := panel.signInFrom("boss", passwordOf("boss"), testAddress); err != ErrBlocked {
		t.Fatalf("after three failures with the setting at three: %v, want ErrBlocked", err)
	}
	for count := 1; count <= 3; count++ {
		panel.sessions.Attempt("boss", func(time.Time) (bool, error) { return true, nil })
	}
	if err := panel.sessions.Attempt("boss", func(time.Time) (bool, error) { return false, nil }); err != ErrAccountBlocked {
		t.Fatalf("after three wrong passwords with the setting at three: %v, want ErrAccountBlocked", err)
	}
}

func TestLoopbackIsNotBlockedWhenTheSettingSaysSo(t *testing.T) {
	t.Parallel()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	panel.setServerSettings(map[settings.Key]string{settings.FailedSignInsBeforeBlock: "3", settings.NeverBlockLoopback: "on"})
	loopbackAddresses := []string{"127.0.0.1:5000", "[::1]:5000", "[::ffff:127.0.0.1]:5000", "127.8.9.10:5000"}

	for _, remoteAddr := range loopbackAddresses {
		for range 3 {
			if _, err := panel.signInFrom("boss", "not the password", remoteAddr); err != ErrWrongNameOrPassword {
				t.Fatalf("a wrong password from %s: %v", remoteAddr, err)
			}
		}
		if _, err := panel.signInFrom("boss", passwordOf("boss"), remoteAddr); err != nil {
			t.Errorf("the right password from %s after three failures: %v", remoteAddr, err)
		}
	}
	// Any other address is counted as before.
	for range 3 {
		panel.signInFrom("boss", "not the password", testAddress)
	}
	if _, err := panel.signInFrom("boss", passwordOf("boss"), testAddress); err != ErrBlocked {
		t.Errorf("an address that is not loopback, after three failures: %v, want ErrBlocked", err)
	}

	// Without the tick loopback is an address like any other.
	panel.setServerSettings(map[settings.Key]string{settings.FailedSignInsBeforeBlock: "3"})
	for range 3 {
		panel.signInFrom("boss", "not the password", "127.0.0.1:5000")
	}
	if _, err := panel.signInFrom("boss", passwordOf("boss"), "127.0.0.1:5000"); err != ErrBlocked {
		t.Errorf("loopback after three failures, without the tick: %v, want ErrBlocked", err)
	}
}

// A wrong API token counts against its address like a failed sign-in, and a blocked address is
// refused before the token is looked at.
func TestAttemptFromSharesTheBrakeOfTheAddress(t *testing.T) {
	t.Parallel()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	limit := panel.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	otherFailure := errors.New("the database could not be read")
	attemptFrom := func(remoteAddr string, credentialWasWrong bool, err error) (ran bool, result error) {
		result = panel.sessions.AttemptFrom(remoteAddr, func() (bool, error) {
			ran = true
			return credentialWasWrong, err
		})
		return ran, result
	}

	for range 3 * limit {
		if _, err := attemptFrom(testAddress, false, otherFailure); err != otherFailure {
			t.Fatalf("a request that failed for another reason: %v", err)
		}
	}
	// One failed sign-in and then wrong tokens, from other ports of the same address.
	if _, err := panel.signInFrom("boss", "not the password", "203.0.113.7:1"); err != ErrWrongNameOrPassword {
		t.Fatal(err)
	}
	wrongToken := errors.New("no token that counts")
	for count := 2; count <= limit; count++ {
		if _, err := attemptFrom(fmt.Sprintf("203.0.113.7:%d", count), true, wrongToken); err != wrongToken {
			t.Fatalf("failure %d: %v", count, err)
		}
	}
	if ran, err := attemptFrom(testAddress, false, nil); err != ErrBlocked || ran {
		t.Fatalf("a right token after %d failures from its address: %v, looked at: %v; want ErrBlocked before it is looked at", limit, err, ran)
	}
	if _, err := panel.signInFrom("boss", passwordOf("boss"), testAddress); err != ErrBlocked {
		t.Errorf("a sign-in from the address wrong tokens blocked: %v, want ErrBlocked", err)
	}
	if ran, err := attemptFrom("198.51.100.20:1000", false, nil); err != nil || !ran {
		t.Errorf("another address: %v", err)
	}
	panel.clock.advance(blockTime)
	if _, err := attemptFrom(testAddress, false, nil); err != nil {
		t.Errorf("an hour later: %v", err)
	}
}

func TestWithCurrentPasswordSharesTheBrakeOfTheAccount(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	panel.setServerSettings(map[settings.Key]string{settings.FailedSignInsBeforeBlock: "3"})
	ran := 0
	do := func() error {
		ran++
		return nil
	}

	if err := panel.sessions.WithCurrentPassword(ctx, "boss", passwordOf("boss"), do); err != nil || ran != 1 {
		t.Fatalf("the right password: %v, ran %d times", err, ran)
	}
	for count := 1; count <= 3; count++ {
		err := panel.sessions.WithCurrentPassword(ctx, "boss", "not the password", do)
		var fieldError *accounts.FieldError
		if !errors.As(err, &fieldError) || fieldError.Field != accounts.FieldCurrentPassword || ran != 1 {
			t.Fatalf("wrong password %d: %v, ran %d times; want an error under the current password and nothing done", count, err, ran)
		}
	}
	if err := panel.sessions.WithCurrentPassword(ctx, "boss", passwordOf("boss"), do); err != ErrAccountBlocked || ran != 1 {
		t.Fatalf("the right password after three wrong ones: %v, ran %d times; want ErrAccountBlocked", err, ran)
	}
	// What is done may refuse for a reason of its own, which is not counted.
	panel.clock.advance(blockTime)
	refusal := &accounts.FieldError{Field: "name", Message: "Fill this in."}
	for range 5 {
		if err := panel.sessions.WithCurrentPassword(ctx, "boss", passwordOf("boss"), func() error { return refusal }); err != refusal {
			t.Fatalf("a form refused for another reason: %v", err)
		}
	}
	if err := panel.sessions.WithCurrentPassword(ctx, "boss", passwordOf("boss"), do); err != nil || ran != 2 {
		t.Errorf("after refusals for other reasons: %v, ran %d times", err, ran)
	}
}
