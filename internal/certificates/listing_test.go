package certificates

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func (fixture *fixture) list() []string {
	fixture.t.Helper()
	listed, err := fixture.service.List(ctx)
	if err != nil {
		fixture.t.Fatal(err)
	}
	var rows []string
	for _, each := range listed {
		rows = append(rows, fmt.Sprintf("%s %s %s %s renews %t failed %t ends %s", each.Name, each.Username, each.Source, each.Status,
			each.RenewsByItself(), each.HasRenewalFailed, each.Ends().Sub(now)))
	}
	return rows
}

// Rule: the list holds every pair a domain serves of its own and the hostname's two pairs as one
// row in the worse state, the first to end on top; a stored pair of a domain that serves the
// server's certificate is not listed, and a failed try counts as a failed renewal only for a pair
// from Let's Encrypt.
func TestTheListHoldsEveryServedPairFirstToEndOnTop(t *testing.T) {
	fixture := lookFixture(t)
	fixture.addRenewable("expired.example.org", -24*time.Hour)
	fixture.addRenewable("failed.example.org", 12*24*time.Hour)
	fixture.addRenewable("valid.example.org", 66*24*time.Hour)
	fixture.addRenewable("pasted.example.org", 83*24*time.Hour)
	fixture.addRenewable("unserved.example.org", time.Hour)
	fixture.exec("UPDATE certificates SET try_failed = 1 WHERE domain IN ('failed.example.org', 'pasted.example.org')")
	fixture.exec("UPDATE certificates SET source = 'pasted' WHERE domain = 'pasted.example.org'")
	fixture.exec("UPDATE domains SET certificate = 'server' WHERE name = 'unserved.example.org'")
	fixture.notePairs(hostnameFacts("server", false, 40*24*time.Hour), hostnameFacts("panel", false, 54*24*time.Hour))
	if err := fixture.service.noteServerTry(ctx, panelsPairRow, Try{Moment: now, HasFailed: true}); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"expired.example.org sally lets_encrypt Expired renews true failed false ends -24h0m0s",
		"failed.example.org sally lets_encrypt Renewal failed renews true failed true ends 288h0m0s",
		hostname + "  lets_encrypt Renewal failed renews true failed true ends 1296h0m0s",
		"valid.example.org sally lets_encrypt Valid renews true failed false ends 1584h0m0s",
		"pasted.example.org sally pasted Valid renews false failed false ends 1992h0m0s",
	}
	if got := fixture.list(); !slices.Equal(got, want) {
		t.Errorf("the list is\n%q, want\n%q", got, want)
	}

	fixture.notePairs(hostnameFacts("server", true, 40*24*time.Hour), hostnameFacts("panel", false, 20*24*time.Hour))
	fixture.exec("UPDATE server_certificate SET try_failed = 0")
	if got := fixture.list()[2]; got != hostname+"  self_signed Self-signed renews false failed false ends 960h0m0s" {
		t.Errorf("the hostname's row is %q, want the self-signed pair, worse than a valid one that ends sooner", got)
	}
}

// Rule: without a hostname the list has no row of the panel.
func TestTheListHasNoPanelRowWithoutAHostname(t *testing.T) {
	fixture := newFixture(t, "")
	fixture.notePairs(selfSigned, selfSigned)
	if got := fixture.list(); len(got) != 0 {
		t.Errorf("the list is %q", got)
	}
}
