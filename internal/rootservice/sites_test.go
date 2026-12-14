package rootservice

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

func TestWriteSiteMakesEverythingTheFileNames(t *testing.T) {
	system := twoAccounts()
	job := newJob(t, system)
	site := fullSite()

	ask(t, job, rootapi.WriteSite, site)

	want, _ := siteFileContent(site, "", httpsRedirect{})
	if content := readFile(t, job.path(siteFile(aliceDomain))); content != string(want) {
		t.Errorf("the site file is not what the template makes:\n%s", content)
	}
	files := filesOf(t, job)
	wantFiles := map[string]string{
		"/etc/apache2/sites-enabled/panel-example.org.conf": "link to ../sites-available/panel-example.org.conf",
		"/etc/server-panel/sites/alice1/example.org":        "file: ",
		"/var/log/server-panel/sites/example.org":           "folder",
		"/etc/server-panel/htpasswd/example.org/7":          "file: ",
		"/etc/server-panel/htpasswd/example.org/12":         "file: ",
		// What the file was before, until the web server has tested the new one.
		"/etc/apache2/sites-available/panel-example.org.conf.absent": "file: ",
	}
	for name, wantFile := range wantFiles {
		if files[name] != wantFile {
			t.Errorf("%s is %q, want %q", name, files[name], wantFile)
		}
	}
	wantGroups := []string{
		job.path("/var/log/server-panel/sites/example.org") + " panel",
		job.path("/etc/server-panel/htpasswd/example.org") + " www-data",
		job.path("/etc/server-panel/htpasswd/example.org/7") + " www-data",
		job.path("/etc/server-panel/htpasswd/example.org/12") + " www-data",
	}
	if !slices.Equal(system.groupsSet, wantGroups) {
		t.Errorf("set the groups %q, want %q", system.groupsSet, wantGroups)
	}
	modes := map[string]os.FileMode{
		"/var/log/server-panel/sites/example.org":             0o750,
		"/etc/server-panel/htpasswd/example.org":              0o750,
		"/etc/server-panel/htpasswd/example.org/7":            0o640,
		"/etc/apache2/sites-available/panel-example.org.conf": 0o644,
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
	if !slices.Contains(job.output, "wrote /etc/apache2/sites-available/panel-example.org.conf") {
		t.Errorf("output %q does not say that the site file was written", job.output)
	}
}

// Rule: a domain's sites are written for port 443 too when its account has SSL and the web
// server has mod_ssl, serving the server's pair or, for "own", the domain's pair, which must be
// there and load; without it the request is refused with "missing" and nothing changes.
func TestWriteSiteServesPort443WithTheChosenPair(t *testing.T) {
	tests := []struct {
		about        string
		ssl          bool
		hasModSSL    bool
		certificate  string
		ownPair      []byte
		wantPairFile string // empty: no site on port 443
	}{
		{"an account without SSL", false, true, rootapi.CertificateServer, nil, ""},
		{"a web server without mod_ssl", true, false, rootapi.CertificateServer, nil, ""},
		{"the server's certificate", true, true, rootapi.CertificateServer, nil, serverPairFile},
		{"a pair of its own", true, true, rootapi.CertificateOwn, selfSignedPairFile(t, aliceDomain, time.Now()), sitePairFile(aliceDomain)},
		{"a pair of its own, unserved without SSL", false, true, rootapi.CertificateOwn, selfSignedPairFile(t, aliceDomain, time.Now()), ""},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job := newJob(t, twoAccounts())
			if test.hasModSSL {
				writeFile(t, job.path(modSSLFile), "")
			}
			if test.ownPair != nil {
				writeFile(t, job.path(sitePairFile(aliceDomain)), string(test.ownPair))
			}
			site := aliceSite()
			site.SSL = test.ssl
			site.Certificate = test.certificate

			ask(t, job, rootapi.WriteSite, site)

			content := readFile(t, job.path(siteFile(aliceDomain)))
			want, _ := siteFileContent(site, test.wantPairFile, httpsRedirect{})
			if content != string(want) {
				t.Errorf("the site file is not what the template makes with the pair %q:\n%s", test.wantPairFile, content)
			}
			if isOn443 := strings.Contains(content, ":443>"); isOn443 != (test.wantPairFile != "") {
				t.Errorf("has a site on port 443: %v, want %v", isOn443, test.wantPairFile != "")
			}
		})
	}
}

