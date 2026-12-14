package rootservice

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json/v2"
	"encoding/pem"
	"io/fs"
	"math/big"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/certrules"
	"serverpanel/internal/rootapi"
)

const serverHostname = "server.example.net"

var (
	mailServersTryReloadCommand = []string{"/usr/bin/systemctl", "try-reload-or-restart", "exim4.service", "dovecot.service"}
	ftpServerTryReloadCommand   = []string{"/usr/bin/systemctl", "try-reload-or-restart", "proftpd.service"}
)

// certificateSystem is a machine after the install steps of the mail server and of the
// certificates, which make the folders of the mail servers' and ProFTPD's copies.
func certificateSystem(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	system := twoAccounts()
	job := newJob(t, system)
	for _, folder := range []string{mailFolder + "/tls", ftpCertificateFolder} {
		if err := os.MkdirAll(job.path(folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return job, system
}

// keepFor asks keep_server_certificate and returns what it kept.
func keepFor(t *testing.T, job *job, hostname string) rootapi.ServerCertificates {
	t.Helper()
	var kept rootapi.ServerCertificates
	if err := json.Unmarshal(ask(t, job, rootapi.KeepServerCertificate, rootapi.ServerCertificateFields{Hostname: hostname}), &kept); err != nil {
		t.Fatal(err)
	}
	return kept
}

// loadedPair loads a pair file, which must load: key and certificate in the one file.
func loadedPair(t *testing.T, job *job, file string) tls.Certificate {
	t.Helper()
	pair, err := job.loadPair(file)
	if err != nil {
		t.Fatalf("%s does not load: %v", file, err)
	}
	return pair
}

func publicKeyOf(pair tls.Certificate) *ecdsa.PublicKey {
	return pair.PrivateKey.(*ecdsa.PrivateKey).Public().(*ecdsa.PublicKey)
}

func fingerprintOf(certificate *x509.Certificate) string {
	sum := sha256.Sum256(certificate.Raw)
	return hex.EncodeToString(sum[:])
}

// selfSignedPairFile is a pair the root service would have made for the name at that moment.
func selfSignedPairFile(t *testing.T, name string, madeAt time.Time) []byte {
	t.Helper()
	content, err := newSelfSignedPair(name, madeAt)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// authoritySignedPairFile is a pair for the name signed by an authority, valid from validFrom
// until validUntil, with the authority's certificate beside it; it returns that certificate too.
func authoritySignedPairFile(t *testing.T, name string, validFrom, validUntil time.Time) (pairFile, authority []byte) {
	t.Helper()
	authorityKey, err := certrules.NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authorityTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{Organization: []string{"Test Authority"}},
		NotBefore: validFrom.Add(-time.Hour), NotAfter: validUntil.Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	authority, err = x509.CreateCertificate(rand.Reader, authorityTemplate, authorityTemplate, authorityKey.Public(), authorityKey)
	if err != nil {
		t.Fatal(err)
	}
	authorityCertificate, err := x509.ParseCertificate(authority)
	if err != nil {
		t.Fatal(err)
	}
	key, err := certrules.NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(2), DNSNames: []string{name}, NotBefore: validFrom, NotAfter: validUntil,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature,
	}
	certificate, err := x509.CreateCertificate(rand.Reader, template, authorityCertificate, key.Public(), authorityKey)
	if err != nil {
		t.Fatal(err)
	}
	pairFile, err = certrules.PairFile(key, certificate, [][]byte{authority})
	if err != nil {
		t.Fatal(err)
	}
	return pairFile, authority
}

func certificatePEM(der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// Rule: on a machine without pairs keep_server_certificate makes the store and two self-signed
// pairs for the hostname, each with a key of its own. The panel's pair is copied for panel-web
// alone and the server's pair for the mail servers and ProFTPD, each file with its mode and group
// before it is renamed into place, and each service whose files changed is reloaded. Asked again
// it changes nothing.
func TestKeepServerCertificateMakesBothPairsAndHandsThemOver(t *testing.T) {
	job, system := certificateSystem(t)

	kept := keepFor(t, job, serverHostname)

	wantModes := map[string]fs.FileMode{
		certificateStore: 0o700, certificateStore + "/server": 0o700, certificateStore + "/panel": 0o700, siteCertificatesFolder: 0o700,
		serverPairFile: 0o600, panelPairFile: 0o600, panelCopyFolder: 0o750, panelCopyFile: 0o640,
		mailKeyFile: 0o640, mailCertificateFile: 0o644, ftpPairFile: 0o600, ftpChainFile: 0o644,
	}
	for file, want := range wantModes {
		if mode := modeOf(t, job.path(file)).Perm(); mode != want {
			t.Errorf("%s has mode %v, want %v", file, mode, want)
		}
	}
	server, panel := loadedPair(t, job, serverPairFile), loadedPair(t, job, panelPairFile)
	for name, pair := range map[string]tls.Certificate{"server's": server, "panel's": panel} {
		facts, err := factsOf(pair)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(facts.Names, []string{serverHostname}) || !facts.IsSelfSigned || time.Until(pair.Leaf.NotAfter) < 360*24*time.Hour {
			t.Errorf("the %s pair is for %q until %v, self-signed %v", name, facts.Names, pair.Leaf.NotAfter, facts.IsSelfSigned)
		}
	}
	if publicKeyOf(server).Equal(publicKeyOf(panel)) {
		t.Error("the server's pair and the panel's pair have the same key")
	}
	if !kept.Server.IsNew || !kept.Panel.IsNew {
		t.Errorf("the answer says made anew: server %v, panel %v; want both", kept.Server.IsNew, kept.Panel.IsNew)
	}
	if kept.Server.Facts.Fingerprint != fingerprintOf(server.Leaf) || kept.Panel.Facts.Fingerprint != fingerprintOf(panel.Leaf) {
		t.Error("the fingerprints of the answer are not those of the store")
	}

	if copied := loadedPair(t, job, panelCopyFile); !publicKeyOf(copied).Equal(publicKeyOf(panel)) {
		t.Error("panel-web's copy does not hold the panel's key")
	}
	mailPair, err := tls.LoadX509KeyPair(job.path(mailCertificateFile), job.path(mailKeyFile))
	if err != nil {
		t.Fatal(err)
	}
	if !publicKeyOf(mailPair).Equal(publicKeyOf(server)) || !mailPair.Leaf.Equal(server.Leaf) {
		t.Error("the mail servers' copy is not the server's pair")
	}
	if ftpPair := loadedPair(t, job, ftpPairFile); !publicKeyOf(ftpPair).Equal(publicKeyOf(server)) {
		t.Error("ProFTPD's copy is not the server's pair")
	}
	if chain := readFile(t, job.path(ftpChainFile)); chain != certificatePEM(server.Leaf.Raw) {
		t.Error("the chain file of a pair without CA certificates is not the certificate itself")
	}

	wantGroups := []string{
		job.path(certificateStore) + " root", job.path(certificateStore+"/server") + " root", job.path(certificateStore+"/panel") + " root",
		job.path(siteCertificatesFolder) + " root",
		job.path(serverPairFile) + ".new root", job.path(panelPairFile) + ".new root",
		job.path(mailKeyFile) + ".new Debian-exim", job.path(mailCertificateFile) + ".new Debian-exim",
		job.path(ftpPairFile) + ".new root", job.path(ftpChainFile) + ".new root",
		job.path(panelCopyFolder) + " panel", job.path(panelCopyFile) + ".new panel",
	}
	if !slices.Equal(system.groupsSet, wantGroups) {
		t.Errorf("set the groups\n%q\nwant\n%q", system.groupsSet, wantGroups)
	}
	if commands, want := system.commandsRun(), [][]string{mailServersTryReloadCommand, ftpServerTryReloadCommand}; !slices.EqualFunc(commands, want, slices.Equal) {
		t.Errorf("ran %q, want the reloads of the mail servers and ProFTPD", commands)
	}
	checkNoNewMailFiles(t, job)

	before := filesOf(t, job)
	system.commands, system.groupsSet = nil, nil
	again := keepFor(t, job, serverHostname)
	if again.Server.IsNew || again.Panel.IsNew || again.Server.Facts.Fingerprint != kept.Server.Facts.Fingerprint {
		t.Errorf("asked again it answered %+v, want both pairs kept", again)
	}
	checkNothingWasDone(t, job, before)
}

// Rule: keep_server_certificate leaves a pair alone that covers the hostname and has not ended,
// unless it signed itself and ends within 30 days, and makes it anew, self-signed, in every other
// case; each of the two pairs on its own. A new server's pair reloads the services that serve it,
// and a new panel's pair reloads none of them.
func TestKeepServerCertificateKeepsOrMakesEachPair(t *testing.T) {
	now := time.Now()
	day := 24 * time.Hour
	tests := []struct {
		name     string
		pairFile func(t *testing.T) []byte
		wantNew  bool
	}{
		{"missing", nil, true},
		{"no pair", func(t *testing.T) []byte { return []byte("not a pair\n") }, true},
		{"self-signed for the hostname", func(t *testing.T) []byte { return selfSignedPairFile(t, serverHostname, now) }, false},
		{"self-signed for another name", func(t *testing.T) []byte { return selfSignedPairFile(t, "old.example.net", now) }, true},
		{"self-signed with 31 days left", func(t *testing.T) []byte { return selfSignedPairFile(t, serverHostname, now.Add(-334*day)) }, false},
		{"self-signed with 29 days left", func(t *testing.T) []byte { return selfSignedPairFile(t, serverHostname, now.Add(-336*day)) }, true},
		{"signed by an authority, 10 days left", func(t *testing.T) []byte {
			pairFile, _ := authoritySignedPairFile(t, serverHostname, now.Add(-80*day), now.Add(10*day))
			return pairFile
		}, false},
		{"signed by an authority, ended", func(t *testing.T) []byte {
			pairFile, _ := authoritySignedPairFile(t, serverHostname, now.Add(-91*day), now.Add(-time.Minute))
			return pairFile
		}, true},
		{"signed by an authority for another name", func(t *testing.T) []byte {
			pairFile, _ := authoritySignedPairFile(t, "old.example.net", now.Add(-day), now.Add(80*day))
			return pairFile
		}, true},
		{"signed by an authority for a wildcard that covers it", func(t *testing.T) []byte {
			pairFile, _ := authoritySignedPairFile(t, "*.example.net", now.Add(-day), now.Add(80*day))
			return pairFile
		}, false},
	}
	for _, pairOf := range []string{serverPairFile, panelPairFile} {
		otherPair := panelPairFile
		if pairOf == panelPairFile {
			otherPair = serverPairFile
		}
		for _, test := range tests {
			t.Run(pairOf+": "+test.name, func(t *testing.T) {
				job, system := certificateSystem(t)
				keepFor(t, job, serverHostname)
				otherBefore := readFile(t, job.path(otherPair))
				var stored string
				if test.pairFile == nil {
					if err := os.Remove(job.path(pairOf)); err != nil {
						t.Fatal(err)
					}
				} else {
					stored = string(test.pairFile(t))
					writeFile(t, job.path(pairOf), stored)
				}
				system.commands = nil

				kept := keepFor(t, job, serverHostname)

				isNew, isOtherNew := kept.Server.IsNew, kept.Panel.IsNew
				if pairOf == panelPairFile {
					isNew, isOtherNew = isOtherNew, isNew
				}
				if isNew != test.wantNew || isOtherNew {
					t.Errorf("made anew: this pair %v, the other %v; want %v and false", isNew, isOtherNew, test.wantNew)
				}
				pair := loadedPair(t, job, pairOf)
				if test.wantNew {
					if !slices.Equal(pair.Leaf.DNSNames, []string{serverHostname}) || time.Until(pair.Leaf.NotAfter) < 360*day {
						t.Errorf("the new pair is for %q until %v", pair.Leaf.DNSNames, pair.Leaf.NotAfter)
					}
				} else if readFile(t, job.path(pairOf)) != stored {
					t.Error("the pair was not kept as it was")
				}
				if readFile(t, job.path(otherPair)) != otherBefore {
					t.Error("the other pair changed")
				}

				// The copies follow the store, the panel's for panel-web alone.
				copyOfPair := mailKeyFile
				if pairOf == panelPairFile {
					copyOfPair = panelCopyFile
				}
				copied, err := os.ReadFile(job.path(copyOfPair))
				if err != nil {
					t.Fatal(err)
				}
				block, _ := pem.Decode(copied)
				copiedKey, err := x509.ParsePKCS8PrivateKey(block.Bytes)
				if err != nil || !copiedKey.(*ecdsa.PrivateKey).Equal(pair.PrivateKey) {
					t.Errorf("%s does not hold the key of %s", copyOfPair, pairOf)
				}
				wantCommands := [][]string{mailServersTryReloadCommand, ftpServerTryReloadCommand}
				if pairOf == panelPairFile {
					wantCommands = nil
				}
				if commands := system.commandsRun(); !slices.EqualFunc(commands, wantCommands, slices.Equal) {
					t.Errorf("ran %q, want %q", commands, wantCommands)
				}
			})
		}
	}
}

// Rule: the server's pair goes to the mail servers and ProFTPD only where their folders are, and
// a service without its folder gets no file and no reload; panel-web's folder is made when it is
// missing.
func TestTheHandOverWritesOnlyWhereTheFoldersAre(t *testing.T) {
	tests := map[string]struct {
		removed      string
		absent       []string
		wantCommands [][]string
	}{
		"no mail server": {mailFolder + "/tls", []string{mailKeyFile, mailCertificateFile}, [][]string{ftpServerTryReloadCommand}},
		"no FTP folder":  {ftpCertificateFolder, []string{ftpPairFile, ftpChainFile}, [][]string{mailServersTryReloadCommand}},
	}
	for about, test := range tests {
		t.Run(about, func(t *testing.T) {
			job, system := certificateSystem(t)
			if err := os.RemoveAll(job.path(test.removed)); err != nil {
				t.Fatal(err)
			}

			keepFor(t, job, serverHostname)

			for _, file := range test.absent {
				if isThere, _ := exists(job.path(file)); isThere {
					t.Errorf("%s was written", file)
				}
			}
			if isThere, _ := exists(job.path(test.removed)); isThere {
				t.Errorf("%s was made", test.removed)
			}
			if commands := system.commandsRun(); !slices.EqualFunc(commands, test.wantCommands, slices.Equal) {
				t.Errorf("ran %q, want %q", commands, test.wantCommands)
			}
			loadedPair(t, job, panelCopyFile)
		})
	}
}

// Rule: a pair with CA certificates is copied with them: the mail servers' certificate file holds
// the certificate and its CA certificates, ProFTPD's chain file the CA certificates alone.
func TestTheHandOverCopiesTheCACertificates(t *testing.T) {
	job, _ := certificateSystem(t)
	pairFile, authority := authoritySignedPairFile(t, serverHostname, time.Now().Add(-time.Hour), time.Now().Add(60*24*time.Hour))
	writeFile(t, job.path(serverPairFile), string(pairFile))

	kept := keepFor(t, job, serverHostname)

	if kept.Server.IsNew || kept.Server.Facts.AuthorityCount != 1 || kept.Server.Facts.IssuedBy != "Test Authority" {
		t.Errorf("the server's pair is answered as %+v", kept.Server)
	}
	server := loadedPair(t, job, serverPairFile)
	if certificates := readFile(t, job.path(mailCertificateFile)); certificates != certificatePEM(server.Leaf.Raw)+certificatePEM(authority) {
		t.Error("the mail servers' certificate file is not the certificate and its CA certificate")
	}
	if chain := readFile(t, job.path(ftpChainFile)); chain != certificatePEM(authority) {
		t.Error("ProFTPD's chain file is not the CA certificate")
	}
	if ftpPair := readFile(t, job.path(ftpPairFile)); ftpPair != string(pairFile) {
		t.Error("ProFTPD's pair file is not the pair as stored")
	}
}

// Rule: without a hostname both pairs are for default.invalid; a new hostname gets two new pairs
// that name it alone.
func TestKeepServerCertificateFollowsTheHostname(t *testing.T) {
	job, _ := certificateSystem(t)

	keepFor(t, job, "")
	for _, file := range []string{serverPairFile, panelPairFile} {
		if names := loadedPair(t, job, file).Leaf.DNSNames; !slices.Equal(names, []string{"default.invalid"}) {
			t.Errorf("without a hostname %s is for %q", file, names)
		}
	}

	keepFor(t, job, serverHostname)
	kept := keepFor(t, job, "web-01.example.net")

	if !kept.Server.IsNew || !kept.Panel.IsNew {
		t.Error("a new hostname kept a pair for the old one")
	}
	for _, file := range []string{serverPairFile, panelPairFile, panelCopyFile, ftpPairFile} {
		if names := loadedPair(t, job, file).Leaf.DNSNames; !slices.Equal(names, []string{"web-01.example.net"}) {
			t.Errorf("after the new hostname %s is for %q", file, names)
		}
	}
}

func TestKeepServerCertificateRefusesAHostnameThatBreaksTheRule(t *testing.T) {
	refused := []string{"localhost", "Server.example.net", "server.example.net.", "203.0.113.10", "-server.example.net",
		"server.example.net\n", "server example.net", "../server.example.net", strings.Repeat("a.", 127) + "net"}
	for _, hostname := range refused {
		job, _ := certificateSystem(t)
		before := filesOf(t, job)

		wantCode(t, job, rootapi.KeepServerCertificate, rootapi.ServerCertificateFields{Hostname: hostname}, rootapi.CodeInvalid)

		checkNothingWasDone(t, job, before)
	}
}

// Rule: keep_server_certificate refuses a hostname a site file answers on, as
// request_server_certificate does, and touches nothing then.
func TestKeepServerCertificateRefusesAHostnameASiteAnswersOn(t *testing.T) {
	for _, hostname := range []string{aliceDomain, "www." + aliceDomain} {
		job, system := certificateSystem(t)
		ask(t, job, rootapi.WriteSite, aliceSite())
		system.groupsSet = nil
		before := filesOf(t, job)

		reason := wantCode(t, job, rootapi.KeepServerCertificate, rootapi.ServerCertificateFields{Hostname: hostname}, rootapi.CodeInvalid)

		if !strings.Contains(reason, "a site answers on the hostname") {
			t.Errorf("%s: refused with %q", hostname, reason)
		}
		checkNothingWasDone(t, job, before)
	}
}

// Rule: neither the answer nor the output of keep_server_certificate holds a private key or any
// part of one, nor does the log line of the operation.
func TestKeepServerCertificateAnswersNoKey(t *testing.T) {
	server, logged := newTestServer(t, twoAccounts())
	request := requestFor(t, rootapi.KeepServerCertificate, rootapi.ServerCertificateFields{Hostname: serverHostname})

	answer := server.operateOneAtATime(request)
	again := server.operateOneAtATime(request)

	if !answer.OK || !again.OK {
		t.Fatalf("got %+v and %+v", answer, again)
	}
	job := &job{fileRoot: server.fileRoot}
	var keys []string
	for _, file := range []string{serverPairFile, panelPairFile} {
		key, err := x509.MarshalPKCS8PrivateKey(loadedPair(t, job, file).PrivateKey)
		if err != nil {
			t.Fatal(err)
		}
		encoded := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))
		// A line of the key's base64 text, which no other text holds by chance.
		keys = append(keys, strings.Split(encoded, "\n")[1])
	}
	for _, text := range []string{string(mustMarshal(t, answer)), string(mustMarshal(t, again)), logged.String()} {
		if strings.Contains(text, "PRIVATE KEY") {
			t.Errorf("%q names a private key", text)
		}
		for _, key := range keys {
			if strings.Contains(text, key) {
				t.Errorf("%q holds a part of a key", text)
			}
		}
	}
}

// Rule: the sweep removes the folder of the store of every domain that has no record under any
// username and whose site file is not there or does not name its pair; it runs in every
// keep_server_certificate and when the root service starts.
func TestTheSweepRemovesTheCertificatesOfDomainsThatAreGone(t *testing.T) {
	prepare := func(t *testing.T, job *job) {
		t.Helper()
		for _, domain := range []string{"gone.example", "unnamed.example", "named.example", aliceDomain} {
			writeFile(t, job.path(sitePairFile(domain)), "a pair\n")
		}
		writeFile(t, job.path(siteFile("unnamed.example")), "    SSLCertificateFile "+serverPairFile+"\n")
		writeFile(t, job.path(siteFile("named.example")), "    SSLCertificateFile "+sitePairFile("named.example")+"\n")
		writeFile(t, job.path(recordFile(alice, aliceDomain)), "")
	}
	checkSwept := func(t *testing.T, job *job) {
		t.Helper()
		for domain, wantKept := range map[string]bool{"gone.example": false, "unnamed.example": false, "named.example": true, aliceDomain: true} {
			if isThere, _ := exists(job.path(siteCertificatesFolderOf(domain))); isThere != wantKept {
				t.Errorf("the folder of %s is there: %v, want %v", domain, isThere, wantKept)
			}
		}
	}

	t.Run("keep_server_certificate", func(t *testing.T) {
		job, _ := certificateSystem(t)
		prepare(t, job)
		keepFor(t, job, serverHostname)
		checkSwept(t, job)
	})
	t.Run("the start of the root service", func(t *testing.T) {
		server, logged := newTestServer(t, twoAccounts())
		job := &job{fileRoot: server.fileRoot}
		prepare(t, job)
		server.SweepCertificateStore()
		checkSwept(t, job)
		if !strings.Contains(logged.String(), "removed the certificates of gone.example") {
			t.Errorf("the log does not name what was removed:\n%s", logged)
		}
	})
}
