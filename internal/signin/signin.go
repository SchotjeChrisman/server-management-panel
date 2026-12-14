package signin

import (
	"context"
	"errors"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/passwords"
)

// ErrWrongNameOrPassword is the one answer to every sign-in that is refused for the account's sake:
// no such name, a wrong password, kept out or not finished. It does not say which.
var ErrWrongNameOrPassword = errors.New("wrong username or password")

// Browser is what a request tells about where it comes from.
type Browser struct {
	// RemoteAddr is http.Request.RemoteAddr as it is: the address the connection comes from,
	// with its port. Forwarding headers are not looked at.
	RemoteAddr string
	// UserAgent is the User-Agent header. Only the device label picked from it is kept.
	UserAgent string
	// DeviceToken is the value of the device cookie, empty when the browser sent none.
	DeviceToken string
}

// SignedIn is a session that has just begun, with what the browser is to be handed.
type SignedIn struct {
	Account accounts.Account
	// SessionToken goes into the session cookie.
	SessionToken string
	// IsKept says the person asked to stay signed in on this device: the cookie gets an end date.
	IsKept bool
	// NewDeviceToken goes into the device cookie of a browser that had none. It is empty when
	// the browser keeps the one it sent.
	NewDeviceToken string
	// IsFromNewDevice says that no sign-in to this account came from this browser before.
	IsFromNewDevice bool
}

// choices is what the person ticked on the way in.
type choices struct {
	keepSignedIn bool
	trustDevice  bool
}

// SignIn handles the sign-in form. A right password begins a session, or, for an account with
// two-step sign-in on a browser it does not trust, a pending sign-in: then pendingToken is set,
// for the cookie the second step is found by, and signedIn is empty.
// It answers ErrWrongNameOrPassword or ErrBlocked.
func (sessions *Sessions) SignIn(ctx context.Context, username, password string, keepSignedIn bool, browser Browser) (signedIn SignedIn, pendingToken string, err error) {
	sessions.signInLock.Lock()
	defer sessions.signInLock.Unlock()

	now := sessions.now()
	if sessions.failedByAddress.isBlocked(brakeKey(browser.RemoteAddr), now) {
		return SignedIn{}, "", ErrBlocked
	}
	account, mayEnter, err := sessions.mayEnter(ctx, username, password)
	if err != nil {
		return SignedIn{}, "", err
	}
	if !mayEnter {
		sessions.countAgainstAddress(browser.RemoteAddr, username, now)
		return SignedIn{}, "", ErrWrongNameOrPassword
	}
	needsSecondStep, err := sessions.needsSecondStep(ctx, account, browser, now)
	if err != nil {
		return SignedIn{}, "", err
	}
	if needsSecondStep {
		pendingToken, err = sessions.beginPending(ctx, username, keepSignedIn, now)
		return SignedIn{}, pendingToken, err
	}
	signedIn, err = sessions.enter(ctx, account, choices{keepSignedIn: keepSignedIn}, browser, now, false)
	return signedIn, "", err
}

// mayEnter says whether this is the right password of an account that can sign in.
func (sessions *Sessions) mayEnter(ctx context.Context, username, password string) (accounts.Account, bool, error) {
	account, found, err := sessions.accounts.Account(ctx, username)
	if err != nil {
		return accounts.Account{}, false, err
	}
	if !found {
		passwords.SpendVerifyTime(password)
		return accounts.Account{}, false, nil
	}
	if !passwords.Verify(account.PasswordHash, password) {
		return accounts.Account{}, false, nil
	}
	canSignIn, err := sessions.canSignIn(ctx, account)
	return account, canSignIn, err
}

// canSignIn says whether an account could sign in with the right password: it is finished and
// not kept out.
func (sessions *Sessions) canSignIn(ctx context.Context, account accounts.Account) (bool, error) {
	if account.NotFinished {
		return false, nil
	}
	creator, err := sessions.accounts.Creator(ctx, account)
	if err != nil {
		return false, err
	}
	return !accounts.KeptOut(account, creator), nil
}

// needsSecondStep says whether the right password is not enough: the account has two-step
// sign-in on and the browser is not one it trusts.
func (sessions *Sessions) needsSecondStep(ctx context.Context, account accounts.Account, browser Browser, now time.Time) (bool, error) {
	state, err := sessions.TwoStep(ctx, account.Username)
	if err != nil || !state.IsOn {
		return false, err
	}
	isTrusted, err := sessions.isTrusted(ctx, account, browser.DeviceToken, now)
	return !isTrusted, err
}

// enter begins the account's own session, once everything it had to show was right, writes down
// the browser it came from and tells the function CallOnSignIn handed in.
func (sessions *Sessions) enter(ctx context.Context, account accounts.Account, chosen choices, browser Browser, now time.Time, isSecondStepAsked bool) (SignedIn, error) {
	device, err := sessions.noteDevice(ctx, account.Username, browser.DeviceToken, chosen.trustDevice, now)
	if err != nil {
		return SignedIn{}, err
	}
	token, err := sessions.begin(ctx, newSession{username: account.Username, isKept: chosen.keepSignedIn, browser: browser}, now)
	if err != nil {
		return SignedIn{}, err
	}
	if sessions.tellSignIn != nil {
		sessions.tellSignIn(SignInDone{Username: account.Username, Moment: now, IsSecondStepAsked: isSecondStepAsked})
	}
	return SignedIn{
		Account:         account,
		SessionToken:    token,
		IsKept:          chosen.keepSignedIn,
		NewDeviceToken:  device.newToken,
		IsFromNewDevice: device.isNew,
	}, nil
}

// SignInDone is a sign-in to the panel that succeeded: the account, when, and whether the second
// step was asked.
type SignInDone struct {
	Username          string
	Moment            time.Time
	IsSecondStepAsked bool
}

// CallOnSignIn hands in the function told of every sign-in that succeeded. It is called while
// sign-ins wait, so it must return at once and must not call back into Sessions.
func (sessions *Sessions) CallOnSignIn(tell func(SignInDone)) {
	sessions.tellSignIn = tell
}
