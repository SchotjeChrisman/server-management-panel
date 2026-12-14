package signin

import (
	"errors"
	"net/netip"
	"slices"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/settings"
)

// How many failures block is a setting of the panel; the window they must fall in and the
// length of the block are fixed.
const (
	failedAttemptWindow = 10 * time.Minute
	blockTime           = time.Hour
)

var (
	// ErrBlocked means the address had too many failed attempts and is refused for now.
	ErrBlocked = errors.New("too many failed sign-ins from this address")

	// ErrAccountBlocked means too many wrong codes or current passwords were given for the
	// account, and what asks for one is refused for now.
	ErrAccountBlocked = errors.New("too many wrong codes or passwords for this account")
)

// failedAttempts remembers the failed attempts of each key, an address or a username, in memory:
// a restart forgets them. It is not safe for two goroutines at once; Sessions.signInLock guards it.
type failedAttempts struct {
	recent       map[string][]time.Time
	blockedUntil map[string]time.Time
}

func newFailedAttempts() failedAttempts {
	return failedAttempts{recent: map[string][]time.Time{}, blockedUntil: map[string]time.Time{}}
}

func (failed *failedAttempts) isBlocked(key string, now time.Time) bool {
	return now.Before(failed.blockedUntil[key])
}

// add notes one failed attempt and blocks the key when that makes limit of them within the
// window. It returns when the block it made ends; the zero time: it made none.
func (failed *failedAttempts) add(key string, now time.Time, limit int) (blockedUntil time.Time) {
	failed.forget(now)
	failed.recent[key] = append(failed.recent[key], now)
	if len(failed.recent[key]) < limit {
		return time.Time{}
	}
	delete(failed.recent, key)
	failed.blockedUntil[key] = now.Add(blockTime)
	return failed.blockedUntil[key]
}

// drop forgets every failed attempt and the block of a key.
func (failed *failedAttempts) drop(key string) {
	delete(failed.recent, key)
	delete(failed.blockedUntil, key)
}

// forget drops what no longer counts, so the maps hold only keys that failed in the last ten
// minutes or are blocked. It walks every key on every failed attempt, which is fine as long as
// there are at most a few thousand of them: a failed sign-in costs a password hash, thousands of
// times the work of the walk.
func (failed *failedAttempts) forget(now time.Time) {
	for key, moments := range failed.recent {
		inWindow := slices.DeleteFunc(moments, func(moment time.Time) bool {
			return now.Sub(moment) > failedAttemptWindow
		})
		if len(inWindow) == 0 {
			delete(failed.recent, key)
			continue
		}
		failed.recent[key] = inWindow
	}
	for key, until := range failed.blockedUntil {
		if !now.Before(until) {
			delete(failed.blockedUntil, key)
		}
	}
}

// failuresBeforeBlock is the count both brakes share, as Administrator settings has it now.
func (sessions *Sessions) failuresBeforeBlock() int {
	return sessions.settings.Current().Number(settings.FailedSignInsBeforeBlock)
}

// countAgainstAddress notes a failed attempt from the address a request came from, with the
// name typed (empty when none was), and tells the function CallOnAddressFailure handed in. With
// the setting that keeps loopback from being blocked, a failure from the server itself is not
// counted. The caller holds signInLock.
func (sessions *Sessions) countAgainstAddress(remoteAddr, typedName string, now time.Time) {
	address, isAddress := addressOf(remoteAddr)
	if sessions.settings.Current().IsOn(settings.NeverBlockLoopback) && address.IsLoopback() {
		return
	}
	blockedUntil := sessions.failedByAddress.add(brakeKey(remoteAddr), now, sessions.failuresBeforeBlock())
	if isAddress && sessions.tellAddressFailure != nil {
		sessions.tellAddressFailure(AddressFailure{Address: address, TypedName: typedName, Moment: now, BlockedUntil: blockedUntil})
	}
}

// AddressFailure is a failed attempt the brake of an address counted: the address the request
// came from, the name typed (as it was typed, empty for an API token), when, and until when the
// brake refuses that address from then on; the zero time: the attempt did not make the brake
// refuse it.
type AddressFailure struct {
	Address      netip.Addr
	TypedName    string
	Moment       time.Time
	BlockedUntil time.Time
}

// CallOnAddressFailure hands in the function told of every failed attempt the brake of an
// address counts. It is called while sign-ins wait, so it must return at once and must not call
// back into Sessions.
func (sessions *Sessions) CallOnAddressFailure(tell func(AddressFailure)) {
	sessions.tellAddressFailure = tell
}

// ForgetAddress has the brake forget the failed attempts and the block of an address, so that it
// signs in again at once: an admin unblocked it.
func (sessions *Sessions) ForgetAddress(address netip.Addr) {
	sessions.signInLock.Lock()
	defer sessions.signInLock.Unlock()
	sessions.failedByAddress.drop(carerules.AddressKey(address).String())
}

// Attempt runs a check of something only the account's owner knows, its current password or a
// code, behind the brake of that account: it is refused with ErrAccountBlocked while the brake
// holds, and counted when attempt reports that the secret was wrong. attempt gets the moment
// the check is made at. Checks run one at a time, as sign-ins do.
func (sessions *Sessions) Attempt(username string, attempt func(now time.Time) (secretWasWrong bool, err error)) error {
	sessions.signInLock.Lock()
	defer sessions.signInLock.Unlock()

	now := sessions.now()
	if sessions.failedByAccount.isBlocked(username, now) {
		return ErrAccountBlocked
	}
	secretWasWrong, err := attempt(now)
	if secretWasWrong {
		sessions.failedByAccount.add(username, now, sessions.failuresBeforeBlock())
	}
	return err
}

// AttemptFrom runs a check of a credential that belongs to no sign-in form, an API token, behind
// the brake of the address the request came from: it is refused with ErrBlocked while that
// address is blocked, and counted like a failed sign-in when attempt reports that the credential
// was wrong. remoteAddr is http.Request.RemoteAddr as it is.
//
// ponytail: it waits behind a sign-in that is hashing a password, up to about a second. Give the
// address brake a lock of its own when API calls must not wait for sign-ins.
func (sessions *Sessions) AttemptFrom(remoteAddr string, attempt func() (credentialWasWrong bool, err error)) error {
	sessions.signInLock.Lock()
	defer sessions.signInLock.Unlock()

	now := sessions.now()
	if sessions.failedByAddress.isBlocked(brakeKey(remoteAddr), now) {
		return ErrBlocked
	}
	credentialWasWrong, err := attempt()
	if credentialWasWrong {
		sessions.countAgainstAddress(remoteAddr, "", now)
	}
	return err
}

// addressWithoutPort makes every connection of one address count as that address.
// What is not an address with a port is taken as it is.
func addressWithoutPort(remoteAddr string) string {
	address, isAddress := addressOf(remoteAddr)
	if !isAddress {
		return remoteAddr
	}
	return address.String()
}

// addressOf reads the address of http.Request.RemoteAddr, unmapped from IPv4-mapped IPv6.
func addressOf(remoteAddr string) (netip.Addr, bool) {
	parsed, err := netip.ParseAddrPort(remoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	return parsed.Addr().Unmap(), true
}

// brakeKey is what the brake of an address counts a request under: its address, an IPv6 one as
// its /64, since a single line has a /64 or more and one IPv6 address costs an attacker nothing.
func brakeKey(remoteAddr string) string {
	address, isAddress := addressOf(remoteAddr)
	if !isAddress {
		return remoteAddr
	}
	return carerules.AddressKey(address).String()
}
