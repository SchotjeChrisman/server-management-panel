package messages

import (
	"context"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
)

func (fixture *fixture) options(username string, level accounts.Level) Options {
	fixture.t.Helper()
	options, err := fixture.service.Options(context.Background(), fixture.account(username), level)
	if err != nil {
		fixture.t.Fatal(err)
	}
	return options
}

// Rule: the ticket options belong to the side that answers: one set for all admins, one per
// account at Reseller level.
func TestTicketOptionsBelongToTheSideThatAnswers(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	untouched := Options{IsEnabled: true}
	if got := fixture.options("boss", accounts.LevelAdmin); got != untouched {
		t.Errorf("before anybody saved, the options are %+v, want %+v", got, untouched)
	}

	ofTheAdmins := Options{TextWhenOff: "The admins are away."}
	ofBoss := Options{IsEnabled: true, TextWhenOff: "Boss is away."}
	ofHostco := Options{TextWhenOff: "Hostco is away."}
	saves := []struct {
		username string
		level    accounts.Level
		options  Options
	}{
		{"second", accounts.LevelAdmin, Options{TextWhenOff: "An earlier text."}},
		{"boss", accounts.LevelAdmin, ofTheAdmins},
		{"boss", accounts.LevelReseller, ofBoss},
		{"hostco", accounts.LevelReseller, ofHostco},
	}
	for _, save := range saves {
		if err := fixture.service.SetOptions(ctx, fixture.account(save.username), save.level, OptionsForm{Options: save.options}); err != nil {
			t.Fatal(err)
		}
	}
	reads := []struct {
		username string
		level    accounts.Level
		want     Options
	}{
		{"boss", accounts.LevelAdmin, ofTheAdmins},
		{"second", accounts.LevelAdmin, ofTheAdmins},
		{"boss", accounts.LevelReseller, ofBoss},
		{"second", accounts.LevelReseller, untouched},
		{"hostco", accounts.LevelReseller, ofHostco},
		{"webhaus", accounts.LevelReseller, untouched},
	}
	for _, read := range reads {
		if got := fixture.options(read.username, read.level); got != read.want {
			t.Errorf("the options of %s at %s level are %+v, want %+v", read.username, read.level, got, read.want)
		}
	}
	if rows := fixture.rows("ticket_options"); rows != 3 {
		t.Errorf("%d sets of options are stored, want 3", rows)
	}

	// What the people below are shown is the set of whoever answers them.
	above := map[string]Options{"hostco": ofTheAdmins, "webhaus": ofTheAdmins, "alice": ofHostco, "carol": ofBoss, "bobby": untouched}
	for username, want := range above {
		got, err := fixture.service.OptionsAbove(ctx, fixture.account(username))
		if err != nil || got != want {
			t.Errorf("the options above %s are %+v, %v, want %+v", username, got, err, want)
		}
	}
	_, err := fixture.service.OptionsAbove(ctx, fixture.account("boss"))
	wantNotAllowed(t, "the options above an admin", err)

	for _, outside := range []struct {
		username string
		level    accounts.Level
	}{{"hostco", accounts.LevelAdmin}, {"alice", accounts.LevelReseller}, {"boss", accounts.LevelUser}} {
		actor := fixture.account(outside.username)
		_, err := fixture.service.Options(ctx, actor, outside.level)
		wantNotAllowed(t, outside.username+" reads options at "+string(outside.level)+" level", err)
		err = fixture.service.SetOptions(ctx, actor, outside.level, OptionsForm{})
		wantNotAllowed(t, outside.username+" saves options at "+string(outside.level)+" level", err)
	}
	if got := fixture.options("boss", accounts.LevelAdmin); got != ofTheAdmins {
		t.Errorf("a refused save changed the options of the admins to %+v", got)
	}
}

// Rule: while tickets are off a new ticket is refused, and open tickets can still be answered.
func TestTicketsTurnedOff(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	alice, hostco := fixture.account("alice"), fixture.account("hostco")
	number := fixture.createTicket("alice")
	if err := fixture.service.SetOptions(ctx, hostco, accounts.LevelReseller, OptionsForm{}); err != nil {
		t.Fatal(err)
	}

	before := fixture.stored()
	_, err := fixture.service.CreateTicket(ctx, alice, draft)
	wantFieldError(t, "a new ticket while tickets are off", err, "")
	if fixture.stored() != before {
		t.Error("a ticket was stored while tickets are off")
	}
	if err := fixture.service.Reply(ctx, alice, number, "Still there?"); err != nil {
		t.Errorf("a reply to an open ticket while tickets are off: %v", err)
	}
	if err := fixture.service.Answer(ctx, hostco, accounts.LevelReseller, number, "Yes.", StatusOpen); err != nil {
		t.Errorf("an answer to an open ticket while tickets are off: %v", err)
	}
	// The users of another reseller and the resellers themselves are not touched by it.
	fixture.createTicket("bobby")
	fixture.createTicket("hostco")
}

// Rule: the text shown while tickets are off is 0 to 500 characters on one line.
func TestTextWhenOffRule(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	hostco := fixture.account("hostco")
	tests := []struct {
		why     string
		text    string
		isTaken bool
	}{
		{"no text", "", true},
		{"500 characters", strings.Repeat("é", 500), true},
		{"501 characters", strings.Repeat("é", 501), false},
		{"two lines", "one\ntwo", false},
		{"spaces only", "   ", false},
	}
	for _, test := range tests {
		form := OptionsForm{Options: Options{IsEnabled: true, TextWhenOff: test.text}}
		err := fixture.service.SetOptions(ctx, hostco, accounts.LevelReseller, form)
		if test.isTaken {
			if err != nil || fixture.options("hostco", accounts.LevelReseller).TextWhenOff != test.text {
				t.Errorf("%s: %v", test.why, err)
			}
			continue
		}
		wantFieldError(t, test.why, err, FieldTextWhenOff)
	}
}

