package signin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	// PendingSignInLasts is how long the second step of a sign-in may take, and so how long
	// its cookie is kept.
	PendingSignInLasts = 5 * time.Minute

	// maxWrongCodes wrong codes end a pending sign-in: the person starts again with the password.
	maxWrongCodes = 5
)

var (
	// ErrNoPendingSignIn means the token is of no sign-in that waits for its second step: there
	// was none, it took too long, it had too many wrong codes or it was finished already.
	ErrNoPendingSignIn = errors.New("no sign-in waits for its second step")

	// ErrWrongCode means the code or recovery code of the second step was not right.
	ErrWrongCode = errors.New("wrong code")
)

// pendingSignIn is one row of the pending_sign_ins table.
type pendingSignIn struct {
	username string
	isKept   bool
}

// beginPending writes down that the right password was given and the second step is still to
// come, and returns the token that step is found by. The database gets only its SHA-256.
func (sessions *Sessions) beginPending(ctx context.Context, username string, keepSignedIn bool, now time.Time) (string, error) {
	if err := sessions.RemoveOldPendingSignIns(ctx); err != nil {
		return "", err
	}
	token := randomHex(tokenBytes)
	const statement = "INSERT INTO pending_sign_ins (token_hash, username, kept, began, wrong_codes) VALUES (?, ?, ?, ?, 0)"
	if _, err := sessions.database.ExecContext(ctx, statement, hashOf(token), username, keepSignedIn, now.UnixNano()); err != nil {
		return "", fmt.Errorf("write the pending sign-in: %w", err)
	}
	return token, nil
}

// RemoveOldPendingSignIns removes the sign-ins whose second step took too long. Nothing finds
// them any more. The next sign-in that waits for its code clears them away, and so does the
// running panel once a day: a panel on which nobody signs in with two steps for a while would
// keep the last ones for as long.
func (sessions *Sessions) RemoveOldPendingSignIns(ctx context.Context) error {
	const forget = "DELETE FROM pending_sign_ins WHERE began <= ?"
	if _, err := sessions.database.ExecContext(ctx, forget, sessions.now().Add(-PendingSignInLasts).UnixNano()); err != nil {
		return fmt.Errorf("remove old pending sign-ins: %w", err)
	}
	return nil
}

// HasPendingSignIn says whether a sign-in with this token still waits for its second step.
func (sessions *Sessions) HasPendingSignIn(ctx context.Context, pendingToken string) (bool, error) {
	_, found, err := sessions.findPending(ctx, hashOf(pendingToken), sessions.now())
	return found, err
}

func (sessions *Sessions) findPending(ctx context.Context, tokenHash string, now time.Time) (pending pendingSignIn, found bool, err error) {
	const query = "SELECT username, kept FROM pending_sign_ins WHERE token_hash = ? AND began > ?"
	row := sessions.database.QueryRowContext(ctx, query, tokenHash, now.Add(-PendingSignInLasts).UnixNano())
	err = row.Scan(&pending.username, &pending.isKept)
	if errors.Is(err, sql.ErrNoRows) {
		return pendingSignIn{}, false, nil
	}
	if err != nil {
		return pendingSignIn{}, false, fmt.Errorf("read the pending sign-in: %w", err)
	}
	return pending, true, nil
}

// EnterCode handles the code step of a sign-in: a right code of the authenticator app begins
// the session, and with trustDevice marks the browser so that the next 30 days the password
// alone signs in from it. It answers ErrNoPendingSignIn, ErrWrongCode, ErrBlocked or
// ErrAccountBlocked.
func (sessions *Sessions) EnterCode(ctx context.Context, pendingToken, code string, trustDevice bool, browser Browser) (SignedIn, error) {
	return sessions.secondStep(ctx, pendingToken, trustDevice, browser, func(username string, now time.Time) (bool, error) {
		return sessions.useCode(ctx, username, code, now)
	})
}

