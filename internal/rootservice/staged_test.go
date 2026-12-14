package rootservice

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

var (
	apacheTest   = []string{"/usr/sbin/apache2ctl", "configtest"}
	apacheReload = []string{"/usr/bin/systemctl", "reload", "apache2.service"}
	phpTest      = []string{"/usr/sbin/php-fpm8.5", "--test"}
	phpReload    = []string{"/usr/bin/systemctl", "reload", "php8.5-fpm.service"}
)

// keptFilesOf returns the names of everything kept for putting back on the machine.
func keptFilesOf(t *testing.T, job *job) []string {
	t.Helper()
	var kept []string
	for name := range filesOf(t, job) {
		if strings.HasSuffix(name, keptPreviousSuffix) || strings.HasSuffix(name, keptAbsentSuffix) || strings.HasSuffix(name, newFileSuffix) {
			kept = append(kept, name)
		}
	}
	slices.Sort(kept)
	return kept
}

func TestStageLeavesAFileWithTheAskedContentAlone(t *testing.T) {
	job := newJob(t, twoAccounts())
	ask(t, job, rootapi.WriteSite, aliceSite())
	ask(t, job, rootapi.WritePHPPool, alicePool())
	ask(t, job, rootapi.WriteDefaultSites, rootapi.DefaultSitesFields{Addresses: []string{address}})
	ask(t, job, rootapi.ReloadWebServer, rootapi.NoFields{})
	ask(t, job, rootapi.ReloadPHP, rootapi.NoFields{})
	filesBefore := filesOf(t, job)
	job.output = nil

	ask(t, job, rootapi.WriteSite, aliceSite())
	ask(t, job, rootapi.WritePHPPool, alicePool())
	ask(t, job, rootapi.WriteDefaultSites, rootapi.DefaultSitesFields{Addresses: []string{address}})

	if filesAfter := filesOf(t, job); !reflect.DeepEqual(filesAfter, filesBefore) {
		t.Errorf("the files changed, nothing kept included:\nbefore: %q\nafter:  %q", filesBefore, filesAfter)
	}
	wantOutput := []string{
		"left /etc/apache2/sites-available/panel-example.org.conf as it is",
		"left /etc/php/8.5/fpm/pool.d/panel-example.org.conf as it is",
		"left /etc/apache2/sites-available/000-panel-default.conf as it is",
	}
	if !slices.Equal(job.output, wantOutput) {
		t.Errorf("output %q, want %q", job.output, wantOutput)
	}
}

func TestASecondWriteBeforeTheReloadKeepsWhatWasLoaded(t *testing.T) {
	job := newJob(t, twoAccounts())
	ask(t, job, rootapi.WriteSite, aliceSite())
	ask(t, job, rootapi.ReloadWebServer, rootapi.NoFields{})
	loaded := readFile(t, job.path(siteFile(aliceDomain)))

	suspended := aliceSite()
	suspended.Suspended = true
	ask(t, job, rootapi.WriteSite, suspended)
	withSubdomain := aliceSite()
	withSubdomain.Subdomains = []string{"blog"}
	ask(t, job, rootapi.WriteSite, withSubdomain)

	if kept := readFile(t, job.path(siteFile(aliceDomain)+keptPreviousSuffix)); kept != loaded {
		t.Errorf("kept for putting back:\n%s\nwant what the web server loaded:\n%s", kept, loaded)
	}
	if want := []string{"/etc/apache2/sites-available/panel-example.org.conf.previous"}; !slices.Equal(keptFilesOf(t, job), want) {
		t.Errorf("kept %q, want %q", keptFilesOf(t, job), want)
	}
}

// changeThreeSites changes a loaded site twice, writes a new one and removes a loaded one, all
// before the next reload.
func changeThreeSites(t *testing.T, job *job) {
	t.Helper()
	changed := aliceSite()
	changed.Suspended = true
	ask(t, job, rootapi.WriteSite, changed)
	changed.Subdomains = []string{"blog"}
	ask(t, job, rootapi.WriteSite, changed)
	ask(t, job, rootapi.WriteSite, rootapi.SiteFields{Username: alice, Domain: "new.example", Address: address, Certificate: rootapi.CertificateServer})
	ask(t, job, rootapi.RemoveSite, rootapi.DomainFields{Username: bob, Domain: bobDomain})
}

