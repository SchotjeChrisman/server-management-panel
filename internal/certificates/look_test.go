package certificates

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// begunJobs writes down the jobs a look begins, as "what for username".
type begunJobs struct {
	begun []string
}

func (jobs *begunJobs) watcherFor(what, username string) steps.Watcher {
	return &namedJob{jobs: jobs, name: what + " for " + username}
}

type namedJob struct {
	watcher
	jobs *begunJobs
	name string
}

func (job *namedJob) Begin(ctx context.Context, subject string, steps []string) {
	job.jobs.begun = append(job.jobs.begun, job.name)
}

// lookFixture is the fixture whose hostname's pairs are from Let's Encrypt and not due, and whose
// domains from addRenewable point here.
func lookFixture(t *testing.T) *fixture {
	t.Helper()
	fixture := hostnameFixture(t, notDueYet, notDueYet)
	fixture.rootService.facts = factsWith("renewed", 1)
	fixture.exec("DELETE FROM domains")
	delete(fixture.domains.domains, sallyDomain)
	return fixture
}

// addRenewable gives sally a finished domain that serves its certificate from Let's Encrypt,
// which ends in so many days.
func (fixture *fixture) addRenewable(name string, endsIn time.Duration) {
	fixture.t.Helper()
	fixture.exec(`INSERT INTO domains (name, username, suspended, not_finished, memory_mb, upload_mb, run_seconds, opcache, show_errors, certificate)
		VALUES (?, ?, 0, 0, 128, 10, 30, 1, 0, 'own')`, name, sally)
	fixture.domains.domains[name] = sites.Domain{Name: name, Username: sally, Certificate: rootapi.CertificateOwn}
	fixture.domains.names[name] = []string{name, "www." + name}
	fixture.domains.pointingHere = append(fixture.domains.pointingHere, name, "www."+name)
	facts := factsWith("old "+name, 1)
	facts.Names, facts.ValidUntilUnix = []string{name, "www." + name}, now.Add(endsIn).Unix()
	if err := fixture.service.notePair(ctx, name, SourceLetsEncrypt, facts); err != nil {
		fixture.t.Fatal(err)
	}
}

func (fixture *fixture) look() []string {
	fixture.t.Helper()
	jobs := &begunJobs{}
	fixture.service.Look(ctx, jobs.watcherFor)
	return jobs.begun
}

func (fixture *fixture) rowOf(domain string) Row {
	fixture.t.Helper()
	row, err := fixture.service.RowOf(ctx, domain)
	if err != nil {
		fixture.t.Fatal(err)
	}
	return row
}

// Rule: the look renews the certificates from Let's Encrypt with 30 days or less to their end,
// soonest end first and at most 20, each as an entry "Renew certificate for <domain>" for its
// account; one with 31 days and one the panel tried in the last 24 hours wait.
func TestTheLookRenewsTheTwentySoonestEnds(t *testing.T) {
	fixture := lookFixture(t)
	var want []string
	for day := 22; day >= 1; day-- {
		fixture.addRenewable(fmt.Sprintf("d%02d.example.org", day), time.Duration(day)*24*time.Hour+time.Hour)
	}
	for day := 1; day <= 20; day++ {
		want = append(want, fmt.Sprintf("Renew certificate for d%02d.example.org for sally", day))
	}
	fixture.addRenewable("later.example.org", 31*24*time.Hour)
	fixture.addRenewable("tried.example.org", time.Hour)
	if err := fixture.service.noteTry(ctx, "tried.example.org", Try{Moment: now.Add(-23 * time.Hour), HasFailed: true}); err != nil {
		t.Fatal(err)
	}
	fixture.rootService.asked = nil

	begun := fixture.look()

	if !slices.Equal(begun, want) {
		t.Errorf("the look began\n%q, want\n%q", begun, want)
	}
	if first := fixture.rootService.requestedNames[0]; !slices.Equal(first, []string{"d01.example.org", "www.d01.example.org"}) {
		t.Errorf("the first renewal asked for %q", first)
	}
	if row := fixture.rowOf("d01.example.org"); row.Facts.Fingerprint != "renewed" || row.Try.HasFailed || !row.Try.Moment.Equal(now) {
		t.Errorf("the renewed row is %+v", row)
	}
	if row := fixture.rowOf("later.example.org"); row.Facts.Fingerprint != "old later.example.org" {
		t.Errorf("the certificate with 31 days left was renewed: %+v", row)
	}
	if tries := fixture.countedTries(); len(tries) != maxRenewalsPerLook || tries[0] != "d01.example.org sally false" {
		t.Errorf("counted %d tries, the first %q; want 20 of the panel's", len(tries), tries)
	}
}

