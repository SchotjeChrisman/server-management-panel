// Package apitokens holds the API tokens of the accounts: credentials of their own with which a
// script does what its owner can do in the panel, only reads, or only deploys one site. A token is shown
// once, when it is made; the database keeps its SHA-256, so reading the database gives nobody a
// token.
package apitokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/plaintext"
)

// Schema is the table of this package, for accounts.UpgradeSchema. A token goes with its owner.
// AUTOINCREMENT keeps the id of a revoked token from naming a later one.
const Schema = `
CREATE TABLE api_tokens (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	owner      TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	name       TEXT NOT NULL,
	can        TEXT NOT NULL CHECK (can IN ('read', 'everything')),
	token_hash TEXT NOT NULL UNIQUE,
	created    INTEGER NOT NULL,
	last_used  INTEGER,
	ends       INTEGER
) STRICT;
CREATE INDEX api_tokens_by_owner ON api_tokens (owner);
`

// DeploySchema is what milestone 9 adds to the table of Schema, for the step that brings a
// database file up to it: the kind that deploys one site, with that site's domain, which the
// token goes with. SQLite cannot change the CHECK of a table that exists, so the table is made
// anew and takes over the rows and the last id given, which keeps a revoked id unused.
const DeploySchema = `
CREATE TABLE api_tokens_with_deploy (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	owner      TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	name       TEXT NOT NULL,
	can        TEXT NOT NULL CHECK (can IN ('read', 'everything', 'deploy')),
	domain     TEXT REFERENCES domains (name) ON DELETE CASCADE,
	token_hash TEXT NOT NULL UNIQUE,
	created    INTEGER NOT NULL,
	last_used  INTEGER,
	ends       INTEGER,
	CHECK ((can = 'deploy') = (domain IS NOT NULL))
) STRICT;
INSERT INTO api_tokens_with_deploy (id, owner, name, can, token_hash, created, last_used, ends)
	SELECT id, owner, name, can, token_hash, created, last_used, ends FROM api_tokens;
DELETE FROM sqlite_sequence WHERE name = 'api_tokens_with_deploy';
INSERT INTO sqlite_sequence (name, seq) SELECT 'api_tokens_with_deploy', seq FROM sqlite_sequence WHERE name = 'api_tokens';
DROP TABLE api_tokens;
ALTER TABLE api_tokens_with_deploy RENAME TO api_tokens;
CREATE INDEX api_tokens_by_owner ON api_tokens (owner);
CREATE INDEX api_tokens_by_domain ON api_tokens (domain);
`

// Scope is what a token can do.
type Scope string

const (
	// CanRead lets a token read everything its owner sees and change nothing.
	CanRead Scope = "read"
	// CanEverything lets a token do what its owner can do.
	CanEverything Scope = "everything"
	// CanDeploy lets a token start and follow the deployments of its one domain, and nothing else.
	CanDeploy Scope = "deploy"
)

// The choices of when a token ends, as the Create token form sends them.
const (
	LastsNever   = "never"
	DefaultLasts = "90"
)

// daysOf holds the choices that end, each with its number of days.
var daysOf = map[string]int{"30": 30, DefaultLasts: 90, "365": 365}

const (
	// MaxPerOwner is how many tokens an account can have, ended ones included.
	MaxPerOwner = 20
	// secretPrefix marks a text as a token of this panel, for people and for secret scanners.
	secretPrefix = "spt_"
	secretBytes  = 32
	// lastUsedStep is how much newer a use must be than the stored one to be written down, so
	// that a script that asks every second does not write every second.
	lastUsedStep = time.Minute
)

// Names of form fields, as accounts.FieldError.Field carries them.
const (
	FieldName   = "name"
	FieldCan    = "can"
	FieldLasts  = "lasts"
	FieldDomain = "domain"
)

var nameRule = plaintext.Rule{MinLength: 1, MaxLength: 64}

// ErrNoToken is the one answer to a token that does not count: missing, unknown, revoked, ended,
// or of an owner that cannot sign in. It does not say which.
var ErrNoToken = errors.New("no API token that counts")

// Token is one token as its owner's list shows it. The token itself is not in it.
type Token struct {
	ID    int64
	Owner string
	Name  string
	Can   Scope
	// Domain is the one domain a token of CanDeploy deploys, and empty for the other kinds.
	Domain string
	// Created is when the token was made.
	Created time.Time
	// LastUsed is the zero time for a token that was never used.
	LastUsed time.Time
	// Ends is the zero time for a token that never ends.
	Ends time.Time
}

