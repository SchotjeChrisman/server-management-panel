package signin

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
)

// SignInAs lets the person of the session with sessionToken, working at this level, go on as
// another account: the person's own session ends and one of the other account begins that
// records who works in it. There is no way back but signing in again; a way back inside the
// browser would let a script that ran in the lower account's pages climb to the person's own.
// It asks for no second step and is never kept.
// It answers ErrNotSignedIn, or accounts.ErrNotAllowed for an account the person may not sign
// in as, which is also the answer for a name that does not exist.
func (sessions *Sessions) SignInAs(ctx context.Context, sessionToken string, level accounts.Level, username string, browser Browser) (SignedIn, error) {
	own, err := sessions.Session(ctx, sessionToken, browser.RemoteAddr)
	if err != nil {
		return SignedIn{}, err
	}
	// Whoever works as another account does not go on from there to a third.
	if own.IsActing() {
		return SignedIn{}, accounts.ErrNotAllowed
	}
	account, found, err := sessions.accounts.Account(ctx, username)
	if err != nil {
		return SignedIn{}, err
	}
	if !found {
		return SignedIn{}, accounts.ErrNotAllowed
	}
	maySignInAs, err := sessions.maySignInAs(ctx, own.Account, level, account)
	if err != nil {
		return SignedIn{}, err
	}
	if !maySignInAs {
		return SignedIn{}, accounts.ErrNotAllowed
	}
	// One statement ends the own session, and only the request that ended it goes on.
	const endOwn = "DELETE FROM sessions WHERE token_hash = ?"
	wasSignedIn, err := changedARow(sessions.database.ExecContext(ctx, endOwn, hashOf(sessionToken)))
	if err != nil {
		return SignedIn{}, fmt.Errorf("end the own session: %w", err)
	}
	if !wasSignedIn {
		return SignedIn{}, ErrNotSignedIn
	}
	opening := newSession{username: account.Username, browser: browser, actingFor: own.Account.Username, actingLevel: level}
	token, err := sessions.begin(ctx, opening, sessions.now())
	if err != nil {
		return SignedIn{}, err
	}
	return SignedIn{Account: account, SessionToken: token}, nil
}

// maySignInAs says whether the person, working at this level, may work as the account now: the
// accounts' rules give the right, and both could sign in themselves. A session somebody works
// in is held to this at every request.
func (sessions *Sessions) maySignInAs(ctx context.Context, person accounts.Account, level accounts.Level, account accounts.Account) (bool, error) {
	if !accounts.May(person, level, accounts.ActionSignInAs, account) {
		return false, nil
	}
	personCanSignIn, err := sessions.canSignIn(ctx, person)
	if err != nil || !personCanSignIn {
		return false, err
	}
	return sessions.canSignIn(ctx, account)
}