func loadTwoSites(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	system := twoAccounts()
	job := newJob(t, system)
	ask(t, job, rootapi.WriteSite, aliceSite())
	ask(t, job, rootapi.WriteSite, rootapi.SiteFields{Username: bob, Domain: bobDomain, Address: address, Certificate: rootapi.CertificateServer})
	ask(t, job, rootapi.ReloadWebServer, rootapi.NoFields{})
	system.commands = nil
	return job, system
}

func TestAFailedTestOfTheWebServerPutsEveryFileBack(t *testing.T) {
	job, system := loadTwoSites(t)
	loaded := filesOf(t, job)
	changeThreeSites(t, job)
	system.commandErr = exitedWith(1)
	system.commandOutput = "AH00526: Syntax error on line 3 of /etc/apache2/sites-enabled/panel-new.example.conf:\nInvalid command\n"
	job.output = nil

	err := refused(t, job, rootapi.ReloadWebServer, rootapi.NoFields{})

	if err.Error() != "the web server did not accept its configuration; every file was put back" {
		t.Errorf("got error %q, want the one sentence that names no file", err)
	}
	if !slices.Contains(job.output, "AH00526: Syntax error on line 3 of /etc/apache2/sites-enabled/panel-new.example.conf:") {
		t.Errorf("output %q does not have the words of the test", job.output)
	}
	if commands := system.commandsRun(); len(commands) != 1 || !slices.Equal(commands[0], apacheTest) {
		t.Errorf("ran %q, want the test alone and no reload", commands)
	}
	after := filesOf(t, job)
	for _, sameAsLoaded := range []string{
		// The changed file is back, the removed one is restored with its link and log folder.
		"/etc/apache2/sites-available/panel-example.org.conf",
		"/etc/apache2/sites-enabled/panel-example.org.conf",
		"/etc/apache2/sites-available/panel-bob.example.conf",
		"/etc/apache2/sites-enabled/panel-bob.example.conf",
		"/var/log/server-panel/sites/bob.example",
		// The new one is gone with its link.
		"/etc/apache2/sites-available/panel-new.example.conf",
		"/etc/apache2/sites-enabled/panel-new.example.conf",
	} {
		if after[sameAsLoaded] != loaded[sameAsLoaded] {
			t.Errorf("%s is %q, want it as it was loaded: %q", sameAsLoaded, after[sameAsLoaded], loaded[sameAsLoaded])
		}
	}
	if kept := keptFilesOf(t, job); len(kept) != 0 {
		t.Errorf("still kept: %q", kept)
	}
	// The records are not staged: they stay empty files that claim no name.
	if after["/etc/server-panel/sites/alice1/new.example"] != "file: " {
		t.Errorf("the record of the new domain is %q, want it kept", after["/etc/server-panel/sites/alice1/new.example"])
	}
}

func TestAPassedTestOfTheWebServerDropsWhatWasKeptAndReloads(t *testing.T) {
	job, system := loadTwoSites(t)
	changeThreeSites(t, job)
	changed := filesOf(t, job)
	job.output = nil

	ask(t, job, rootapi.ReloadWebServer, rootapi.NoFields{})

	if commands := system.commandsRun(); len(commands) != 2 || !slices.Equal(commands[0], apacheTest) || !slices.Equal(commands[1], apacheReload) {
		t.Errorf("ran %q, want the test and then the reload", commands)
	}
	if kept := keptFilesOf(t, job); len(kept) != 0 {
		t.Errorf("still kept: %q", kept)
	}
	after := filesOf(t, job)
	for name, file := range changed {
		isKept := strings.HasSuffix(name, keptPreviousSuffix) || strings.HasSuffix(name, keptAbsentSuffix)
		if !isKept && after[name] != file {
			t.Errorf("%s is %q after the reload, want %q", name, after[name], file)
		}
	}
	wantOutput := []string{"the configuration of apache2.service passed its test", "reloaded apache2.service"}
	if !slices.Equal(job.output, wantOutput) {
		t.Errorf("output %q, want %q", job.output, wantOutput)
	}
}

