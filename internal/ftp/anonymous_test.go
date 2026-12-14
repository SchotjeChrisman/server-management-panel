package ftp

import (
	"errors"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

const (
	aliceAddress    = "203.0.113.20"
	alanAddress     = "203.0.113.21"
	aliceSecond     = "alice.example.com"
	aliceWelcome    = "alice/domains/alice.example.org/public_ftp/welcome.msg"
	defaultSettings = "stall=20 upload-bytes=10485760"
)

// giveAddress gives an account an address of hostco with this status: owned or shared.
func (fixture *fixture) giveAddress(username, address, status string) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO ips (address, netmask, status, reseller) VALUES (?, '255.255.255.0', ?, 'hostco')", address, status)
	fixture.exec("INSERT INTO account_ips (username, address) VALUES (?, ?)", username, address)
}

// turnOnAnonymous writes the row of a domain whose anonymous FTP is on.
func (fixture *fixture) turnOnAnonymous(domain string, upload bool) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO anonymous_ftp (domain, upload) VALUES (?, ?)", domain, upload)
}

// wantAnonymous wants the row of a domain to say this: off, on, or on with upload.
func (fixture *fixture) wantAnonymous(domain, want string) {
	fixture.t.Helper()
	setting, err := fixture.service.anonymousOf(ctx, domain)
	if err != nil {
		fixture.t.Fatal(err)
	}
	got := "off"
	switch {
	case setting.upload:
		got = "on with upload"
	case setting.isOn:
		got = "on"
	}
	if got != want {
		fixture.t.Errorf("the anonymous FTP of %s is %s, want %s", domain, got, want)
	}
}

func (fixture *fixture) saveAnonymous(domain string, typed TypedAnonymous) error {
	return fixture.service.SaveAnonymous(ctx, fixture.domain(domain), typed, nil)
}

// aliceCanHaveAnonymous is the fixture with an address alice has for herself.
func aliceCanHaveAnonymous(t *testing.T) *fixture {
	fixture := newFixture(t)
	fixture.giveAddress("alice", aliceAddress, "owned")
	return fixture
}

// Rule: the first reason that applies is the one shown, in this order: the package tick, an
// address of the account's own, another domain of the account with anonymous FTP, a domain that
// is finished and not suspended, and an account that is not kept out.
func TestReasonAgainstAnonymousFTP(t *testing.T) {
	allowed := accounts.Limits{AnonymousFTP: true}
	user := accounts.Account{Username: "alice", Role: accounts.RoleUser, Limits: allowed}
	suspendedUser := user
	suspendedUser.Suspended = true
	suspendedCreator := accounts.Account{Username: "hostco", Role: accounts.RoleReseller, Suspended: true}
	finished := sites.Domain{Name: aliceDomain, Username: "alice"}
	suspended := sites.Domain{Name: aliceDomain, Username: "alice", Suspended: true}
	notFinished := sites.Domain{Name: aliceDomain, Username: "alice", NotFinished: true}
	canHaveIt := standing{owner: user, isOwned: true}

	for _, test := range []struct {
		name     string
		domain   sites.Domain
		standing standing
		want     string
	}{
		{"everything holds", finished, canHaveIt, ""},
		{"no tick, before all else", suspended, standing{owner: accounts.Account{Role: accounts.RoleUser}, otherWithIt: aliceSecond}, notInPackage},
		{"a shared address, before another domain", finished, standing{owner: user, otherWithIt: aliceSecond}, sharesItsAddress},
		{"another domain, before a suspension", suspended, standing{owner: user, isOwned: true, otherWithIt: aliceSecond}, "alice.example.com already has anonymous FTP on this address."},
		{"not finished", notFinished, canHaveIt, domainNotFinished},
		{"the domain suspended", suspended, canHaveIt, domainIsSuspended},
		{"the account suspended", finished, standing{owner: suspendedUser, isOwned: true}, accountIsSuspended},
		{"its creator suspended", finished, standing{owner: user, creator: suspendedCreator, isOwned: true}, accountIsSuspended},
	} {
		if got := reasonAgainst(test.domain, test.standing); got != test.want {
			t.Errorf("%s: the reason is %q, want %q", test.name, got, test.want)
		}
	}
}

