package certificates

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

const sallyPointer = "sally.example.net"

// letsEncryptFixture is the fixture with sally's domain answering on a pointer too, before its
// two subdomains, as package sites lists the names; every name but the subdomain shop points
// here.
func letsEncryptFixture(t *testing.T) *fixture {
	t.Helper()
	fixture := newFixture(t, "web-01.example.net")
	fixture.domains.names[sallyDomain] = []string{sallyDomain, "www." + sallyDomain, sallyPointer, "blog." + sallyDomain, "shop." + sallyDomain}
	fixture.domains.pointingHere = []string{sallyDomain, "www." + sallyDomain, sallyPointer, "blog." + sallyDomain}
	fixture.rootService.facts = factsWith("issued", 1)
	return fixture
}

func (fixture *fixture) requestLetsEncrypt(told steps.Watcher) error {
	fixture.t.Helper()
	return fixture.service.RequestLetsEncrypt(ctx, sallyAccount(), sallyDomain, told)
}

// countedTries are the rows of certificate_tries, as "domain username by_person".
func (fixture *fixture) countedTries() []string {
	fixture.t.Helper()
	rows, err := fixture.database.Query("SELECT domain, username, by_person FROM certificate_tries ORDER BY tried")
	if err != nil {
		fixture.t.Fatal(err)
	}
	defer rows.Close()
	var tries []string
	for rows.Next() {
		var domain, username string
		var byPerson bool
		if err := rows.Scan(&domain, &username, &byPerson); err != nil {
			fixture.t.Fatal(err)
		}
		tries = append(tries, fmt.Sprintf("%s %s %t", domain, username, byPerson))
	}
	return tries
}

// Rule: the job asks Let's Encrypt for the domain's names that point here, in the order domain,
// www., subdomains, pointers, leaves the others out and says so in its output and on the row,
// stores the pair as from Let's Encrypt, then writes the site and reloads; the try counts for
// the brakes on people.
func TestRequestLetsEncryptAsksForTheNamesThatPointHere(t *testing.T) {
	fixture := letsEncryptFixture(t)
	told := &watcher{}

	if err := fixture.requestLetsEncrypt(told); err != nil {
		t.Fatal(err)
	}

	if want := [][]string{{sallyDomain, "www." + sallyDomain, "blog." + sallyDomain, sallyPointer}}; !slices.EqualFunc(fixture.rootService.requestedNames, want, slices.Equal) {
		t.Errorf("Let's Encrypt was asked for %q, want %q", fixture.rootService.requestedNames, want)
	}
	if want := []string{checkNamesPhrase, requestPhrase, "Write web server configuration", "Reload web server"}; !slices.Equal(told.steps, want) || told.hasFailed {
		t.Errorf("the job had the steps %q and failed %v", told.steps, told.hasFailed)
	}
	row := fixture.row()
	if row.Source != SourceLetsEncrypt || row.Facts.Fingerprint != "issued" || fixture.served() != rootapi.CertificateOwn {
		t.Errorf("the row is %+v and the domain serves %q", row, fixture.served())
	}
	if row.Try.HasFailed || !row.Try.Moment.Equal(now) || !slices.Equal(row.Try.LeftOut, []string{"shop." + sallyDomain}) {
		t.Errorf("the try is noted as %+v", row.Try)
	}
	if tries := fixture.countedTries(); !slices.Equal(tries, []string{sallyDomain + " sally true"}) {
		t.Errorf("counted %q", tries)
	}
}

// Rule: of the names that point here the first 100 are asked for.
func TestRequestLetsEncryptAsksForAHundredNames(t *testing.T) {
	fixture := letsEncryptFixture(t)
	names := []string{sallyDomain}
	for number := range 120 {
		names = append(names, fmt.Sprintf("sub%d.%s", number, sallyDomain))
	}
	fixture.domains.names[sallyDomain], fixture.domains.pointingHere = names, names

	if err := fixture.requestLetsEncrypt(nil); err != nil {
		t.Fatal(err)
	}

	if asked := fixture.rootService.requestedNames[0]; !slices.Equal(asked, names[:100]) {
		t.Errorf("asked for %d names, want the first 100", len(asked))
	}
	if leftOut := fixture.row().Try.LeftOut; !slices.Equal(leftOut, names[100:]) {
		t.Errorf("left out %q", leftOut)
	}
}

// Rule: when the domain itself does not point here the job ends at its first step with the
// sentence that says so, which the row notes as a failed try; nothing is sent and nothing counts.
func TestRequestLetsEncryptEndsWhenTheDomainDoesNotPointHere(t *testing.T) {
	fixture := letsEncryptFixture(t)
	fixture.domains.pointingHere = []string{"www." + sallyDomain}
	told := &watcher{}

	err := fixture.requestLetsEncrypt(told)

	sentence := sallyDomain + " does not point at 203.0.113.11, so Let's Encrypt cannot check it."
	wantFieldError(t, err, "", sentence)
	if len(fixture.rootService.requestedNames) != 0 || !told.hasFailed || fixture.served() != rootapi.CertificateServer {
		t.Errorf("asked %q, the job failed %v, the domain serves %q", fixture.rootService.requestedNames, told.hasFailed, fixture.served())
	}
	if try := fixture.row().Try; !try.HasFailed || !slices.Equal(try.Output, []string{sentence}) {
		t.Errorf("the try is noted as %+v", try)
	}
	if tries := fixture.countedTries(); len(tries) != 0 {
		t.Errorf("counted %q", tries)
	}
}

