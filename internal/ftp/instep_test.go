package ftp

import (
	"strings"
	"testing"

	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
)

// saveTimeoutAndUploadSize saves the server card with these two settings.
func (fixture *fixture) saveTimeoutAndUploadSize(timeout, uploadBytes string) {
	fixture.t.Helper()
	card := map[settings.Key]string{
		settings.TimeoutSeconds: timeout, settings.SessionTimeoutMinutes: "60", settings.MaxUploadBytes: uploadBytes,
		settings.ApacheLogBackups: "10", settings.FailedSignInsBeforeBlock: "10", settings.PartitionWarningPercent: "90",
		settings.PartitionCheckEvery: settings.EveryDay,
	}
	if err := fixture.settings.Save(ctx, settings.CardServer, card); err != nil {
		fixture.t.Fatal(err)
	}
}

// Rule: after the settings were saved the FTP server is sent the two settings as they are now,
// with every domain that may have anonymous FTP, as one job about the whole server.
func TestWriteServerSendsTheSavedSettings(t *testing.T) {
	fixture := aliceCanHaveAnonymous(t)
	fixture.turnOnAnonymous(aliceDomain, false)
	fixture.saveTimeoutAndUploadSize("3600", "1000")
	told := &watcher{}

	if err := fixture.service.WriteServer(ctx, told); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("write-server stall=3600 upload-bytes=1000 alice/" + aliceDomain + "@" + aliceAddress + " upload=false")
	if got := strings.Join(told.told, ""); got != ": Write the FTP server configuration" {
		t.Errorf("the watcher was told %q, want one job about the server with its one step", got)
	}

	fixture.rootService.failures[writeServer] = refusal
	wantFailedWith(t, fixture.service.WriteServer(ctx, nil), "The server refused: the root service says no.")
}

// Rule: the start-up run locks the lines of every account that is kept out and opens those of
// every other, and then writes the FTP server, last, as one job about the whole server. When a
// lock fails the server is not written.
func TestBringInStepLocksEveryAccountAndThenWritesTheServer(t *testing.T) {
	fixture := aliceCanHaveAnonymous(t)
	fixture.turnOnAnonymous(aliceDomain, true)
	fixture.suspend("alan")
	told := &watcher{}

	if err := fixture.service.BringInStep(ctx, told); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"lock alan locked=true", "lock alice locked=false", "lock boss locked=false", "lock hostco locked=false",
		"write-server "+defaultSettings+" alice/"+aliceDomain+"@"+aliceAddress+" upload=true",
	)
	want := ": Lock the FTP accounts of alan; Unlock the FTP accounts of alice; Unlock the FTP accounts of boss; " +
		"Unlock the FTP accounts of hostco; Write the FTP server configuration"
	if got := strings.Join(told.told, ""); got != want {
		t.Errorf("the watcher was told %q, want %q", got, want)
	}

	// A suspended reseller keeps its users out with it.
	fixture.rootService.asked = nil
	fixture.suspend("hostco")
	fixture.rootService.failures[lockFTP] = notAnswered
	wantFailedWith(t, fixture.service.BringInStep(ctx, nil), "The server gave no answer.")
	fixture.wantAsked("lock alan locked=true")

	fixture.rootService.asked = nil
	fixture.rootService.failures = map[string]error{}
	if err := fixture.service.BringInStep(ctx, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"lock alan locked=true", "lock alice locked=true", "lock boss locked=false", "lock hostco locked=true",
		"write-server "+defaultSettings,
	)
}

// Rule: a change of an account's suspension or limits locks or opens the lines of the account
// and of the users kept out with it, writes the FTP server when one of them has a domain with a
// row for anonymous FTP, and then ends the processes of each that is kept out: the lock and the
// configuration always before the ending.
func TestFollowAccountLocksThenWritesThenEnds(t *testing.T) {
	fixture := aliceCanHaveAnonymous(t)
	fixture.turnOnAnonymous(aliceDomain, false)
	fixture.suspend("hostco")

	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"lock hostco locked=true", "lock alan locked=true", "lock alice locked=true",
		"write-server "+defaultSettings,
		"end hostco", "end alan", "end alice",
	)

	// Unsuspended: the lines are opened, alice's anonymous FTP is back, and nothing is ended.
	fixture.rootService.asked = nil
	fixture.exec("UPDATE accounts SET suspended = 0 WHERE username = 'hostco'")
	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"lock hostco locked=false", "lock alan locked=false", "lock alice locked=false",
		"write-server "+defaultSettings+" alice/"+aliceDomain+"@"+aliceAddress+" upload=false",
	)

	// An account without a domain with anonymous FTP does not write the server.
	fixture.rootService.asked = nil
	fixture.suspend("alan")
	if err := fixture.service.FollowAccount(ctx, "alan"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("lock alan locked=true", "end alan")
}

// Rule: the processes of a kept-out account are ended also when its lock or the FTP server
// failed; the failure is the answer all the same.
func TestFollowAccountEndsTheProcessesWhenTheLockFails(t *testing.T) {
	for _, failing := range []string{lockFTP, writeServer} {
		fixture := aliceCanHaveAnonymous(t)
		fixture.turnOnAnonymous(aliceDomain, false)
		fixture.suspend("alice")
		fixture.rootService.failures[failing] = refusal

		wantFailedWith(t, fixture.service.FollowAccount(ctx, "alice"), "The server refused: the root service says no.")
		if asked := strings.Join(fixture.rootService.asked, ", "); !strings.HasSuffix(asked, "end alice") {
			t.Errorf("with %s failing the root service was asked %q, want the processes of alice ended last", failing, asked)
		}
	}
}

// Rule: a domain whose suspension turned has the FTP server written only when it has a row for
// anonymous FTP.
func TestSuspensionTurnedWritesTheServerForAnonymousFTPOnly(t *testing.T) {
	fixture := aliceCanHaveAnonymous(t)
	for _, test := range []struct {
		domain string
		want   string
	}{
		{alanDomain, ""},
		{aliceDomain, "Write the FTP server configuration"},
	} {
		fixture.turnOnAnonymous(aliceDomain, false)
		list, err := fixture.service.SuspensionTurned(ctx, fixture.domain(test.domain))
		if err != nil {
			t.Fatal(err)
		}
		var phrases []string
		for _, step := range list {
			phrases = append(phrases, step.Phrase)
		}
		if got := strings.Join(phrases, "; "); got != test.want {
			t.Errorf("a suspension of %s gives the steps %q, want %q", test.domain, got, test.want)
		}
		fixture.exec("DELETE FROM anonymous_ftp")
	}
	fixture.exec("UPDATE domains SET suspended = 1 WHERE name = ?", aliceDomain)
	fixture.turnOnAnonymous(aliceDomain, true)
	list, err := fixture.service.SuspensionTurned(ctx, fixture.domain(aliceDomain))
	if err != nil {
		t.Fatal(err)
	}
	if err := sites.RunSteps(ctx, nil, "", list...); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("write-server " + defaultSettings)
}
