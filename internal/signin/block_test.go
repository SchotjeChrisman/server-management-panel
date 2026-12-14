package signin

import (
	"fmt"
	"net/netip"
	"testing"
	"time"

	"serverpanel/internal/settings"
)

func TestFailedSignIns(t *testing.T) {
	const address, other = "203.0.113.7", "203.0.113.8"
	const limit = 10
	start := time.Unix(1_800_000_000, 0)
	failTimes := func(failed *failedAttempts, address string, count int, from time.Time, apart time.Duration) time.Time {
		moment := from
		for range count {
			failed.add(address, moment, limit)
			moment = moment.Add(apart)
		}
		return moment.Add(-apart)
	}

	t.Run("the tenth failure within ten minutes blocks for an hour", func(t *testing.T) {
		failed := newFailedAttempts()
		last := failTimes(&failed, address, 9, start, time.Minute)
		if failed.isBlocked(address, last) {
			t.Fatal("blocked after nine failures")
		}
		tenth := start.Add(failedAttemptWindow)
		failed.add(address, tenth, limit)
		if !failed.isBlocked(address, tenth) {
			t.Fatal("not blocked after ten failures within ten minutes")
		}
		if failed.isBlocked(other, tenth) {
			t.Error("another address is blocked too")
		}
		if !failed.isBlocked(address, tenth.Add(blockTime-time.Second)) {
			t.Error("the block ended before the hour was over")
		}
		if failed.isBlocked(address, tenth.Add(blockTime)) {
			t.Error("still blocked after an hour")
		}
	})

	t.Run("failures older than ten minutes do not count", func(t *testing.T) {
		failed := newFailedAttempts()
		failTimes(&failed, address, 9, start, time.Second)
		late := start.Add(failedAttemptWindow + 9*time.Second)
		failed.add(address, late, limit)
		if failed.isBlocked(address, late) {
			t.Error("blocked by a tenth failure more than ten minutes after the first nine")
		}
	})

	t.Run("failures that never come ten in ten minutes do not block", func(t *testing.T) {
		failed := newFailedAttempts()
		last := failTimes(&failed, address, 40, start, 67*time.Second)
		if failed.isBlocked(address, last) {
			t.Error("blocked by failures 67 seconds apart, nine of which span more than ten minutes")
		}
	})

	t.Run("after a block the count starts again", func(t *testing.T) {
		failed := newFailedAttempts()
		failTimes(&failed, address, 10, start, time.Second)
		after := start.Add(blockTime + time.Minute)
		last := failTimes(&failed, address, 9, after, time.Second)
		if failed.isBlocked(address, last) {
			t.Error("blocked again by nine failures after the block ended")
		}
	})

	t.Run("what no longer counts is forgotten", func(t *testing.T) {
		failed := newFailedAttempts()
		failTimes(&failed, address, 10, start, time.Second)
		failTimes(&failed, other, 3, start, time.Second)
		failed.forget(start.Add(blockTime + time.Minute))
		if len(failed.recent) != 0 || len(failed.blockedUntil) != 0 {
			t.Errorf("%d addresses with failures and %d blocks are still remembered", len(failed.recent), len(failed.blockedUntil))
		}
	})
}

func TestAddressWithoutPort(t *testing.T) {
	tests := []struct{ remoteAddr, want string }{
		{"203.0.113.7:51234", "203.0.113.7"},
		{"[2001:db8::1]:443", "2001:db8::1"},
		{"[::ffff:127.0.0.1]:443", "127.0.0.1"},
		{"@", "@"},
		{"", ""},
	}
	for _, test := range tests {
		if got := addressWithoutPort(test.remoteAddr); got != test.want {
			t.Errorf("addressWithoutPort(%q) = %q, want %q", test.remoteAddr, got, test.want)
		}
	}
}

func TestSignInBlocksAnAddress(t *testing.T) {
	t.Parallel()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")

	limit := panel.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	// Fifteen wrong sign-ins at once from one address, each from another port:
	// ten are looked at, five find the address blocked.
	const attempts = 15
	results := make(chan error, attempts)
	for attempt := range attempts {
		go func() {
			remoteAddr := fmt.Sprintf("203.0.113.7:%d", 40000+attempt)
			_, err := panel.signInFrom("boss", "not the password", remoteAddr)
			results <- err
		}()
	}
	wrong, blocked := 0, 0
	for range attempts {
		switch err := <-results; err {
		case ErrWrongNameOrPassword:
			wrong++
		case ErrBlocked:
			blocked++
		default:
			t.Fatalf("a wrong sign-in: %v", err)
		}
	}
	if wrong != limit || blocked != attempts-limit {
		t.Fatalf("%d sign-ins were looked at and %d blocked, want %d and %d", wrong, blocked, limit, attempts-limit)
	}

	if _, err := panel.signInFrom("boss", passwordOf("boss"), "203.0.113.7:50000"); err != ErrBlocked {
		t.Errorf("the right password from a blocked address: %v, want ErrBlocked", err)
	}
	if _, err := panel.signInFrom("boss", passwordOf("boss"), "203.0.113.8:50000"); err != nil {
		t.Errorf("the right password from another address: %v", err)
	}

	panel.clock.advance(blockTime)
	if _, err := panel.signInFrom("boss", passwordOf("boss"), "203.0.113.7:50000"); err != nil {
		t.Errorf("the right password an hour later: %v", err)
	}
}

// Rule: the brake takes an IPv6 visitor by its /64, tells of every failure it counts with the
// moment of the block it makes, and forgets an address an admin unblocked.
func TestTheAddressBrakeTellsAndForgets(t *testing.T) {
	t.Parallel()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	var told []AddressFailure
	panel.sessions.CallOnAddressFailure(func(failure AddressFailure) { told = append(told, failure) })

	limit := panel.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	for attempt := range limit {
		remoteAddr := fmt.Sprintf("[2001:db8:1:2::%x]:40000", attempt+1)
		if _, err := panel.signInFrom("boss", "not the password", remoteAddr); err != ErrWrongNameOrPassword {
			t.Fatalf("wrong sign-in %d: %v", attempt+1, err)
		}
	}
	if _, err := panel.signInFrom("boss", passwordOf("boss"), "[2001:db8:1:2::ffff]:40000"); err != ErrBlocked {
		t.Fatalf("the right password from another address of the /64: %v, want ErrBlocked", err)
	}
	if _, err := panel.signInFrom("boss", passwordOf("boss"), "[2001:db8:1:3::1]:40000"); err != nil {
		t.Fatalf("the right password from another /64: %v", err)
	}
	if len(told) != limit {
		t.Fatalf("%d failures were told, want %d", len(told), limit)
	}
	last := told[limit-1]
	if last.Address != netip.MustParseAddr(fmt.Sprintf("2001:db8:1:2::%x", limit)) || last.TypedName != "boss" || !last.BlockedUntil.Equal(last.Moment.Add(blockTime)) {
		t.Errorf("the last failure was told as %+v", last)
	}
	if !told[0].BlockedUntil.IsZero() {
		t.Errorf("the first failure was told with a block: %+v", told[0])
	}

	panel.sessions.ForgetAddress(netip.MustParseAddr("2001:db8:1:2::abcd"))
	if _, err := panel.signInFrom("boss", passwordOf("boss"), "[2001:db8:1:2::ffff]:40000"); err != nil {
		t.Errorf("the right password after the /64 was forgotten: %v", err)
	}
}
