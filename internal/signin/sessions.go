// Package signin decides who is signed in: signing in with a password and a second step, sessions
// and the devices they are on, signing in as another account, the brakes after failed attempts
// and the setup code of first run.
//
// Where what is:
//
//	sessions.go       the tables, a request's session, how a session begins and ends
//	signin.go         the sign-in form
//	pending.go        the second step of a sign-in: a code or a recovery code
//	twostep.go        turning two-step sign-in on and off
//	recoverycodes.go  the codes that stand in for a lost authenticator app
//	devices.go        the browsers an account signed in from, and the trust one can be given
//	devicelist.go     an account's sessions, as its page lists them
//	devicelabel.go    what a browser is called in that list
//	signinas.go       an admin or reseller signing in as an account below it
//	block.go          the brakes per address and per account
//	firstrun.go       the setup code
package signin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
)

// KeptSessionLasts is how long a session lasts that was begun with "Keep me signed in", however
// much it is used, and so how long its cookie is kept.
const KeptSessionLasts = 30 * 24 * time.Hour

const (
	tokenBytes    = 32
	publicIDBytes = 8
)

// ErrNotSignedIn means the token is of no session, or of one that has ended.
var ErrNotSignedIn = errors.New("not signed in")

// Schema is the tables of this package, for the step that brings a database file up to date.
// Milestone 1's table goes first, so everybody signs in again: its sessions belong to a cookie
// the panel no longer reads. Every table goes with the account it is about.
const Schema = `
DROP TABLE IF EXISTS sessions;
CREATE TABLE sessions (
	token_hash   TEXT PRIMARY KEY,
	public_id    TEXT NOT NULL UNIQUE,
	username     TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	began        INTEGER NOT NULL,
	last_request INTEGER NOT NULL,
	address      TEXT NOT NULL,
	device_label TEXT NOT NULL,
	kept         INTEGER NOT NULL,
	acting_for   TEXT REFERENCES accounts (username) ON DELETE CASCADE,
	acting_level TEXT
) STRICT;
CREATE TABLE pending_sign_ins (
	token_hash  TEXT PRIMARY KEY,
	username    TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	kept        INTEGER NOT NULL,
	began       INTEGER NOT NULL,
	wrong_codes INTEGER NOT NULL
) STRICT;
CREATE TABLE two_step (
	username  TEXT PRIMARY KEY REFERENCES accounts (username) ON DELETE CASCADE,
	key       BLOB NOT NULL,
	is_on     INTEGER NOT NULL,
	last_step INTEGER NOT NULL
) STRICT;
CREATE TABLE recovery_codes (
	username  TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	code_hash TEXT NOT NULL,
	used      INTEGER NOT NULL,
	PRIMARY KEY (username, code_hash)
) STRICT;
CREATE TABLE devices (
	username      TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	token_hash    TEXT NOT NULL,
	first_sign_in INTEGER NOT NULL,
	last_sign_in  INTEGER NOT NULL,
	trusted_from  INTEGER NOT NULL,
	trusted_until INTEGER NOT NULL,
	PRIMARY KEY (username, token_hash)
) STRICT;
`

// Sessions signs accounts in and out and says which account a request comes from.
type Sessions struct {
	database *sql.DB
	accounts *accounts.Store
	settings *settings.Store
	now      func() time.Time

	// signInLock lets one check of a password or a code run at a time. That makes the counts of
	// failed attempts exact (ten requests at once cannot all slip under the limit) and keeps
	// password hashing, which is slow on purpose, to one processor of a server that also hosts
	// websites.
	signInLock      sync.Mutex
	failedByAddress failedAttempts
	failedByAccount failedAttempts
	// tellAddressFailure is told of each failed attempt failedByAddress counts; nil: nobody.
	tellAddressFailure func(AddressFailure)
	// tellSignIn is told of each sign-in that succeeded; nil: nobody.
	tellSignIn func(SignInDone)
}