func TestAFailedTestOfPHPPutsEveryPoolBack(t *testing.T) {
	system := twoAccounts()
	job := newJob(t, system)
	bobsPool := alicePool()
	bobsPool.Username, bobsPool.Domain = bob, bobDomain
	ask(t, job, rootapi.WritePHPPool, alicePool())
	ask(t, job, rootapi.WritePHPPool, bobsPool)
	ask(t, job, rootapi.ReloadPHP, rootapi.NoFields{})
	loaded := filesOf(t, job)
	// Ubuntu's own pool, with a name the panel never wrote: nothing of it is the panel's to touch.
	writeFile(t, job.path(poolsFolder+"/www.conf.previous"), "an admin's own copy\n")

	changed := alicePool()
	changed.MemoryMB = 512
	ask(t, job, rootapi.WritePHPPool, changed)
	newPool := alicePool()
	newPool.Domain = "new.example"
	ask(t, job, rootapi.WritePHPPool, newPool)
	ask(t, job, rootapi.RemoveSite, rootapi.DomainFields{Username: bob, Domain: bobDomain})
	system.commands = nil
	system.commandErr = exitedWith(78)
	system.commandOutput = "ERROR: [pool panel-new.example] cannot get uid for user 'alice1'\n"

	err := refused(t, job, rootapi.ReloadPHP, rootapi.NoFields{})

	if err.Error() != "PHP did not accept its configuration; every file was put back" {
		t.Errorf("got error %q, want the one sentence that names no file", err)
	}
	if commands := system.commandsRun(); len(commands) != 1 || !slices.Equal(commands[0], phpTest) {
		t.Errorf("ran %q, want the test alone and no reload", commands)
	}
	after := filesOf(t, job)
	for _, pool := range []string{"panel-example.org.conf", "panel-bob.example.conf", "panel-new.example.conf"} {
		name := poolsFolder + "/" + pool
		if after[name] != loaded[name] {
			t.Errorf("%s is %q, want it as it was loaded: %q", name, after[name], loaded[name])
		}
	}
	if want := []string{"/etc/php/8.5/fpm/pool.d/www.conf.previous"}; !slices.Equal(keptFilesOf(t, job), want) {
		t.Errorf("kept files after putting back: %q, want only the one that is not the panel's", keptFilesOf(t, job))
	}

	system.commandErr = nil
	system.commands = nil
	ask(t, job, rootapi.WritePHPPool, changed)
	ask(t, job, rootapi.ReloadPHP, rootapi.NoFields{})
	if commands := system.commandsRun(); len(commands) != 2 || !slices.Equal(commands[0], phpTest) || !slices.Equal(commands[1], phpReload) {
		t.Errorf("ran %q, want the test and then the reload", commands)
	}
	if want := []string{"/etc/php/8.5/fpm/pool.d/www.conf.previous"}; !slices.Equal(keptFilesOf(t, job), want) {
		t.Errorf("kept files after the reload: %q, want only the one that is not the panel's", keptFilesOf(t, job))
	}
}

// The test passed and its files are loaded as far as the root service can tell, so a reload
// that fails afterwards puts nothing back.
func TestAFailedReloadAfterAPassedTestIsAnErrorWithTheProgramsWords(t *testing.T) {
	job, system := loadTwoSites(t)
	changeThreeSites(t, job)
	system.commandErrs = []error{nil, exitedWith(1)}
	system.commandOutput = "Job for apache2.service failed.\n"

	err := refused(t, job, rootapi.ReloadWebServer, rootapi.NoFields{})

	if !strings.Contains(err.Error(), "exit status 1: Job for apache2.service failed.") {
		t.Errorf("got error %q, want the exit status and the program's words", err)
	}
	if kept := keptFilesOf(t, job); len(kept) != 0 {
		t.Errorf("still kept: %q", kept)
	}
}
