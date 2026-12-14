package sites

import (
	"fmt"
	"strings"
	"testing"
)

const takenOffAlan = "remove-site alan.example.org of alan, reload-php, reload-web"

// Rule: a new domain has its mail written last, once the web server has loaded its site, so that
// the account's own mailbox takes mail for it. When the mail server does not take it the domain
// stays not finished, says so in the page's sentence, and its site is taken off again.
func TestAddWritesTheMailLast(t *testing.T) {
	fixture := newFixture(t)
	fixture.mail.hasMail["alan.example.org"] = true
	if err := fixture.service.Add(ctx, fixture.account("alan"), "alan.example.org", nil); err != nil {
		t.Fatal(err)
	}
	if asked := fixture.asked(); !strings.HasSuffix(asked, "reload-web, mail alan.example.org suspended=false pointers=") {
		t.Errorf("a new domain asked\n%s\nwant the mail written right after the web server reloaded", asked)
	}
	fixture.wantRows("alan.example.org of alan")

	fixture.mail.hasMail["alan.example.net"] = true
	for _, failure := range []error{refusal, notAnswered} {
		fixture.rootService.failures = map[string]error{writeMail: failure}
		fixture.forgetAsked()
		err := fixture.service.Add(ctx, fixture.account("alan"), "alan.example.net", nil)
		says := "The server gave no answer."
		if failure == refusal {
			says = MailRefused
		}
		wantFailed(t, err, says)
		if asked := fixture.asked(); !strings.HasSuffix(asked, "mail alan.example.net suspended=false pointers=, remove-site alan.example.net of alan, reload-php, reload-web") {
			t.Errorf("a new domain whose mail failed asked\n%s\nwant its site taken off after the mail", asked)
		}
		fixture.wantRows("alan.example.net of alan not finished; alan.example.org of alan")
		fixture.exec("DELETE FROM domains WHERE name = 'alan.example.net'")
	}
}