// NewSessions works on a database that holds the tables of Schema. now is the clock.
func NewSessions(database *sql.DB, store *accounts.Store, settingsStore *settings.Store, now func() time.Time) *Sessions {
	return &Sessions{
		database:        database,
		accounts:        store,
		settings:        settingsStore,
		now:             now,
		failedByAddress: newFailedAttempts(),
		failedByAccount: newFailedAttempts(),
	}
}

// Session is what a request's cookie stands for.
type Session struct {
	// Account is the account the request acts as, read from the database for this request.
	Account accounts.Account
	// PublicID names the session in the list of signed-in devices. It is no secret.
	PublicID string
	// ActingFor is the username of the admin or reseller who signed in as Account. It is empty
	// when the account signed in itself.
	ActingFor string
}

// IsActing says whether somebody else works in this session as the account.
func (session Session) IsActing() bool {
	return session.ActingFor != ""
}

// storedSession is one row of the sessions table.
type storedSession struct {
	publicID    string
	username    string
	began       time.Time
	lastRequest time.Time
	address     string
	deviceLabel string
	isKept      bool
	actingFor   string
	actingLevel accounts.Level
}

const sessionColumns = `public_id, username, began, last_request, address, device_label, kept,
	COALESCE(acting_for, ''), COALESCE(acting_level, '')`

// Session returns the session a request with this token belongs to, or ErrNotSignedIn. The token
// is the value of the session cookie; an empty one is not signed in. remoteAddr is
// http.Request.RemoteAddr as it is. A request that finds its session still good keeps it alive
// and leaves its address as the place the session was last used from.
func (sessions *Sessions) Session(ctx context.Context, token, remoteAddr string) (Session, error) {
	tokenHash := hashOf(token)
	const query = "SELECT " + sessionColumns + " FROM sessions WHERE token_hash = ?"
	found, err := scanSession(sessions.database.QueryRowContext(ctx, query, tokenHash))
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotSignedIn
	}
	if err != nil {
		return Session{}, fmt.Errorf("read the session: %w", err)
	}
	now := sessions.now()
	account, counts, err := sessions.accountOf(ctx, found, now)
	if err != nil {
		return Session{}, err
	}
	if !counts {
		// A session that has ended once stays ended, also when its account is let in again later.
		if err := sessions.remove(ctx, tokenHash); err != nil {
			return Session{}, err
		}
		return Session{}, ErrNotSignedIn
	}
	const statement = "UPDATE sessions SET last_request = ?, address = ? WHERE token_hash = ?"
	if _, err := sessions.database.ExecContext(ctx, statement, now.UnixNano(), addressWithoutPort(remoteAddr), tokenHash); err != nil {
		return Session{}, fmt.Errorf("keep the session alive: %w", err)
	}
	return Session{Account: account, PublicID: found.publicID, ActingFor: found.actingFor}, nil
}

// rowScanner is what *sql.Row and *sql.Rows share.
type rowScanner interface {
	Scan(destinations ...any) error
}

func scanSession(row rowScanner) (storedSession, error) {
	var found storedSession
	var began, lastRequest int64
	err := row.Scan(&found.publicID, &found.username, &began, &lastRequest, &found.address, &found.deviceLabel,
		&found.isKept, &found.actingFor, &found.actingLevel)
	found.began = time.Unix(0, began)
	found.lastRequest = time.Unix(0, lastRequest)
	return found, err
}

// accountOf looks up the account of a session and says whether the session still counts. It
// does not when the account has been deleted, or, for a session somebody else works in, when
// that person could not begin it again now.
func (sessions *Sessions) accountOf(ctx context.Context, found storedSession, now time.Time) (account accounts.Account, counts bool, err error) {
	account, exists, err := sessions.accounts.Account(ctx, found.username)
	if err != nil || !exists {
		return accounts.Account{}, false, err
	}
	creator, err := sessions.accounts.Creator(ctx, account)
	if err != nil {
		return accounts.Account{}, false, err
	}
	if !stillCounts(found, account, creator, sessions.idleLimit(), now) {
		return account, false, nil
	}
	if found.actingFor == "" {
		return account, true, nil
	}
	person, exists, err := sessions.accounts.Account(ctx, found.actingFor)
	if err != nil || !exists {
		return account, false, err
	}
	if !found.began.After(person.SessionsCountFrom) {
		return account, false, nil
	}
	maySignInAs, err := sessions.maySignInAs(ctx, person, found.actingLevel, account)
	return account, maySignInAs, err
}

