package signin

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/totp"
)

// wantFieldError fails the test unless err is a refusal under this form field.
func wantFieldError(t *testing.T, err error, field, what string) {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != field {
		t.Fatalf("%s: %v, want a refusal under the field %q", what, err, field)
	}
}

func TestSignInWithTwoStep(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	token := panel.signIn("boss")
	key, _ := panel.turnOnTwoStep("boss", token)

	pendingToken := panel.passwordStep("boss", firefox)
	if panel.rowCount("sessions", "boss") != 1 {
		t.Fatal("the right password alone began a session")
	}
	var stored string
	if err := panel.database.QueryRow("SELECT token_hash FROM pending_sign_ins").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != hashOf(pendingToken) {
		t.Errorf("the database holds %q, want only the SHA-256 of the pending token", stored)
	}
	if isPending, err := panel.sessions.HasPendingSignIn(ctx, pendingToken); err != nil || !isPending {
		t.Fatalf("the sign-in does not wait for its second step: %v", err)
	}
	if isPending, _ := panel.sessions.HasPendingSignIn(ctx, ""); isPending {
		t.Error("no token counts as a pending sign-in")
	}

	code := panel.nextCode(key)
	if _, err := panel.sessions.EnterCode(ctx, pendingToken, wrongCode(code), false, firefox); err != ErrWrongCode {
		t.Fatalf("a wrong code: %v, want ErrWrongCode", err)
	}
	if _, err := panel.sessions.EnterCode(ctx, "not a pending token", code, false, firefox); err != ErrNoPendingSignIn {
		t.Fatalf("a right code without a pending sign-in: %v, want ErrNoPendingSignIn", err)
	}
	signedIn, err := panel.sessions.EnterCode(ctx, pendingToken, code, false, firefox)
	if err != nil {
		t.Fatalf("the right code: %v", err)
	}
	panel.wantSignedIn(signedIn.SessionToken, "boss")
	if signedIn.Account.Username != "boss" || signedIn.IsKept {
		t.Errorf("the sign-in is of %q, kept %v", signedIn.Account.Username, signedIn.IsKept)
	}

	if _, err := panel.sessions.EnterCode(ctx, pendingToken, panel.nextCode(key), false, firefox); err != ErrNoPendingSignIn {
		t.Errorf("a pending sign-in that was finished: %v, want ErrNoPendingSignIn", err)
	}
	// The clock is one step on, so the code that signed in is still inside the window.
	again := panel.passwordStep("boss", firefox)
	if _, err := panel.sessions.EnterCode(ctx, again, code, false, firefox); err != ErrWrongCode {
		t.Errorf("a code that was used once: %v, want ErrWrongCode", err)
	}
	if _, err := panel.sessions.EnterCode(ctx, again, panel.nextCode(key), false, firefox); err != nil {
		t.Errorf("the next code: %v", err)
	}
}

func TestSecondStepLooksTheAccountUpAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	boss := panel.addFirstAdmin("boss")
	hostco := panel.addReseller(boss, "hostco")
	key, _ := panel.turnOnTwoStep("hostco", panel.signIn("hostco"))

	pendingToken := panel.passwordStep("hostco", firefox)
	panel.afterChange(panel.service.Suspend(ctx, boss, accounts.LevelAdmin, []string{hostco.Username}))
	if _, err := panel.sessions.EnterCode(ctx, pendingToken, panel.nextCode(key), false, firefox); err != ErrNoPendingSignIn {
		t.Fatalf("the right code of an account suspended since the password: %v, want ErrNoPendingSignIn", err)
	}
	if panel.rowCount("sessions", "hostco") != 1 {
		t.Error("a suspended account got a session through the second step")
	}
}

func TestPendingSignInEndsAfterFiveMinutesOrFiveWrongCodes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	key, _ := panel.turnOnTwoStep("boss", panel.signIn("boss"))

	pendingToken := panel.pendingSignInOf("boss")
	panel.clock.advance(PendingSignInLasts - time.Second)
	if isPending, _ := panel.sessions.HasPendingSignIn(ctx, pendingToken); !isPending {
		t.Fatal("the pending sign-in ended before five minutes were over")
	}
	panel.clock.advance(time.Second)
	if isPending, _ := panel.sessions.HasPendingSignIn(ctx, pendingToken); isPending {
		t.Fatal("the pending sign-in still waits after five minutes")
	}
	if _, err := panel.sessions.EnterCode(ctx, pendingToken, panel.codeNow(key), false, firefox); err != ErrNoPendingSignIn {
		t.Fatalf("the right code after five minutes: %v, want ErrNoPendingSignIn", err)
	}

	pendingToken = panel.pendingSignInOf("boss")
	code := panel.nextCode(key)
	for attempt := 1; attempt <= maxWrongCodes; attempt++ {
		if _, err := panel.sessions.EnterCode(ctx, pendingToken, wrongCode(code), false, firefox); err != ErrWrongCode {
			t.Fatalf("wrong code %d: %v, want ErrWrongCode", attempt, err)
		}
	}
	if _, err := panel.sessions.EnterCode(ctx, pendingToken, code, false, firefox); err != ErrNoPendingSignIn {
		t.Fatalf("the right code after five wrong ones: %v, want ErrNoPendingSignIn", err)
	}
}

