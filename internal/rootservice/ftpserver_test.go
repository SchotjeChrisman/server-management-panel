package rootservice

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

var (
	ftpServerTest   = []string{"/usr/sbin/proftpd", "-t", "-c", "/etc/proftpd/server-panel/proftpd.conf.new"}
	ftpServerReload = []string{"/usr/bin/systemctl", "reload-or-restart", "proftpd.service"}
)

const bobAddress = "198.51.100.7"

func aliceFTPServer() rootapi.FTPServerFields {
	return rootapi.FTPServerFields{
		StallSeconds:         600,
		AnonymousUploadBytes: 10485760,
		Anonymous:            []rootapi.AnonymousFTP{{Username: alice, Domain: aliceDomain, Address: address}},
	}
}

func ftpServerFileOf(t *testing.T, job *job) string {
	t.Helper()
	return readFile(t, job.path(ftpServerFile))
}

func checkNoNewFTPServerFile(t *testing.T, job *job) {
	t.Helper()
	if _, err := os.Lstat(job.path(ftpServerFile + newFileSuffix)); err == nil {
		t.Error("the new configuration of the FTP server was left")
	}
}

func TestFTPServerFileAgainstGoldenFiles(t *testing.T) {
	twoWithUpload := aliceFTPServer()
	twoWithUpload.Anonymous = []rootapi.AnonymousFTP{
		{Username: alice, Domain: aliceDomain, Address: address, Upload: true},
		{Username: bob, Domain: bobDomain, Address: bobAddress, Upload: true},
	}
	tests := []struct {
		golden string
		fields rootapi.FTPServerFields
		hasTLS bool
	}{
		{"proftpd-without-anonymous.conf", rootapi.FTPServerFields{StallSeconds: 600, AnonymousUploadBytes: 10485760}, false},
		{"proftpd-one-without-upload.conf", aliceFTPServer(), false},
		{"proftpd-two-with-upload.conf", twoWithUpload, false},
		{"proftpd-tls.conf", aliceFTPServer(), true},
	}
	for _, test := range tests {
		t.Run(test.golden, func(t *testing.T) {
			job, system := ftpSystem(t)
			if test.hasTLS {
				prepareFTPTLS(t, job)
			}

			ask(t, job, rootapi.WriteFTPServer, test.fields)

			checkGolden(t, test.golden, []byte(ftpServerFileOf(t, job)))
			if mode := modeOf(t, job.path(ftpServerFile)); mode != 0o644 {
				t.Errorf("the configuration has mode %v, want 0644", mode)
			}
			commands := system.commandsRun()
			if len(commands) != 2 || !slices.Equal(commands[0], ftpServerTest) || !slices.Equal(commands[1], ftpServerReload) {
				t.Errorf("ran %q, want the test and then the reload", commands)
			}
			checkNoNewFTPServerFile(t, job)
		})
	}
}

// prepareFTPTLS makes what the certificates' install step leaves for the FTP server: mod_tls and
// the folder of its copy of the server's pair.
func prepareFTPTLS(t *testing.T, job *job) {
	t.Helper()
	writeFile(t, job.path(ftpTLSModule), "")
	if err := os.MkdirAll(job.path(ftpCertificateFolder), 0o700); err != nil {
		t.Fatal(err)
	}
}

// Rule: the FTP server is written with TLS, required for every session, only when it has mod_tls
// and the folder of its pair; with either missing it is written without.
func TestWriteFTPServerRequiresTLSOnlyWhenItCanServeIt(t *testing.T) {
	tests := []struct {
		about                string
		hasModule, hasFolder bool
		wantsTLS             bool
	}{
		{"mod_tls and the folder", true, true, true},
		{"no mod_tls", false, true, false},
		{"no folder", true, false, false},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, _ := ftpSystem(t)
			if test.hasModule {
				writeFile(t, job.path(ftpTLSModule), "")
			}
			if test.hasFolder {
				if err := os.MkdirAll(job.path(ftpCertificateFolder), 0o700); err != nil {
					t.Fatal(err)
				}
			}

			ask(t, job, rootapi.WriteFTPServer, aliceFTPServer())

			content := ftpServerFileOf(t, job)
			for _, line := range []string{"LoadModule mod_tls.c\n", "  TLSRequired on\n"} {
				if hasLine := strings.Contains(content, line); hasLine != test.wantsTLS {
					t.Errorf("has %q: %v, want %v", line, hasLine, test.wantsTLS)
				}
			}
		})
	}
}

