package signin

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/accounts"
)

const (
	// DeviceRemembered is how long a browser an account signed in from is known without another
	// sign-in, and so how long its cookie is kept.
	DeviceRemembered = 365 * 24 * time.Hour

	// trustLasts is how long "Trust this device" lets the right password alone sign in.
	trustLasts = 30 * 24 * time.Hour
)

// notedDevice is what noteDevice found out about the browser of a sign-in.
type notedDevice struct {
	newToken string // for the browser's device cookie; empty when it keeps the one it sent
	isNew    bool   // no sign-in to the account came from this browser before
}

// noteDevice writes down that the account signed in from this browser, and marks it trusted
// when the person asked for that. A browser without a device token of the panel's making gets a
// new one. The database keeps only the token's SHA-256.
func (sessions *Sessions) noteDevice(ctx context.Context, username, deviceToken string, trust bool, now time.Time) (notedDevice, error) {
	const forget = "DELETE FROM devices WHERE last_sign_in <= ?"
	if _, err := sessions.database.ExecContext(ctx, forget, now.Add(-DeviceRemembered).UnixNano()); err != nil {
		return notedDevice{}, fmt.Errorf("forget old devices: %w", err)
	}
	var noted notedDevice
	if !isDeviceToken(deviceToken) {
		deviceToken = randomHex(tokenBytes)
		noted.newToken = deviceToken
	}
	tokenHash := hashOf(deviceToken)
	const seenAgain = "UPDATE devices SET last_sign_in = ? WHERE username = ? AND token_hash = ?"
	wasKnown, err := changedARow(sessions.database.ExecContext(ctx, seenAgain, now.UnixNano(), username, tokenHash))
	if err != nil {
		return notedDevice{}, fmt.Errorf("write down the device: %w", err)
	}
	if !wasKnown {
		noted.isNew = true
		const firstSeen = `INSERT INTO devices (username, token_hash, first_sign_in, last_sign_in, trusted_from, trusted_until)
			VALUES (?, ?, ?, ?, 0, 0)`
		if _, err := sessions.database.ExecContext(ctx, firstSeen, username, tokenHash, now.UnixNano(), now.UnixNano()); err != nil {
			return notedDevice{}, fmt.Errorf("write down the device: %w", err)
		}
	}
	if trust {
		const statement = "UPDATE devices SET trusted_from = ?, trusted_until = ? WHERE username = ? AND token_hash = ?"
		if _, err := sessions.database.ExecContext(ctx, statement, now.UnixNano(), now.Add(trustLasts).UnixNano(), username, tokenHash); err != nil {
			return notedDevice{}, fmt.Errorf("trust the device: %w", err)
		}
	}
	return noted, nil
}

// isDeviceToken says whether a cookie value has the shape of a token the panel made. Anything
// else is taken as no token, so the panel never keeps a value somebody else chose.
func isDeviceToken(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == tokenBytes
}

// isTrusted says whether the right password alone signs the account in from this browser: the
// device was marked trusted, the 30 days are not over, and nothing ended the account's sessions
// since. That last part is how setting the password takes the trust away.
func (sessions *Sessions) isTrusted(ctx context.Context, account accounts.Account, deviceToken string, now time.Time) (bool, error) {
	const query = "SELECT trusted_from, trusted_until FROM devices WHERE username = ? AND token_hash = ?"
	var from, until int64
	err := sessions.database.QueryRowContext(ctx, query, account.Username, hashOf(deviceToken)).Scan(&from, &until)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the device: %w", err)
	}
	return now.Before(time.Unix(0, until)) && time.Unix(0, from).After(account.SessionsCountFrom), nil
}

// executor is what *sql.DB and *sql.Tx share, for a write that runs alone or as part of several.
type executor interface {
	ExecContext(ctx context.Context, query string, values ...any) (sql.Result, error)
}

// distrustDevices takes the trust from every device of the account but the one with this token.
// With an empty token no device keeps it.
func distrustDevices(ctx context.Context, database executor, username, exceptDeviceToken string) error {
	const statement = "UPDATE devices SET trusted_until = 0 WHERE username = ? AND token_hash <> ?"
	if _, err := database.ExecContext(ctx, statement, username, hashOf(exceptDeviceToken)); err != nil {
		return fmt.Errorf("take the trust from the devices of %s: %w", username, err)
	}
	return nil
}

// endOtherSessions ends every session of the account but the one with this token hash, the
// ones somebody else works in included.
func endOtherSessions(ctx context.Context, database executor, username, exceptTokenHash string) error {
	const statement = "DELETE FROM sessions WHERE username = ? AND token_hash <> ?"
	if _, err := database.ExecContext(ctx, statement, username, exceptTokenHash); err != nil {
		return fmt.Errorf("end the other sessions of %s: %w", username, err)
	}
	return nil
}