func TestTurningTwoStepOnAndOff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	token := panel.signIn("boss")
	elsewhere := panel.signIn("boss")

	if state := panel.twoStep("boss"); state.IsOn || state.KeyBeingSetUp != nil {
		t.Fatalf("a new account stands at %+v", state)
	}
	if err := panel.sessions.StartTwoStep(ctx, "boss"); err != nil {
		t.Fatal(err)
	}
	key := panel.twoStep("boss").KeyBeingSetUp
	if len(key) != totp.KeyBytes || panel.twoStep("boss").IsOn {
		t.Fatalf("after Set up the key has %d bytes and two-step is on: %v", len(key), panel.twoStep("boss").IsOn)
	}
	// The key does nothing yet: the password alone still signs in.
	panel.signIn("boss")

	code := panel.nextCode(key)
	_, err := panel.sessions.TurnOnTwoStep(ctx, "boss", token, "not the password", code)
	wantFieldError(t, err, accounts.FieldCurrentPassword, "a wrong current password")
	_, err = panel.sessions.TurnOnTwoStep(ctx, "boss", token, passwordOf("boss"), wrongCode(code))
	wantFieldError(t, err, FieldCode, "a wrong code")
	if panel.twoStep("boss").IsOn {
		t.Fatal("a refused form turned two-step sign-in on")
	}
	panel.wantSignedIn(elsewhere, "boss")

	recoveryCodes, err := panel.sessions.TurnOnTwoStep(ctx, "boss", token, passwordOf("boss"), code)
	if err != nil {
		t.Fatal(err)
	}
	state := panel.twoStep("boss")
	if !state.IsOn || state.KeyBeingSetUp != nil || state.RecoveryCodesLeft != RecoveryCodeCount {
		t.Fatalf("after turning on the account stands at %+v", state)
	}
	panel.wantSignedIn(token, "boss")
	panel.wantNotSignedIn(elsewhere, "another session of the account, after two-step sign-in was turned on")

	// The code that proved the key signs nobody in.
	pendingToken := panel.passwordStep("boss", firefox)
	if _, err := panel.sessions.EnterCode(ctx, pendingToken, code, false, firefox); err != ErrWrongCode {
		t.Errorf("the code that turned two-step on, at the code step: %v, want ErrWrongCode", err)
	}

	// Set up changes nothing while two-step sign-in is on.
	if err := panel.sessions.StartTwoStep(ctx, "boss"); err != nil {
		t.Fatal(err)
	}
	if !panel.twoStep("boss").IsOn {
		t.Fatal("Set up turned two-step sign-in off")
	}
	if _, err := panel.sessions.EnterCode(ctx, pendingToken, panel.nextCode(key), false, firefox); err != nil {
		t.Fatalf("a code of the key, after Set up was sent again: %v", err)
	}

	err = panel.sessions.TurnOffTwoStep(ctx, "boss", "not the password", panel.nextCode(key))
	wantFieldError(t, err, accounts.FieldCurrentPassword, "turning off with a wrong password")
	err = panel.sessions.TurnOffTwoStep(ctx, "boss", passwordOf("boss"), wrongCode(panel.codeNow(key)))
	wantFieldError(t, err, FieldCode, "turning off with a wrong code")
	if !panel.twoStep("boss").IsOn {
		t.Fatal("a refused form turned two-step sign-in off")
	}
	if err := panel.sessions.TurnOffTwoStep(ctx, "boss", passwordOf("boss"), recoveryCodes[0]); err != nil {
		t.Fatalf("turning off with a recovery code: %v", err)
	}
	if panel.twoStep("boss").IsOn || panel.rowCount("two_step", "boss") != 0 || panel.rowCount("recovery_codes", "boss") != 0 {
		t.Fatal("two-step sign-in is not off, or left its key or codes behind")
	}
	panel.signIn("boss")

	err = panel.sessions.TurnOffTwoStep(ctx, "boss", passwordOf("boss"), "123456")
	wantFieldError(t, err, "", "turning off what is off")
	_, err = panel.sessions.TurnOnTwoStep(ctx, "boss", token, passwordOf("boss"), "123456")
	wantFieldError(t, err, "", "turning on without a setup")
}