// Rule: with the redirect to https, write_site sends to https only the names of the domain's own
// site and its subdomains that the stored pair covers, worked out from the pair file whatever
// panel-web sent, and says which names it left on http. It sends none while the domain is not
// served on port 443 or is suspended.
func TestWriteSiteSendsToHTTPSOnlyTheNamesThePairCovers(t *testing.T) {
	tests := []struct {
		about       string
		hasModSSL   bool
		isSuspended bool
		wantToHTTPS bool
	}{
		{"served on 443", true, false, true},
		{"a web server without mod_ssl", false, false, false},
		{"suspended", true, true, false},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job := newJob(t, twoAccounts())
			if test.hasModSSL {
				writeFile(t, job.path(modSSLFile), "")
			}
			writeFile(t, job.path(sitePairFile(aliceDomain)), string(selfSignedPairFile(t, aliceDomain, time.Now())))
			site := aliceSite()
			site.SSL, site.Certificate, site.HTTPSRedirect, site.Suspended = true, rootapi.CertificateOwn, 301, test.isSuspended
			site.Subdomains = []string{"blog"}

			ask(t, job, rootapi.WriteSite, site)

			content := readFile(t, job.path(siteFile(aliceDomain)))
			tlsPairFile, toHTTPS := "", httpsRedirect{}
			if test.hasModSSL {
				tlsPairFile = sitePairFile(aliceDomain)
			}
			if test.wantToHTTPS {
				toHTTPS = httpsRedirect{Code: 301, covers: func(name string) bool { return name == aliceDomain }}
			}
			want, _ := siteFileContent(site, tlsPairFile, toHTTPS)
			if content != string(want) {
				t.Errorf("the site file is not what the template makes with the redirect %+v:\n%s", toHTTPS, content)
			}
			saysLeft := slices.Contains(job.output, "left on http, since the certificate does not cover them: www.example.org, blog.example.org")
			if saysLeft != test.wantToHTTPS {
				t.Errorf("output %q names the names left on http: %v, want %v", job.output, saysLeft, test.wantToHTTPS)
			}
		})
	}
}

// Rule: write_site takes the redirect to https only with SSL and a pair of the domain's own.
func TestWriteSiteRefusesTheRedirectToHTTPSWithoutSSLOrAnOwnPair(t *testing.T) {
	for _, ssl := range []bool{false, true} {
		for _, certificate := range []string{rootapi.CertificateServer, rootapi.CertificateOwn} {
			if ssl && certificate == rootapi.CertificateOwn {
				continue
			}
			job := newJob(t, twoAccounts())
			writeFile(t, job.path(modSSLFile), "")
			writeFile(t, job.path(sitePairFile(aliceDomain)), string(selfSignedPairFile(t, aliceDomain, time.Now())))
			filesBefore := filesOf(t, job)
			site := aliceSite()
			site.SSL, site.Certificate, site.HTTPSRedirect = ssl, certificate, 301

			err := refused(t, job, rootapi.WriteSite, site)

			if err.Error() != "The redirect to https needs SSL and a certificate of the domain's own." {
				t.Errorf("with SSL %v and the certificate %s: got error %q", ssl, certificate, err)
			}
			checkNothingWasDone(t, job, filesBefore)
		}
	}
}

func TestWriteSiteRefusesAPairOfItsOwnThatDoesNotLoad(t *testing.T) {
	tests := []struct {
		about    string
		isThere  bool
		pairFile string
	}{
		{"no pair", false, ""},
		{"an empty file", true, ""},
		{"a key that does not fit", true, mismatchedPairFile(t, aliceDomain)},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job := newJob(t, twoAccounts())
			writeFile(t, job.path(modSSLFile), "")
			if test.isThere {
				writeFile(t, job.path(sitePairFile(aliceDomain)), test.pairFile)
			}
			filesBefore := filesOf(t, job)
			site := aliceSite()
			site.SSL = true
			site.Certificate = rootapi.CertificateOwn

			err := refused(t, job, rootapi.WriteSite, site)

			if err.Error() != "missing: the domain has no pair of its own that loads" {
				t.Errorf("got error %q, want missing", err)
			}
			checkNothingWasDone(t, job, filesBefore)
		})
	}
}