// idleLimit is how long a session that is not kept lasts without a request.
func (sessions *Sessions) idleLimit() time.Duration {
	return time.Duration(sessions.settings.Current().Number(settings.SessionTimeoutMinutes)) * time.Minute
}

// stillCounts says whether a session is still good: not run out, begun after the moment the
// account's sessions count from, and of an account that is not kept out.
func stillCounts(found storedSession, account, creator accounts.Account, idleLimit time.Duration, now time.Time) bool {
	if hasRunOut(found, idleLimit, now) {
		return false
	}
	if !found.began.After(account.SessionsCountFrom) {
		return false
	}
	return !accounts.KeptOut(account, creator)
}

// hasRunOut says whether a session has reached its end by time alone: a kept one 30 days after
// the sign-in however much it is used, any other after idleLimit without a request.
func hasRunOut(found storedSession, idleLimit time.Duration, now time.Time) bool {
	if found.isKept {
		return now.Sub(found.began) >= KeptSessionLasts
	}
	return now.Sub(found.lastRequest) >= idleLimit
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

// newSession is what begin writes down about a session beside its moment.
type newSession struct {
	username string
	isKept   bool
	browser  Browser
	// actingFor and actingLevel are set when somebody signs in as the account: who, and at
	// which level that person works.
	actingFor   string
	actingLevel accounts.Level
}

// begin writes a new session and returns its token. The database gets only the token's SHA-256,
// so reading the database gives nobody a session.
func (sessions *Sessions) begin(ctx context.Context, opening newSession, now time.Time) (string, error) {
	// Sessions nobody came back to are never looked up again; this is where their rows go.
	const forget = "DELETE FROM sessions WHERE (kept = 0 AND last_request <= ?) OR (kept = 1 AND began <= ?)"
	lastRequestBefore := now.Add(-sessions.idleLimit()).UnixNano()
	beganBefore := now.Add(-KeptSessionLasts).UnixNano()
	if _, err := sessions.database.ExecContext(ctx, forget, lastRequestBefore, beganBefore); err != nil {
		return "", fmt.Errorf("remove old sessions: %w", err)
	}
	token := randomHex(tokenBytes)
	const statement = `INSERT INTO sessions
		(token_hash, public_id, username, began, last_request, address, device_label, kept, acting_for, acting_level)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''))`
	_, err := sessions.database.ExecContext(ctx, statement,
		hashOf(token), randomHex(publicIDBytes), opening.username, now.UnixNano(), now.UnixNano(),
		addressWithoutPort(opening.browser.RemoteAddr), DeviceLabel(opening.browser.UserAgent), opening.isKept,
		opening.actingFor, string(opening.actingLevel))
	if err != nil {
		return "", fmt.Errorf("write the session: %w", err)
	}
	return token, nil
}

// inTransaction makes several writes happen together or not at all.
func (sessions *Sessions) inTransaction(ctx context.Context, change func(transaction *sql.Tx) error) error {
	transaction, err := sessions.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	if err := change(transaction); err != nil {
		return err
	}
	return transaction.Commit()
}

// changedARow says whether a statement changed exactly one row. Where one thing may be used
// once, this is what decides: of two requests at the same moment only one finds the row unused.
func changedARow(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed == 1, err
}

func randomHex(byteCount int) string {
	random := make([]byte, byteCount)
	rand.Read(random)
	return hex.EncodeToString(random)
}

// LooksLikeSessionToken says whether a secret has the shape of a session's token: as many
// lower-case hex digits as begin makes. It says nothing of whether a session has it.
func LooksLikeSessionToken(secret string) bool {
	return len(secret) == 2*tokenBytes && !strings.ContainsFunc(secret, func(character rune) bool {
		return (character < '0' || character > '9') && (character < 'a' || character > 'f')
	})
}

func hashOf(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