var shownRecoveryCode = regexp.MustCompile(`^[a-z2-7]{5}-[a-z2-7]{5}$`)

func TestRecoveryCodes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	key, codes := panel.turnOnTwoStep("boss", panel.signIn("boss"))

	if len(codes) != RecoveryCodeCount {
		t.Fatalf("%d recovery codes, want %d", len(codes), RecoveryCodeCount)
	}
	seen := map[string]bool{}
	for _, code := range codes {
		if !shownRecoveryCode.MatchString(code) || seen[code] {
			t.Errorf("the recovery code %q is not two groups of five of a-z and 2-7, or was given twice", code)
		}
		seen[code] = true
		typed := strings.ReplaceAll(code, "-", "")
		var count int
		const query = "SELECT COUNT(*) FROM recovery_codes WHERE username = 'boss' AND code_hash = ? AND used = 0"
		if err := panel.database.QueryRow(query, hashOf(typed)).Scan(&count); err != nil || count != 1 {
			t.Errorf("the database does not hold the SHA-256 of the code %q: %v", code, err)
		}
	}

	enter := func(typed string) error {
		t.Helper()
		_, err := panel.sessions.EnterRecoveryCode(ctx, panel.pendingSignInOf("boss"), typed, firefox)
		return err
	}
	if err := enter(codes[0]); err != nil {
		t.Fatalf("a recovery code: %v", err)
	}
	if left := panel.twoStep("boss").RecoveryCodesLeft; left != RecoveryCodeCount-1 {
		t.Errorf("%d codes are left after one was used", left)
	}
	if err := enter(codes[0]); err != ErrWrongCode {
		t.Errorf("a recovery code used twice: %v, want ErrWrongCode", err)
	}
	if err := enter(strings.ToUpper(codes[1])); err != ErrWrongCode {
		t.Errorf("a recovery code in capitals: %v, want ErrWrongCode", err)
	}
	if err := enter(panel.codeNow(key)); err != ErrWrongCode {
		t.Errorf("a code of the app at the recovery-code step: %v, want ErrWrongCode", err)
	}
	withoutHyphen := " " + codes[1][:5] + " " + codes[1][6:] + " "
	if err := enter(withoutHyphen); err != nil {
		t.Errorf("a recovery code typed with spaces for the hyphen: %v", err)
	}

	_, err := panel.sessions.NewRecoveryCodes(ctx, "boss", "not the password", panel.nextCode(key))
	wantFieldError(t, err, accounts.FieldCurrentPassword, "new codes with a wrong password")
	_, err = panel.sessions.NewRecoveryCodes(ctx, "boss", passwordOf("boss"), codes[2])
	wantFieldError(t, err, FieldCode, "new codes with a recovery code")
	if err := enter(codes[2]); err != nil {
		t.Fatalf("an old code after a refused form: %v", err)
	}
	fresh, err := panel.sessions.NewRecoveryCodes(ctx, "boss", passwordOf("boss"), panel.nextCode(key))
	if err != nil {
		t.Fatal(err)
	}
	if len(fresh) != RecoveryCodeCount || panel.twoStep("boss").RecoveryCodesLeft != RecoveryCodeCount {
		t.Fatalf("%d new codes, %d left", len(fresh), panel.twoStep("boss").RecoveryCodesLeft)
	}
	if err := enter(codes[3]); err != ErrWrongCode {
		t.Errorf("an old code after new ones were made: %v, want ErrWrongCode", err)
	}
	if err := enter(fresh[0]); err != nil {
		t.Errorf("a new code: %v", err)
	}
}

