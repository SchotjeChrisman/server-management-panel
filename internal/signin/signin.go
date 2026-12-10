package signin

import (
	"context"
	"errors"
	"net/netip"

	"serverpanel/internal/accounts"
	"serverpanel/internal/passwords"
)

var (
	// ErrWrongNameOrPassword is the one answer to every sign-in that is refused for the account's sake:
	// no such name, a wrong password, kept out or not finished. It does not say which.
	ErrWrongNameOrPassword = errors.New("wrong username or password")

	// ErrBlocked means the address had too many failed sign-ins and is refused for now.
	ErrBlocked = errors.New("too many failed sign-ins from this address")
)

// SignIn handles the sign-in form. remoteAddr is http.Request.RemoteAddr as it is: the address the
// connection comes from, with its port. It returns the token to put in the session cookie, or
// ErrWrongNameOrPassword or ErrBlocked.
func (sessions *Sessions) SignIn(ctx context.Context, username, password, remoteAddr string) (token string, err error) {
	sessions.signInLock.Lock()
	defer sessions.signInLock.Unlock()

	address := addressWithoutPort(remoteAddr)
	now := sessions.now()
	if sessions.failed.isBlocked(address, now) {
		return "", ErrBlocked
	}
	mayEnter, err := sessions.mayEnter(ctx, username, password)
	if err != nil {
		return "", err
	}
	if !mayEnter {
		sessions.failed.add(address, now)
		return "", ErrWrongNameOrPassword
	}
	return sessions.begin(ctx, username, now)
}

// mayEnter says whether this is the right password of an account that can sign in.
func (sessions *Sessions) mayEnter(ctx context.Context, username, password string) (bool, error) {
	account, found, err := sessions.accounts.Account(ctx, username)
	if err != nil {
		return false, err
	}
	if !found {
		passwords.SpendVerifyTime(password)
		return false, nil
	}
	if !passwords.Verify(account.PasswordHash, password) || account.NotFinished {
		return false, nil
	}
	creator, err := sessions.accounts.Creator(ctx, account)
	if err != nil {
		return false, err
	}
	return !accounts.KeptOut(account, creator), nil
}

// addressWithoutPort makes every connection of one address count as that address.
// What is not an address with a port is taken as it is.
func addressWithoutPort(remoteAddr string) string {
	parsed, err := netip.ParseAddrPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return parsed.Addr().String()
}
