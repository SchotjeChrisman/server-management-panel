package ftp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/filerules"
	"serverpanel/internal/sites"
)

func typed(local, access string) Typed {
	return Typed{Local: local, Password: goodPassword, Access: access}
}

// Rule: Create writes the row, has the root service write the line with the access, the domain
// and the local part, and the domain then lists it after the one named after the user, with the
// folder of its access.
func TestCreateWritesTheRowAndTheLine(t *testing.T) {
	fixture := newFixture(t)
	told := &watcher{}
	if err := fixture.service.Create(ctx, fixture.account("alice"), fixture.domain(aliceDomain), typed("web", "domain"), told); err != nil {
		t.Fatal(err)
	}
	fixture.wantRows(aliceDomain, "domain:web")
	fixture.wantAsked("set alice domain web@alice.example.org password=" + goodPassword + " locked=false")
	if got, want := strings.Join(told.told, ""), "web@alice.example.org: Write FTP account web@alice.example.org"; got != want {
		t.Errorf("the watcher was told %q, want %q", got, want)
	}

	fixture.addRow(aliceDomain, "up", "ftp")
	fixture.addRow(aliceDomain, "blog", "user")
	listed, err := fixture.service.Accounts(ctx, fixture.domain(aliceDomain))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, account := range listed {
		lines = append(lines, fmt.Sprintf("%s %s %s main=%t", account.SignInName, account.Access, account.Folder, account.IsNamedAfterTheUser()))
	}
	want := []string{
		"alice main /home/alice main=true",
		"blog@alice.example.org user /home/alice/domains/alice.example.org/public_html/blog main=false",
		"up@alice.example.org ftp /home/alice/domains/alice.example.org/public_ftp main=false",
		"web@alice.example.org domain /home/alice/domains/alice.example.org main=false",
	}
	if got := strings.Join(lines, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("the domain lists\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}

// Rule: the local part, the password and the access each break their rule at their own field,
// and nothing is written or asked. main is no access a form may choose.
func TestCreateRefusesWhatBreaksARule(t *testing.T) {
	for _, test := range []struct {
		name         string
		typed        Typed
		field, error string
	}{
		{"no local part", typed("", "ftp"), FieldLocal, "Give 1 to 32 lower-case letters, digits, . _ and -, beginning with a letter or digit."},
		{"anonymous", typed("anonymous", "ftp"), FieldLocal, "anonymous and ftp are the names of anonymous FTP. Choose another."},
		{"a colon", typed("we:b", "ftp"), FieldLocal, "Give 1 to 32 lower-case letters, digits, . _ and -, beginning with a letter or digit."},
		{"a short password", Typed{Local: "web", Password: "elevenbytes", Access: "ftp"}, FieldPassword, "A password has 12 to 128 characters."},
		{"a space in the password", Typed{Local: "web", Password: "twelve bytes", Access: "ftp"}, FieldPassword, "Use only letters, digits and signs of an English keyboard, without spaces."},
		{"main", typed("web", "main"), FieldAccess, "Choose Domain, FTP or User."},
		{"no access", typed("web", ""), FieldAccess, "Choose Domain, FTP or User."},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newFixture(t)
			err := fixture.service.Create(ctx, fixture.account("alice"), fixture.domain(aliceDomain), test.typed, nil)
			wantRefusedAt(t, err, test.field, test.error)
			fixture.wantRows(aliceDomain, "")
			fixture.wantAsked()
		})
	}
}

// Rule: a local part the domain has already is refused; another domain may have it.
func TestCreateRefusesALocalPartTheDomainHas(t *testing.T) {
	fixture := newFixture(t)
	fixture.addRow(aliceDomain, "web", "domain")
	err := fixture.service.Create(ctx, fixture.account("alice"), fixture.domain(aliceDomain), typed("web", "ftp"), nil)
	wantRefusedAt(t, err, FieldLocal, "This domain has an FTP account of that name already.")
	fixture.wantRows(aliceDomain, "domain:web")
	if err := fixture.service.Create(ctx, fixture.account("alan"), fixture.domain(alanDomain), typed("web", "ftp"), nil); err != nil {
		t.Fatal(err)
	}
}

// Rule: when the root service refuses or does not answer, the row is removed again and the page
// says why.
func TestCreateRemovesTheRowWhenTheLineIsNotWritten(t *testing.T) {
	for failure, reason := range map[error]string{
		refusal:     "The server refused: the root service says no.",
		notAnswered: "The server gave no answer.",
	} {
		fixture := newFixture(t)
		fixture.rootService.failures[setAccount] = failure
		err := fixture.service.Create(ctx, fixture.account("alice"), fixture.domain(aliceDomain), typed("web", "user"), nil)
		wantFailedWith(t, err, reason)
		fixture.wantRows(aliceDomain, "")
	}
}

// Rule: only a finished domain of the account has FTP accounts; the job checks that again once
// it holds the server.
func TestJobsOnADomainThatIsNotFinishedOrNotTheAccountsAreRefused(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.account("alice")
	notFinished := fixture.domain(unfinished)
	asAlice := fixture.domain(alanDomain)
	asAlice.Username = "alice"
	for _, domain := range []sites.Domain{notFinished, asAlice} {
		jobs := map[string]error{
			"create": fixture.service.Create(ctx, alice, domain, typed("web", "ftp"), nil),
			"modify": fixture.service.Modify(ctx, alice, domain, "web", typed("", "ftp"), nil),
			"delete": fixture.service.Delete(ctx, alice, domain, []string{"web"}, nil),
		}
		for job, err := range jobs {
			if !errors.Is(err, accounts.ErrNotAllowed) {
				t.Errorf("%s on %s answered %v, want not allowed", job, domain.Name, err)
			}
		}
	}
	fixture.wantAsked()
}

// Rule: an account's FTP accounts are the one named after it and all rows of its domains; a
// user's also count against its reseller's limit, with the reseller's own and those of its
// other users. A limit that is reached refuses the next one.
func TestCreateCountsAgainstTheLimitsOfTheAccountAndItsReseller(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.domain(aliceDomain)
	fixture.addRow(aliceDomain, "web", "domain")

	fixture.setFTPLimit("alice", 2)
	err := fixture.service.Create(ctx, fixture.account("alice"), alice, typed("up", "ftp"), nil)
	wantRefusedAt(t, err, FieldLocal, "This account has as many FTP accounts as its limit allows.")

	fixture.setFTPLimit("alice", 3)
	if err := fixture.service.Create(ctx, fixture.account("alice"), alice, typed("up", "ftp"), nil); err != nil {
		t.Fatalf("alice has 2 of 3: %v", err)
	}

	// hostco 1, alice 3, alan 1.
	fixture.setFTPLimit("hostco", 5)
	err = fixture.service.Create(ctx, fixture.account("alan"), fixture.domain(alanDomain), typed("web", "ftp"), nil)
	wantRefusedAt(t, err, FieldLocal, "The reseller of this account has as many FTP accounts as its limit allows.")
	fixture.setFTPLimit("hostco", 6)
	if err := fixture.service.Create(ctx, fixture.account("alan"), fixture.domain(alanDomain), typed("web", "ftp"), nil); err != nil {
		t.Fatalf("hostco has 5 of 6: %v", err)
	}
	fixture.wantRows(aliceDomain, "ftp:up, domain:web")
	fixture.wantRows(alanDomain, "ftp:web")
}

// Rule: a limit below what exists removes nothing; with 0 the account named after the user
// still counts, as "1 of 0".
func TestCountsOfAnAccount(t *testing.T) {
	fixture := newFixture(t)
	counts, err := fixture.service.CountsOf(ctx, "hostco")
	if err != nil {
		t.Fatal(err)
	}
	if counts.Whole() != 1 {
		t.Errorf("a new account has %d FTP accounts, want 1", counts.Whole())
	}
	fixture.setFTPLimit("hostco", 0)
	err = fixture.service.Create(ctx, fixture.account("alan"), fixture.domain(alanDomain), typed("web", "ftp"), nil)
	wantRefusedAt(t, err, FieldLocal, "The reseller of this account has as many FTP accounts as its limit allows.")

	fixture.addRow(aliceDomain, "web", "domain")
	fixture.addRow(aliceDomain, "up", "ftp")
	fixture.addRow(alanDomain, "web", "domain")
	counts, err = fixture.service.CountsOf(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprintf("%d %d %d", counts.Whole(), counts.OfDomain(aliceDomain), counts.OfDomain(unfinished))
	if got != "3 3 1" {
		t.Errorf("alice has %s FTP accounts in all, on %s and on %s, want 3 3 1", got, aliceDomain, unfinished)
	}
}

// Rule: a domain has at most 100 FTP accounts.
func TestCreateRefusesTheHundredAndFirstOfADomain(t *testing.T) {
	fixture := newFixture(t)
	for number := range filerules.MaxFTPAccountsPerDomain {
		fixture.addRow(aliceDomain, fmt.Sprintf("web%d", number), "domain")
	}
	err := fixture.service.Create(ctx, fixture.account("alice"), fixture.domain(aliceDomain), typed("one", "ftp"), nil)
	wantRefusedAt(t, err, FieldLocal, "A domain has at most 100 FTP accounts.")
	fixture.wantAsked()
}

// Rule: Modify sends the typed password with the new access; when the root service does not
// take it the access goes back.
func TestModifyChangesTheAccessAndPutsItBackOnFailure(t *testing.T) {
	fixture := newFixture(t)
	fixture.addRow(aliceDomain, "web", "domain")
	alice, domain := fixture.account("alice"), fixture.domain(aliceDomain)
	if err := fixture.service.Modify(ctx, alice, domain, "web", Typed{Password: otherPassword, Access: "user"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantRows(aliceDomain, "user:web")
	fixture.wantAsked("set alice user web@alice.example.org password=" + otherPassword + " locked=false")

	fixture.rootService.failures[setAccount] = refusal
	err := fixture.service.Modify(ctx, alice, domain, "web", Typed{Password: otherPassword, Access: "ftp"}, nil)
	wantFailedWith(t, err, "The server refused: the root service says no.")
	fixture.wantRows(aliceDomain, "user:web")

	err = fixture.service.Modify(ctx, alice, domain, "web", Typed{Password: otherPassword, Access: "main"}, nil)
	wantRefusedAt(t, err, FieldAccess, "Choose Domain, FTP or User.")
}

// Rule: a local part that is not an FTP account of the domain is refused like another account's.
func TestModifyAndAccountOfALocalPartTheDomainDoesNotHave(t *testing.T) {
	fixture := newFixture(t)
	fixture.addRow(alanDomain, "web", "domain")
	alice, domain := fixture.account("alice"), fixture.domain(aliceDomain)
	if _, err := fixture.service.Account(ctx, domain, "web"); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("Account answered %v, want not allowed", err)
	}
	if err := fixture.service.Modify(ctx, alice, domain, "web", typed("", "ftp"), nil); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("Modify answered %v, want not allowed", err)
	}
	fixture.wantRows(aliceDomain, "")
	fixture.wantAsked()
}

// Rule: the account named after the user gets its password with the access main and no domain
// or local part; one that is kept out gets its line locked.
func TestSetMainPassword(t *testing.T) {
	fixture := newFixture(t)
	told := &watcher{}
	if err := fixture.service.SetMainPassword(ctx, fixture.account("alice"), goodPassword, told); err != nil {
		t.Fatal(err)
	}
	fixture.suspend("hostco")
	if err := fixture.service.SetMainPassword(ctx, fixture.account("alice"), otherPassword, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"set alice main @ password="+goodPassword+" locked=false",
		"set alice main @ password="+otherPassword+" locked=true",
	)
	if got, want := strings.Join(told.told, ""), "alice: Write FTP account alice"; got != want {
		t.Errorf("the watcher was told %q, want %q", got, want)
	}
	err := fixture.service.SetMainPassword(ctx, fixture.account("alice"), "short", nil)
	wantRefusedAt(t, err, FieldPassword, "A password has 12 to 128 characters.")
}

// Rule: Delete has the lines removed and then the rows; the folder of an account with the access
// User goes when it is empty and no subdomain has its name, every other folder stays.
func TestDeleteRemovesTheLinesThenTheRowsAndEmptyFoldersOfUser(t *testing.T) {
	fixture := newFixture(t)
	fixture.addRow(aliceDomain, "web", "domain")
	fixture.addRow(aliceDomain, "up", "user")
	fixture.addRow(aliceDomain, "blog", "user")
	fixture.addRow(aliceDomain, "kept", "ftp")
	fixture.exec("INSERT INTO subdomains (domain, label) VALUES (?, 'blog')", aliceDomain)
	told := &watcher{}
	ticked := []string{"web", "up", "blog", "up"}
	if err := fixture.service.Delete(ctx, fixture.account("alice"), fixture.domain(aliceDomain), ticked, told); err != nil {
		t.Fatal(err)
	}
	fixture.wantRows(aliceDomain, "ftp:kept")
	fixture.wantAsked(
		"remove alice alice.example.org blog+up+web",
		"remove-folder alice domains/alice.example.org/public_html/up",
	)
	want := "alice.example.org: Remove FTP accounts blog@alice.example.org, up@alice.example.org, web@alice.example.org; " +
		"Remove folder /home/alice/domains/alice.example.org/public_html/up when it is empty"
	if got := strings.Join(told.told, ""); got != want {
		t.Errorf("the watcher was told\n%q, want\n%q", got, want)
	}
}

// Rule: a ticked name that is not one of the domain's FTP accounts refuses the whole request,
// the account named after the user among them; and rows whose lines stay stay too.
func TestDeleteRefusesWhatIsNotTheDomainsAndKeepsRowsWhoseLinesStay(t *testing.T) {
	fixture := newFixture(t)
	fixture.addRow(aliceDomain, "web", "domain")
	fixture.addRow(alanDomain, "other", "domain")
	alice, domain := fixture.account("alice"), fixture.domain(aliceDomain)
	for _, ticked := range [][]string{{"web", "other"}, {"web", "alice"}, {"web", ""}, {"web", "../x"}} {
		if err := fixture.service.Delete(ctx, alice, domain, ticked, nil); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("deleting %q answered %v, want not allowed", ticked, err)
		}
	}
	fixture.wantAsked()

	fixture.rootService.failures[removeAccounts] = notAnswered
	err := fixture.service.Delete(ctx, alice, domain, []string{"web"}, nil)
	wantFailedWith(t, err, "The server gave no answer.")
	fixture.wantRows(aliceDomain, "domain:web")
}

// Rule: every change runs under the one lock of sites, and gives up as busy after its wait.
func TestChangesBesideARunningJobAreBusy(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	holding, release := make(chan struct{}), make(chan struct{})
	go fixture.domains.RunAlone(ctx, func(context.Context) error {
		close(holding)
		<-release
		return nil
	})
	defer close(release)
	<-holding
	started := time.Now()
	err := fixture.service.SetMainPassword(ctx, fixture.account("alice"), goodPassword, nil)
	if !errors.Is(err, sites.ErrBusy) || time.Since(started) < sites.LockWait {
		t.Errorf("beside a running job the change answered %v after %s, want busy after %s", err, time.Since(started), sites.LockWait)
	}
	fixture.wantAsked()
}

// Rule: a name is an FTP account's when its domain has an FTP account of that local part; a
// username alone is not, since the accounts answer for it.
func TestIsSignInName(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addRow(aliceDomain, "up", "ftp")
	for name, want := range map[string]bool{"up@" + aliceDomain: true, "down@" + aliceDomain: false, "up@" + alanDomain: false, "alice": false} {
		got, err := fixture.service.IsSignInName(ctx, name)
		if err != nil || got != want {
			t.Errorf("%s is an FTP account: %v (%v), want %v", name, got, err, want)
		}
	}
}
