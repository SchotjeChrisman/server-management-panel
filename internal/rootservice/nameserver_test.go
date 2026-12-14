package rootservice

import (
	"encoding/json/v2"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

var (
	nameServerTest   = []string{"/usr/bin/named-checkconf", "-z", "/etc/bind/named.conf"}
	nameServerReload = []string{"/usr/bin/systemctl", "reload", "named.service"}
)

const errNameServerNotAccepted = "the name server did not accept its configuration; every file was put back"

// loadTwoDomainsZones writes and loads the zones of alice's domain with a pointer and of bob's
// domain, as the install step leaves the name server's folder.
func loadTwoDomainsZones(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	system := twoAccounts()
	job := newJob(t, system)
	writeFile(t, job.path(zoneListFile), "")
	zones := aliceZones()
	zones.Pointers = []string{alicePointer}
	ask(t, job, rootapi.WriteZones, zones)
	ask(t, job, rootapi.WriteZones, bobZones())
	ask(t, job, rootapi.ReloadNameServer, rootapi.NoFields{})
	system.commands = nil
	job.output = nil
	return job, system
}

func bobZones() rootapi.ZonesFields {
	return rootapi.ZonesFields{Username: bob, Domain: bobDomain, Serial: aliceSerial, Records: []rootapi.ZoneRecord{
		{Name: "", Type: "NS", Value: "ns1.elsewhere.example"},
		{Name: "", Type: "A", Value: address},
	}}
}

func TestReloadNameServerListsTheZonesTestsAndReloads(t *testing.T) {
	job, system := loadTwoDomainsZones(t)

	checkGolden(t, "zones.conf", []byte(readFile(t, job.path(zoneListFile))))
	ask(t, job, rootapi.ReloadNameServer, rootapi.NoFields{})

	if commands := system.commandsRun(); len(commands) != 2 || !slices.Equal(commands[0], nameServerTest) || !slices.Equal(commands[1], nameServerReload) {
		t.Errorf("ran %q, want the test and then the reload", commands)
	}
	if kept := keptFilesOf(t, job); len(kept) != 0 {
		t.Errorf("still kept: %q", kept)
	}
	wantOutput := []string{
		"left /etc/bind/server-panel/zones.conf as it is",
		"the configuration of named.service passed its test",
		"reloaded named.service",
	}
	if !slices.Equal(job.output, wantOutput) {
		t.Errorf("output %q, want %q", job.output, wantOutput)
	}
}

// changeZonesOfTwoDomains changes alice's zones, writes a new domain's zones and removes bob's,
// all before the next reload.
func changeZonesOfTwoDomains(t *testing.T, job *job) {
	t.Helper()
	changed := aliceZones()
	changed.Serial++
	changed.Pointers = []string{alicePointer, "example.com"}
	ask(t, job, rootapi.WriteZones, changed)
	newDomain := aliceZones()
	newDomain.Domain = "new.example"
	newDomain.Records = bobZones().Records
	ask(t, job, rootapi.WriteZones, newDomain)
	ask(t, job, rootapi.RemoveZones, rootapi.DomainFields{Username: bob, Domain: bobDomain})
}

func TestAFailedTestOfTheNameServerPutsEveryFileBack(t *testing.T) {
	job, system := loadTwoDomainsZones(t)
	loaded := filesOf(t, job)
	changeZonesOfTwoDomains(t, job)
	system.commandErr = exitedWith(1)
	system.commandOutput = "zone new.example/IN: has no NS records\nzone new.example/IN: not loaded due to errors.\n"

	err := refused(t, job, rootapi.ReloadNameServer, rootapi.NoFields{})

	if err.Error() != errNameServerNotAccepted {
		t.Errorf("got error %q, want the one sentence that names no file", err)
	}
	if !slices.Contains(job.output, "zone new.example/IN: has no NS records") {
		t.Errorf("output %q does not have the words of the test", job.output)
	}
	if commands := system.commandsRun(); len(commands) != 1 || !slices.Equal(commands[0], nameServerTest) {
		t.Errorf("ran %q, want the test alone and no reload", commands)
	}
	checkAsLoaded(t, job, loaded)
}

// A name server that is stopped passes the test and fails the reload. It would load the files
// when it starts, so they go back as after a failed test.
func TestAFailedReloadOfTheNameServerPutsEveryFileBack(t *testing.T) {
	job, system := loadTwoDomainsZones(t)
	loaded := filesOf(t, job)
	changeZonesOfTwoDomains(t, job)
	system.commandErrs = []error{nil, exitedWith(1)}
	system.commandOutput = "named.service is not active, cannot reload.\n"

	err := refused(t, job, rootapi.ReloadNameServer, rootapi.NoFields{})

	if !strings.Contains(err.Error(), "exit status 1: named.service is not active, cannot reload.") {
		t.Errorf("got error %q, want the exit status and the program's words", err)
	}
	if commands := system.commandsRun(); len(commands) != 2 || !slices.Equal(commands[1], nameServerReload) {
		t.Errorf("ran %q, want the test and then the reload", commands)
	}
	checkAsLoaded(t, job, loaded)
}

// A test program that hangs is stopped by Host.Run, and the files go back as after a failed test.
func TestATestOfTheNameServerThatHangsPutsEveryFileBack(t *testing.T) {
	job, system := loadTwoDomainsZones(t)
	loaded := filesOf(t, job)
	changeZonesOfTwoDomains(t, job)
	system.commandErr = errors.New("/usr/bin/named-checkconf: stopped, it ran longer than 1m0s")

	err := refused(t, job, rootapi.ReloadNameServer, rootapi.NoFields{})

	if err.Error() != errNameServerNotAccepted {
		t.Errorf("got error %q, want the one sentence that names no file", err)
	}
	if commands := system.commandsRun(); len(commands) != 1 {
		t.Errorf("ran %q, want the test alone and no reload", commands)
	}
	checkAsLoaded(t, job, loaded)
}

// checkAsLoaded fails the test unless every zone file and the list are what they were at the last
// reload, and nothing is kept: the changed file is back, the new one gone and the removed one
// there again.
func checkAsLoaded(t *testing.T, job *job, loaded map[string]string) {
	t.Helper()
	after := filesOf(t, job)
	for _, name := range []string{
		zoneListFile,
		zoneFile(aliceDomain, aliceDomain),
		zoneFile(aliceDomain, alicePointer),
		zoneFile(aliceDomain, "example.com"),
		zoneFile(bobDomain, bobDomain),
		zoneFile("new.example", "new.example"),
	} {
		if after[name] != loaded[name] {
			t.Errorf("%s is %q, want it as it was loaded: %q", name, after[name], loaded[name])
		}
	}
	if kept := keptFilesOf(t, job); len(kept) != 0 {
		t.Errorf("still kept: %q", kept)
	}
}

func TestAPassedTestOfTheNameServerDropsWhatWasKeptAndRemovesEmptyFolders(t *testing.T) {
	job, system := loadTwoDomainsZones(t)
	changeZonesOfTwoDomains(t, job)

	ask(t, job, rootapi.ReloadNameServer, rootapi.NoFields{})

	if commands := system.commandsRun(); len(commands) != 2 || !slices.Equal(commands[1], nameServerReload) {
		t.Errorf("ran %q, want the test and then the reload", commands)
	}
	if kept := keptFilesOf(t, job); len(kept) != 0 {
		t.Errorf("still kept: %q", kept)
	}
	files := filesOf(t, job)
	if _, isThere := files[zonesFolderOf(bobDomain)]; isThere {
		t.Error("the folder of the domain whose zones went is still there")
	}
	wantList := `zone "example.com" { type primary; file "/etc/bind/server-panel/zones/example.org/example.com.db"; };
zone "example.net" { type primary; file "/etc/bind/server-panel/zones/example.org/example.net.db"; };
zone "example.org" { type primary; file "/etc/bind/server-panel/zones/example.org/example.org.db"; };
zone "new.example" { type primary; file "/etc/bind/server-panel/zones/new.example/new.example.db"; };
`
	if list := readFile(t, job.path(zoneListFile)); list != wantList {
		t.Errorf("the list of zones is\n%s\nwant\n%s", list, wantList)
	}
	if !slices.Contains(job.output, "removed /etc/bind/server-panel/zones/bob.example") {
		t.Errorf("output %q does not say that the empty folder was removed", job.output)
	}
	// What staging kept beside the zone files is the panel's own, and no name to report.
	for _, line := range job.output {
		if strings.Contains(line, "out of the list of zones") {
			t.Errorf("output %q names a file that was left out", job.output)
		}
	}
}

func TestReloadNameServerLeavesOutNamesOutsideTheDomainRule(t *testing.T) {
	job, _ := loadTwoDomainsZones(t)
	listBefore := readFile(t, job.path(zoneListFile))
	for _, name := range []string{
		`/x"; }; include "/etc/shadow/a.example.db`,
		"/Upper.example/upper.example.db",
		"/a.example/x y.db",
		`/a.example/b.example"; };.db`,
		"/a.example/c.example.db.txt",
		"/file-in-the-zones-folder.example",
	} {
		writeFile(t, job.path(zonesFolder+name), "")
	}
	if err := os.Mkdir(job.path(zonesFolder+"/a.example/folder.example.db"), 0o755); err != nil {
		t.Fatal(err)
	}

	ask(t, job, rootapi.ReloadNameServer, rootapi.NoFields{})

	if list := readFile(t, job.path(zoneListFile)); list != listBefore {
		t.Errorf("the list of zones is\n%s\nwant it as before\n%s", list, listBefore)
	}
	for _, leftOut := range []string{
		`left /etc/bind/server-panel/zones/x"; }; include " out of the list of zones`,
		"left /etc/bind/server-panel/zones/Upper.example out of the list of zones",
		"left /etc/bind/server-panel/zones/a.example/x y.db out of the list of zones",
		`left /etc/bind/server-panel/zones/a.example/b.example"; };.db out of the list of zones`,
		"left /etc/bind/server-panel/zones/a.example/c.example.db.txt out of the list of zones",
		"left /etc/bind/server-panel/zones/a.example/folder.example.db out of the list of zones",
		"left /etc/bind/server-panel/zones/file-in-the-zones-folder.example out of the list of zones",
	} {
		if !slices.Contains(job.output, leftOut) {
			t.Errorf("output %q does not have %q", job.output, leftOut)
		}
	}
}

func TestReloadNameServerFailsForAZoneInTwoFolders(t *testing.T) {
	job, system := loadTwoDomainsZones(t)
	loaded := filesOf(t, job)
	changeZonesOfTwoDomains(t, job)
	// Put there by hand: write_zones refuses a zone that another folder has.
	writeFile(t, job.path(zoneFile("third.example", alicePointer)), "")
	system.commands = nil

	err := refused(t, job, rootapi.ReloadNameServer, rootapi.NoFields{})

	if err.Error() != errNameServerNotAccepted {
		t.Errorf("got error %q, want the sentence of a failed test", err)
	}
	if !slices.Contains(job.output, "the zone example.net has a file in more than one folder") {
		t.Errorf("output %q does not name the zone", job.output)
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want nothing", commands)
	}
	checkAsLoaded(t, job, loaded)
}

// A zone file that is too large for one request never arrives: the request is refused whole.
func TestServerRefusesAZoneRequestOfMoreThanTheLimit(t *testing.T) {
	system := &fakeSystem{callerUid: webUid, groupsOf: twoAccounts().groupsOf}
	server, _ := newTestServer(t, system)
	request, err := json.Marshal(requestFor(t, rootapi.WriteZones, aliceZones()))
	if err != nil {
		t.Fatal(err)
	}
	padded := strings.TrimSuffix(string(request), "}}") + strings.Repeat(" ", rootapi.MaxRequestBytes-len(request)) + "}}\n"

	line := answerLine(t, server, write(padded))

	if !strings.Contains(line, "longer than 131072 bytes") {
		t.Errorf("answered %q, want the request refused for its length", line)
	}
	if zoneFolders, err := os.ReadDir(server.fileRoot + zonesFolder); err != nil || len(zoneFolders) != 0 {
		t.Errorf("the zones folder holds %v (%v), want nothing", zoneFolders, err)
	}
}
