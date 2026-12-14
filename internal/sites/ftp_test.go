package sites

import (
	"testing"
)

// Rule: a delete first takes the domain's FTP accounts off and, when it had anonymous FTP, has
// the FTP server written without it, both before milestone 3's first step while the record is
// still there. When one of them fails the domain stays not finished and nothing else is asked
// beyond taking its site off.
func TestDeleteRemovesTheFTPAccountsFirst(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "one.example.org", "two.example.org")
	fixture.ftp.hasAnonymous["one.example.org"] = true
	fixture.ftp.hasAnonymous["two.example.org"] = false
	alice := fixture.account("alice")

	if err := fixture.service.Delete(ctx, alice, []string{"one.example.org"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("remove-all-ftp one.example.org", "ftp-server without one.example.org",
		"remove-site one.example.org of alice", "reload-php", "reload-web",
		"remove-zones one.example.org", "reload-names", "remove-folders one.example.org of alice",
		"remove-certificates one.example.org of alice with request true")

	fixture.ftp.hasAnonymous["two.example.org"] = true
	takenOff := "remove-site two.example.org of alice, reload-php, reload-web"
	for _, test := range []struct {
		failing string
		failure error
		says    string
		asked   string
	}{
		{removeAllFTP, refusal, "The FTP server did not accept the change.", "remove-all-ftp two.example.org, " + takenOff},
		{writeFTPServer, notAnswered, "The server gave no answer.", "remove-all-ftp two.example.org, ftp-server without two.example.org, " + takenOff},
	} {
		fixture.forgetAsked()
		fixture.rootService.failures = map[string]error{test.failing: test.failure}
		wantFailed(t, fixture.service.Delete(ctx, alice, []string{"two.example.org"}, nil), test.says)
		fixture.wantRows("two.example.org of alice not finished")
		if asked := fixture.asked(); asked != test.asked {
			t.Errorf("a delete whose step %s failed asked\n%s, want\n%s", test.failing, asked, test.asked)
		}
	}
}

// Rule: suspending or unsuspending a domain with anonymous FTP has the FTP server written once
// the web server has loaded the site, as a job of its own under the domain's name. When the FTP
// server does not take it the domain stays changed and the page says so; a domain without
// anonymous FTP asks nothing more.
func TestSuspensionOfADomainWithAnonymousFTPWritesTheFTPServer(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "one.example.org", "two.example.org")
	fixture.ftp.hasAnonymous["one.example.org"] = true
	alice := fixture.account("alice")
	watcher := &follower{}

	if err := fixture.service.Suspend(ctx, alice, []string{"one.example.org", "two.example.org"}, watcher); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"site one.example.org of alice on "+sharedAddress+" suspended", "reload-web", "ftp-server one.example.org suspended=true",
		"site two.example.org of alice on "+sharedAddress+" suspended", "reload-web",
	)
	watcher.want(t,
		"begin one.example.org: Write web server configuration of one.example.org, Reload web server",
		"step 0 ended, failed false: ", "step 1 ended, failed false: ", "end one.example.org, failed false",
		"begin one.example.org: Write the FTP server configuration",
		"step 0 ended, failed false: ", "end one.example.org, failed false",
		"begin two.example.org: Write web server configuration of two.example.org, Reload web server",
		"step 0 ended, failed false: ", "step 1 ended, failed false: ", "end two.example.org, failed false",
	)

	for _, failure := range []error{refusal, notAnswered} {
		fixture.forgetAsked()
		fixture.rootService.failures = map[string]error{writeFTPServer: failure}
		wasSuspended := fixture.rows()
		wantFailed(t, fixture.service.Suspend(ctx, alice, []string{"one.example.org"}, nil), ftpDidNotFollow)
		if fixture.rows() == wasSuspended {
			t.Errorf("a suspension the FTP server did not take (%v) was undone: %s", failure, fixture.rows())
		}
	}
	fixture.wantRows("one.example.org of alice suspended; two.example.org of alice suspended")
}
