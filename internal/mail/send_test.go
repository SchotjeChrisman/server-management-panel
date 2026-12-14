package mail

import (
	"errors"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

func TestSendHandsTheMessageToTheRootService(t *testing.T) {
	fixture := newFixture(t)

	if err := fixture.service.Send(ctx, "anna@example.net", "Hello", "Some text."); err != nil {
		t.Fatal(err)
	}

	fixture.wantAsked("send anna@example.net subject=Hello text=Some text.")
}

func TestSendSendsNothingWithoutAHostname(t *testing.T) {
	fixture := newFixtureWithHostname(t, "")

	err := fixture.service.Send(ctx, "anna@example.net", "Hello", "Some text.")

	if !errors.Is(err, ErrCannotSend) {
		t.Errorf("got %v, want ErrCannotSend", err)
	}
	fixture.wantAsked()
}

func TestSendCannotSendWithoutTheMailServer(t *testing.T) {
	fixture := newFixture(t)
	fixture.rootService.failures[sendMail] = refusedWith(rootapi.CodeUnreachable)

	if err := fixture.service.Send(ctx, "anna@example.net", "Hello", "Some text."); !errors.Is(err, ErrCannotSend) {
		t.Errorf("got %v, want ErrCannotSend", err)
	}
}

func TestSendPassesOnTheOtherRefusals(t *testing.T) {
	fixture := newFixture(t)
	fixture.rootService.failures[sendMail] = refusedWith(rootapi.CodeTooMany)

	err := fixture.service.Send(ctx, "anna@example.net", "Hello", "Some text.")

	if refusalCode(err) != rootapi.CodeTooMany {
		t.Errorf("got %v, want the refusal too_many", err)
	}
}

// An address milestone 1 took may hold a sign that means something to Exim.
func TestSendRefusesAReceiverTheMailServerDoesNotTake(t *testing.T) {
	fixture := newFixture(t)

	if err := fixture.service.Send(ctx, "a|b@example.net", "Hello", "Some text."); err == nil {
		t.Error("got no error, want one")
	}
	fixture.wantAsked()
}

func TestSendCutsASubjectAndATextThatAreTooLongAtTheEndOfACharacter(t *testing.T) {
	fixture := newFixture(t)
	subject := "a" + strings.Repeat("é", 100)
	text := "a" + strings.Repeat("é", 8192)

	if err := fixture.service.Send(ctx, "anna@example.net", subject, text); err != nil {
		t.Fatal(err)
	}

	fixture.wantAsked("send anna@example.net subject=a" + strings.Repeat("é", 99) + " text=a" + strings.Repeat("é", 8191))
}