// Rule: the page shows the row, the welcome message as the file holds it, and why the domain
// cannot have anonymous FTP; a welcome file that the rule does not take is shown as an empty box
// with a note.
func TestAnonymousOfShowsTheSettingAndTheWelcome(t *testing.T) {
	fixture := newFixture(t)
	shown, err := fixture.service.AnonymousOf(ctx, fixture.domain(aliceDomain))
	if err != nil || shown != (Anonymous{CannotBeOn: sharesItsAddress}) {
		t.Errorf("a domain of an account that shares its address shows %+v, %v", shown, err)
	}

	fixture.giveAddress("alice", aliceAddress, "owned")
	fixture.turnOnAnonymous(aliceDomain, true)
	fixture.rootService.files[aliceWelcome] = "Hello\r\nthere"
	shown, err = fixture.service.AnonymousOf(ctx, fixture.domain(aliceDomain))
	if want := (Anonymous{IsOn: true, Upload: true, Welcome: "Hello\nthere"}); err != nil || shown != want {
		t.Errorf("the domain shows %+v, %v; want %+v", shown, err, want)
	}

	for name, file := range map[string]string{
		"a zero byte":              "Hello\x00",
		"bytes that are not UTF-8": "\xff\xfe",
		"1001 characters":          strings.Repeat("a", 1001),
		"over the bytes":           strings.Repeat("é", 2001),
	} {
		fixture.rootService.files[aliceWelcome] = file
		shown, err = fixture.service.AnonymousOf(ctx, fixture.domain(aliceDomain))
		if err != nil || shown.Welcome != "" || shown.WelcomeNote != welcomeNotFromPage {
			t.Errorf("a welcome file with %s shows %+v, %v", name, shown, err)
		}
	}
	for _, code := range []string{rootapi.CodeNotFile, rootapi.CodeOutside, rootapi.CodeDenied} {
		fixture.rootService.readRefusals[aliceWelcome] = code
		shown, err = fixture.service.AnonymousOf(ctx, fixture.domain(aliceDomain))
		if err != nil || shown.WelcomeNote != welcomeNotFromPage {
			t.Errorf("a welcome file refused with %s shows %+v, %v", code, shown, err)
		}
	}
	fixture.rootService.readRefusals[aliceWelcome] = rootapi.CodeNotFolder
	if shown, err = fixture.service.AnonymousOf(ctx, fixture.domain(aliceDomain)); err != nil || shown.WelcomeNote != "" {
		t.Errorf("a public_ftp that is no folder shows %+v, %v; want an empty box without a note", shown, err)
	}

	fixture.rootService.readRefusals[aliceWelcome] = rootapi.CodeBusy
	if _, err := fixture.service.AnonymousOf(ctx, fixture.domain(aliceDomain)); !errors.Is(err, sites.ErrBusy) {
		t.Errorf("a full room answers %v, want busy", err)
	}
	fixture.rootService.readRefusals[aliceWelcome] = rootapi.CodeFailed
	if _, err := fixture.service.AnonymousOf(ctx, fixture.domain(aliceDomain)); err == nil {
		t.Error("a read that failed shows the page")
	}
}