// Rule: the copy address is a tick and an address per account, the address required when ticked.
func TestCopyAddress(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	alice, hostco := fixture.account("alice"), fixture.account("hostco")
	tests := []struct {
		why     string
		copyTo  CopyAddress
		isTaken bool
	}{
		{"neither a tick nor an address", CopyAddress{}, true},
		{"a tick and an address", CopyAddress{IsOn: true, Address: "alice@example.com"}, true},
		{"an address without the tick", CopyAddress{Address: "alice@example.com"}, true},
		{"a tick without an address", CopyAddress{IsOn: true}, false},
		{"a tick and something that is no address", CopyAddress{IsOn: true, Address: "alice"}, false},
		{"something that is no address, without the tick", CopyAddress{Address: "Alice <alice@example.com>"}, false},
	}
	for _, test := range tests {
		err := fixture.service.SetCopyAddress(ctx, alice, test.copyTo)
		stored, readErr := fixture.service.CopyAddress(ctx, alice)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if test.isTaken {
			if err != nil || stored != test.copyTo {
				t.Errorf("%s: %v, stored as %+v", test.why, err, stored)
			}
			continue
		}
		wantFieldError(t, test.why, err, FieldCopyAddress)
		if stored == test.copyTo {
			t.Errorf("%s was refused, but stored", test.why)
		}
	}
	if stored, _ := fixture.service.CopyAddress(ctx, hostco); stored != (CopyAddress{}) {
		t.Errorf("the address of alice is also that of hostco: %+v", stored)
	}

	// The Ticket options card saves the options and the address, both or neither.
	form := OptionsForm{Options: Options{TextWhenOff: "Away."}, Copy: CopyAddress{IsOn: true, Address: "no address"}}
	wantFieldError(t, "options with an address that is none", fixture.service.SetOptions(ctx, hostco, accounts.LevelReseller, form), FieldCopyAddress)
	if got := fixture.options("hostco", accounts.LevelReseller); !got.IsEnabled {
		t.Error("the options were stored although the address was refused")
	}
	form.Copy.Address = "hostco@example.com"
	if err := fixture.service.SetOptions(ctx, hostco, accounts.LevelReseller, form); err != nil {
		t.Fatal(err)
	}
	if stored, _ := fixture.service.CopyAddress(ctx, hostco); stored != form.Copy {
		t.Errorf("the card stored the address as %+v, want %+v", stored, form.Copy)
	}
}

// Rule: in the text shown while tickets are off, <a href="U">W</a> becomes a link when U begins
// with https:// or http:// and holds no quote, space or angle bracket and W holds no angle
// bracket. Everything else is shown as typed.
func TestTextParts(t *testing.T) {
	const link = `<a href="https://www.example.net/support">this link</a>`
	linkPart := TextPart{Text: "this link", LinkTo: "https://www.example.net/support"}
	words := func(text string) []TextPart { return []TextPart{{Text: text}} }
	tests := []struct {
		text string
		want []TextPart
	}{
		{"", nil},
		{"Call us.", words("Call us.")},
		{"Follow " + link + " for support.", []TextPart{{Text: "Follow "}, linkPart, {Text: " for support."}}},
		{link, []TextPart{linkPart}},
		{link + link, []TextPart{linkPart, linkPart}},
		{`<a href="http://example.net/?a=1&b=2">plain & simple</a>`, []TextPart{{Text: "plain & simple", LinkTo: "http://example.net/?a=1&b=2"}}},
		{`<a href="javascript:alert(1)">x</a>`, words(`<a href="javascript:alert(1)">x</a>`)},
		{`<a href="ftp://example.net/">x</a>`, words(`<a href="ftp://example.net/">x</a>`)},
		{`<a href="//example.net/">x</a>`, words(`<a href="//example.net/">x</a>`)},
		{`<a href="/admin">x</a>`, words(`<a href="/admin">x</a>`)},
		{`<a href="HTTPS://example.net/">x</a>`, words(`<a href="HTTPS://example.net/">x</a>`)},
		{`<a href="https://example.net/ onclick=x">x</a>`, words(`<a href="https://example.net/ onclick=x">x</a>`)},
		{`<a href="https://example.net/'x">x</a>`, words(`<a href="https://example.net/'x">x</a>`)},
		{`<a href="https://example.net/<b>">x</a>`, words(`<a href="https://example.net/<b>">x</a>`)},
		{`<a href="https://example.net/" onclick="x">x</a>`, words(`<a href="https://example.net/" onclick="x">x</a>`)},
		{`<a href='https://example.net/'>x</a>`, words(`<a href='https://example.net/'>x</a>`)},
		{`<a  href="https://example.net/">x</a>`, words(`<a  href="https://example.net/">x</a>`)},
		{`<A HREF="https://example.net/">x</A>`, words(`<A HREF="https://example.net/">x</A>`)},
		{`<a href="https://example.net/"><b>x</b></a>`, words(`<a href="https://example.net/"><b>x</b></a>`)},
		{`<a href="https://example.net/"></a>`, words(`<a href="https://example.net/"></a>`)},
		{`<a href="https://example.net/">x`, words(`<a href="https://example.net/">x`)},
		{`<script>alert(1)</script>`, words(`<script>alert(1)</script>`)},
	}
	for _, test := range tests {
		if got := TextParts(test.text); !slices.Equal(got, test.want) {
			t.Errorf("TextParts(%q) = %+v, want %+v", test.text, got, test.want)
		}
	}
}