// HasEnded says whether the token no longer counts at this moment.
func (token Token) HasEnded(now time.Time) bool {
	return !token.Ends.IsZero() && !now.Before(token.Ends)
}

// NewToken is the Create token form as it was sent.
type NewToken struct {
	Name string
	// Can is a Scope.
	Can string
	// Domain is the domain a token of CanDeploy deploys; the other kinds do not read it.
	Domain string
	// Lasts is "30", "90" or "365" days, or LastsNever; empty means 90 days.
	Lasts string
}

// Service keeps the tokens.
type Service struct {
	database *sql.DB
	accounts *accounts.Store
	now      func() time.Time
}

// New works on a database that holds the table of Schema. now is the clock.
func New(database *sql.DB, store *accounts.Store, now func() time.Time) *Service {
	return &Service{database: database, accounts: store, now: now}
}

// Create makes a token for an account and returns it together with the secret, which is shown
// this once. It answers with a *accounts.FieldError for a form that is refused. Whether the owner
// may deploy the domain of a deploy token is for the caller to check: this package knows no levels.
func (service *Service) Create(ctx context.Context, owner accounts.Account, form NewToken) (Token, string, error) {
	now := service.now()
	token, err := checkNewToken(owner.Username, form, now)
	if err != nil {
		return Token{}, "", err
	}
	if token.Can == CanDeploy {
		if err := service.checkIsFinishedDomain(ctx, token.Domain); err != nil {
			return Token{}, "", err
		}
	}
	random := make([]byte, secretBytes)
	rand.Read(random)
	secret := secretPrefix + hex.EncodeToString(random)

	// One statement counts and writes, so two forms at the same moment cannot both take the last place.
	const statement = `INSERT INTO api_tokens (owner, name, can, domain, token_hash, created, ends)
		SELECT ?, ?, ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM api_tokens WHERE owner = ?) < ?`
	result, err := service.database.ExecContext(ctx, statement,
		token.Owner, token.Name, string(token.Can), nullableText(token.Domain), hashOf(secret), now.UnixNano(), nullableMoment(token.Ends), token.Owner, MaxPerOwner)
	if err != nil {
		return Token{}, "", fmt.Errorf("store an API token of %s: %w", owner.Username, err)
	}
	if written, err := result.RowsAffected(); err != nil || written == 0 {
		if err != nil {
			return Token{}, "", fmt.Errorf("store an API token of %s: %w", owner.Username, err)
		}
		return Token{}, "", &accounts.FieldError{Message: fmt.Sprintf("You have %d tokens, which is the most an account can have. Revoke one first.", MaxPerOwner)}
	}
	if token.ID, err = result.LastInsertId(); err != nil {
		return Token{}, "", fmt.Errorf("store an API token of %s: %w", owner.Username, err)
	}
	return token, secret, nil
}

// checkNewToken returns the token a form asks for, made at the moment now.
func checkNewToken(owner string, form NewToken, now time.Time) (Token, error) {
	name, err := nameRule.Check(form.Name)
	if err != nil {
		return Token{}, &accounts.FieldError{Field: FieldName, Message: err.Error()}
	}
	can := Scope(form.Can)
	if can != CanRead && can != CanEverything && can != CanDeploy {
		return Token{}, &accounts.FieldError{Field: FieldCan, Message: "Choose one from the list."}
	}
	token := Token{Owner: owner, Name: name, Can: can, Created: now}
	if can == CanDeploy {
		token.Domain = form.Domain
	}
	lasts := form.Lasts
	if lasts == "" {
		lasts = DefaultLasts
	}
	if lasts == LastsNever {
		return token, nil
	}
	days, isChoice := daysOf[lasts]
	if !isChoice {
		return Token{}, &accounts.FieldError{Field: FieldLasts, Message: "Choose one from the list."}
	}
	token.Ends = now.AddDate(0, 0, days)
	return token, nil
}

// checkIsFinishedDomain refuses a domain for a deploy token that is not a domain made to its end.
func (service *Service) checkIsFinishedDomain(ctx context.Context, domain string) error {
	var isFinished bool
	const query = "SELECT EXISTS (SELECT 1 FROM domains WHERE name = ? AND not_finished = 0)"
	if err := service.database.QueryRowContext(ctx, query, domain).Scan(&isFinished); err != nil {
		return fmt.Errorf("look up the domain of a deploy token: %w", err)
	}
	if !isFinished {
		return &accounts.FieldError{Field: FieldDomain, Message: "Choose one from the list."}
	}
	return nil
}