func TestWriteFTPServerMakesTheAnonymousLinesMatchTheList(t *testing.T) {
	job, _ := ftpSystem(t)
	setAccountFile(t, job, aliceMainLine, bobAnonymousLine, aliceAnnaLine)

	ask(t, job, rootapi.WriteFTPServer, aliceFTPServer())

	if file, want := accountFileOf(t, job), aliceMainLine+aliceAnnaLine+aliceAnonymousLine; file != want {
		t.Errorf("the account file is\n%s\nwant\n%s", file, want)
	}

	ask(t, job, rootapi.WriteFTPServer, aliceFTPServer())
	if file, want := accountFileOf(t, job), aliceMainLine+aliceAnnaLine+aliceAnonymousLine; file != want {
		t.Errorf("written again, the account file is\n%s\nwant it the same", file)
	}

	ask(t, job, rootapi.WriteFTPServer, rootapi.FTPServerFields{StallSeconds: 600, AnonymousUploadBytes: 1})
	if file, want := accountFileOf(t, job), aliceMainLine+aliceAnnaLine; file != want {
		t.Errorf("without anonymous domains the account file is\n%s\nwant\n%s", file, want)
	}
}

func TestAFailedTestOfTheFTPServerChangesNothing(t *testing.T) {
	job, system := ftpSystem(t)
	writeFile(t, job.path(ftpServerFile), "the configuration that runs\n")
	setAccountFile(t, job, aliceMainLine, bobAnonymousLine)
	system.commandErr = exitedWith(1)
	system.commandOutput = "Fatal: unknown configuration directive 'Bogus' on line 3 of '/etc/proftpd/server-panel/proftpd.conf.new'\n"

	err := refused(t, job, rootapi.WriteFTPServer, aliceFTPServer())

	if err.Error() != errFTPServerNotAccepted.Error() {
		t.Errorf("got error %q, want the one sentence that names no file", err)
	}
	if !slices.Contains(job.output, strings.TrimSuffix(system.commandOutput, "\n")) {
		t.Errorf("output %q does not have the words of the test", job.output)
	}
	if commands := system.commandsRun(); len(commands) != 1 || !slices.Equal(commands[0], ftpServerTest) {
		t.Errorf("ran %q, want the test alone", commands)
	}
	if file := ftpServerFileOf(t, job); file != "the configuration that runs\n" {
		t.Errorf("the configuration is %q, want it as it was", file)
	}
	if file := accountFileOf(t, job); file != aliceMainLine+bobAnonymousLine {
		t.Errorf("the account file is %q, want it as it was", file)
	}
	checkNoNewFTPServerFile(t, job)
}

// The file that passed its test stays: the server loads it when it starts.
func TestAFailedReloadOfTheFTPServerKeepsTheNewFile(t *testing.T) {
	job, system := ftpSystem(t)
	writeFile(t, job.path(ftpServerFile), "the configuration that runs\n")
	system.commandErrs = []error{nil, exitedWith(1)}
	system.commandOutput = "Job for proftpd.service failed.\n"

	err := refused(t, job, rootapi.WriteFTPServer, aliceFTPServer())

	if !strings.Contains(err.Error(), "exit status 1: Job for proftpd.service failed.") {
		t.Errorf("got error %q, want the exit status and the program's words", err)
	}
	if file := ftpServerFileOf(t, job); !strings.Contains(file, "<VirtualHost 203.0.113.10>") {
		t.Errorf("the configuration is\n%s\nwant the new one", file)
	}
	if file := accountFileOf(t, job); file != aliceAnonymousLine {
		t.Errorf("the account file is %q, want the anonymous line", file)
	}
	checkNoNewFTPServerFile(t, job)
}

