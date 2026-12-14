package rootservice

import (
	"encoding/pem"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

// mismatchedPairFile is a pair file whose key is not the certificate's: configtest passes it, and
// the reload after that stops the web server.
func mismatchedPairFile(t *testing.T, name string) string {
	t.Helper()
	keyBlock, _ := pem.Decode(selfSignedPairFile(t, name, time.Now()))
	_, certificateBlocks := pem.Decode(selfSignedPairFile(t, name, time.Now()))
	return string(pem.EncodeToMemory(keyBlock)) + string(certificateBlocks)
}

// loadSitesOn443 is a machine with mod_ssl and the server's pair on which alice's domain serves a
// pair of its own and bob's the server's, both loaded by the web server.
func loadSitesOn443(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	system := twoAccounts()
	job := newJob(t, system)
	writeFile(t, job.path(modSSLFile), "")
	writeFile(t, job.path(serverPairFile), string(selfSignedPairFile(t, serverHostname, time.Now())))
	writeFile(t, job.path(sitePairFile(aliceDomain)), string(selfSignedPairFile(t, aliceDomain, time.Now())))
	alicesSite := aliceSite()
	alicesSite.SSL, alicesSite.Certificate = true, rootapi.CertificateOwn
	ask(t, job, rootapi.WriteSite, alicesSite)
	ask(t, job, rootapi.WriteSite, rootapi.SiteFields{Username: bob, Domain: bobDomain, Address: address, SSL: true, Certificate: rootapi.CertificateServer})
	ask(t, job, rootapi.WriteDefaultSites, rootapi.DefaultSitesFields{Addresses: []string{address}})
	ask(t, job, rootapi.ReloadWebServer, rootapi.NoFields{})
	system.commands = nil
	return job, system
}

// Rule: reload_web_server first loads every pair the panel's site files and its default-sites
// file name. One that does not load counts as a failed test: every staged file is put back,
// nothing is run, and the output names the domain.
func TestReloadWebServerRefusesAPairThatDoesNotLoad(t *testing.T) {
	tests := []struct {
		about      string
		pairFile   string
		wantOutput string
	}{
		{"a domain's own pair", sitePairFile(aliceDomain), "the certificate of example.org does not load"},
		{"the server's pair", serverPairFile, "the server's certificate does not load"},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, system := loadSitesOn443(t)
			loaded := filesOf(t, job)
			suspended := aliceSite()
			suspended.SSL, suspended.Certificate, suspended.Suspended = true, rootapi.CertificateOwn, true
			ask(t, job, rootapi.WriteSite, suspended)
			ask(t, job, rootapi.WriteSite, rootapi.SiteFields{Username: alice, Domain: "new.example", Address: address, Certificate: rootapi.CertificateServer})
			writeFile(t, job.path(test.pairFile), mismatchedPairFile(t, aliceDomain))
			job.output = nil

			err := refused(t, job, rootapi.ReloadWebServer, rootapi.NoFields{})

			if err.Error() != "the web server did not accept its configuration; every file was put back" {
				t.Errorf("got error %q, want that of a failed test", err)
			}
			if !slices.ContainsFunc(job.output, func(line string) bool { return strings.HasPrefix(line, test.wantOutput) }) {
				t.Errorf("output %q does not say %q", job.output, test.wantOutput)
			}
			if commands := system.commandsRun(); len(commands) != 0 {
				t.Errorf("ran %q, want neither the test nor the reload", commands)
			}
			after := filesOf(t, job)
			for _, file := range []string{siteFile(aliceDomain), siteFile("new.example"), "/etc/apache2/sites-enabled/panel-new.example.conf"} {
				if after[file] != loaded[file] {
					t.Errorf("%s is %q, want it as it was loaded: %q", file, after[file], loaded[file])
				}
			}
			if kept := keptFilesOf(t, job); len(kept) != 0 {
				t.Errorf("still kept: %q", kept)
			}
		})
	}
}

// A pair that no site file names is not the web server's to load, and is not looked at: alice's
// site no longer names hers, and bob's never named one of its own.
func TestReloadWebServerLooksOnlyAtThePairsTheSiteFilesName(t *testing.T) {
	job, system := loadSitesOn443(t)
	withoutSSL := aliceSite()
	withoutSSL.Certificate = rootapi.CertificateOwn
	ask(t, job, rootapi.WriteSite, withoutSSL)
	for _, domain := range []string{aliceDomain, bobDomain} {
		writeFile(t, job.path(sitePairFile(domain)), mismatchedPairFile(t, domain))
	}

	ask(t, job, rootapi.ReloadWebServer, rootapi.NoFields{})

	if commands := system.commandsRun(); len(commands) != 2 || !slices.Equal(commands[0], apacheTest) || !slices.Equal(commands[1], apacheReload) {
		t.Errorf("ran %q, want the test and then the reload", commands)
	}
}

// Rule: with mod_ssl the default sites get a twin on port 443 that serves the server's pair, and
// write_default_sites answers "missing" while that pair is not there.
func TestWriteDefaultSitesServesTheServersPairOn443(t *testing.T) {
	job := newJob(t, &fakeSystem{})
	writeFile(t, job.path(modSSLFile), "")
	filesBefore := filesOf(t, job)

	err := refused(t, job, rootapi.WriteDefaultSites, rootapi.DefaultSitesFields{Addresses: []string{address}})

	if err.Error() != "missing: the server's pair is not there" {
		t.Errorf("got error %q, want missing", err)
	}
	checkNothingWasDone(t, job, filesBefore)

	writeFile(t, job.path(serverPairFile), string(selfSignedPairFile(t, serverHostname, time.Now())))
	ask(t, job, rootapi.WriteDefaultSites, rootapi.DefaultSitesFields{Addresses: []string{address}})
	content := readFile(t, job.path(sitesAvailableFolder+"/"+defaultSitesFileName))
	if sites := strings.Count(content, ":443>"); sites != 2 {
		t.Errorf("the file has %d sites on port 443, want one for all addresses and one for the address", sites)
	}
	if pairs := strings.Count(content, "SSLCertificateFile "+serverPairFile+"\n"); pairs != 2 {
		t.Errorf("the server's pair is named %d times, want once per site on port 443", pairs)
	}
}
