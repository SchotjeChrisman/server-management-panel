package messages

import (
	"context"
	"testing"
)

// Rule: a message from the server goes to every finished admin and to nobody else, with "The
// server" as its sender.
func TestAMessageFromTheServerGoesToEveryAdmin(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	fixture.addAccount("unfinished", "admin", "boss")
	fixture.exec("UPDATE accounts SET not_finished = 1 WHERE username = 'unfinished'")

	if err := fixture.service.SendFromServerToAdmins(ctx, "proftpd is not running", "proftpd is not running."); err != nil {
		t.Fatal(err)
	}
	for _, admin := range []string{"boss", "second"} {
		received, err := fixture.service.Received(ctx, fixture.account(admin))
		if err != nil {
			t.Fatal(err)
		}
		if len(received) != 1 || received[0].Sender != ServerSender || received[0].Subject != "proftpd is not running" {
			t.Errorf("%s received %+v, want the server's message", admin, received)
		}
	}
	if copies := fixture.rows("message_copies"); copies != 2 {
		t.Errorf("%d copies, want one for each of the two finished admins", copies)
	}
}