func TestWriteFTPServerRefuses(t *testing.T) {
	tooMany := aliceFTPServer()
	for number := range 257 {
		tooMany.Anonymous = append(tooMany.Anonymous, rootapi.AnonymousFTP{Username: alice, Domain: fmt.Sprintf("d%d.example", number), Address: address})
	}
	tooMany.Anonymous = tooMany.Anonymous[1:]
	tests := []struct {
		about  string
		change func(fields *rootapi.FTPServerFields)
	}{
		{"a stall of 0 seconds", func(fields *rootapi.FTPServerFields) { fields.StallSeconds = 0 }},
		{"a stall of 3601 seconds", func(fields *rootapi.FTPServerFields) { fields.StallSeconds = 3601 }},
		{"uploads of 0 bytes", func(fields *rootapi.FTPServerFields) { fields.AnonymousUploadBytes = 0 }},
		{"uploads of 2147483648 bytes", func(fields *rootapi.FTPServerFields) { fields.AnonymousUploadBytes = 2147483648 }},
		{"257 domains", func(fields *rootapi.FTPServerFields) { *fields = tooMany }},
		{"an address twice", func(fields *rootapi.FTPServerFields) {
			fields.Anonymous = append(fields.Anonymous, rootapi.AnonymousFTP{Username: bob, Domain: bobDomain, Address: address})
		}},
		{"a domain twice", func(fields *rootapi.FTPServerFields) {
			fields.Anonymous = append(fields.Anonymous, rootapi.AnonymousFTP{Username: alice, Domain: aliceDomain, Address: bobAddress})
		}},
		{"an account the system does not have", func(fields *rootapi.FTPServerFields) { fields.Anonymous[0].Username = "carol1" }},
		{"a username that breaks its rule", func(fields *rootapi.FTPServerFields) { fields.Anonymous[0].Username = "" }},
		{"a domain without a record", func(fields *rootapi.FTPServerFields) { fields.Anonymous[0].Domain = "missing.example" }},
		{"a domain whose record is under another username", func(fields *rootapi.FTPServerFields) { fields.Anonymous[0].Domain = bobDomain }},
		{"a domain that breaks its rule", func(fields *rootapi.FTPServerFields) { fields.Anonymous[0].Domain = "example.org>\n<Global" }},
		{"the loopback address", func(fields *rootapi.FTPServerFields) { fields.Anonymous[0].Address = "127.0.0.1" }},
		{"an address with a port", func(fields *rootapi.FTPServerFields) { fields.Anonymous[0].Address = address + ":21" }},
		{"an address with a line feed", func(fields *rootapi.FTPServerFields) { fields.Anonymous[0].Address = address + "\n" }},
		{"no address", func(fields *rootapi.FTPServerFields) { fields.Anonymous[0].Address = "" }},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, system := ftpSystem(t)
			setAccountFile(t, job, bobAnonymousLine)
			fields := aliceFTPServer()
			test.change(&fields)

			refused(t, job, rootapi.WriteFTPServer, fields)

			checkFTPUntouched(t, job, system, bobAnonymousLine)
			if _, err := os.Lstat(job.path(ftpServerFile)); err == nil {
				t.Error("the configuration was written")
			}
			checkNoNewFTPServerFile(t, job)
		})
	}
}

func TestWriteFTPServerTakesTheTimeoutSettingInFull(t *testing.T) {
	for _, seconds := range []int{1, 3600} {
		job, _ := ftpSystem(t)
		fields := aliceFTPServer()
		fields.StallSeconds = seconds

		ask(t, job, rootapi.WriteFTPServer, fields)

		if want := fmt.Sprintf("\n  TimeoutStalled %d\n", seconds); !strings.Contains(ftpServerFileOf(t, job), want) {
			t.Errorf("the configuration has no line %q", strings.TrimSpace(want))
		}
	}
}

// ftpServerFixedLines are the lines of the FTP server's configuration that hold no value.
var ftpServerFixedLines = []string{
	"# Written by the server panel. A change made by hand is overwritten.",
	"ModulePath /usr/lib/proftpd",
	"LoadModule mod_ls.c", "LoadModule mod_xfer.c", "LoadModule mod_delay.c", "LoadModule mod_vroot.c",
	`ServerName "FTP server"`, "ServerType standalone", "DefaultServer on", "DefaultAddress 127.0.0.1",
	"UseIPv6 off", "UseReverseDNS off", "ControlsEngine off", "Port 21", "User proftpd", "Group nogroup",
	"MaxInstances 100", "TimeoutIdle 1200", "TimeoutNoTransfer 600",
	"SystemLog /var/log/proftpd/proftpd.log",
	"<Global>", "  TransferLog /var/log/proftpd/xferlog",
	"  AuthOrder mod_auth_file.c",
	"  AuthUserFile /etc/proftpd/server-panel/ftpd.passwd id 1000-60000 home ^/home/",
	"  RequireValidShell off", "  VRootEngine on", "  DefaultRoot ~", "  AllowChrootSymlinks off",
	"  RootRevoke on", "  CapabilitiesEngine off", "  Umask 022 022", "  AllowOverwrite on",
	"  PassivePorts 49152 65534", "  TimeoutLogin 30", "  MaxConnectionsPerHost 10", "  MaxClients 30",
	"</Global>",
	"  Port 21",
	"    MaxClients 10",
	"    DisplayLogin welcome.msg",
	"    <Limit WRITE SITE_CHMOD SITE_CHGRP>", "      DenyAll", "    </Limit>",
	"    <Directory /incoming>", "      AllowOverwrite off", "      AllowStoreRestart off", "      DeleteAbortedStores on",
	"      <Limit READ DIRS>", "        DenyAll", "      </Limit>",
	"      <Limit STOR CWD>", "        AllowAll", "      </Limit>",
	"    </Directory>",
	"  </Anonymous>",
	"</VirtualHost>",
}

