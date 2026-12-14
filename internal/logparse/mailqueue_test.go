package logparse

import (
	"os"
	"reflect"
	"testing"
)

// Rule: a message is a line of an age, a size, a number and a sender between "<" and ">" with the
// frozen mark only at the end, then its recipients that are not delivered; a message whose first
// line breaks the form is left out with its recipients.
func TestParseQueueListing(t *testing.T) {
	listing, err := os.ReadFile("testdata/exim-bp")
	if err != nil {
		t.Fatal(err)
	}
	want := []QueuedMessage{
		{AgeMinutes: 0, SizeBytes: 288, ID: "1xbrX5-0000000010w-0Xh5", Sender: "alice@panel.test", Recipients: []string{"anna@example.org", "dora@example.org"}},
		{AgeMinutes: 0, SizeBytes: 1536, ID: "1xbrX5-0000000011L-0lHE", Sender: "", IsFrozen: true, Recipients: []string{"nobody@panel.test"}},
		// A sender that types the frozen mark is not frozen by it.
		{AgeMinutes: 25 * 60, SizeBytes: 12 * 1048576, ID: "1xbrX5-0000000012a-0aaa", Sender: "a b> *** frozen ***", Recipients: []string{"x@example.org"}},
		{AgeMinutes: 3 * 1440, SizeBytes: 1024, ID: "1xbrX5-0000000013b-0bbb", Sender: `"x y"@example.org`, IsFrozen: true, Recipients: []string{"y@example.org"}},
		{AgeMinutes: 60, SizeBytes: 100, ID: "1xbrX5-0000000016e-0eee", Sender: "a@example.org", Recipients: []string{"b@example.org"}},
	}
	if got := ParseQueueListing(string(listing)); !reflect.DeepEqual(got, want) {
		t.Errorf("read\n%+v\nwant\n%+v", got, want)
	}
}

// Rule: a sender of 300 bytes or with control bytes comes back as the listing has it; the root
// service cuts and cleans it.
func TestParseQueueListingKeepsALongAndAControlSender(t *testing.T) {
	long := string(make([]byte, 0, 300))
	for range 300 {
		long += "a"
	}
	listing := " 0m   288 1xbrX5-0000000010w-0Xh5 <" + long + ">\n          x@example.org\n\n" +
		" 0m   288 1xbrX5-0000000010w-0Xh6 <a\x01\x1b[31mb>\n          y@example.org\n"
	messages := ParseQueueListing(listing)
	if len(messages) != 2 || messages[0].Sender != long || messages[1].Sender != "a\x01\x1b[31mb" {
		t.Errorf("read %+v", messages)
	}
}

// Rule: the state of a message is its last deferral's: a server that does not answer, a remote
// server's error, or any other deferral; without one it was not tried. Exim's frozen bounce has
// its own line.
func TestParseMessageLog(t *testing.T) {
	tests := []struct {
		about            string
		log              string
		wantState        DeliveryState
		wantFrozenBounce bool
	}{
		{"nothing tried", "2026-12-13 10:00:00 Received from alice@panel.test U=alice P=local S=288\n", NotTried, false},
		{"refused, as seen", "2026-12-13 10:00:01 carla@closed.test R=dnslookup T=remote_smtp defer (111): Connection refused\n", NoAnswer, false},
		{"timed out", "x anna@example.org R=out T=remote_smtp defer (110): Connection timed out\n", NoAnswer, false},
		{"greylisted, as seen", "2026-12-13 10:00:01 H=mx.remote.test [192.0.2.9] SMTP error from remote mail server after RCPT TO:<anna@remote.test>: 451 4.7.1 Greylisted, try again later\n", TryLater, false},
		{"another deferral, as seen", "2026-12-13 10:00:01 x@example.org R=dnslookup defer (-1): host lookup did not complete\n", Waiting, false},
		{"the last line decides", "a defer (111): Connection refused\nb R=dnslookup defer (-1): host lookup did not complete\n", Waiting, false},
		{"frozen bounce, as seen", "2026-12-13 10:00:01 routing failed for nobody@alice.test : Unrouteable address\n2026-12-13 10:00:01 *** Frozen (delivery error message)\n", NotTried, true},
		{"the connection words without a deferral", "Connection refused by somebody\n", NotTried, false},
	}
	for _, test := range tests {
		state, isFrozenBounce := ParseMessageLog(test.log)
		if state != test.wantState || isFrozenBounce != test.wantFrozenBounce {
			t.Errorf("%s: got %v, %v; want %v, %v", test.about, state, isFrozenBounce, test.wantState, test.wantFrozenBounce)
		}
	}
}
