package rootservice

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"

	"serverpanel/internal/rootapi"
)

func TestWriteZonesStagesAFilePerZoneAndRunsNothing(t *testing.T) {
	system := twoAccounts()
	job := newJob(t, system)
	zones := aliceZones()
	zones.Pointers = []string{alicePointer}

	ask(t, job, rootapi.WriteZones, zones)

	files := filesOf(t, job)
	for _, zone := range []string{aliceDomain, alicePointer} {
		want, _ := zoneFileContent(zones, zone)
		if files[zoneFile(aliceDomain, zone)] != "file: "+string(want) {
			t.Errorf("the zone file of %s is %q, want what the template makes", zone, files[zoneFile(aliceDomain, zone)])
		}
		// What the file was before, until the name server has tested the new one.
		if files[zoneFile(aliceDomain, zone)+keptAbsentSuffix] != "file: " {
			t.Errorf("nothing is kept to put back for the zone %s", zone)
		}
	}
	if files[recordFile(alice, aliceDomain)] != "file: " {
		t.Errorf("the record of the domain is %q, want it written", files[recordFile(alice, aliceDomain)])
	}
	modes := map[string]os.FileMode{
		zonesFolderOf(aliceDomain):          0o755,
		zoneFile(aliceDomain, aliceDomain):  0o644,
		zoneFile(aliceDomain, alicePointer): 0o644,
	}
	for name, wantMode := range modes {
		info, err := os.Stat(job.path(name))
		if err != nil || info.Mode().Perm() != wantMode {
			t.Errorf("%s has mode %v (%v), want %v", name, info.Mode().Perm(), err, wantMode)
		}
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want no program", commands)
	}
	if !slices.Contains(job.output, "wrote /etc/bind/server-panel/zones/example.org/example.net.db") {
		t.Errorf("output %q does not say that the pointer's zone was written", job.output)
	}
}

// Tests run under umask 022, which hides a folder made with a narrower mode and a missing Chmod,
// so this one sets a stricter umask. It does not run in parallel: the umask is the process's.
func TestWriteZonesFolderIsReadableUnderAStrictUmask(t *testing.T) {
	job := newJob(t, twoAccounts())
	previous := syscall.Umask(0o077)
	t.Cleanup(func() { syscall.Umask(previous) })

	ask(t, job, rootapi.WriteZones, aliceZones())

	info, err := os.Stat(job.path(zonesFolderOf(aliceDomain)))
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("the zones folder has mode %v (%v), want 0755 whatever the umask", info.Mode().Perm(), err)
	}
}

func TestWriteZonesRemovesTheZoneOfAPointerThatIsGone(t *testing.T) {
	job := newJob(t, twoAccounts())
	zones := aliceZones()
	zones.Pointers = []string{alicePointer, "example.com"}
	ask(t, job, rootapi.WriteZones, zones)
	ask(t, job, rootapi.ReloadNameServer, rootapi.NoFields{})

	zones.Pointers = []string{"example.com"}
	ask(t, job, rootapi.WriteZones, zones)

	files := filesOf(t, job)
	if _, isThere := files[zoneFile(aliceDomain, alicePointer)]; isThere {
		t.Error("the zone file of the pointer that is gone is still there")
	}
	if _, isKept := files[zoneFile(aliceDomain, alicePointer)+keptPreviousSuffix]; !isKept {
		t.Error("the zone file of the pointer that is gone is not kept for putting back")
	}
	for _, zone := range []string{aliceDomain, "example.com"} {
		if _, isThere := files[zoneFile(aliceDomain, zone)]; !isThere {
			t.Errorf("the zone file of %s is gone", zone)
		}
	}
}

func TestWriteZonesRefusesADomainWhoseRecordIsAnotherAccounts(t *testing.T) {
	job := newJob(t, twoAccounts())
	writeFile(t, job.path(recordFile(bob, aliceDomain)), "")
	filesBefore := filesOf(t, job)

	err := refused(t, job, rootapi.WriteZones, aliceZones())

	if err != errDomainOfAnotherAccount {
		t.Errorf("got error %v, want %v", err, errDomainOfAnotherAccount)
	}
	checkNothingWasDone(t, job, filesBefore)
}

// A pointer is a zone name too: one that is a domain recorded under another account is refused
// whether or not that domain has a zone file, which remove_zones takes away and leaves the record.
func TestWriteZonesRefusesAPointerWhoseRecordIsAnotherAccounts(t *testing.T) {
	job := newJob(t, twoAccounts())
	writeFile(t, job.path(recordFile(bob, alicePointer)), "")
	filesBefore := filesOf(t, job)
	zones := aliceZones()
	zones.Pointers = []string{alicePointer}

	err := refused(t, job, rootapi.WriteZones, zones)

	if err != errDomainOfAnotherAccount {
		t.Errorf("got error %v, want %v", err, errDomainOfAnotherAccount)
	}
	checkNothingWasDone(t, job, filesBefore)
}

// The zones of a domain whose record names an account, or of a folder that has no record.
func TestWriteZonesRefusesAZoneNameThatHasAFileInAnotherDomainsFolder(t *testing.T) {
	for _, owner := range []string{alice, bob, ""} {
		t.Run("owner "+owner, func(t *testing.T) {
			job := newJob(t, twoAccounts())
			if owner != "" {
				writeFile(t, job.path(recordFile(owner, "other.example")), "")
			}
			writeFile(t, job.path(zoneFile("other.example", alicePointer)), "")
			filesBefore := filesOf(t, job)
			zones := aliceZones()
			zones.Pointers = []string{alicePointer}

			err := refused(t, job, rootapi.WriteZones, zones)

			if want := "The name server has the zone example.net for another domain already."; err.Error() != want {
				t.Errorf("got error %q, want %q", err, want)
			}
			checkNothingWasDone(t, job, filesBefore)
		})
	}
}

