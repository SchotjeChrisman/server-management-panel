package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

const spamRoute = "/user/domains/alice.example.org/mail/spam"

// Spam filters as drawn on 128: the choice of what to block with its box and Block, the adult
// filter's switch, then the blocks with their kind and "Delete selected" with its ordinary
// question; each change writes the domain's mail.
func TestSpamFiltersPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	asked := panel.rootService.requests()
	for kind, value := range map[string]string{"address": "Spammer@Example.org", "domain": "casino.example", "word": "lottery", "size": "20000"} {
		wantRedirect(t, alice.post(spamRoute+"/blocks/create", url.Values{"kind": {kind}, "value": {value}}), spamRoute+"?notice=block-added")
	}
	wantLoggedNext(t, panel, len(panel.logged())-1, "adding a block", did("Add block to alice.example.org", "alice", "alice"))
	wantRedirect(t, alice.post(spamRoute+"/adult", url.Values{"adult": {"on"}}), spamRoute+"?notice=adult-filter-saved")
	wantLoggedNext(t, panel, len(panel.logged())-1, "setting the adult filter", did("Set adult filter of alice.example.org", "alice", "alice"))
	if got := panel.askedSince(asked); strings.Count(got, "write mail of alice.example.org") != 5 {
		t.Errorf("the changes asked the root service %q", got)
	}
	if written := panel.rootService.lastMailWritten(); !written.Adult || written.MaxKB != 20000 || written.BlockedAddresses[0] != "spammer@example.org" {
		t.Errorf("the spam filters written are %+v", written)
	}

	numbers := strings.Fields(panel.rowsOf("mail_blocks"))
	page := alice.get(spamRoute + "?notice=adult-filter-saved").Body.String()
	wantAll(t, page, "Adult filter saved")
	wantInOrder(t, page,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Spam filters</h1>`,
		`action="/user/domains/alice.example.org/mail/spam/blocks/create"`,
		`<option value="address">Block an address</option>`, `<option value="domain">Block a domain</option>`,
		`<option value="word">Block mail with a word</option>`, `<option value="size">Block mail larger than (KB)</option>`,
		`placeholder="spammer@example.org"`, "Block",
		`action="/user/domains/alice.example.org/mail/spam/adult"`, `name="adult" checked`, "Adult filter", "Blocks mail that contains adult words.", "Save",
		cellOf("Blocks", "spammer@example.org"), cellOf("Kind", "Address"),
		"Delete selected", "Delete the ticked blocks?", `formaction="/user/domains/alice.example.org/mail/spam/blocks/delete"`,
	)
	wantAll(t, page, cellOf("Blocks", "casino.example"), cellOf("Kind", "Domain"), cellOf("Blocks", "lottery"), cellOf("Kind", "Word"),
		cellOf("Blocks", "Larger than 20000 KB"), cellOf("Kind", "Size"))

	first := numbers[0]
	wantRedirect(t, alice.post(spamRoute+"/blocks/delete", url.Values{"ticked": {first}}), spamRoute+"?notice=blocks-deleted")
	wantLoggedNext(t, panel, len(panel.logged())-1, "deleting blocks", did("Delete blocks of alice.example.org", "alice", "alice"))
	if strings.Count(panel.rowsOf("mail_blocks"), "\n") != 3 {
		t.Errorf("after the delete the blocks are %q", panel.rowsOf("mail_blocks"))
	}
	wantRedirect(t, alice.post(spamRoute+"/adult", nil), spamRoute+"?notice=adult-filter-saved")
	wantNone(t, alice.get(spamRoute).Body.String(), `name="adult" checked`)
}

// Rule: a block that breaks its rule, or is there already, is refused under the box as typed; a
// number that is not a block of the domain refuses the delete; nothing changes then. A block the
// mail server does not take is not stored.
func TestSpamFiltersRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "alice.example.net")
	panel.exec("INSERT INTO mail_blocks (domain, kind, value) VALUES ('alice.example.org', 'word', 'lottery'), ('alice.example.net', 'word', 'other')")
	before, asked := panel.state(), panel.rootService.requests()
	for _, value := range []string{"lottery", "<script>x</script>"} {
		answer := alice.post(spamRoute+"/blocks/create", url.Values{"kind": {"word"}, "value": {value}})
		wantStatus(t, answer, statusRefusedForm)
		wantAll(t, answer.Body.String(), fieldErrorMark("value"), `<option value="word" selected>`)
		wantNone(t, answer.Body.String(), "<script>x")
	}
	wantAll(t, alice.post(spamRoute+"/blocks/create", url.Values{"kind": {"word"}, "value": {"lottery"}}).Body.String(), "This is blocked already.", `name="value" value="lottery"`)
	wantStatus(t, alice.post(spamRoute+"/blocks/create", url.Values{"kind": {"header"}, "value": {"x"}}), statusRefusedForm)
	wantStatus(t, alice.post(spamRoute+"/blocks/delete", url.Values{"ticked": {"2"}}), http.StatusForbidden)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused change changed what is stored or asked %q", panel.askedSince(asked))
	}

	panel.rootService.failWriteMail = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	failed := alice.post(spamRoute+"/blocks/create", url.Values{"kind": {"word"}, "value": {"casino"}})
	wantStatus(t, failed, http.StatusInternalServerError)
	wantAll(t, failed.Body.String(), failureMessageMark, "The mail server did not finish the change; see Activity.")
	if rows := panel.rowsOf("mail_blocks"); strings.Contains(rows, "casino") {
		t.Errorf("a block the mail server did not take is stored: %q", rows)
	}
}