// Rule: Save writes the row, makes the folders, writes the welcome message with line feeds and
// sends the FTP server the settings and every domain that may have anonymous FTP, as one job.
func TestSaveAnonymousWritesTheRowTheFoldersTheWelcomeAndTheServer(t *testing.T) {
	fixture := aliceCanHaveAnonymous(t)
	told := &watcher{}
	typed := TypedAnonymous{IsOn: true, Upload: true, Welcome: "Welcome to alice\r\nBye"}
	if err := fixture.service.SaveAnonymous(ctx, fixture.domain(aliceDomain), typed, told); err != nil {
		t.Fatal(err)
	}
	fixture.wantAnonymous(aliceDomain, "on with upload")
	fixture.wantAsked(
		"make-folders alice alice.example.org upload=true",
		`write alice domains/alice.example.org/public_ftp/welcome.msg "Welcome to alice\nBye"`,
		"write-server "+defaultSettings+" alice/alice.example.org@"+aliceAddress+" upload=true",
	)
	want := "alice.example.org: Create folder /home/alice/domains/alice.example.org/public_ftp; " +
		"Write /home/alice/domains/alice.example.org/public_ftp/welcome.msg; Write the FTP server configuration"
	if got := strings.Join(told.told, ""); got != want {
		t.Errorf("the watcher was told %q, want %q", got, want)
	}

	// Upload counts only with access.
	fixture.rootService.asked = nil
	if err := fixture.saveAnonymous(aliceDomain, TypedAnonymous{Upload: true}); err != nil {
		t.Fatal(err)
	}
	fixture.wantAnonymous(aliceDomain, "off")
	fixture.wantAsked(
		"make-folders alice alice.example.org upload=false",
		"delete alice domains/alice.example.org/public_ftp welcome.msg",
		"write-server "+defaultSettings,
	)
	if _, isThere := fixture.rootService.files[aliceWelcome]; isThere {
		t.Error("an empty welcome message left the file")
	}
}

// Rule: an empty welcome message removes a file and nothing else: a missing file and a folder of
// that name are left as they are.
func TestEmptyWelcomeRemovesOnlyAFile(t *testing.T) {
	fixture := aliceCanHaveAnonymous(t)
	if err := fixture.saveAnonymous(aliceDomain, TypedAnonymous{IsOn: true}); err != nil {
		t.Fatal(err)
	}
	fixture.rootService.readRefusals[aliceWelcome] = rootapi.CodeNotFile
	if err := fixture.saveAnonymous(aliceDomain, TypedAnonymous{IsOn: true}); err != nil {
		t.Fatal(err)
	}
	server := "write-server " + defaultSettings + " alice/alice.example.org@" + aliceAddress + " upload=false"
	folders := "make-folders alice alice.example.org upload=false"
	fixture.wantAsked(folders, server, folders, server)

	// A file too large for the page is a file all the same.
	delete(fixture.rootService.readRefusals, aliceWelcome)
	fixture.rootService.files[aliceWelcome] = strings.Repeat("a", 5000)
	fixture.rootService.asked = nil
	if err := fixture.saveAnonymous(aliceDomain, TypedAnonymous{IsOn: true}); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(folders, "delete alice domains/alice.example.org/public_ftp welcome.msg", server)
}

// Rule: when the domain cannot have anonymous FTP the ticks are not looked at, the row stays as
// it is, and the server leaves the domain out; a second domain of the account is refused while
// the first has it.
func TestSaveAnonymousKeepsTheRowWhenTheDomainCannotHaveIt(t *testing.T) {
	fixture := newFixture(t)
	fixture.giveAddress("alice", aliceAddress, "shared")
	fixture.turnOnAnonymous(aliceDomain, true)
	if err := fixture.saveAnonymous(aliceDomain, TypedAnonymous{}); err != nil {
		t.Fatal(err)
	}
	fixture.wantAnonymous(aliceDomain, "on with upload")
	fixture.wantAsked("make-folders alice alice.example.org upload=true", "write-server "+defaultSettings)

	fixture = aliceCanHaveAnonymous(t)
	fixture.addDomain("alice", aliceSecond, false)
	fixture.turnOnAnonymous(aliceDomain, false)
	if err := fixture.saveAnonymous(aliceSecond, TypedAnonymous{IsOn: true, Upload: true}); err != nil {
		t.Fatal(err)
	}
	fixture.wantAnonymous(aliceSecond, "off")
	fixture.wantAsked(
		"make-folders alice alice.example.com upload=false",
		"write-server "+defaultSettings+" alice/alice.example.org@"+aliceAddress+" upload=false",
	)
	shown, err := fixture.service.AnonymousOf(ctx, fixture.domain(aliceSecond))
	if err != nil || shown.CannotBeOn != "alice.example.org already has anonymous FTP on this address." {
		t.Errorf("the second domain shows %+v, %v", shown, err)
	}
}