// Rule: a certificate is renewed from 30 days before its end on.
func TestTheLookRenewsFromThirtyDaysBeforeTheEnd(t *testing.T) {
	fixture := lookFixture(t)
	fixture.addRenewable("thirty.example.org", 30*24*time.Hour)
	fixture.addRenewable("later.example.org", 30*24*time.Hour+time.Minute)

	if begun := fixture.look(); !slices.Equal(begun, []string{"Renew certificate for thirty.example.org for sally"}) {
		t.Errorf("the look began %q", begun)
	}
}

// Rule: the look renews no certificate of a suspended domain, of an account without the SSL limit
// or kept out, of a domain that serves the server's certificate, or one that is not from Let's
// Encrypt.
func TestTheLookRenewsOnlyServedCertificatesFromLetsEncrypt(t *testing.T) {
	fixture := lookFixture(t)
	for _, name := range []string{"suspended.example.org", "server.example.org", "pasted.example.org", "unfinished.example.org"} {
		fixture.addRenewable(name, time.Hour)
	}
	fixture.exec("UPDATE domains SET suspended = 1 WHERE name = 'suspended.example.org'")
	fixture.exec("UPDATE domains SET certificate = 'server' WHERE name = 'server.example.org'")
	fixture.exec("UPDATE domains SET not_finished = 1 WHERE name = 'unfinished.example.org'")
	fixture.exec("UPDATE certificates SET source = 'pasted' WHERE domain = 'pasted.example.org'")
	if begun := fixture.look(); len(begun) != 0 {
		t.Errorf("the look began %q", begun)
	}

	withoutSSL := lookFixture(t)
	withoutSSL.addRenewable("sally.example.org", time.Hour)
	withoutSSL.domains.withoutSSL = []string{sally}
	if begun := withoutSSL.look(); len(begun) != 0 {
		t.Errorf("the look began %q for an account without the SSL limit", begun)
	}
}

// Rule: when the domain itself no longer points here, the look writes no entry and sends
// nothing: it notes the failed try with the sentence, "SSL certificates" says "Renewal failed",
// and the next look that day leaves it alone.
func TestTheLookNotesADomainThatMovedAway(t *testing.T) {
	fixture := lookFixture(t)
	fixture.addRenewable(sallyDomain, 10*24*time.Hour)
	fixture.domains.pointingHere = []string{"www." + sallyDomain}

	begun := fixture.look()

	if len(begun) != 0 || len(fixture.rootService.requestedNames) != 0 {
		t.Errorf("the look began %q and asked for %q", begun, fixture.rootService.requestedNames)
	}
	sentence := sallyDomain + " does not point at 203.0.113.11, so Let's Encrypt cannot check it."
	if try := fixture.rowOf(sallyDomain).Try; !try.HasFailed || !slices.Equal(try.Output, []string{sentence}) || !try.Moment.Equal(now) {
		t.Errorf("the try is noted as %+v", try)
	}
	current, err := fixture.service.CurrentOf(ctx, fixture.domains.domains[sallyDomain])
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != StatusRenewalFailed {
		t.Errorf("the status is %q", current.Status)
	}
	if tries := fixture.countedTries(); len(tries) != 0 {
		t.Errorf("counted %q", tries)
	}
	fixture.domains.pointingHere = []string{sallyDomain}
	if begun := fixture.look(); len(begun) != 0 {
		t.Errorf("the next look began %q within the day", begun)
	}
}