const tokenColumns = "id, owner, name, can, domain, created, last_used, ends"

// Tokens lists an account's own tokens, newest first. Ended ones stay listed.
func (service *Service) Tokens(ctx context.Context, owner accounts.Account) ([]Token, error) {
	const query = "SELECT " + tokenColumns + " FROM api_tokens WHERE owner = ? ORDER BY created DESC, id DESC"
	rows, err := service.database.QueryContext(ctx, query, owner.Username)
	if err != nil {
		return nil, fmt.Errorf("read the API tokens of %s: %w", owner.Username, err)
	}
	defer rows.Close()

	var tokens []Token
	for rows.Next() {
		token, err := scanToken(rows)
		if err != nil {
			return nil, fmt.Errorf("read an API token of %s: %w", owner.Username, err)
		}
		tokens = append(tokens, token)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the API tokens of %s: %w", owner.Username, err)
	}
	return tokens, nil
}

// rowScanner is what *sql.Row and *sql.Rows share.
type rowScanner interface {
	Scan(destinations ...any) error
}

func scanToken(row rowScanner) (Token, error) {
	var token Token
	var created int64
	var domain sql.NullString
	var lastUsed, ends sql.NullInt64
	if err := row.Scan(&token.ID, &token.Owner, &token.Name, &token.Can, &domain, &created, &lastUsed, &ends); err != nil {
		return Token{}, err
	}
	token.Domain = domain.String
	token.Created = time.Unix(0, created)
	if lastUsed.Valid {
		token.LastUsed = time.Unix(0, lastUsed.Int64)
	}
	if ends.Valid {
		token.Ends = time.Unix(0, ends.Int64)
	}
	return token, nil
}

// Revoke removes one of the owner's own tokens and returns what it was. The id of another
// account's token, or of none, is answered with ErrNotAllowed and changes nothing.
func (service *Service) Revoke(ctx context.Context, owner accounts.Account, id int64) (Token, error) {
	const statement = "DELETE FROM api_tokens WHERE id = ? AND owner = ? RETURNING " + tokenColumns
	token, err := scanToken(service.database.QueryRowContext(ctx, statement, id, owner.Username))
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, accounts.ErrNotAllowed
	}
	if err != nil {
		return Token{}, fmt.Errorf("revoke an API token of %s: %w", owner.Username, err)
	}
	return token, nil
}

// Authenticate returns the token a request came with and its owner as the account stands at
// this moment, or ErrNoToken. The token must be known and not ended, and its owner an account
// that could sign in: finished and not kept out, by its own suspension or its creator's. A password
// change does not end a token.
func (service *Service) Authenticate(ctx context.Context, secret string) (Token, accounts.Account, error) {
	if !strings.HasPrefix(secret, secretPrefix) {
		return Token{}, accounts.Account{}, ErrNoToken
	}
	const query = "SELECT " + tokenColumns + " FROM api_tokens WHERE token_hash = ?"
	token, err := scanToken(service.database.QueryRowContext(ctx, query, hashOf(secret)))
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, accounts.Account{}, ErrNoToken
	}
	if err != nil {
		return Token{}, accounts.Account{}, fmt.Errorf("look up an API token: %w", err)
	}
	now := service.now()
	if token.HasEnded(now) {
		return Token{}, accounts.Account{}, ErrNoToken
	}
	owner, found, err := service.accounts.Account(ctx, token.Owner)
	if err != nil {
		return Token{}, accounts.Account{}, err
	}
	if !found || owner.NotFinished {
		return Token{}, accounts.Account{}, ErrNoToken
	}
	creator, err := service.accounts.Creator(ctx, owner)
	if err != nil {
		return Token{}, accounts.Account{}, err
	}
	if accounts.KeptOut(owner, creator) {
		return Token{}, accounts.Account{}, ErrNoToken
	}
	const noteUse = "UPDATE api_tokens SET last_used = ? WHERE id = ? AND (last_used IS NULL OR last_used < ?)"
	if _, err := service.database.ExecContext(ctx, noteUse, now.UnixNano(), token.ID, now.Add(-lastUsedStep).UnixNano()); err != nil {
		return Token{}, accounts.Account{}, fmt.Errorf("note the use of an API token: %w", err)
	}
	return token, owner, nil
}

// nullableMoment is a moment as its column holds it: NULL for the zero time.
func nullableMoment(moment time.Time) any {
	if moment.IsZero() {
		return nil
	}
	return moment.UnixNano()
}

// nullableText is a text as its column holds it: NULL for the empty text.
func nullableText(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func hashOf(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}