// Rule: when a step fails the row is put back and the page gets the sentence of that step; the
// root service's own words, and the test's output, never reach it.
func TestSaveAnonymousPutsTheRowBackWhenAStepFails(t *testing.T) {
	busy := &rootapi.RefusedError{Reason: rootapi.CodeBusy}
	for _, test := range []struct {
		failing string
		err     error
		reason  string
	}{
		{makeFolders, refusal, foldersNotMade},
		{writeFile, refusal, welcomeNotSaved},
		{writeFile, busy, homeIsBusy},
		{writeServer, refusal, serverDidNotTakeIt},
		{writeServer, notAnswered, "The server gave no answer."},
	} {
		fixture := aliceCanHaveAnonymous(t)
		fixture.turnOnAnonymous(aliceDomain, false)
		fixture.rootService.failures[test.failing] = test.err
		err := fixture.saveAnonymous(aliceDomain, TypedAnonymous{IsOn: true, Upload: true, Welcome: "Hello"})
		wantFailedWith(t, err, test.reason)
		fixture.wantAnonymous(aliceDomain, "on")
	}

	fixture := aliceCanHaveAnonymous(t)
	fixture.rootService.files[aliceWelcome] = "Hello"
	fixture.rootService.notDeleted = rootapi.CodeDenied
	wantFailedWith(t, fixture.saveAnonymous(aliceDomain, TypedAnonymous{IsOn: true}), welcomeNotSaved)
	fixture.wantAnonymous(aliceDomain, "off")
}

// Rule: the welcome message is 0 to 1000 characters of milestone 2's rule for a text of several
// lines; one over it is refused at its field and nothing is asked.
func TestSaveAnonymousRefusesAWelcomeOverItsRule(t *testing.T) {
	fixture := aliceCanHaveAnonymous(t)
	for _, welcome := range []string{strings.Repeat("a", 1001), "tab\there", "   "} {
		err := fixture.saveAnonymous(aliceDomain, TypedAnonymous{IsOn: true, Welcome: welcome})
		var fieldError *accounts.FieldError
		if !errors.As(err, &fieldError) || fieldError.Field != FieldWelcome {
			t.Errorf("the welcome %q answers %v, want a refusal at its field", welcome, err)
		}
	}
	fixture.wantAsked()
	fixture.wantAnonymous(aliceDomain, "off")

	longest := strings.Repeat("é", 1000)
	if err := fixture.saveAnonymous(aliceDomain, TypedAnonymous{Welcome: longest}); err != nil {
		t.Fatal(err)
	}
	if fixture.rootService.files[aliceWelcome] != longest {
		t.Error("a welcome message of 1000 characters was not written whole")
	}
}

// Rule: the FTP server is sent only the domains whose conditions hold now, each on the address
// its account has for itself; a domain left out keeps its row.
func TestServerFieldsLeaveOutDomainsThatCannotHaveIt(t *testing.T) {
	fixture := aliceCanHaveAnonymous(t)
	fixture.giveAddress("alan", alanAddress, "shared")
	fixture.turnOnAnonymous(aliceDomain, true)
	fixture.turnOnAnonymous(alanDomain, false)
	wantSent := func(want string) {
		t.Helper()
		fields, err := fixture.service.serverFields(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var sent []string
		for _, anonymous := range fields.Anonymous {
			sent = append(sent, anonymous.Domain+"@"+anonymous.Address)
		}
		if got := strings.Join(sent, " "); got != want || fields.StallSeconds != 20 || fields.AnonymousUploadBytes != 10485760 {
			t.Errorf("the server is sent %q with %+v, want %q", got, fields, want)
		}
	}
	wantSent(aliceDomain + "@" + aliceAddress)

	fixture.exec("UPDATE domains SET suspended = 1 WHERE name = ?", aliceDomain)
	wantSent("")
	fixture.exec("UPDATE domains SET suspended = 0 WHERE name = ?", aliceDomain)
	fixture.suspend("hostco")
	wantSent("")
	fixture.exec("UPDATE accounts SET suspended = 0 WHERE username = 'hostco'")
	fixture.exec(`UPDATE accounts SET limits = json_set(limits, '$.AnonymousFTP', json('false')) WHERE username = 'alice'`)
	wantSent("")
	fixture.wantAnonymous(aliceDomain, "on with upload")
}
