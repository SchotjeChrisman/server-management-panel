package signin

import (
	"slices"
	"time"
)

const (
	// maxFailedSignIns failed sign-ins from one address within failedSignInWindow get the address
	// refused for blockTime, also with the right password.
	maxFailedSignIns   = 10
	failedSignInWindow = 10 * time.Minute
	blockTime          = time.Hour
)

// failedSignIns remembers the failed sign-ins of each address, in memory: a restart forgets them.
// It is not safe for two goroutines at once; Sessions.signInLock guards it.
type failedSignIns struct {
	recent       map[string][]time.Time
	blockedUntil map[string]time.Time
}

func newFailedSignIns() failedSignIns {
	return failedSignIns{recent: map[string][]time.Time{}, blockedUntil: map[string]time.Time{}}
}

func (failed *failedSignIns) isBlocked(address string, now time.Time) bool {
	return now.Before(failed.blockedUntil[address])
}

// add notes one failed sign-in and blocks the address when it is one too many.
func (failed *failedSignIns) add(address string, now time.Time) {
	failed.forget(now)
	failed.recent[address] = append(failed.recent[address], now)
	if len(failed.recent[address]) < maxFailedSignIns {
		return
	}
	delete(failed.recent, address)
	failed.blockedUntil[address] = now.Add(blockTime)
}

// forget drops what no longer counts, so the maps hold only addresses that failed in the last
// ten minutes or are blocked. It walks every address on every failed sign-in, which is fine as
// long as a failed sign-in costs a password hash, thousands of times the work of the walk.
func (failed *failedSignIns) forget(now time.Time) {
	for address, moments := range failed.recent {
		inWindow := slices.DeleteFunc(moments, func(moment time.Time) bool {
			return now.Sub(moment) > failedSignInWindow
		})
		if len(inWindow) == 0 {
			delete(failed.recent, address)
			continue
		}
		failed.recent[address] = inWindow
	}
	for address, until := range failed.blockedUntil {
		if !now.Before(until) {
			delete(failed.blockedUntil, address)
		}
	}
}
