package rootservice

import (
	"crypto/tls"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/tlscert"
)

const mailHostname = "server.example.net"

var (
	eximTest      = []string{"/usr/sbin/exim4", "-C", "/etc/exim4/exim4.conf.new", "-bV"}
	dovecotTest   = []string{"/usr/bin/doveconf", "-c", "/etc/dovecot/server-panel/dovecot.conf.new", "-n"}
	eximReload    = []string{"/usr/bin/systemctl", "reload-or-restart", "exim4.service"}
	dovecotReload = []string{"/usr/bin/systemctl", "reload-or-restart", "dovecot.service"}
)

// mailSystem is a machine after the mail server's install step.
func mailSystem(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	system := twoAccounts()
	system.paths = []string{eximProgram, doveadmProgram}
	job := newJob(t, system)
	for _, folder := range []string{mailFolder + "/tls", mailFolder + "/domains", dovecotFolder} {
		if err := os.MkdirAll(job.path(folder), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	return job, system
}

func mailServerFields() rootapi.MailServerFields {
	return rootapi.MailServerFields{Hostname: mailHostname}
}

// mailCertificateOf loads the mail servers' pair, which must be one whose key fits.
func mailCertificateOf(t *testing.T, job *job) tls.Certificate {
	t.Helper()
	pair, err := tls.LoadX509KeyPair(job.path(mailCertificateFile), job.path(mailKeyFile))
	if err != nil {
		t.Fatal(err)
	}
	return pair
}

func checkNoNewMailFiles(t *testing.T, job *job) {
	t.Helper()
	for name := range filesOf(t, job) {
		if strings.HasSuffix(name, newFileSuffix) {
			t.Errorf("%s was left", name)
		}
	}
}

func TestWriteMailServerWritesBothConfigurationsTestsThemAndReloads(t *testing.T) {
	job, system := mailSystem(t)

	ask(t, job, rootapi.WriteMailServer, mailServerFields())

	if file := readFile(t, job.path(eximConfigurationFile)); file != string(mailserver.EximConfiguration(mailHostname)) {
		t.Errorf("Exim's configuration is\n%s\nwant the template's for %s", file, mailHostname)
	}
	if file := readFile(t, job.path(dovecotConfigurationFile)); file != string(mailserver.DovecotConfiguration()) {
		t.Errorf("Dovecot's configuration is\n%s\nwant the template's", file)
	}
	if file := readFile(t, job.path(mailHostnameFile)); file != mailHostname+"\n" {
		t.Errorf("the hostname file holds %q", file)
	}
	pair := mailCertificateOf(t, job)
	if !slices.Equal(pair.Leaf.DNSNames, []string{mailHostname}) {
		t.Errorf("the certificate is for %q, want the hostname alone", pair.Leaf.DNSNames)
	}
	wantModes := map[string]fs.FileMode{
		eximConfigurationFile: 0o644, dovecotConfigurationFile: 0o640, mailHostnameFile: 0o640, mailCertificateFile: 0o644, mailKeyFile: 0o640,
	}
	for file, want := range wantModes {
		if mode := modeOf(t, job.path(file)); mode != want {
			t.Errorf("%s has mode %v, want %v", file, mode, want)
		}
	}
	// Each group is given to the new file, before it is renamed into place.
	wantGroups := []string{
		job.path(mailKeyFile) + ".new Debian-exim",
		job.path(mailCertificateFile) + ".new Debian-exim",
		job.path(eximConfigurationFile) + ".new root",
		job.path(dovecotConfigurationFile) + ".new dovecot",
		job.path(mailHostnameFile) + ".new Debian-exim",
	}
	if !slices.Equal(system.groupsSet, wantGroups) {
		t.Errorf("set the groups\n%q\nwant\n%q", system.groupsSet, wantGroups)
	}
	if commands, want := system.commandsRun(), [][]string{eximTest, dovecotTest, eximReload, dovecotReload}; !slices.EqualFunc(commands, want, slices.Equal) {
		t.Errorf("ran %q, want both tests and then both reloads", commands)
	}
	checkNoNewMailFiles(t, job)
}

func TestWriteMailServerKeepsAPairThatStillHolds(t *testing.T) {
	job, _ := mailSystem(t)
	ask(t, job, rootapi.WriteMailServer, mailServerFields())
	certificate := readFile(t, job.path(mailCertificateFile))
	key := readFile(t, job.path(mailKeyFile))

	ask(t, job, rootapi.WriteMailServer, mailServerFields())

	if readFile(t, job.path(mailCertificateFile)) != certificate || readFile(t, job.path(mailKeyFile)) != key {
		t.Error("the pair was made again, want it kept")
	}
}

func TestWriteMailServerMakesANewPairWhenTheOldOneNoLongerHolds(t *testing.T) {
	writePair := func(t *testing.T, job *job, hostname string, madeAt time.Time) {
		t.Helper()
		certificatePEM, keyPEM, err := tlscert.NewPair([]string{hostname}, nil, madeAt)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, job.path(mailCertificateFile), string(certificatePEM))
		writeFile(t, job.path(mailKeyFile), string(keyPEM))
	}
	tests := map[string]func(t *testing.T, job *job){
		"another hostname": func(t *testing.T, job *job) {
			writePair(t, job, "old.example.net", time.Now())
		},
		"ends within 30 days": func(t *testing.T, job *job) {
			writePair(t, job, mailHostname, time.Now().Add(-340*24*time.Hour))
		},
		"no key": func(t *testing.T, job *job) {
			writePair(t, job, mailHostname, time.Now())
			if err := os.Remove(job.path(mailKeyFile)); err != nil {
				t.Fatal(err)
			}
		},
		"a key of another pair": func(t *testing.T, job *job) {
			writePair(t, job, mailHostname, time.Now())
			certificate := readFile(t, job.path(mailCertificateFile))
			writePair(t, job, mailHostname, time.Now())
			writeFile(t, job.path(mailCertificateFile), certificate)
		},
		"not a certificate": func(t *testing.T, job *job) {
			writeFile(t, job.path(mailCertificateFile), "not a certificate\n")
			writeFile(t, job.path(mailKeyFile), "not a key\n")
		},
	}
	for about, prepare := range tests {
		t.Run(about, func(t *testing.T) {
			job, _ := mailSystem(t)
			prepare(t, job)
			before := readFile(t, job.path(mailCertificateFile))

			ask(t, job, rootapi.WriteMailServer, mailServerFields())

			if readFile(t, job.path(mailCertificateFile)) == before {
				t.Fatal("the certificate was kept, want a new one")
			}
			leaf := mailCertificateOf(t, job).Leaf
			if !slices.Equal(leaf.DNSNames, []string{mailHostname}) || time.Until(leaf.NotAfter) < 360*24*time.Hour {
				t.Errorf("the new certificate is for %q until %v", leaf.DNSNames, leaf.NotAfter)
			}
		})
	}
}

func TestAFailedTestOfTheMailServerLeavesItsFilesAsTheyWere(t *testing.T) {
	tests := []struct {
		name         string
		commandErrs  []error
		output       string
		wantCommands [][]string
	}{
		{"Exim's test", []error{exitedWith(1)}, "Exim configuration error in line 42 of /etc/exim4/exim4.conf.new:\n", [][]string{eximTest}},
		{"Dovecot's test", []error{nil, exitedWith(89)}, "doveconf: Fatal: Error in configuration file /etc/dovecot/server-panel/dovecot.conf.new line 3\n", [][]string{eximTest, dovecotTest}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			job, system := mailSystem(t)
			writeFile(t, job.path(eximConfigurationFile), "the Exim configuration that runs\n")
			writeFile(t, job.path(dovecotConfigurationFile), "the Dovecot configuration that runs\n")
			writeFile(t, job.path(mailHostnameFile), "old.example.net\n")
			system.commandErrs = test.commandErrs
			system.commandOutput = test.output

			reason := wantCode(t, job, rootapi.WriteMailServer, mailServerFields(), rootapi.CodeFailed)

			if reason != errMailServerNotAccepted.Error() {
				t.Errorf("got the reason %q, want the one sentence", reason)
			}
			if !slices.Contains(job.output, strings.TrimSuffix(test.output, "\n")) {
				t.Errorf("output %q does not have the words of the test", job.output)
			}
			if commands := system.commandsRun(); !slices.EqualFunc(commands, test.wantCommands, slices.Equal) {
				t.Errorf("ran %q, want %q", commands, test.wantCommands)
			}
			wantFiles := map[string]string{
				eximConfigurationFile:    "the Exim configuration that runs\n",
				dovecotConfigurationFile: "the Dovecot configuration that runs\n",
				mailHostnameFile:         "old.example.net\n",
			}
			for file, want := range wantFiles {
				if content := readFile(t, job.path(file)); content != want {
					t.Errorf("%s holds %q, want it as it was", file, content)
				}
			}
			checkNoNewMailFiles(t, job)
		})
	}
}

