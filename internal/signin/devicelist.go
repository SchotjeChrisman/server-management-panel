package signin

import (
	"context"
	"fmt"
	"time"
)

// SignedInDevice is one session of an account, as the list of its signed-in devices shows it.
type SignedInDevice struct {
	// PublicID names the session when it is signed out from the list.
	PublicID string
	// Label is what the browser is called, such as "Firefox on Linux".
	Label string
	// Address is where the session's last request came from.
	Address     string
	LastRequest time.Time
	// ActingFor is the username of whoever signed in as the account; empty for the account's own.
	ActingFor string
}

// Devices lists the sessions of an account that still count, the one used last first.
func (sessions *Sessions) Devices(ctx context.Context, username string) ([]SignedInDevice, error) {
	stored, err := sessions.sessionsOf(ctx, username)
	if err != nil {
		return nil, err
	}
	now := sessions.now()
	var devices []SignedInDevice
	for _, found := range stored {
		_, counts, err := sessions.accountOf(ctx, found, now)
		if err != nil {
			return nil, err
		}
		if !counts {
			continue
		}
		devices = append(devices, SignedInDevice{
			PublicID:    found.publicID,
			Label:       found.deviceLabel,
			Address:     found.address,
			LastRequest: found.lastRequest,
			ActingFor:   found.actingFor,
		})
	}
	return devices, nil
}

func (sessions *Sessions) sessionsOf(ctx context.Context, username string) ([]storedSession, error) {
	const query = "SELECT " + sessionColumns + " FROM sessions WHERE username = ? ORDER BY last_request DESC, public_id"
	rows, err := sessions.database.QueryContext(ctx, query, username)
	if err != nil {
		return nil, fmt.Errorf("read the sessions of %s: %w", username, err)
	}
	defer rows.Close()

	var stored []storedSession
	for rows.Next() {
		found, err := scanSession(rows)
		if err != nil {
			return nil, fmt.Errorf("read the sessions of %s: %w", username, err)
		}
		stored = append(stored, found)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the sessions of %s: %w", username, err)
	}
	return stored, nil
}

// SignOutDevice ends the session of the account that has this public id. The id of another
// account's session, or of none, changes nothing.
func (sessions *Sessions) SignOutDevice(ctx context.Context, username, publicID string) error {
	const statement = "DELETE FROM sessions WHERE username = ? AND public_id = ?"
	if _, err := sessions.database.ExecContext(ctx, statement, username, publicID); err != nil {
		return fmt.Errorf("end a session of %s: %w", username, err)
	}
	return nil
}

// SignOutEverywhereElse ends every session of the account but the one with sessionToken and
// takes the trust from every device but the one with deviceToken. The sessions the account
// works in as somebody else end as well: they were begun from a sign-in of this account, and
// whoever signs out everywhere else means every one of those.
func (sessions *Sessions) SignOutEverywhereElse(ctx context.Context, username, sessionToken, deviceToken string) error {
	if err := endOtherSessions(ctx, sessions.database, username, hashOf(sessionToken)); err != nil {
		return err
	}
	const endActing = "DELETE FROM sessions WHERE acting_for = ?"
	if _, err := sessions.database.ExecContext(ctx, endActing, username); err != nil {
		return fmt.Errorf("end the sessions %s works in as somebody else: %w", username, err)
	}
	return distrustDevices(ctx, sessions.database, username, deviceToken)
}
