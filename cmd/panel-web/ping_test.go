package main

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"serverpanel/internal/checks"
)

// Rule: the echo request carries a checksum that sums the message to zero, as RFC 1071 checks it.
func TestTheEchoRequestSumsToZero(t *testing.T) {
	message := echoMessage()
	if message[0] != echoRequest || internetChecksum(message) != 0 {
		t.Errorf("echo %x sums to %x, want type 8 and 0", message, internetChecksum(message))
	}
}

// Rule: a ping of this machine comes back, where the kernel lets the panel's group ping; else the
// refusal is checks.ErrNoPing.
func TestAPingOfThisMachine(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := ping(ctx, netip.MustParseAddr("127.0.0.1"))
	if errors.Is(err, checks.ErrNoPing) {
		if mayPing() {
			t.Error("mayPing says yes where the socket was refused")
		}
		t.Skip("this machine lets the test ping nothing")
	}
	if err != nil || !mayPing() {
		t.Errorf("a ping of 127.0.0.1: %v", err)
	}
}