// Rule: a renewal the root service answers too_many is no try: nothing is noted, and the next
// look takes it up again.
func TestARenewalAnsweredTooManyIsTakenUpAgain(t *testing.T) {
	fixture := lookFixture(t)
	fixture.addRenewable(sallyDomain, 10*24*time.Hour)
	fixture.rootService.failures[rootapi.RequestCertificate] = &rootapi.RefusedError{Reason: rootapi.CodeTooMany}

	fixture.look()

	if row := fixture.rowOf(sallyDomain); !row.Try.Moment.IsZero() || row.Facts.Fingerprint != "old "+sallyDomain {
		t.Errorf("the row is %+v", row)
	}
	delete(fixture.rootService.failures, rootapi.RequestCertificate)
	if begun := fixture.look(); !slices.Equal(begun, []string{"Renew certificate for " + sallyDomain + " for sally"}) {
		t.Errorf("the next look began %q", begun)
	}
	if row := fixture.rowOf(sallyDomain); row.Facts.Fingerprint != "renewed" {
		t.Errorf("the row is %+v", row)
	}
}

// Rule: the look asks for the hostname's pairs when a try is due, as an entry about the server,
// before the domains.
func TestTheLookAsksForTheHostnameFirst(t *testing.T) {
	fixture := lookFixture(t)
	fixture.notePairs(selfSigned, notDueYet)
	fixture.addRenewable(sallyDomain, time.Hour)

	begun := fixture.look()

	want := []string{"Request certificate for web-01.example.net for ", "Renew certificate for " + sallyDomain + " for sally"}
	if !slices.Equal(begun, want) {
		t.Errorf("the look began %q, want %q", begun, want)
	}
	if server := fixture.serverCertificate().Server; server.Facts.Fingerprint != "new server" {
		t.Errorf("the server's pair is noted as %+v", server)
	}
}

// Rule: the look renews the pair that ends soonest first, whatever the domains are called.
func TestTheLookRenewsTheSoonestEndingPairFirst(t *testing.T) {
	fixture := lookFixture(t)
	fixture.addRenewable("a.example.org", 20*24*time.Hour)
	fixture.addRenewable("b.example.org", 2*24*time.Hour)
	fixture.addRenewable("c.example.org", 10*24*time.Hour)

	begun := fixture.look()

	want := []string{"Renew certificate for b.example.org for sally", "Renew certificate for c.example.org for sally", "Renew certificate for a.example.org for sally"}
	if !slices.Equal(begun, want) {
		t.Errorf("the look began %q, want %q", begun, want)
	}
}

// Rule: a domain whose pair was pasted, or that switched to the server's certificate, after the
// look chose it is left alone by the renewal that holds the lock.
func TestARenewalLeavesADomainThatChangedItsPair(t *testing.T) {
	changes := map[string]func(fixture *fixture){
		"pasted": func(fixture *fixture) { fixture.exec("UPDATE certificates SET source = 'pasted'") },
		"the server": func(fixture *fixture) {
			fixture.domains.domains[sallyDomain] = sites.Domain{Name: sallyDomain, Username: sally, Certificate: rootapi.CertificateServer}
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			fixture := lookFixture(t)
			fixture.addRenewable(sallyDomain, time.Hour)
			change(fixture)
			fixture.rootService.asked = nil

			if err := fixture.service.renew(ctx, sallyAccount(), sallyDomain, nil); err != nil {
				t.Fatal(err)
			}

			if len(fixture.rootService.asked) != 0 || len(fixture.countedTries()) != 0 {
				t.Errorf("sent %q, counted %q", fixture.rootService.asked, fixture.countedTries())
			}
		})
	}
}