// Rule: a try the root service refuses changes nothing the domain serves. Refused with failed it
// counts and the row notes certbot's lines; not set up and too many start no certbot and count
// for nothing.
func TestRequestLetsEncryptRefused(t *testing.T) {
	tests := []struct {
		code      string
		want      string
		isCounted bool
	}{
		{rootapi.CodeFailed, "Let's Encrypt did not issue the certificate.", true},
		{rootapi.CodeInvalid, "Let's Encrypt did not issue the certificate.", true},
		{rootapi.CodeUnreachable, "Let's Encrypt is not set up on this server.", false},
		{rootapi.CodeTooMany, "Let's Encrypt was asked too often from this server in the last hour. Try again later.", false},
	}
	for _, test := range tests {
		t.Run(test.code, func(t *testing.T) {
			fixture := letsEncryptFixture(t)
			fixture.rootService.failures[rootapi.RequestCertificate] = &rootapi.RefusedError{Reason: test.code}

			err := fixture.requestLetsEncrypt(nil)

			wantFieldError(t, err, "", test.want)
			if row := fixture.row(); row.HasPair() || fixture.served() != rootapi.CertificateServer {
				t.Errorf("the row is %+v and the domain serves %q", row, fixture.served())
			}
			if isCounted := len(fixture.countedTries()) == 1; isCounted != test.isCounted {
				t.Errorf("counted %v, want %v", isCounted, test.isCounted)
			}
			try := fixture.row().Try
			if wantOutput := []string{"checked the request", "the reason of request_certificate"}; test.isCounted && (!try.HasFailed || !slices.Equal(try.Output, wantOutput)) {
				t.Errorf("the try is noted as %+v", try)
			}
			if !test.isCounted && !try.Moment.IsZero() {
				t.Errorf("a try that was not sent is noted as %+v", try)
			}
		})
	}
}

// Rule: after a request that got no answer the store is read once: a pair other than the one
// noted is the one Let's Encrypt issued and is served; else the try failed.
func TestRequestLetsEncryptWithoutAnAnswer(t *testing.T) {
	fixture := letsEncryptFixture(t)
	fixture.rootService.failures[rootapi.RequestCertificate] = noAnswer
	fixture.rootService.read = rootapi.SiteCertificate{HasPair: true, Facts: factsWith("issued", 1)}
	if err := fixture.requestLetsEncrypt(nil); err != nil {
		t.Fatal(err)
	}
	if row := fixture.row(); row.Source != SourceLetsEncrypt || row.Try.HasFailed || fixture.served() != rootapi.CertificateOwn {
		t.Errorf("the row is %+v and the domain serves %q", row, fixture.served())
	}

	fixture = letsEncryptFixture(t)
	fixture.rootService.failures[rootapi.RequestCertificate] = noAnswer
	err := fixture.requestLetsEncrypt(nil)
	var failed *sites.FailedError
	if !errors.As(err, &failed) || failed.Reason != "The server gave no answer." {
		t.Errorf("got %v, want the job to have failed without an answer", err)
	}
	if row := fixture.row(); row.HasPair() || !row.Try.HasFailed || len(fixture.countedTries()) != 1 {
		t.Errorf("the row is %+v, counted %q", row, fixture.countedTries())
	}
}

// Rule: the 6th try people start for a domain within 7 days is refused before anything is sent,
// with the day it can be tried again; the panel's own tries and older ones do not count.
func TestTheBrakeOnPeoplePerDomain(t *testing.T) {
	fixture := letsEncryptFixture(t)
	insertTry := func(domain, username string, moment time.Time, byPerson bool) {
		fixture.exec("INSERT INTO certificate_tries (domain, username, tried, by_person) VALUES (?, ?, ?, ?)", domain, username, moment.Unix(), byPerson)
	}
	insertTry(sallyDomain, sally, now.Add(-8*24*time.Hour), true)
	insertTry(sallyDomain, sally, now.Add(-6*24*time.Hour), true)
	for hoursAgo := range 3 {
		insertTry(sallyDomain, sally, now.Add(-time.Duration(hoursAgo+2)*time.Hour), true)
	}
	insertTry(sallyDomain, sally, now.Add(-time.Hour), false)
	if err := fixture.requestLetsEncrypt(nil); err != nil {
		t.Fatalf("the 5th try was refused: %v", err)
	}
	fixture.rootService.requestedNames = nil

	err := fixture.requestLetsEncrypt(nil)

	freed := now.Add(-6 * 24 * time.Hour).Add(7 * 24 * time.Hour).In(time.Local).Format("2 January 2006")
	wantFieldError(t, err, "", "Let's Encrypt was asked 5 times for "+sallyDomain+" in the last 7 days. Try again on "+freed+".")
	if len(fixture.rootService.requestedNames) != 0 {
		t.Error("a refused try was sent")
	}
}

