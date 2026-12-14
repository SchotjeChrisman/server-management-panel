package certificates

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// renewalJob writes down one job of a renewal: its entry's name, whether it began, its output
// and how it ended.
type renewalJob struct {
	name      string
	hasBegun  bool
	output    []string
	hasFailed bool
}

func (job *renewalJob) Begin(ctx context.Context, subject string, steps []string) {
	job.hasBegun = true
}
func (job *renewalJob) StepStarts(ctx context.Context, position int) bool { return true }
func (job *renewalJob) StepEnded(ctx context.Context, position int, output []string, hasFailed bool) {
	job.output = append(job.output, output...)
}
func (job *renewalJob) End(ctx context.Context, hasFailed bool) { job.hasFailed = hasFailed }

type renewalJobs struct {
	jobs []*renewalJob
}

func (jobs *renewalJobs) watcherFor(what, username string) steps.Watcher {
	job := &renewalJob{name: what + " for " + username}
	jobs.jobs = append(jobs.jobs, job)
	return job
}

// renew asks for the names and runs the renewals to their end.
func (fixture *fixture) renew(names ...string) []*renewalJob {
	fixture.t.Helper()
	renewals, err := fixture.service.RenewalsAsked(ctx, names)
	if err != nil {
		fixture.t.Fatal(err)
	}
	jobs := &renewalJobs{}
	fixture.service.StartRenewals(ctx, renewals, jobs.watcherFor)
	fixture.service.Wait()
	return jobs.jobs
}

const other = "other"

// giveToOther moves a domain to the account other.
func (fixture *fixture) giveToOther(name string) {
	fixture.t.Helper()
	fixture.exec(`INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
			package_name, suspended, not_finished, sessions_count_from)
		VALUES (?, 'user', ?, 'other@example.com', '', '{}', '', '', 0, 0, 0)`, other, other)
	fixture.exec("UPDATE domains SET username = ? WHERE name = ?", other, name)
	domain := fixture.domains.domains[name]
	domain.Username = other
	fixture.domains.domains[name] = domain
}

// Rule: "Renew selected" takes what the hourly look takes, and one ticked row outside that refuses
// the whole request with its reason before anything is asked.
func TestRenewSelectedRefusesAllForOneRowTheLookWouldNotTake(t *testing.T) {
	const name = "x.example.org"
	tests := []struct {
		change func(fixture *fixture)
		want   string
	}{
		{func(fixture *fixture) {
			fixture.exec("UPDATE certificates SET source = 'pasted' WHERE domain = ?", name)
		},
			name + " has a pasted certificate. Its owner replaces it on SSL certificates."},
		{func(fixture *fixture) {
			fixture.exec("UPDATE certificates SET source = 'self_signed' WHERE domain = ?", name)
		},
			name + " has a self-signed certificate. Its owner replaces it on SSL certificates."},
		{func(fixture *fixture) { fixture.exec("UPDATE domains SET certificate = 'server' WHERE name = ?", name) }, name + " serves the server's certificate."},
		{func(fixture *fixture) { fixture.exec("UPDATE domains SET suspended = 1 WHERE name = ?", name) }, name + " is suspended."},
		{func(fixture *fixture) { fixture.giveToOther(name); fixture.domains.keptOut = []string{other} }, name + " is suspended."},
		{func(fixture *fixture) { fixture.giveToOther(name); fixture.domains.withoutSSL = []string{other} }, name + "'s account has no SSL."},
		{func(fixture *fixture) {
			domain := fixture.domains.domains[name]
			domain.NotFinished = true
			fixture.domains.domains[name] = domain
		}, name + " is not finished: it can only be deleted."},
	}
	for _, test := range tests {
		fixture := lookFixture(t)
		fixture.addRenewable("fine.example.org", 60*24*time.Hour)
		fixture.addRenewable(name, 60*24*time.Hour)
		test.change(fixture)
		fixture.rootService.asked = nil
		renewals, err := fixture.service.RenewalsAsked(ctx, []string{"fine.example.org", name})
		wantFieldError(t, err, "", test.want)
		if renewals != nil || len(fixture.rootService.asked) != 0 {
			t.Errorf("a refused row gave %v and asked %q", renewals, fixture.rootService.asked)
		}
	}
}