func TestWriteSiteKeepsThePasswordsOfFoldersThatStayProtected(t *testing.T) {
	job := newJob(t, twoAccounts())
	site := aliceSite()
	site.Protected = []rootapi.ProtectedFolder{{Number: 1, Path: "members", Prompt: "Members"}, {Number: 2, Path: "staff", Prompt: "Staff"}}
	ask(t, job, rootapi.WriteSite, site)
	writeFile(t, job.path(passwordFile(aliceDomain, 1)), "anna:$2y$10$hash\n")
	writeFile(t, job.path(passwordFile(aliceDomain, 2)), "ben:$2y$10$hash\n")

	site.Protected = []rootapi.ProtectedFolder{{Number: 1, Path: "members", Prompt: "Members"}, {Number: 3, Path: "board", Prompt: "Board"}}
	ask(t, job, rootapi.WriteSite, site)

	if content := readFile(t, job.path(passwordFile(aliceDomain, 1))); content != "anna:$2y$10$hash\n" {
		t.Errorf("the password file of the folder that stays holds %q, want its user", content)
	}
	if content := readFile(t, job.path(passwordFile(aliceDomain, 3))); content != "" {
		t.Errorf("the password file of the new folder holds %q, want it empty", content)
	}
	if _, err := os.Lstat(job.path(passwordFile(aliceDomain, 2))); err == nil {
		t.Error("the password file of the folder that is no longer protected is still there")
	}
}

// A name is answered by one site only, whatever the web part checked: write_site reads the site
// files the root service wrote itself.
func TestWriteSiteRefusesANameAnotherSiteFileAnswersOn(t *testing.T) {
	// Beside alice's example.org: bob's domain with a subdomain, an alias pointer and two
	// redirecting pointers, a second domain of alice herself, and a file with one name more.
	// Bob's file and alice's own are written for port 443 too, so each of their names stands
	// in them twice.
	writeOtherSites := func(job *job) {
		ask(t, job, rootapi.WriteSite, rootapi.SiteFields{
			Username: bob, Domain: bobDomain, Address: address, Subdomains: []string{"shop"},
			Pointers: []rootapi.Pointer{
				{Name: "bob-alias.example", Alias: true}, {Name: "bob-redirect.example"}, {Name: "taken." + aliceDomain},
			},
			SSL: true, Certificate: rootapi.CertificateServer,
		})
		ask(t, job, rootapi.WriteSite, rootapi.SiteFields{
			Username: alice, Domain: "second.example", Address: address, Subdomains: []string{"blog"},
			Certificate: rootapi.CertificateServer,
		})
		writeFile(t, job.path(siteFile("third.example")), "    ServerName third.example\n    ServerAlias www.third.example www.only-www.example\n")
	}
	pointer := func(name string, isAlias bool) func(*rootapi.SiteFields) {
		return func(site *rootapi.SiteFields) {
			site.Pointers = append(site.Pointers, rootapi.Pointer{Name: name, Alias: isAlias})
		}
	}
	tests := []struct {
		about       string
		change      func(site *rootapi.SiteFields)
		wantRefused bool
	}{
		{"an alias pointer that is another account's domain", pointer(bobDomain, true), true},
		{"a redirecting pointer that is another account's domain", pointer(bobDomain, false), true},
		{"a pointer that is another account's alias pointer", pointer("bob-alias.example", true), true},
		{"a pointer that is another account's redirecting pointer", pointer("bob-redirect.example", false), true},
		{"a pointer that is another account's subdomain", pointer("shop."+bobDomain, true), true},
		{"a pointer whose www form alone stands in another file", pointer("only-www.example", true), true},
		{"a redirecting pointer whose www form alone stands in another file", pointer("only-www.example", false), true},
		{"a subdomain whose name is another account's pointer", func(site *rootapi.SiteFields) {
			site.Subdomains = append(site.Subdomains, "taken")
		}, true},
		{"a domain that is another account's pointer", func(site *rootapi.SiteFields) {
			site.Domain = "bob-alias.example"
		}, true},
		{"a pointer that is another domain of the same account", pointer("second.example", true), true},
		{"a pointer that is a subdomain of the same account's other domain", pointer("blog.second.example", false), true},
		{"the names the domain's own file answers on, written again", func(site *rootapi.SiteFields) {
			site.Suspended = true
		}, false},
		{"a pointer under another account's domain, which is another name for the web server", pointer("deeper.shop."+bobDomain, true), false},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job := newJob(t, twoAccounts())
			writeFile(t, job.path(modSSLFile), "")
			writeOtherSites(job)
			site := aliceSite()
			site.SSL = true
			site.Subdomains = []string{"blog"}
			site.Pointers = []rootapi.Pointer{{Name: "example.net", Alias: true}}
			ask(t, job, rootapi.WriteSite, site)
			filesBefore := filesOf(t, job)

			test.change(&site)
			_, err := operate(job, requestFor(t, rootapi.WriteSite, site))
			if !test.wantRefused {
				if err != nil {
					t.Errorf("got error %v, want none", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "Another site answers on this name") {
				t.Fatalf("got error %v, want the refusal of the name", err)
			}
			if filesAfter := filesOf(t, job); !reflect.DeepEqual(filesAfter, filesBefore) {
				t.Errorf("the files changed:\nbefore: %q\nafter:  %q", filesBefore, filesAfter)
			}
		})
	}
}