// EnterRecoveryCode handles the recovery-code step of a sign-in: a recovery code that was not
// used before begins the session. Its errors are those of EnterCode.
func (sessions *Sessions) EnterRecoveryCode(ctx context.Context, pendingToken, recoveryCode string, browser Browser) (SignedIn, error) {
	const trustDevice = false
	return sessions.secondStep(ctx, pendingToken, trustDevice, browser, func(username string, now time.Time) (bool, error) {
		return sessions.useRecoveryCode(ctx, username, recoveryCode)
	})
}

// secondStep carries a pending sign-in through its second step. use says whether what was
// typed is right for the account and uses it up. A wrong answer counts against the address, the
// account and the pending sign-in.
func (sessions *Sessions) secondStep(ctx context.Context, pendingToken string, trustDevice bool, browser Browser, use func(username string, now time.Time) (bool, error)) (SignedIn, error) {
	sessions.signInLock.Lock()
	defer sessions.signInLock.Unlock()

	now := sessions.now()
	tokenHash := hashOf(pendingToken)
	pending, found, err := sessions.findPending(ctx, tokenHash, now)
	if err != nil {
		return SignedIn{}, err
	}
	if !found {
		return SignedIn{}, ErrNoPendingSignIn
	}
	if sessions.failedByAddress.isBlocked(brakeKey(browser.RemoteAddr), now) {
		return SignedIn{}, ErrBlocked
	}
	if sessions.failedByAccount.isBlocked(pending.username, now) {
		return SignedIn{}, ErrAccountBlocked
	}
	isRight, err := use(pending.username, now)
	if err != nil {
		return SignedIn{}, err
	}
	if !isRight {
		sessions.countAgainstAddress(browser.RemoteAddr, pending.username, now)
		sessions.failedByAccount.add(pending.username, now, sessions.failuresBeforeBlock())
		if err := sessions.countWrongCode(ctx, tokenHash); err != nil {
			return SignedIn{}, err
		}
		return SignedIn{}, ErrWrongCode
	}
	// One statement removes the pending sign-in, and only the request that removed it goes on:
	// one right password leads to one session.
	const finish = "DELETE FROM pending_sign_ins WHERE token_hash = ?"
	wasPending, err := changedARow(sessions.database.ExecContext(ctx, finish, tokenHash))
	if err != nil {
		return SignedIn{}, fmt.Errorf("finish the pending sign-in: %w", err)
	}
	if !wasPending {
		return SignedIn{}, ErrNoPendingSignIn
	}
	// The password was right minutes ago; whether the account may still sign in is asked now.
	account, found, err := sessions.accounts.Account(ctx, pending.username)
	if err != nil {
		return SignedIn{}, err
	}
	if !found {
		return SignedIn{}, ErrNoPendingSignIn
	}
	canSignIn, err := sessions.canSignIn(ctx, account)
	if err != nil {
		return SignedIn{}, err
	}
	if !canSignIn {
		return SignedIn{}, ErrNoPendingSignIn
	}
	return sessions.enter(ctx, account, choices{keepSignedIn: pending.isKept, trustDevice: trustDevice}, browser, now, true)
}

// countWrongCode notes one wrong code on a pending sign-in and removes it at the last one allowed.
func (sessions *Sessions) countWrongCode(ctx context.Context, tokenHash string) error {
	const count = "UPDATE pending_sign_ins SET wrong_codes = wrong_codes + 1 WHERE token_hash = ?"
	if _, err := sessions.database.ExecContext(ctx, count, tokenHash); err != nil {
		return fmt.Errorf("count the wrong code: %w", err)
	}
	const giveUp = "DELETE FROM pending_sign_ins WHERE token_hash = ? AND wrong_codes >= ?"
	if _, err := sessions.database.ExecContext(ctx, giveUp, tokenHash, maxWrongCodes); err != nil {
		return fmt.Errorf("end the pending sign-in: %w", err)
	}
	return nil
}
