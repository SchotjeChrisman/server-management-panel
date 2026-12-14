package ftp

import (
	"testing"

	"serverpanel/internal/sites"
)

// runDomainRemoving runs the steps a domain's delete gets, as sites runs them, on the domain
// marked not finished as sites marks it.
func (fixture *fixture) runDomainRemoving(domain string) error {
	fixture.t.Helper()
	list, err := fixture.service.DomainRemoving(ctx, fixture.domain(domain))
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.exec("UPDATE domains SET not_finished = 1 WHERE name = ?", domain)
	return sites.RunSteps(ctx, nil, domain, list...)
}

// Rule: a domain's delete removes its lines, the anonymous one included, and then its rows, and
// writes the FTP server without it when it had anonymous FTP. When the root service does not
// remove the lines the rows stay, so the two stay one for one.
func TestDomainRemovingTakesTheLinesThenTheRows(t *testing.T) {
	fixture := aliceCanHaveAnonymous(t)
	fixture.addRow(aliceDomain, "web", "user")
	fixture.addRow(alanDomain, "up", "ftp")
	fixture.turnOnAnonymous(aliceDomain, true)

	fixture.rootService.failures[removeAll] = refusal
	wantFailedWith(t, fixture.runDomainRemoving(aliceDomain), "The server refused: the root service says no.")
	fixture.wantRows(aliceDomain, "user:web")
	fixture.wantAsked("remove-all alice " + aliceDomain)

	fixture.rootService.asked = nil
	fixture.rootService.failures = map[string]error{}
	if err := fixture.runDomainRemoving(aliceDomain); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("remove-all alice "+aliceDomain, "write-server "+defaultSettings)
	fixture.wantRows(aliceDomain, "")
	fixture.wantRows(alanDomain, "ftp:up")

	// Without anonymous FTP the FTP server is not written.
	fixture.rootService.asked = nil
	if err := fixture.runDomainRemoving(alanDomain); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("remove-all alan " + alanDomain)
	fixture.wantRows(alanDomain, "")
}

// Rule: before an account is deleted every line of it goes, then the rows of its domains' FTP
// accounts and anonymous FTP, and the FTP server is written without its anonymous domain. Other
// accounts keep theirs. When the lines are not removed nothing else is changed.
func TestRemoveAllOfTakesEveryLineOfTheAccount(t *testing.T) {
	fixture := aliceCanHaveAnonymous(t)
	fixture.giveAddress("alan", alanAddress, "owned")
	fixture.addRow(aliceDomain, "web", "user")
	fixture.addRow(alanDomain, "up", "ftp")
	fixture.turnOnAnonymous(aliceDomain, true)
	fixture.turnOnAnonymous(alanDomain, false)
	alanStays := "alan/" + alanDomain + "@" + alanAddress + " upload=false"

	fixture.rootService.failures[removeAll] = notAnswered
	wantFailedWith(t, fixture.service.RemoveAllOf(ctx, "alice"), "The server gave no answer.")
	fixture.wantRows(aliceDomain, "user:web")
	fixture.wantAnonymous(aliceDomain, "on with upload")

	fixture.rootService.asked = nil
	fixture.rootService.failures = map[string]error{}
	if err := fixture.service.RemoveAllOf(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("remove-all alice", "write-server "+defaultSettings+" "+alanStays)
	fixture.wantRows(aliceDomain, "")
	fixture.wantAnonymous(aliceDomain, "off")
	fixture.wantRows(alanDomain, "ftp:up")
	fixture.wantAnonymous(alanDomain, "on")

	// An account without anonymous FTP does not write the FTP server; one without a domain too
	// loses its line.
	fixture.rootService.asked = nil
	for _, username := range []string{"alice", "hostco"} {
		if err := fixture.service.RemoveAllOf(ctx, username); err != nil {
			t.Fatal(err)
		}
	}
	fixture.wantAsked("remove-all alice", "remove-all hostco")
}