// Rule: a ticked name that is no domain, a name twice and more than 20 names are not allowed; the
// hostname is taken while a pair of it is due and refused with milestone 8's sentence otherwise.
func TestRenewSelectedAllowsDomainsAndADueHostname(t *testing.T) {
	fixture := lookFixture(t)
	var twentyOne []string
	for number := range 21 {
		name := fmt.Sprintf("d%02d.example.org", number)
		fixture.addRenewable(name, 60*24*time.Hour)
		twentyOne = append(twentyOne, name)
	}
	for _, names := range [][]string{{"missing.example.org"}, {"d01.example.org", "d01.example.org"}, twentyOne} {
		if _, err := fixture.service.RenewalsAsked(ctx, names); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("%d names gave %v, want not allowed", len(names), err)
		}
	}
	if renewals, err := fixture.service.RenewalsAsked(ctx, twentyOne[:20]); err != nil || len(renewals) != 20 {
		t.Errorf("20 domains gave %d renewals: %v", len(renewals), err)
	}

	_, err := fixture.service.RenewalsAsked(ctx, []string{"d01.example.org", hostname})
	wantFieldError(t, err, "", errNotDue.Message)
	fixture.notePairs(dueInAMonth, notDueYet)
	if renewals, err := fixture.service.RenewalsAsked(ctx, []string{"d01.example.org", hostname}); err != nil || len(renewals) != 2 {
		t.Errorf("a due hostname gave %d renewals: %v", len(renewals), err)
	}
}

// Rule: the renewals run one after the other as people's tries, a domain's counted against its
// account and the hostname's against the server; a refusal by a brake is that row's entry, with
// the brake's sentence, and the next row is renewed all the same.
func TestRenewalsRunOneAfterTheOtherAsPeoplesTries(t *testing.T) {
	fixture := lookFixture(t)
	fixture.notePairs(dueInAMonth, notDueYet)
	fixture.addRenewable("braked.example.org", 60*24*time.Hour)
	fixture.addRenewable("fine.example.org", 60*24*time.Hour)
	for range maxPersonTriesPerDomain {
		if err := fixture.service.noteSentTry(ctx, sites.Domain{Name: "braked.example.org", Username: sally}, true); err != nil {
			t.Fatal(err)
		}
	}

	jobs := fixture.renew("braked.example.org", hostname, "fine.example.org")

	var got []string
	for _, job := range jobs {
		got = append(got, fmt.Sprintf("%s begun %t failed %t", job.name, job.hasBegun, job.hasFailed))
	}
	want := []string{
		"Renew certificate for braked.example.org for sally begun true failed true",
		"Renew certificate for " + hostname + " for  begun true failed false",
		"Renew certificate for fine.example.org for sally begun true failed false",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the jobs were\n%q, want\n%q", got, want)
	}
	if output := strings.Join(jobs[0].output, " | "); !strings.Contains(output, "Let's Encrypt was asked 5 times for braked.example.org in the last 7 days.") {
		t.Errorf("the braked job's output is %q", output)
	}
	tries := fixture.countedTries()
	if want := []string{"  true", "fine.example.org sally true"}; !slices.Equal(tries[maxPersonTriesPerDomain:], want) {
		t.Errorf("counted %q, want %q after the brake's", tries, want)
	}
	if row := fixture.rowOf("fine.example.org"); row.Facts.Fingerprint != "renewed" {
		t.Errorf("the renewed row is %+v", row)
	}
}

// Rule: a renewal that does not get the lock of Let's Encrypt within the wait ends as busy in its
// own entry.
func TestARenewalThatWaitsInVainEndsAsBusy(t *testing.T) {
	fixture := lookFixture(t)
	fixture.addRenewable("waiting.example.org", 60*24*time.Hour)
	fixture.service.lockWait = time.Millisecond
	fixture.service.letsEncryptRunning <- struct{}{}

	jobs := fixture.renew("waiting.example.org")

	<-fixture.service.letsEncryptRunning
	if len(jobs) != 1 || !jobs[0].hasFailed || !slices.Contains(jobs[0].output, sites.ErrBusy.Error()) {
		t.Errorf("the job is %+v", jobs)
	}
	if len(fixture.rootService.requestedNames) != 0 {
		t.Errorf("Let's Encrypt was asked for %q", fixture.rootService.requestedNames)
	}
}
