package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/notify"
	"serverpanel/internal/rootapi"
)

// A failed read leaves security_update_since as it was; a read with no security update empties it.
func TestSecurityUpdatesReadOnlyCountsAReadThatWorked(t *testing.T) {
	waiting := rootapi.Updates{Waiting: []rootapi.WaitingUpdate{{Package: "openssl", IsSecurity: true}, {Package: "vim"}}}
	tests := []struct {
		err          error
		wantSecurity int
		wantIsRead   bool
	}{
		{nil, 1, true},
		{errors.New("the socket closed"), 0, false},
		{&rootapi.RefusedError{Reason: rootapi.CodeUnreachable}, 0, false},
	}
	for _, test := range tests {
		if security, isRead := securityUpdatesRead(waiting, test.err); security != test.wantSecurity || isRead != test.wantIsRead {
			t.Errorf("%v: got %d %v, want %d %v", test.err, security, isRead, test.wantSecurity, test.wantIsRead)
		}
	}
}

// A share is in hundredths of a per cent, and only where its whole was measured and is not zero.
func TestSharesOfTheMinuteRows(t *testing.T) {
	values := map[monitorrules.Watch]int64{}
	setShare(values, monitorrules.WatchMemory, sql.NullInt64{Int64: 3, Valid: true}, sql.NullInt64{Int64: 8, Valid: true})
	setShare(values, monitorrules.WatchSwap, sql.NullInt64{Int64: 0, Valid: true}, sql.NullInt64{Int64: 0, Valid: true})
	if values[monitorrules.WatchMemory] != 3750 {
		t.Errorf("3 of 8 is %d hundredths of a per cent", values[monitorrules.WatchMemory])
	}
	if _, isSet := values[monitorrules.WatchSwap]; isSet {
		t.Error("a swap of no size has a share")
	}
}

// The root service's refusal of a mail past the hour's count is the error an alert's event names.
func TestAMailPastTheHourIsTheHoursRefusal(t *testing.T) {
	refusing := func(reason string) func(context.Context, string, string, string) error {
		return func(context.Context, string, string, string) error {
			return fmt.Errorf("send: %w", &rootapi.RefusedError{Reason: reason})
		}
	}
	if err := mailForNotifications(refusing(rootapi.CodeTooMany))(context.Background(), "a@example.net", "s", "t"); !errors.Is(err, notify.ErrMailsOfHourSent) {
		t.Errorf("too many gave %v", err)
	}
	if err := mailForNotifications(refusing(rootapi.CodeUnreachable))(context.Background(), "a@example.net", "s", "t"); errors.Is(err, notify.ErrMailsOfHourSent) {
		t.Error("another refusal counted as the hour's")
	}
}
