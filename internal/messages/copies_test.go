package messages

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"serverpanel/internal/accounts"
)

// mailedCopies stands in for the mail server: it notes every copy as "to|subject|text".
type mailedCopies struct {
	lock    sync.Mutex
	got     []string
	refusal error
}

func (mailed *mailedCopies) send(ctx context.Context, to, subject, text string) error {
	mailed.lock.Lock()
	defer mailed.lock.Unlock()
	if mailed.refusal != nil {
		return mailed.refusal
	}
	mailed.got = append(mailed.got, to+"|"+subject+"|"+text)
	return nil
}

func (mailed *mailedCopies) received() []string {
	mailed.lock.Lock()
	defer mailed.lock.Unlock()
	return append([]string(nil), mailed.got...)
}

const copyPanelAddress = "https://panel.example.com:2222"

// mailCopies gives the service the stand-in mail server and a panel with a hostname.
func (fixture *fixture) mailCopies() *mailedCopies {
	mailed := &mailedCopies{}
	fixture.service.CallToMailCopies(mailed.send, func() (string, string) { return "panel.example.com", copyPanelAddress })
	return mailed
}

func (fixture *fixture) setCopyAddress(username, address string, isOn bool) {
	fixture.t.Helper()
	if err := fixture.service.SetCopyAddress(context.Background(), fixture.account(username), CopyAddress{IsOn: isOn, Address: address}); err != nil {
		fixture.t.Fatal(err)
	}
}

func copyOf(to, author, subject, text string) string {
	return to + "|[panel.example.com] " + subject + "|From " + author + " in the panel:\n\n" + text + "\n\n" + copyPanelAddress + "\n"
}

func TestAMessageIsMailedToEachRecipientWithTheCopyTick(t *testing.T) {
	fixture := newFixture(t)
	mailed := fixture.mailCopies()
	fixture.setCopyAddress("hostco", "copies@hostco.example", true)
	fixture.setCopyAddress("webhaus", "kept@webhaus.example", false)

	fixture.send("boss", accounts.LevelAdmin, "hostco", "webhaus")

	want := []string{copyOf("copies@hostco.example", "boss", draft.Subject, draft.Text)}
	if got := mailed.received(); !slices.Equal(got, want) {
		t.Errorf("mailed %q, want %q", got, want)
	}
}

func TestATicketAndItsRepliesAreMailedToTheOtherSide(t *testing.T) {
	fixture := newFixture(t)
	mailed := fixture.mailCopies()
	fixture.setCopyAddress("hostco", "copies@hostco.example", true)
	fixture.setCopyAddress("alice", "alice@home.example", true)
	ctx := context.Background()

	number := fixture.createTicket("alice")
	if err := fixture.service.Answer(ctx, fixture.account("hostco"), accounts.LevelReseller, number, "Looking into it.", StatusOpen); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Reply(ctx, fixture.account("alice"), number, "Thank you."); err != nil {
		t.Fatal(err)
	}

	want := []string{
		copyOf("copies@hostco.example", "alice", draft.Subject, draft.Text),
		copyOf("alice@home.example", "hostco", draft.Subject, "Looking into it."),
		copyOf("copies@hostco.example", "alice", draft.Subject, "Thank you."),
	}
	if got := mailed.received(); !slices.Equal(got, want) {
		t.Errorf("mailed\n%q\nwant\n%q", got, want)
	}
}

func TestTheTicketOfAResellerIsMailedToEveryAdminWithTheTick(t *testing.T) {
	fixture := newFixture(t)
	mailed := fixture.mailCopies()
	fixture.setCopyAddress("second", "second@admins.example", true)

	fixture.createTicket("hostco")

	want := []string{copyOf("second@admins.example", "hostco", draft.Subject, draft.Text)}
	if got := mailed.received(); !slices.Equal(got, want) {
		t.Errorf("mailed %q, want %q", got, want)
	}
}

func TestAnAccountGetsSixtyCopiesAnHour(t *testing.T) {
	fixture := newFixture(t)
	mailed := fixture.mailCopies()
	fixture.setCopyAddress("hostco", "copies@hostco.example", true)
	for range maxCopiesAnHour + 1 {
		fixture.send("boss", accounts.LevelAdmin, "hostco")
	}
	if got := len(mailed.received()); got != maxCopiesAnHour {
		t.Errorf("mailed %d copies, want %d", got, maxCopiesAnHour)
	}

	fixture.clock.advance(copiesCountedOver)
	fixture.send("boss", accounts.LevelAdmin, "hostco")
	if got := len(mailed.received()); got != maxCopiesAnHour+1 {
		t.Errorf("an hour later %d copies were mailed in all, want %d", got, maxCopiesAnHour+1)
	}
}

func TestACopyThatIsNotSentChangesNothingAboutTheMessage(t *testing.T) {
	fixture := newFixture(t)
	mailed := fixture.mailCopies()
	mailed.refusal = errors.New("the mail server is not installed")
	fixture.setCopyAddress("hostco", "copies@hostco.example", true)

	fixture.send("boss", accounts.LevelAdmin, "hostco")

	if waiting := fixture.waiting("hostco"); waiting != 1 {
		t.Errorf("hostco has %d messages waiting, want the one sent", waiting)
	}
}

func TestNoCopyIsMailedWithoutAHostname(t *testing.T) {
	fixture := newFixture(t)
	mailed := &mailedCopies{}
	fixture.service.CallToMailCopies(mailed.send, func() (string, string) { return "", "" })
	fixture.setCopyAddress("hostco", "copies@hostco.example", true)

	fixture.send("boss", accounts.LevelAdmin, "hostco")

	if got := mailed.received(); len(got) != 0 {
		t.Errorf("mailed %q, want nothing", got)
	}
}
