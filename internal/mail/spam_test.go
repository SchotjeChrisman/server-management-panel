package mail

import (
	"errors"
	"fmt"
	"strconv"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
)

// blocksText is the blocks of a domain as a text to compare: "number:kind=value ...".
func (fixture *fixture) blocksText(domain string) string {
	fixture.t.Helper()
	filters, err := fixture.service.SpamFilters(ctx, fixture.domain(domain))
	if err != nil {
		fixture.t.Fatal(err)
	}
	text := ""
	for _, block := range filters.Blocks {
		text += fmt.Sprintf(" %d:%s=%s", block.Number, block.Kind, block.Value)
	}
	return text
}

// Rule: a block of each kind is stored with its capitals made small and written into the list of
// its kind, a size block as the largest message the domain takes.
func TestAddBlocks(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	domain := fixture.domain(aliceDomain)
	for kind, value := range map[mailrules.BlockKind]string{
		mailrules.BlockAddress: "Spammer@Example.ORG",
		mailrules.BlockDomain:  "Casino.Example",
		mailrules.BlockWord:    "Cheap Pills",
		mailrules.BlockSize:    "20000",
	} {
		if err := fixture.service.AddBlock(ctx, domain, string(kind), value, newWatcher()); err != nil {
			t.Fatalf("%s %q: %v", kind, value, err)
		}
	}
	written := fixture.rootService.lastWritten(t)
	if fmt.Sprint(written.BlockedAddresses, written.BlockedDomains, written.BlockedWords, written.MaxKB) != "[spammer@example.org] [casino.example] [cheap pills] 20000" {
		t.Errorf("the blocks written are %v %v %v %d", written.BlockedAddresses, written.BlockedDomains, written.BlockedWords, written.MaxKB)
	}
}

// Rule: a kind that is none and a value that breaks its kind's rule are refused at their fields; a
// block is not added twice, a domain has one size block and at most 200 blocks; each refusal
// changes nothing.
func TestAddBlockRefused(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	domain := fixture.domain(aliceDomain)
	if err := fixture.service.AddBlock(ctx, domain, string(mailrules.BlockSize), "100", newWatcher()); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.AddBlock(ctx, domain, string(mailrules.BlockWord), "lottery", newWatcher()); err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()
	wantRefusedAt(t, fixture.service.AddBlock(ctx, domain, "header", "x", newWatcher()), FieldBlockKind, "Choose what to block.")
	for _, test := range []struct{ kind, value string }{
		{"word", "Lottery"},
		{"size", "200"},
		{"size", "0"},
		{"size", "51201"},
		{"word", "a|b"},
		{"word", "x"},
		{"address", "a:b@example.net"},
		{"domain", "-casino.example"},
	} {
		err := fixture.service.AddBlock(ctx, domain, test.kind, test.value, newWatcher())
		if refusal := fieldErrorOf(err); refusal == nil || refusal.Field != FieldBlockValue {
			t.Errorf("%s %q answers %v, want a refusal at the value", test.kind, test.value, err)
		}
	}
	if got := fixture.blocksText(aliceDomain); got != " 1:size=100 2:word=lottery" {
		t.Errorf("refused blocks left %q", got)
	}
	fixture.wantAsked()

	for number := range mailrules.MaxBlocksPerDomain - 2 {
		fixture.exec("INSERT INTO mail_blocks (domain, kind, value) VALUES (?, 'word', ?)", aliceDomain, "word"+strconv.Itoa(number))
	}
	wantRefusedAt(t, fixture.service.AddBlock(ctx, domain, "word", "more", newWatcher()), FieldBlockValue, "A domain has at most 200 blocks.")
	fixture.wantAsked()
}

// Rule: a delete takes ticked blocks of the domain only, by number; when the domain's mail is not
// written the blocks are back under their numbers, as is a block that was not written.
func TestDeleteBlocks(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.exec("INSERT INTO mail_blocks (domain, kind, value) VALUES (?, 'word', 'lottery'), (?, 'domain', 'casino.example'), (?, 'word', 'other')", aliceDomain, aliceDomain, alanDomain)
	domain := fixture.domain(aliceDomain)
	for _, ticked := range [][]string{{"1", "3"}, {"01"}, {"x"}} {
		if err := fixture.service.DeleteBlocks(ctx, domain, ticked, newWatcher()); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("deleting %v answers %v", ticked, err)
		}
	}
	fixture.rootService.failures[writeDomain] = refusedWith(rootapi.CodeFailed)
	wantFailedWith(t, fixture.service.DeleteBlocks(ctx, domain, []string{"1", "2"}, newWatcher()), "The mail server did not finish the change; see Activity.")
	wantFailedWith(t, fixture.service.AddBlock(ctx, domain, "word", "casino", newWatcher()), "The mail server did not finish the change; see Activity.")
	if got := fixture.blocksText(aliceDomain); got != " 1:word=lottery 2:domain=casino.example" {
		t.Errorf("changes that were not written left %q", got)
	}
	delete(fixture.rootService.failures, writeDomain)
	if err := fixture.service.DeleteBlocks(ctx, domain, []string{"2"}, newWatcher()); err != nil {
		t.Fatal(err)
	}
	if got := fixture.blocksText(aliceDomain); got != " 1:word=lottery" {
		t.Errorf("the blocks after the delete are %q", got)
	}
}

// Rule: the adult filter is turned on and off with the domain's mail, the catch-all untouched;
// when that is not written it is as it was.
func TestSetAdultFilter(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.setCatchAll(aliceDomain, CatchAllIgnore, "")
	domain := fixture.domain(aliceDomain)
	isFiltered := func() bool {
		filters, err := fixture.service.SpamFilters(ctx, domain)
		if err != nil {
			t.Fatal(err)
		}
		return filters.IsAdultFiltered
	}
	if err := fixture.service.SetAdultFilter(ctx, domain, true, newWatcher()); err != nil {
		t.Fatal(err)
	}
	if written := fixture.rootService.lastWritten(t); !isFiltered() || !written.Adult || written.CatchAll != mailrules.DestinationBlackhole {
		t.Errorf("turned on, the filter is %v and written as %v with the catch-all %q", isFiltered(), written.Adult, written.CatchAll)
	}
	fixture.rootService.failures[writeDomain] = refusedWith(rootapi.CodeFailed)
	wantFailedWith(t, fixture.service.SetAdultFilter(ctx, domain, false, newWatcher()), "The mail server did not finish the change; see Activity.")
	if !isFiltered() {
		t.Error("a filter turned off that was not written is off")
	}
}
