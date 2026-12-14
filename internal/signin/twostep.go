package signin

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/passwords"
	"serverpanel/internal/totp"
)

// FieldCode is the form field a wrong code belongs to.
const FieldCode = "code"

// TwoStepState is where an account stands with two-step sign-in.
type TwoStepState struct {
	IsOn bool
	// KeyBeingSetUp is the key of a setup that was started and not finished. It does nothing
	// until a code of it turns two-step sign-in on. It is nil when none was started, and once
	// two-step sign-in is on.
	KeyBeingSetUp []byte
	// RecoveryCodesLeft counts the recovery codes that were not used yet.
	RecoveryCodesLeft int
}

// storedTwoStep is one row of the two_step table. The key is stored readable, as with any
// server that checks such codes: whoever reads the database file reads the keys.
type storedTwoStep struct {
	key      []byte
	isOn     bool
	lastStep int64
}

func (sessions *Sessions) findTwoStep(ctx context.Context, username string) (stored storedTwoStep, found bool, err error) {
	const query = "SELECT key, is_on, last_step FROM two_step WHERE username = ?"
	err = sessions.database.QueryRowContext(ctx, query, username).Scan(&stored.key, &stored.isOn, &stored.lastStep)
	if errors.Is(err, sql.ErrNoRows) {
		return storedTwoStep{}, false, nil
	}
	if err != nil {
		return storedTwoStep{}, false, fmt.Errorf("read the two-step sign-in of %s: %w", username, err)
	}
	return stored, true, nil
}

// TwoStep says where the account stands with two-step sign-in.
func (sessions *Sessions) TwoStep(ctx context.Context, username string) (TwoStepState, error) {
	stored, found, err := sessions.findTwoStep(ctx, username)
	if err != nil || !found {
		return TwoStepState{}, err
	}
	if !stored.isOn {
		return TwoStepState{KeyBeingSetUp: stored.key}, nil
	}
	left, err := sessions.recoveryCodesLeft(ctx, username)
	return TwoStepState{IsOn: true, RecoveryCodesLeft: left}, err
}

// StartTwoStep makes a fresh key for the account that does nothing yet, in place of one from a
// setup that was not finished. It changes nothing while two-step sign-in is on.
func (sessions *Sessions) StartTwoStep(ctx context.Context, username string) error {
	key := make([]byte, totp.KeyBytes)
	rand.Read(key)
	const statement = `INSERT INTO two_step (username, key, is_on, last_step) VALUES (?, ?, 0, 0)
		ON CONFLICT (username) DO UPDATE SET key = excluded.key WHERE is_on = 0`
	if _, err := sessions.database.ExecContext(ctx, statement, username, key); err != nil {
		return fmt.Errorf("start the two-step setup of %s: %w", username, err)
	}
	return nil
}

var (
	errNoSetupToFinish = &accounts.FieldError{Message: "There is no setup to finish. Start the setup again."}
	errTwoStepIsOff    = &accounts.FieldError{Message: "Two-step sign-in is not on."}
)

// TurnOnTwoStep handles the form that finishes a setup: the current password and a code of the
// key that was set up. It turns two-step sign-in on, ends every session of the account but the
// one with sessionToken, takes the trust from every device and returns the recovery codes, to
// show once. It answers a *accounts.FieldError for what the person can put right, or
// ErrAccountBlocked.
func (sessions *Sessions) TurnOnTwoStep(ctx context.Context, username, sessionToken, currentPassword, code string) (recoveryCodes []string, err error) {
	err = sessions.Attempt(username, func(now time.Time) (secretWasWrong bool, err error) {
		if isWrong, err := sessions.checkCurrentPassword(ctx, username, currentPassword); err != nil {
			return isWrong, err
		}
		setup, found, err := sessions.findTwoStep(ctx, username)
		if err != nil {
			return false, err
		}
		if !found || setup.isOn {
			return false, errNoSetupToFinish
		}
		step, isAccepted := totp.AcceptedStep(setup.key, code, now, setup.lastStep)
		if !isAccepted {
			return true, &accounts.FieldError{Field: FieldCode, Message: "This is not the code your authenticator app shows now."}
		}
		recoveryCodes, err = sessions.turnOn(ctx, username, hashOf(sessionToken), step)
		return false, err
	})
	return recoveryCodes, err
}

// turnOn writes everything that turning two-step sign-in on changes, together or not at all.
// The step of the code that proved the key is written as used, so that code signs nobody in.
func (sessions *Sessions) turnOn(ctx context.Context, username, keptTokenHash string, usedStep int64) (recoveryCodes []string, err error) {
	err = sessions.inTransaction(ctx, func(transaction *sql.Tx) error {
		const statement = "UPDATE two_step SET is_on = 1, last_step = ? WHERE username = ? AND is_on = 0"
		wasOff, err := changedARow(transaction.ExecContext(ctx, statement, usedStep, username))
		if err != nil {
			return err
		}
		if !wasOff {
			return errNoSetupToFinish
		}
		if err := endOtherSessions(ctx, transaction, username, keptTokenHash); err != nil {
			return err
		}
		const noDevice = ""
		if err := distrustDevices(ctx, transaction, username, noDevice); err != nil {
			return err
		}
		recoveryCodes, err = replaceRecoveryCodes(ctx, transaction, username)
		return err
	})
	if err != nil && !errors.Is(err, errNoSetupToFinish) {
		return nil, fmt.Errorf("turn on the two-step sign-in of %s: %w", username, err)
	}
	return recoveryCodes, err
}