// Rule: a delete takes the domain's mail off after its FTP accounts and before its site, while
// the record is still there, and before its folder goes. When that fails the domain stays not
// finished and nothing but taking its site off is asked after it.
func TestDeleteRemovesTheMailBeforeTheSite(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alan", "alan.example.org")
	fixture.ftp.hasAnonymous["alan.example.org"] = false
	fixture.mail.hasMail["alan.example.org"] = true
	alan := fixture.account("alan")

	fixture.rootService.failures[removeMail] = refusal
	wantFailed(t, fixture.service.Delete(ctx, alan, []string{"alan.example.org"}, nil), MailRefused)
	fixture.wantRows("alan.example.org of alan not finished")
	if asked, want := fixture.asked(), "remove-all-ftp alan.example.org, remove-mail alan.example.org of alan, "+takenOffAlan; asked != want {
		t.Errorf("a delete whose mail was refused asked\n%s, want\n%s", asked, want)
	}

	fixture.rootService.failures = map[string]error{}
	fixture.forgetAsked()
	if err := fixture.service.Delete(ctx, alan, []string{"alan.example.org"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("remove-all-ftp alan.example.org", "remove-mail alan.example.org of alan",
		"remove-site alan.example.org of alan", "reload-php", "reload-web",
		"remove-zones alan.example.org", "reload-names", "remove-folders alan.example.org of alan",
		"remove-certificates alan.example.org of alan with request true")
	fixture.wantRows("")
}

// Rule: before an account is deleted the mail of each of its domains leaves the mail servers,
// before any site goes.
func TestRemoveSitesOfRemovesTheMailFirst(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "one.example.org", "two.example.org")
	fixture.mail.hasMail["one.example.org"] = true
	fixture.mail.hasMail["two.example.org"] = true

	if err := fixture.service.RemoveSitesOf(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("remove-mail one.example.org of alice", "remove-mail two.example.org of alice",
		"remove-site one.example.org of alice", "remove-site two.example.org of alice", "reload-php", "reload-web",
		"remove-zones one.example.org", "remove-zones two.example.org", "reload-names",
		"remove-certificates one.example.org of alice with request true", "remove-certificates two.example.org of alice with request true")
	fixture.wantRows("")
}

// Rule: suspending or unsuspending a domain has its mail written with the new mark once the web
// server has loaded the site, in the same job, and the FTP server follows after it as a job of its
// own, also when the mail did not. When the mail server does not take it the domain stays changed
// and the page says so.
func TestSuspensionOfADomainWritesItsMail(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "one.example.org")
	fixture.ftp.hasAnonymous["one.example.org"] = true
	fixture.mail.hasMail["one.example.org"] = true
	alice := fixture.account("alice")
	watcher := &follower{}

	if err := fixture.service.Suspend(ctx, alice, []string{"one.example.org"}, watcher); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("site one.example.org of alice on "+sharedAddress+" suspended", "reload-web",
		"mail one.example.org suspended=true pointers=", "ftp-server one.example.org suspended=true")
	watcher.want(t,
		"begin one.example.org: Write web server configuration of one.example.org, Reload web server, Write mail of one.example.org",
		"step 0 ended, failed false: ", "step 1 ended, failed false: ", "step 2 ended, failed false: ", "end one.example.org, failed false",
		"begin one.example.org: Write the FTP server configuration",
		"step 0 ended, failed false: ", "end one.example.org, failed false",
	)

	for _, failure := range []error{refusal, notAnswered} {
		fixture.forgetAsked()
		fixture.rootService.failures = map[string]error{writeMail: failure}
		wasSuspended := fixture.rows()
		wantFailed(t, fixture.service.Suspend(ctx, alice, []string{"one.example.org"}, nil), mailDidNotFollow)
		if fixture.rows() == wasSuspended {
			t.Errorf("a suspension the mail server did not take (%v) was undone: %s", failure, fixture.rows())
		}
		isSuspended := strings.HasSuffix(fixture.rows(), " suspended")
		want := fmt.Sprintf("mail one.example.org suspended=%t pointers=, ftp-server one.example.org suspended=%t", isSuspended, isSuspended)
		if asked := fixture.asked(); !strings.HasSuffix(asked, want) {
			t.Errorf("a suspension the mail server did not take asked\n%s\nwant the FTP server written all the same", asked)
		}
	}

	fixture.rootService.failures = map[string]error{reloadWebServer: refusal}
	fixture.forgetAsked()
	wantFailed(t, fixture.service.Suspend(ctx, alice, []string{"one.example.org"}, nil), "The web server did not accept the change. Nothing was changed.")
	if asked := fixture.asked(); strings.Contains(asked, "mail one.example.org") {
		t.Errorf("a suspension the web server did not take asked\n%s\nwant no mail written", asked)
	}
	fixture.wantRows("one.example.org of alice suspended")
}

// Rule: adding or deleting a pointer writes the domain's mail again once the web server has loaded
// the site, with the pointers as they are then. When the mail server does not take it the pointer
// change stays and the page says so.
func TestPointersWriteTheMailAgain(t *testing.T) {
	fixture := rowsFixture(t)
	fixture.mail.hasMail["one.example.org"] = true
	if err := fixture.addPointer("alice", "one.example.org", "one.example.net", true); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("zones one.example.org", "reload-names", siteOfOne+" pointers=one.example.net(alias)", "reload-web",
		"mail one.example.org suspended=false pointers=one.example.net")

	fixture.rootService.failures[writeMail] = refusal
	wantFailed(t, fixture.addPointer("alice", "one.example.org", "two.example.net", true), MailRefused+" The pointer is added all the same.")
	wantFailed(t, fixture.service.DeletePointers(ctx, fixture.account("alice"), "one.example.org", []string{"one.example.net"}, nil),
		MailRefused+" The pointers are deleted all the same.")
	pointers, err := fixture.service.Pointers(ctx, "one.example.org")
	if err != nil || len(pointers) != 1 || pointers[0].Name != "two.example.net" {
		t.Errorf("after the mail server did not take them the pointers are %v (%v), want two.example.net alone", pointers, err)
	}

	fixture.rootService.failures = map[string]error{}
	fixture.forgetAsked()
	if err := fixture.service.DeletePointers(ctx, fixture.account("alice"), "one.example.org", []string{"two.example.net"}, nil); err != nil {
		t.Fatal(err)
	}
	if asked := fixture.asked(); !strings.HasSuffix(asked, "reload-web, mail one.example.org suspended=false pointers=") {
		t.Errorf("a deleted pointer asked\n%s\nwant the mail written without it last", asked)
	}
}