// Rule: the 11th try people start for the domains of one account within an hour is refused with
// the time it can be tried again.
func TestTheBrakeOnPeoplePerAccount(t *testing.T) {
	fixture := letsEncryptFixture(t)
	for minutesAgo := range 10 {
		domain := fmt.Sprintf("site%d.example.org", minutesAgo)
		fixture.exec("INSERT INTO certificate_tries (domain, username, tried, by_person) VALUES (?, ?, ?, 1)", domain, sally, now.Add(-time.Duration(minutesAgo+1)*time.Minute).Unix())
	}

	err := fixture.requestLetsEncrypt(nil)

	freed := now.Add(-10 * time.Minute).Add(time.Hour).In(time.Local).Format("15:04")
	wantFieldError(t, err, "", "Let's Encrypt was asked 10 times for this account in the last hour. Try again at "+freed+".")
	fixture.exec("UPDATE certificate_tries SET username = 'other'")
	if err := fixture.requestLetsEncrypt(nil); err != nil {
		t.Errorf("the tries of another account were counted: %v", err)
	}
}

// Rule: a second job of Let's Encrypt waits for the first, and gives up with ErrBusy after the
// wait without asking anything.
func TestRequestLetsEncryptWaitsForTheJobThatRuns(t *testing.T) {
	fixture := letsEncryptFixture(t)
	fixture.service.lockWait = time.Millisecond
	fixture.service.letsEncryptRunning <- struct{}{}

	if err := fixture.requestLetsEncrypt(nil); !errors.Is(err, sites.ErrBusy) {
		t.Errorf("got %v, want ErrBusy", err)
	}
	if len(fixture.rootService.asked) != 0 {
		t.Errorf("asked %q", fixture.rootService.asked)
	}
}

// Rule: the tries older than 7 days go, the others stay.
func TestRemoveOldTries(t *testing.T) {
	fixture := letsEncryptFixture(t)
	fixture.exec("INSERT INTO certificate_tries (domain, username, tried, by_person) VALUES ('old', ?, ?, 1), ('new', ?, ?, 1)",
		sally, now.Add(-7*24*time.Hour).Unix(), sally, now.Add(-7*24*time.Hour+time.Minute).Unix())

	if err := fixture.service.RemoveOldTries(ctx); err != nil {
		t.Fatal(err)
	}

	if tries := strings.Join(fixture.countedTries(), ","); tries != "new sally true" {
		t.Errorf("kept %q", tries)
	}
}

// Rule: a Let's Encrypt certificate the domain serves whose last try failed is "Renewal failed",
// unless it expired; a failed try beside another kind of pair changes nothing.
func TestRenewalFailed(t *testing.T) {
	fixture := letsEncryptFixture(t)
	fixture.domains.domains[sallyDomain] = sites.Domain{Name: sallyDomain, Username: sally, Certificate: rootapi.CertificateOwn}
	if err := fixture.service.noteTry(ctx, sallyDomain, Try{Moment: now, HasFailed: true, Output: []string{"failed"}}); err != nil {
		t.Fatal(err)
	}
	statusWith := func(source string, facts rootapi.CertificateFacts) string {
		t.Helper()
		if err := fixture.service.notePair(ctx, sallyDomain, source, facts); err != nil {
			t.Fatal(err)
		}
		current, err := fixture.service.CurrentOf(ctx, fixture.domains.domains[sallyDomain])
		if err != nil {
			t.Fatal(err)
		}
		return current.Status
	}
	expired := factsWith("expired", 1)
	expired.ValidUntilUnix = now.Unix()

	if status := statusWith(SourceLetsEncrypt, factsWith("issued", 1)); status != StatusRenewalFailed {
		t.Errorf("got %q, want %q", status, StatusRenewalFailed)
	}
	if status := statusWith(SourceLetsEncrypt, expired); status != StatusExpired {
		t.Errorf("an expired one is %q", status)
	}
	if status := statusWith(SourcePasted, factsWith("pasted", 0)); status != StatusValid {
		t.Errorf("a pasted one is %q", status)
	}
}

// stoppedAt is a watcher that does not let the job go on from the step at stop.
type stoppedAt struct {
	watcher
	stop int
}

func (stopped *stoppedAt) StepStarts(ctx context.Context, position int) bool {
	return position < stopped.stop
}

// Rule: a job that ends before request_certificate is sent counts as no try.
func TestAJobThatEndsBeforeTheRequestIsNoTry(t *testing.T) {
	fixture := letsEncryptFixture(t)

	err := fixture.requestLetsEncrypt(&stoppedAt{stop: 1})

	if !errors.Is(err, steps.ErrStopped) {
		t.Errorf("got %v", err)
	}
	if tries := fixture.countedTries(); len(tries) != 0 {
		t.Errorf("counted %q", tries)
	}
}