// The records are the root service's own: a domain that has one under a username is no other
// account's to write, to remove or to work on in a home folder, whatever the request says.
func TestOperationsRefuseADomainWithARecordUnderAnotherUsername(t *testing.T) {
	bobsPool := alicePool()
	bobsPool.Username = bob
	bobsSite := aliceSite()
	bobsSite.Username = bob
	bobsDomain := rootapi.DomainFields{Username: bob, Domain: aliceDomain}
	bobsErrorPage := rootapi.ErrorPageFields{Username: bob, Domain: aliceDomain, Code: 404}
	tests := []struct {
		operation rootapi.Operation
		fields    any
	}{
		{rootapi.WriteSite, bobsSite},
		{rootapi.WritePHPPool, bobsPool},
		{rootapi.RemoveSite, bobsDomain},
		{rootapi.MakeSiteFolders, bobsDomain},
		{rootapi.RemoveSiteFolders, bobsDomain},
		{rootapi.MakeSubdomainFolder, rootapi.SubdomainFields{Username: bob, Domain: aliceDomain, Label: "blog"}},
		{rootapi.RemoveSubdomainFolder, rootapi.SubdomainFields{Username: bob, Domain: aliceDomain, Label: "blog"}},
		{rootapi.ListFolders, rootapi.FolderFields{Username: bob, Domain: aliceDomain}},
		{rootapi.ReadErrorPages, bobsDomain},
		{rootapi.ReadErrorPage, bobsErrorPage},
		{rootapi.WriteErrorPage, rootapi.ErrorPageTextFields{Username: bob, Domain: aliceDomain, Code: 404, Text: "Not here.\n"}},
		{rootapi.RemoveErrorPage, bobsErrorPage},
		{rootapi.SetDirectoryUser, rootapi.DirectoryUserFields{Username: bob, Domain: aliceDomain, Number: 1, Name: "anna", Password: "correct horse"}},
		{rootapi.RemoveDirectoryUsers, rootapi.DirectoryUsersFields{Username: bob, Domain: aliceDomain, Number: 1, Names: []string{"anna"}}},
	}
	for _, test := range tests {
		t.Run(string(test.operation), func(t *testing.T) {
			system := twoAccounts()
			job := newJob(t, system)
			site := aliceSite()
			site.Protected = []rootapi.ProtectedFolder{{Number: 1, Path: "members", Prompt: "Members"}}
			ask(t, job, rootapi.WriteSite, site)
			ask(t, job, rootapi.WritePHPPool, alicePool())
			filesBefore := filesOf(t, job)

			err := refused(t, job, test.operation, test.fields)
			if err.Error() != "that domain belongs to another account" {
				t.Errorf("got error %q, want the refusal for the other account's domain", err)
			}
			if filesAfter := filesOf(t, job); !reflect.DeepEqual(filesAfter, filesBefore) {
				t.Errorf("the files changed:\nbefore: %q\nafter:  %q", filesBefore, filesAfter)
			}
			if commands, tasks := system.commandsRun(), system.tasksGiven(); len(commands) != 0 || len(tasks) != 0 {
				t.Errorf("ran %q and gave the account work %+v, want neither", commands, tasks)
			}
		})
	}
}

func TestWritePHPPoolWritesTheRecordAndStagesThePool(t *testing.T) {
	job := newJob(t, twoAccounts())

	ask(t, job, rootapi.WritePHPPool, alicePool())

	want, _ := poolFileContent(alicePool())
	files := filesOf(t, job)
	wantFiles := map[string]string{
		"/etc/php/8.5/fpm/pool.d/panel-example.org.conf":        "file: " + string(want),
		"/etc/php/8.5/fpm/pool.d/panel-example.org.conf.absent": "file: ",
		"/etc/server-panel/sites/alice1/example.org":            "file: ",
	}
	for name, wantFile := range wantFiles {
		if files[name] != wantFile {
			t.Errorf("%s is %q, want %q", name, files[name], wantFile)
		}
	}
}