// TurnOffTwoStep handles the form that turns two-step sign-in off: the current password and a
// code of the authenticator app or a recovery code. Its errors are those of TurnOnTwoStep.
func (sessions *Sessions) TurnOffTwoStep(ctx context.Context, username, currentPassword, code string) error {
	return sessions.Attempt(username, func(now time.Time) (secretWasWrong bool, err error) {
		if isWrong, err := sessions.checkCurrentPassword(ctx, username, currentPassword); err != nil {
			return isWrong, err
		}
		if err := sessions.checkIsOn(ctx, username); err != nil {
			return false, err
		}
		isRight, err := sessions.useCode(ctx, username, code, now)
		if err == nil && !isRight {
			isRight, err = sessions.useRecoveryCode(ctx, username, code)
		}
		if err != nil {
			return false, err
		}
		if !isRight {
			const message = "This is not the code your authenticator app shows now, and not a recovery code that is still unused."
			return true, &accounts.FieldError{Field: FieldCode, Message: message}
		}
		return false, sessions.RemoveTwoStep(ctx, username)
	})
}

// NewRecoveryCodes handles the form that replaces the account's recovery codes: the current
// password and a code of the authenticator app. It returns the new codes, to show once. Its
// errors are those of TurnOnTwoStep.
func (sessions *Sessions) NewRecoveryCodes(ctx context.Context, username, currentPassword, code string) (recoveryCodes []string, err error) {
	err = sessions.Attempt(username, func(now time.Time) (secretWasWrong bool, err error) {
		if isWrong, err := sessions.checkCurrentPassword(ctx, username, currentPassword); err != nil {
			return isWrong, err
		}
		if err := sessions.checkIsOn(ctx, username); err != nil {
			return false, err
		}
		isRight, err := sessions.useCode(ctx, username, code, now)
		if err != nil {
			return false, err
		}
		if !isRight {
			return true, &accounts.FieldError{Field: FieldCode, Message: "This is not the code your authenticator app shows now."}
		}
		return false, sessions.inTransaction(ctx, func(transaction *sql.Tx) error {
			recoveryCodes, err = replaceRecoveryCodes(ctx, transaction, username)
			return err
		})
	})
	return recoveryCodes, err
}

// RemoveTwoStep turns two-step sign-in off for an account, whoever asks: the caller has decided
// that it may. It is what the forms above end in, what setting another account's password can
// do as well, and the command on the server for someone who lost phone and recovery codes.
func (sessions *Sessions) RemoveTwoStep(ctx context.Context, username string) error {
	err := sessions.inTransaction(ctx, func(transaction *sql.Tx) error {
		if _, err := transaction.ExecContext(ctx, "DELETE FROM two_step WHERE username = ?", username); err != nil {
			return err
		}
		_, err := transaction.ExecContext(ctx, "DELETE FROM recovery_codes WHERE username = ?", username)
		return err
	})
	if err != nil {
		return fmt.Errorf("turn off the two-step sign-in of %s: %w", username, err)
	}
	return nil
}

// WithCurrentPassword runs do when password is the account's current one. It is for a form
// outside this package that asks for the current password before it acts, such as Create token:
// the check shares the account's brake, and a wrong password comes back as the error to show
// under its field. Its other errors are ErrAccountBlocked and what do returns.
func (sessions *Sessions) WithCurrentPassword(ctx context.Context, username, password string, do func() error) error {
	return sessions.Attempt(username, func(time.Time) (secretWasWrong bool, err error) {
		if isWrong, err := sessions.checkCurrentPassword(ctx, username, password); err != nil {
			return isWrong, err
		}
		return false, do()
	})
}

// checkCurrentPassword compares with the hash that is stored now. A wrong password comes back
// as the error to show under its field, with isWrong set for the brake.
func (sessions *Sessions) checkCurrentPassword(ctx context.Context, username, password string) (isWrong bool, err error) {
	account, found, err := sessions.accounts.Account(ctx, username)
	if err != nil {
		return false, err
	}
	if !found {
		return false, accounts.ErrNotAllowed
	}
	if !passwords.Verify(account.PasswordHash, password) {
		return true, &accounts.FieldError{Field: accounts.FieldCurrentPassword, Message: "This is not your current password."}
	}
	return false, nil
}

func (sessions *Sessions) checkIsOn(ctx context.Context, username string) error {
	stored, found, err := sessions.findTwoStep(ctx, username)
	if err != nil {
		return err
	}
	if !found || !stored.isOn {
		return errTwoStepIsOff
	}
	return nil
}

// useCode says whether typed is a code of the account's key that counts now, and uses it up.
// The step is written as the last accepted one in one statement that only a later step passes,
// so of two requests with one code only one is taken.
func (sessions *Sessions) useCode(ctx context.Context, username, typed string, now time.Time) (bool, error) {
	stored, found, err := sessions.findTwoStep(ctx, username)
	if err != nil || !found || !stored.isOn {
		return false, err
	}
	step, isAccepted := totp.AcceptedStep(stored.key, typed, now, stored.lastStep)
	if !isAccepted {
		return false, nil
	}
	const statement = "UPDATE two_step SET last_step = ? WHERE username = ? AND last_step < ?"
	wasUnused, err := changedARow(sessions.database.ExecContext(ctx, statement, step, username, step))
	if err != nil {
		return false, fmt.Errorf("use the code: %w", err)
	}
	return wasUnused, nil
}