func TestWriteZonesRefusesAZoneUnderOrAboveTheZoneOfAnotherAccount(t *testing.T) {
	tests := []struct {
		about       string
		owner       string // of the folder other.example; "" for none
		otherZone   string
		wantRefused bool
	}{
		{"under a zone of another account", bob, "org", true},
		{"above a zone of another account", bob, "shop." + aliceDomain, true},
		{"under a pointer's zone of another account", bob, "net", true},
		{"above a pointer's zone of another account", bob, "mail." + alicePointer, true},
		{"under a zone of a folder without a record", "", "org", true},
		{"above a zone of a folder without a record", "", "shop." + aliceDomain, true},
		{"under a zone of the same account", alice, "org", false},
		{"above a zone of the same account", alice, "shop." + aliceDomain, false},
		{"beside a zone of another account that only ends like it", bob, "xexample.org", false},
		{"beside a zone of another account that only begins like it", bob, aliceDomain + "x.example", false},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job := newJob(t, twoAccounts())
			if test.owner != "" {
				writeFile(t, job.path(recordFile(test.owner, "other.example")), "")
			}
			writeFile(t, job.path(zoneFile("other.example", test.otherZone)), "")
			filesBefore := filesOf(t, job)
			zones := aliceZones()
			zones.Pointers = []string{alicePointer}

			_, err := operate(job, requestFor(t, rootapi.WriteZones, zones))

			if !test.wantRefused {
				if err != nil {
					t.Errorf("got error %v, want none", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "lies under or above the zone "+test.otherZone+", which is not this account's.") {
				t.Errorf("got error %v, want one that names the zone %s", err, test.otherZone)
			}
			checkNothingWasDone(t, job, filesBefore)
		})
	}
}

func TestRemoveZonesStagesTheRemovalOfEveryZoneFileOfTheDomain(t *testing.T) {
	job := newJob(t, twoAccounts())
	zones := aliceZones()
	zones.Pointers = []string{alicePointer}
	ask(t, job, rootapi.WriteZones, zones)
	ask(t, job, rootapi.ReloadNameServer, rootapi.NoFields{})
	// remove_site has removed the record already when a domain is deleted.
	ask(t, job, rootapi.RemoveSite, rootapi.DomainFields{Username: alice, Domain: aliceDomain})

	ask(t, job, rootapi.RemoveZones, rootapi.DomainFields{Username: alice, Domain: aliceDomain})

	if want := []string{
		zoneFile(aliceDomain, alicePointer) + keptPreviousSuffix,
		zoneFile(aliceDomain, aliceDomain) + keptPreviousSuffix,
	}; !reflect.DeepEqual(filesIn(t, job, zonesFolderOf(aliceDomain)), want) {
		t.Errorf("the domain's folder holds %q, want only what was kept: %q", filesIn(t, job, zonesFolderOf(aliceDomain)), want)
	}
}

func TestRemoveZonesIsFineWhenNothingIsThere(t *testing.T) {
	job := newJob(t, &fakeSystem{})
	filesBefore := filesOf(t, job)

	ask(t, job, rootapi.RemoveZones, rootapi.DomainFields{Username: alice, Domain: aliceDomain})

	checkNothingWasDone(t, job, filesBefore)
}

func TestRemoveZonesRefusesADomainWhoseRecordIsAnotherAccounts(t *testing.T) {
	job := newJob(t, twoAccounts())
	ask(t, job, rootapi.WriteZones, aliceZones())
	filesBefore := filesOf(t, job)

	err := refused(t, job, rootapi.RemoveZones, rootapi.DomainFields{Username: bob, Domain: aliceDomain})

	if err != errDomainOfAnotherAccount {
		t.Errorf("got error %v, want %v", err, errDomainOfAnotherAccount)
	}
	checkNothingWasDone(t, job, filesBefore)
}

// filesIn returns the names of the files under a folder of the stand-in machine, in order.
func filesIn(t *testing.T, job *job, folder string) []string {
	t.Helper()
	var names []string
	for name, file := range filesOf(t, job) {
		if strings.HasPrefix(name, folder+"/") && strings.HasPrefix(file, "file: ") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// Zone rule 6: a name that fits under the domain can be too long under a longer pointer.
func TestWriteZonesRefusesANameTooLongUnderAPointer(t *testing.T) {
	job := newJob(t, twoAccounts())
	filesBefore := filesOf(t, job)
	label := strings.Repeat("x", 63)
	// 253 bytes with ".example.org".
	name := label + "." + label + "." + label + "." + strings.Repeat("y", 49)
	zones := zonesWith(append(newZoneRecords("ns1.elsewhere.example", "ns2.elsewhere.example"), rootapi.ZoneRecord{Name: name, Type: "A", Value: address}))
	zones.Pointers = []string{alicePointer, "longer-pointer.example"}

	err := refused(t, job, rootapi.WriteZones, zones)

	if want := name + " is too long under the pointer longer-pointer.example."; err.Error() != want {
		t.Errorf("got error %q, want %q", err, want)
	}
	checkNothingWasDone(t, job, filesBefore)
}