func TestAFailedReloadOfTheMailServerIsAFailure(t *testing.T) {
	job, system := mailSystem(t)
	system.commandErrs = []error{nil, nil, exitedWith(1)}

	wantCode(t, job, rootapi.WriteMailServer, mailServerFields(), rootapi.CodeFailed)

	if file := readFile(t, job.path(eximConfigurationFile)); file != string(mailserver.EximConfiguration(mailHostname)) {
		t.Error("the configuration that passed its test is not in place")
	}
	if commands := system.commandsRun(); len(commands) != 3 {
		t.Errorf("ran %q, want both tests and the reload that failed", commands)
	}
}

func TestWriteMailServerRefusesAHostnameThatBreaksTheRule(t *testing.T) {
	refused := []string{"", "localhost", "Server.example.net", "server.example.net.", "203.0.113.10", "-server.example.net",
		"server.example.net\nspool_directory = /tmp", "server example.net", "server.example.net}", strings.Repeat("a.", 127) + "net"}
	for _, hostname := range refused {
		job, _ := mailSystem(t)
		before := filesOf(t, job)

		wantCode(t, job, rootapi.WriteMailServer, rootapi.MailServerFields{Hostname: hostname}, rootapi.CodeInvalid)

		checkNothingWasDone(t, job, before)
	}
}

func TestWriteMailServerWithoutTheMailServerIsUnreachable(t *testing.T) {
	tests := map[string]func(t *testing.T, job *job, system *fakeSystem){
		"no Exim":    func(t *testing.T, job *job, system *fakeSystem) { system.paths = []string{doveadmProgram} },
		"no Dovecot": func(t *testing.T, job *job, system *fakeSystem) { system.paths = []string{eximProgram} },
		"no folder for Exim": func(t *testing.T, job *job, system *fakeSystem) {
			if err := os.RemoveAll(job.path(mailFolder)); err != nil {
				t.Fatal(err)
			}
		},
		"no folder for Dovecot": func(t *testing.T, job *job, system *fakeSystem) {
			if err := os.RemoveAll(job.path(dovecotFolder)); err != nil {
				t.Fatal(err)
			}
		},
	}
	for about, remove := range tests {
		t.Run(about, func(t *testing.T) {
			job, system := mailSystem(t)
			remove(t, job, system)
			before := filesOf(t, job)

			wantCode(t, job, rootapi.WriteMailServer, mailServerFields(), rootapi.CodeUnreachable)

			checkNothingWasDone(t, job, before)
		})
	}
}