// Fifty requests at the same moment with one thing that may be used once: exactly one gets in.
func TestUsedOnceAlsoByRequestsAtTheSameMoment(t *testing.T) {
	t.Parallel()
	const requests = 50
	ctx := context.Background()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	key, recoveryCodes := panel.turnOnTwoStep("boss", panel.signIn("boss"))

	// Every request comes from an address of its own, so the brake per address holds none up;
	// the brake per account may, which lets nobody in either.
	sessionsBegunBy := func(enter func(request int, browser Browser) error) int {
		t.Helper()
		var waiting sync.WaitGroup
		results := make(chan error, requests)
		for request := range requests {
			waiting.Go(func() {
				results <- enter(request, Browser{RemoteAddr: "198.51.100." + string(rune('0'+request%10)) + ":1000"})
			})
		}
		waiting.Wait()
		close(results)
		begun := 0
		for err := range results {
			switch err {
			case nil:
				begun++
			case ErrWrongCode, ErrNoPendingSignIn, ErrBlocked, ErrAccountBlocked:
			default:
				t.Fatalf("a request failed: %v", err)
			}
		}
		return begun
	}
	pendingTokens := func() []string {
		var tokens []string
		for range requests {
			tokens = append(tokens, panel.pendingSignInOf("boss"))
		}
		return tokens
	}

	t.Run("one right code", func(t *testing.T) {
		tokens, code := pendingTokens(), panel.nextCode(key)
		begun := sessionsBegunBy(func(request int, browser Browser) error {
			_, err := panel.sessions.EnterCode(ctx, tokens[request], code, false, browser)
			return err
		})
		if begun != 1 {
			t.Errorf("one code began %d sessions, want 1", begun)
		}
	})
	panel.clock.advance(blockTime)

	t.Run("one recovery code", func(t *testing.T) {
		tokens := pendingTokens()
		begun := sessionsBegunBy(func(request int, browser Browser) error {
			_, err := panel.sessions.EnterRecoveryCode(ctx, tokens[request], recoveryCodes[0], browser)
			return err
		})
		if begun != 1 {
			t.Errorf("one recovery code began %d sessions, want 1", begun)
		}
	})
	panel.clock.advance(blockTime)

	t.Run("one pending sign-in", func(t *testing.T) {
		token := panel.pendingSignInOf("boss")
		unused := recoveryCodes[1:]
		begun := sessionsBegunBy(func(request int, browser Browser) error {
			_, err := panel.sessions.EnterRecoveryCode(ctx, token, unused[request%len(unused)], browser)
			return err
		})
		if begun != 1 {
			t.Errorf("one pending sign-in began %d sessions, want 1", begun)
		}
	})
}

// The statement that uses a code up decides by itself, also when nothing else holds two
// requests with the same code apart. Which requests overlap is chance, so it is tried with
// many codes.
func TestCodeIsUsedUpByOneStatement(t *testing.T) {
	t.Parallel()
	const codes, requests = 30, 50
	ctx := context.Background()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	key, _ := panel.turnOnTwoStep("boss", panel.signIn("boss"))

	for range codes {
		code, now := panel.nextCode(key), panel.clock.Now()
		var waiting sync.WaitGroup
		var taken atomic.Int32
		start := make(chan struct{})
		for range requests {
			waiting.Go(func() {
				<-start
				wasTaken, err := panel.sessions.useCode(ctx, "boss", code, now)
				if err != nil {
					t.Error(err)
				}
				if wasTaken {
					taken.Add(1)
				}
			})
		}
		close(start)
		waiting.Wait()
		if taken.Load() != 1 {
			t.Fatalf("one code was taken %d times by %d requests at the same moment, want once", taken.Load(), requests)
		}
	}
}

// Rule: every sign-in that succeeded is told with its account, its moment and whether the second
// step was asked; a wrong password and a wrong code are not, and a wrong code tells the brake the
// name of the pending sign-in.
func TestSignInsAreTold(t *testing.T) {
	t.Parallel()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	var told []SignInDone
	var failures []AddressFailure
	panel.sessions.CallOnSignIn(func(signIn SignInDone) { told = append(told, signIn) })
	panel.sessions.CallOnAddressFailure(func(failure AddressFailure) { failures = append(failures, failure) })
	token := panel.signIn("boss")
	if _, err := panel.signInFrom("boss", "not the password", "192.0.2.1:40000"); err != ErrWrongNameOrPassword {
		t.Fatalf("a wrong password: %v", err)
	}
	key, _ := panel.turnOnTwoStep("boss", token)
	pendingToken := panel.passwordStep("boss", Browser{RemoteAddr: "192.0.2.2:40000"})
	if _, err := panel.sessions.EnterCode(context.Background(), pendingToken, wrongCode(panel.nextCode(key)), false, Browser{RemoteAddr: "192.0.2.2:40000"}); err != ErrWrongCode {
		t.Fatalf("a wrong code: %v", err)
	}
	if _, err := panel.sessions.EnterCode(context.Background(), pendingToken, panel.nextCode(key), false, Browser{RemoteAddr: "192.0.2.2:40000"}); err != nil {
		t.Fatal(err)
	}
	if len(told) != 2 || told[0].Username != "boss" || told[0].IsSecondStepAsked || !told[1].IsSecondStepAsked || !told[1].Moment.Equal(panel.clock.Now()) {
		t.Errorf("the sign-ins told are %+v", told)
	}
	if len(failures) != 2 || failures[1].TypedName != "boss" {
		t.Errorf("the failures told are %+v", failures)
	}
}