func TestRemoveSiteRemovesEverythingOfTheDomainOutsideTheHome(t *testing.T) {
	job := newJob(t, twoAccounts())
	untouched := filesOf(t, job)
	ask(t, job, rootapi.WriteSite, fullSite())
	ask(t, job, rootapi.WritePHPPool, alicePool())
	writeFile(t, job.path(siteLogsFolderOf(aliceDomain)+"/access.log"), "a visit\n")
	// The site was loaded: nothing is kept from before it.
	ask(t, job, rootapi.ReloadWebServer, rootapi.NoFields{})
	ask(t, job, rootapi.ReloadPHP, rootapi.NoFields{})

	ask(t, job, rootapi.RemoveSite, rootapi.DomainFields{Username: alice, Domain: aliceDomain})

	files := filesOf(t, job)
	for _, kept := range []string{
		"/etc/apache2/sites-available/panel-example.org.conf.previous",
		"/etc/php/8.5/fpm/pool.d/panel-example.org.conf.previous",
	} {
		if !strings.HasPrefix(files[kept], "file: ") {
			t.Errorf("%s is not kept for a failed test", kept)
		}
		delete(files, kept)
	}
	if !reflect.DeepEqual(files, untouched) {
		t.Errorf("after the removal the machine has %q, want it as before the site: %q", files, untouched)
	}

	// Asked again, as after a delete that stopped half-way: nothing is there and that is fine.
	job.output = nil
	ask(t, job, rootapi.RemoveSite, rootapi.DomainFields{Username: alice, Domain: aliceDomain})
	if len(job.output) != 0 {
		t.Errorf("a removal with nothing to remove says %q, want nothing", job.output)
	}
}

// A user taken out of the panel's group by hand is no panel account any more: remove_site
// refuses it as every other operation does, and its site stays.
func TestRemoveSiteRefusesAUserThatIsNoPanelAccountAnyMore(t *testing.T) {
	job := newJob(t, &fakeSystem{groupsOf: map[string][]string{alice: {alice}}})
	writeFile(t, job.path(recordFile(alice, aliceDomain)), "")
	writeFile(t, job.path(siteFile(aliceDomain)), "a site\n")
	filesBefore := filesOf(t, job)

	if err := refused(t, job, rootapi.RemoveSite, rootapi.DomainFields{Username: alice, Domain: aliceDomain}); err != errNotMadeByPanel {
		t.Errorf("got error %q, want the refusal of a user the panel did not make", err)
	}
	if filesAfter := filesOf(t, job); !reflect.DeepEqual(filesAfter, filesBefore) {
		t.Errorf("the files changed:\nbefore: %q\nafter:  %q", filesBefore, filesAfter)
	}
}

func TestWriteDefaultSitesStagesTheFileAndMakesItsLink(t *testing.T) {
	job := newJob(t, &fakeSystem{})

	ask(t, job, rootapi.WriteDefaultSites, rootapi.DefaultSitesFields{Addresses: []string{address}})

	files := filesOf(t, job)
	if link := files["/etc/apache2/sites-enabled/000-panel-default.conf"]; link != "link to ../sites-available/000-panel-default.conf" {
		t.Errorf("the link of the default sites is %q", link)
	}
	if kept := files["/etc/apache2/sites-available/000-panel-default.conf.absent"]; kept != "file: " {
		t.Errorf("what the default sites were before is kept as %q, want an empty file", kept)
	}
	if sites := strings.Count(files["/etc/apache2/sites-available/000-panel-default.conf"], "<VirtualHost "); sites != 2 {
		t.Errorf("the file has %d sites, want one for all addresses and one for the address", sites)
	}

	// No address at all: the one site for all addresses stays.
	ask(t, job, rootapi.WriteDefaultSites, rootapi.DefaultSitesFields{})
	if sites := strings.Count(readFile(t, job.path(sitesAvailableFolder+"/"+defaultSitesFileName)), "<VirtualHost "); sites != 1 {
		t.Errorf("the file has %d sites, want the one for all addresses", sites)
	}
}

func TestWriteLogRotationRewritesTheFile(t *testing.T) {
	job := newJob(t, &fakeSystem{})
	for _, keep := range []int{0, 99} {
		ask(t, job, rootapi.WriteLogRotation, rootapi.LogRotationFields{Keep: keep})
	}
	if content := readFile(t, job.path(logRotationFile)); !strings.Contains(content, "    rotate 99\n") {
		t.Errorf("the file does not keep 99 backups:\n%s", content)
	}
}