// ftpServerValueLines is every form a line with a value can have. A value sits where its rule's
// characters are allowed and nowhere else.
var ftpServerValueLines = []*regexp.Regexp{
	regexp.MustCompile(`^  TimeoutStalled [1-9][0-9]{0,3}$`),
	regexp.MustCompile(`^<VirtualHost [0-9]{1,3}(\.[0-9]{1,3}){3}>$`),
	regexp.MustCompile(`^  ServerName "[a-z0-9.-]+"$`),
	regexp.MustCompile(`^  <Anonymous /home/[a-z][a-z0-9]{3,7}/domains/[a-z0-9.-]+/public_ftp>$`),
	regexp.MustCompile(`^    User anonymous@[a-z0-9.-]+$`),
	regexp.MustCompile(`^    UserAlias (anonymous|ftp) anonymous@[a-z0-9.-]+$`),
	regexp.MustCompile(`^    StoreUniquePrefix x{250}$`),
	regexp.MustCompile(`^      MaxStoreFileSize [1-9][0-9]{0,9} B$`),
}

// nastyFTPServers are requests the rules accept whose values go as far as the rules let them.
func nastyFTPServers() map[string]rootapi.FTPServerFields {
	longLabel := strings.Repeat("a", 63) + ".example"
	mixed := rootapi.FTPServerFields{
		StallSeconds:         1,
		AnonymousUploadBytes: 2147483647,
		Anonymous: []rootapi.AnonymousFTP{
			{Username: alice, Domain: "xn--bcher-kva.example-1.org", Address: "1.0.0.1", Upload: true},
			{Username: bob, Domain: longLabel, Address: "223.255.255.254"},
			{Username: alice, Domain: "0.virtualhost.example", Address: "100.64.0.1", Upload: true},
		},
	}
	every := rootapi.FTPServerFields{StallSeconds: 3600, AnonymousUploadBytes: 1}
	for number := range 256 {
		every.Anonymous = append(every.Anonymous, rootapi.AnonymousFTP{
			Username: alice, Domain: fmt.Sprintf("d%d.example", number), Address: fmt.Sprintf("10.0.%d.%d", number/200, number%200+1), Upload: number%2 == 0,
		})
	}
	return map[string]rootapi.FTPServerFields{
		"every sign the rules allow": mixed,
		"256 domains":                every,
		"no domain":                  {StallSeconds: 3600, AnonymousUploadBytes: 1},
	}
}

func TestFTPServerFileKeepsEveryValueInItsPlace(t *testing.T) {
	for about, fields := range nastyFTPServers() {
		t.Run(about, func(t *testing.T) {
			job, _ := ftpSystem(t)
			for _, anonymous := range fields.Anonymous {
				writeFile(t, job.path(recordFile(anonymous.Username, anonymous.Domain)), "")
			}

			ask(t, job, rootapi.WriteFTPServer, fields)

			content := ftpServerFileOf(t, job)
			text, endsWithNewline := strings.CutSuffix(content, "\n")
			if !endsWithNewline {
				t.Error("the file does not end with a line feed")
			}
			for number, line := range strings.Split(text, "\n") {
				hasForm := slices.Contains(ftpServerFixedLines, line)
				for _, form := range ftpServerValueLines {
					hasForm = hasForm || form.MatchString(line)
				}
				if !hasForm {
					t.Errorf("line %d has no form a line of the FTP server's configuration can have: %q", number+1, line)
				}
			}
			uploads := 0
			for _, anonymous := range fields.Anonymous {
				if anonymous.Upload {
					uploads++
				}
			}
			for opening, want := range map[string]int{
				"<VirtualHost ": len(fields.Anonymous), "</VirtualHost>": len(fields.Anonymous),
				"<Anonymous ": len(fields.Anonymous), "</Anonymous>": len(fields.Anonymous),
				"<Directory /incoming>": uploads, "</Directory>": uploads,
				"<Global>": 1, "</Global>": 1,
			} {
				if count := strings.Count(content, opening); count != want {
					t.Errorf("the file has %s %d times, want %d", opening, count, want)
				}
			}
			if lines := strings.Count(accountFileOf(t, job), "anonymous@"); lines != len(fields.Anonymous) {
				t.Errorf("the account file has %d anonymous lines, want %d", lines, len(fields.Anonymous))
			}
		})
	}
}
