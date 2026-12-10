// Package signin decides who is signed in: signing in, sessions, the block after failed sign-ins
// and the setup code of first run.
package signin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"serverpanel/internal/accounts"
)

// IdleLimit is how long a session lasts without a request.
const IdleLimit = 60 * time.Minute

const tokenBytes = 32

// ErrNotSignedIn means the token is of no session, or of one that has ended.
var ErrNotSignedIn = errors.New("not signed in")

const schema = `
CREATE TABLE IF NOT EXISTS sessions (
	token_hash   TEXT PRIMARY KEY,
	username     TEXT NOT NULL,
	began        INTEGER NOT NULL,
	last_request INTEGER NOT NULL
) STRICT;
`

// Sessions signs accounts in and out and says which account a request comes from.
type Sessions struct {
	database *sql.DB
	accounts *accounts.Store
	now      func() time.Time

	// signInLock lets one sign-in run at a time. That makes the count of failed sign-ins exact
	// (ten requests at once cannot all slip under the limit) and keeps password hashing, which is
	// slow on purpose, to one processor of a server that also hosts websites.
	signInLock sync.Mutex
	failed     failedSignIns
}

// NewSessions creates the table of this package when it is not there yet. now is the clock.
func NewSessions(ctx context.Context, database *sql.DB, store *accounts.Store, now func() time.Time) (*Sessions, error) {
	if _, err := database.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("create the sessions table: %w", err)
	}
	return &Sessions{database: database, accounts: store, now: now, failed: newFailedSignIns()}, nil
}

// session is one row of the sessions table.
type session struct {
	username    string
	began       time.Time
	lastRequest time.Time
}

// Account returns the account a request with this token comes from, read from the database now,
// or ErrNotSignedIn. The token is the value of the session cookie; an empty one is not signed in.
// A request that finds its session still good keeps it alive for another IdleLimit.
func (sessions *Sessions) Account(ctx context.Context, token string) (accounts.Account, error) {
	tokenHash := hashOf(token)
	found, err := sessions.find(ctx, tokenHash)
	if errors.Is(err, sql.ErrNoRows) {
		return accounts.Account{}, ErrNotSignedIn
	}
	if err != nil {
		return accounts.Account{}, fmt.Errorf("read the session: %w", err)
	}
	now := sessions.now()
	account, counts, err := sessions.accountOf(ctx, found, now)
	if err != nil {
		return accounts.Account{}, err
	}
	if !counts {
		// A session that has ended once stays ended, also when its account is let in again later.
		if err := sessions.remove(ctx, tokenHash); err != nil {
			return accounts.Account{}, err
		}
		return accounts.Account{}, ErrNotSignedIn
	}
	const statement = "UPDATE sessions SET last_request = ? WHERE token_hash = ?"
	if _, err := sessions.database.ExecContext(ctx, statement, now.UnixNano(), tokenHash); err != nil {
		return accounts.Account{}, fmt.Errorf("keep the session alive: %w", err)
	}
	return account, nil
}

func (sessions *Sessions) find(ctx context.Context, tokenHash string) (session, error) {
	const query = "SELECT username, began, last_request FROM sessions WHERE token_hash = ?"
	var found session
	var began, lastRequest int64
	err := sessions.database.QueryRowContext(ctx, query, tokenHash).Scan(&found.username, &began, &lastRequest)
	found.began = time.Unix(0, began)
	found.lastRequest = time.Unix(0, lastRequest)
	return found, err
}

// accountOf looks up the account of a session with its creator, and says whether the
// session still counts. It does not when the account has been deleted.
func (sessions *Sessions) accountOf(ctx context.Context, found session, now time.Time) (account accounts.Account, counts bool, err error) {
	account, exists, err := sessions.accounts.Account(ctx, found.username)
	if err != nil || !exists {
		return accounts.Account{}, false, err
	}
	creator, err := sessions.accounts.Creator(ctx, account)
	if err != nil {
		return accounts.Account{}, false, err
	}
	return account, stillCounts(found, account, creator, now), nil
}

// stillCounts says whether a session is still good: used within the last hour, begun after the
// moment the account's sessions count from, and of an account that is not kept out.
func stillCounts(found session, account, creator accounts.Account, now time.Time) bool {
	if now.Sub(found.lastRequest) >= IdleLimit {
		return false
	}
	if !found.began.After(account.SessionsCountFrom) {
		return false
	}
	return !accounts.KeptOut(account, creator)
}

// SignOut ends the session of this token. A token of no session is not an error.
func (sessions *Sessions) SignOut(ctx context.Context, token string) error {
	return sessions.remove(ctx, hashOf(token))
}

func (sessions *Sessions) remove(ctx context.Context, tokenHash string) error {
	if _, err := sessions.database.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", tokenHash); err != nil {
		return fmt.Errorf("end the session: %w", err)
	}
	return nil
}

// begin writes a new session and returns its token. The database gets only the token's SHA-256,
// so reading the database gives nobody a session.
func (sessions *Sessions) begin(ctx context.Context, username string, now time.Time) (string, error) {
	random := make([]byte, tokenBytes)
	rand.Read(random)
	token := hex.EncodeToString(random)

	// Sessions nobody came back to are never looked up again; this is where their rows go.
	const forget = "DELETE FROM sessions WHERE last_request <= ?"
	if _, err := sessions.database.ExecContext(ctx, forget, now.Add(-IdleLimit).UnixNano()); err != nil {
		return "", fmt.Errorf("remove old sessions: %w", err)
	}
	const statement = "INSERT INTO sessions (token_hash, username, began, last_request) VALUES (?, ?, ?, ?)"
	if _, err := sessions.database.ExecContext(ctx, statement, hashOf(token), username, now.UnixNano(), now.UnixNano()); err != nil {
		return "", fmt.Errorf("write the session: %w", err)
	}
	return token, nil
}

func hashOf(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
