package rootservice

import (
	"fmt"
	"maps"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

type fields = map[string]any

// acceptedFields are the fields of a request of each operation that is done on the stand-in
// machine as prepareMachine leaves it. The tests below break them one member at a time.
var acceptedFields = map[rootapi.Operation]fields{
	rootapi.MakeSiteFolders:       {"username": alice, "domain": aliceDomain},
	rootapi.RemoveSiteFolders:     {"username": alice, "domain": aliceDomain},
	rootapi.MakeSubdomainFolder:   {"username": alice, "domain": aliceDomain, "label": "blog"},
	rootapi.RemoveSubdomainFolder: {"username": alice, "domain": aliceDomain, "label": "blog"},
	rootapi.WritePHPPool: {
		"username": alice, "domain": aliceDomain, "memory_mb": 256, "upload_mb": 64, "run_seconds": 60,
		"opcache": true, "show_errors": false, "extra": []fields{{"name": "max_input_vars", "value": "5000"}},
	},
	rootapi.WriteSite: {
		"username": alice, "domain": aliceDomain, "address": address, "suspended": false, "cgi": true,
		"subdomains": []string{"blog"},
		"pointers":   []fields{{"name": "example.net", "alias": true}},
		"redirects":  []fields{{"path": "/old/*", "destination": "https://elsewhere.example/$1", "code": 301}},
		"mime_types": []fields{{"type": "text/plain", "extensions": []string{"log"}}},
		"handlers":   []fields{{"handler": "cgi-script", "extensions": []string{"cgi"}}},
		"protected":  []fields{{"number": 2, "path": "members", "prompt": "Members"}},
		"ssl":        true, "certificate": rootapi.CertificateServer, "https_redirect": 0,
	},
	rootapi.RemoveSite:           {"username": alice, "domain": aliceDomain},
	rootapi.WriteDefaultSites:    {"addresses": []string{address}},
	rootapi.SetDirectoryUser:     {"username": alice, "domain": aliceDomain, "number": 1, "name": "anna", "password": "correct horse"},
	rootapi.RemoveDirectoryUsers: {"username": alice, "domain": aliceDomain, "number": 1, "names": []string{"anna"}},
	rootapi.ReadErrorPages:       {"username": alice, "domain": aliceDomain},
	rootapi.ReadErrorPage:        {"username": alice, "domain": aliceDomain, "code": 404},
	rootapi.WriteErrorPage:       {"username": alice, "domain": aliceDomain, "code": 404, "text": "Not here.\n"},
	rootapi.RemoveErrorPage:      {"username": alice, "domain": aliceDomain, "code": 404},
	rootapi.ListFolders:          {"username": alice, "domain": aliceDomain, "path": "members/area"},
	rootapi.WriteLogRotation:     {"keep": 3},
	rootapi.WriteZones: {
		"username": alice, "domain": aliceDomain, "pointers": []string{"example.net"}, "serial": 1765400000,
		"records": []fields{
			{"name": "", "type": "NS", "value": "ns1.elsewhere.example", "priority": 0},
			{"name": "www", "type": "A", "value": address, "priority": 0},
		},
	},
	rootapi.RemoveZones:        {"username": alice, "domain": aliceDomain},
	rootapi.CloseDatabaseDoors: {"username": alice},
}

// prepareMachine returns a machine with alice's home folder, bob's site and the password file
// number 1 of alice's domain, which is all the accepted requests need.
func prepareMachine(t *testing.T, system *fakeSystem) *job {
	t.Helper()
	// The home folder made here belongs to whoever runs the tests.
	if system.accounts == nil {
		system.accounts = map[string]Account{alice: {Uid: uint32(os.Getuid()), Gid: uint32(os.Getgid()), Home: "/home/" + alice}}
	}
	job := newJob(t, system)
	if err := os.Mkdir(job.path("/home/"+alice), 0o755); err != nil {
		t.Fatal(err)
	}
	ask(t, job, rootapi.WriteSite, rootapi.SiteFields{
		Username: bob, Domain: bobDomain, Address: address, Pointers: []rootapi.Pointer{{Name: "bob-too.example", Alias: true}},
		Certificate: rootapi.CertificateServer,
	})
	writeFile(t, job.path(passwordFile(aliceDomain, 1)), "")
	system.groupsSet = nil
	return job
}

func skipBelowAccountUids(t *testing.T) {
	t.Helper()
	if os.Getuid() < minAccountUid {
		t.Skipf("the tests run as uid %d, which no account of the panel has", os.Getuid())
	}
}

func TestEveryOperationIsDoneWithItsAcceptedFields(t *testing.T) {
	skipBelowAccountUids(t)
	for operation := range operations {
		if _, isHere := acceptedFields[operation]; !isHere && !isOperationWithoutDomainFields(operation) {
			t.Errorf("%s has no accepted fields in this test", operation)
		}
	}
	for operation, accepted := range acceptedFields {
		t.Run(string(operation), func(t *testing.T) {
			ask(t, prepareMachine(t, twoAccounts()), operation, accepted)
		})
	}
}

// isOperationWithoutDomainFields names the operations tested elsewhere: the two on users
// (operations_test.go), the three reloads, which have no fields, the FTP operations
// (ftpaccounts_test.go and ftpserver_test.go), the database operations (databases_test.go) and the
// mail operations (mailserver_test.go, maildomain_test.go, mailpassword_test.go,
// mailremoval_test.go and sendmail_test.go), the certificate operations
// (servercertificate_test.go and sitecertificates_test.go), the cron operations
// (crontab_test.go), the deploy operations (githosts_test.go and deploykey_test.go), the
// storage keys (storagekey_test.go), and the operations of server care (ftpfailures_test.go,
// osupdates_test.go, sshserver_test.go, sshkeys_test.go, services_test.go and diskusage_test.go), read_panel_update (panelupdate_test.go), and
// the actions of monitoring (processes_test.go, databasestatus_test.go, mailqueue_test.go and
// mailholds_test.go).
func isOperationWithoutDomainFields(operation rootapi.Operation) bool {
	switch operation {
	case rootapi.CreateUser, rootapi.DeleteUser, rootapi.ReloadPHP, rootapi.ReloadWebServer, rootapi.ReloadNameServer,
		rootapi.SetFTPAccount, rootapi.RemoveFTPAccounts, rootapi.RemoveAllFTP, rootapi.LockFTP, rootapi.EndAccountProcesses,
		rootapi.WriteFTPServer, rootapi.CreateDatabase, rootapi.CreateDatabaseUser, rootapi.SetDatabasePassword,
		rootapi.RemoveDatabaseUsers, rootapi.RemoveDatabase, rootapi.LockDatabaseUsers, rootapi.ReadDatabases,
		rootapi.CheckDatabaseLeftovers, rootapi.WriteMailServer, rootapi.WriteMailDomain, rootapi.SetMailText,
		rootapi.SetMailPassword, rootapi.LockMainMailbox, rootapi.RemoveMailFolders, rootapi.RemoveMailDomain,
		rootapi.ReadMailUsage, rootapi.SendMail, rootapi.KeepServerCertificate, rootapi.MakeSelfSignedCertificate,
		rootapi.MakeCertificateRequest, rootapi.StoreCertificate, rootapi.StoreCACertificates, rootapi.RemoveCertificate,
		rootapi.ReadCertificate, rootapi.WriteCrontab, rootapi.RemoveCrontab, rootapi.WriteGitHosts, rootapi.MakeDeployKey,
		rootapi.MakeStorageKey, rootapi.RemoveStorageKey, rootapi.RemoveRun, rootapi.ReadFTPSignInFailures, rootapi.ReadUpdates,
		rootapi.WriteAutomaticUpdates, rootapi.RestartServer, rootapi.ReadSSH, rootapi.WriteSSHServer, rootapi.WriteRootKeys,
		rootapi.WriteAccountSSH, rootapi.LockSystemUser, rootapi.ReadServices, rootapi.ControlService, rootapi.ReadRootVersion,
		rootapi.ReadFileSystems, rootapi.ReadPanelUpdate, rootapi.StopProcess, rootapi.StopDatabaseQuery,
		rootapi.SendQueuedMail, rootapi.RemoveQueuedMail, rootapi.WriteMailHolds:
		return true
	}
	return false
}

// checkNothingWasDone fails the test when the refused operation left a trace on the machine.
func checkNothingWasDone(t *testing.T, job *job, filesBefore map[string]string) {
	t.Helper()
	system := job.system.(*fakeSystem)
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want no command", commands)
	}
	if tasks := system.tasksGiven(); len(tasks) != 0 {
		t.Errorf("gave the account work %+v, want none", tasks)
	}
	if len(system.groupsSet) != 0 {
		t.Errorf("set the groups %q, want none", system.groupsSet)
	}
	if filesAfter := filesOf(t, job); !reflect.DeepEqual(filesAfter, filesBefore) {
		t.Errorf("the files changed:\nbefore: %q\nafter:  %q", filesBefore, filesAfter)
	}
}

func TestOperationsRefuseFieldsThatBreakARule(t *testing.T) {
	skipBelowAccountUids(t)
	list := func(length int, item any) []any {
		items := make([]any, length)
		for index := range items {
			items[index] = item
		}
		return items
	}
	numbered := func(length int, item func(number int) any) []any {
		items := make([]any, length)
		for index := range items {
			items[index] = item(index + 1)
		}
		return items
	}
	letters := func(number int) string {
		return string(rune('a'+number/26)) + string(rune('a'+number%26))
	}
	// zoneRecords are the records of the accepted write_zones request with more after them.
	zoneRecords := func(more ...any) []any {
		var records []any
		for _, record := range acceptedFields[rootapi.WriteZones]["records"].([]fields) {
			records = append(records, record)
		}
		return append(records, more...)
	}
	withDomain := []rootapi.Operation{
		rootapi.MakeSiteFolders, rootapi.RemoveSiteFolders, rootapi.MakeSubdomainFolder, rootapi.RemoveSubdomainFolder,
		rootapi.WritePHPPool, rootapi.WriteSite, rootapi.RemoveSite, rootapi.SetDirectoryUser, rootapi.RemoveDirectoryUsers,
		rootapi.ReadErrorPages, rootapi.ReadErrorPage, rootapi.WriteErrorPage, rootapi.RemoveErrorPage, rootapi.ListFolders,
		rootapi.WriteZones, rootapi.RemoveZones,
	}
	type refusal struct {
		operation rootapi.Operation
		member    string
		value     any
		wantError string // a part of the error text
	}
	var tests []refusal
	for _, operation := range withDomain {
		for _, domain := range []any{"", "Example.org", "example", "www.example.org", "../../etc", "example.org/x", "example.org\n", strings.Repeat("a", 77) + ".org"} {
			tests = append(tests, refusal{operation, "domain", domain, ""})
		}
		if _, hasUsername := acceptedFields[operation]["username"]; hasUsername {
			for _, username := range []any{"", "al", "Alice1", "root", "alice1/..", "-alice"} {
				tests = append(tests, refusal{operation, "username", username, "username"})
			}
		}
	}
	tests = append(tests, []refusal{
		{rootapi.MakeSubdomainFolder, "label", "www", "www is not a subdomain"},
		{rootapi.MakeSubdomainFolder, "label", "..", "Give 1 to 63"},
		{rootapi.MakeSubdomainFolder, "label", "a/b", "Give 1 to 63"},
		{rootapi.RemoveSubdomainFolder, "label", "", "Give 1 to 63"},
		{rootapi.RemoveSubdomainFolder, "label", "-a", "Give 1 to 63"},

		{rootapi.WritePHPPool, "memory_mb", 15, "16M to 1024M"},
		{rootapi.WritePHPPool, "memory_mb", 1025, "16M to 1024M"},
		{rootapi.WritePHPPool, "upload_mb", 0, "1M to 1024M"},
		{rootapi.WritePHPPool, "upload_mb", 1025, "1M to 1024M"},
		{rootapi.WritePHPPool, "run_seconds", 0, "from 1 to 300"},
		{rootapi.WritePHPPool, "run_seconds", 301, "from 1 to 300"},
		{rootapi.WritePHPPool, "run_seconds", "60", "not valid"},
		{rootapi.WritePHPPool, "opcache", "on", "not valid"},
		{rootapi.WritePHPPool, "extra", []fields{{"name": "open_basedir", "value": "/"}}, "does not take this setting"},
		{rootapi.WritePHPPool, "extra", []fields{{"name": "auto_prepend_file", "value": "x"}}, "does not take this setting"},
		{rootapi.WritePHPPool, "extra", []fields{{"name": "max_input_vars", "value": "1\nuser = root"}}, "whole number"},
		{rootapi.WritePHPPool, "extra", []fields{{"name": "short_open_tag", "value": "on"}}, "On or Off"},
		{rootapi.WritePHPPool, "extra", []fields{{"name": "max_input_vars", "value": "1"}, {"name": "max_input_vars", "value": "2"}}, "given twice"},
		{rootapi.WritePHPPool, "extra", list(21, fields{"name": "max_input_vars", "value": "1"}), "at most 20"},
		{rootapi.WritePHPPool, "extra", []fields{{"name": "max_input_vars", "value": "1", "kind": "flag"}}, "unknown"},

		{rootapi.WriteSite, "address", "203.0.113.010", "IPv4 address"},
		{rootapi.WriteSite, "address", "127.0.0.1", "No site can answer"},
		{rootapi.WriteSite, "address", "*", "IPv4 address"},
		{rootapi.WriteSite, "address", "2001:db8::1", "IPv4 address"},
		{rootapi.WriteSite, "suspended", "no", "not valid"},
		{rootapi.WriteSite, "ssl", "yes", "not valid"},
		{rootapi.WriteSite, "certificate", "", "The certificate is server or own."},
		{rootapi.WriteSite, "certificate", "Own", "The certificate is server or own."},
		{rootapi.WriteSite, "certificate", "../server", "The certificate is server or own."},
		{rootapi.WriteSite, "certificate", rootapi.CertificateOwn, "missing: the domain has no pair of its own that loads"},
		{rootapi.WriteSite, "https_redirect", 303, "The redirect to https is 0, 301 or 302."},
		{rootapi.WriteSite, "https_redirect", -1, "The redirect to https is 0, 301 or 302."},
		{rootapi.WriteSite, "https_redirect", "301", "not valid"},
		{rootapi.WriteSite, "https_redirect", 301, "The redirect to https needs SSL and a certificate of the domain's own."},
		{rootapi.WriteSite, "subdomains", []string{"www"}, "www is not a subdomain"},
		{rootapi.WriteSite, "subdomains", []string{"a b"}, "Give 1 to 63"},
		{rootapi.WriteSite, "subdomains", []string{"shop", "shop"}, "given twice"},
		{rootapi.WriteSite, "subdomains", numbered(101, func(number int) any { return "s" + letters(number) }), "at most 100 subdomains"},
		{rootapi.WriteSite, "pointers", []fields{{"name": "www.example.net", "alias": true}}, "Leave out www."},
		{rootapi.WriteSite, "pointers", []fields{{"name": "example.net\n    DocumentRoot /", "alias": true}}, "Give a name such as"},
		{rootapi.WriteSite, "pointers", []fields{{"name": "example.net", "alias": true}, {"name": "example.net", "alias": false}}, "given twice"},
		{rootapi.WriteSite, "pointers", []fields{{"name": aliceDomain, "alias": true}}, "given twice"},
		{rootapi.WriteSite, "pointers", []fields{{"name": "blog." + aliceDomain, "alias": false}}, "given twice"},
		{rootapi.WriteSite, "pointers", numbered(51, func(number int) any { return fields{"name": letters(number) + ".example", "alias": false} }), "at most 50 pointers"},
		{rootapi.WriteSite, "redirects", []fields{{"path": "shop", "destination": "https://elsewhere.example/", "code": 301}}, "Give a path such as"},
		{rootapi.WriteSite, "redirects", []fields{{"path": "/a/../b", "destination": "https://elsewhere.example/", "code": 301}}, "Give a path such as"},
		{rootapi.WriteSite, "redirects", []fields{{"path": "/shop", "destination": "https://elsewhere.example/\" \nServerName x", "code": 301}}, "Give an address such as"},
		{rootapi.WriteSite, "redirects", []fields{{"path": "/shop", "destination": "https://elsewhere.example/${APACHE_RUN_USER}", "code": 301}}, "Leave out any other $"},
		{rootapi.WriteSite, "redirects", []fields{{"path": "/shop", "destination": "https://elsewhere.example/$1", "code": 301}}, "$1 may stand"},
		{rootapi.WriteSite, "redirects", []fields{{"path": "/shop/*", "destination": "https://elsewhere.example/$2", "code": 301}}, "$1 may stand"},
		{rootapi.WriteSite, "redirects", []fields{{"path": "/shop", "destination": "javascript://elsewhere.example/", "code": 301}}, "Give an address such as"},
		{rootapi.WriteSite, "redirects", []fields{{"path": "/shop", "destination": "https://elsewhere.example/", "code": 307}}, "Choose 301 or 302"},
		{rootapi.WriteSite, "redirects", []fields{{"path": "/shop", "destination": "https://elsewhere.example/", "code": 503}}, "Choose 301 or 302"},
		{rootapi.WriteSite, "redirects", []fields{
			{"path": "/shop", "destination": "https://elsewhere.example/", "code": 301},
			{"path": "/shop", "destination": "https://other.example/", "code": 302},
		}, "given twice"},
		{rootapi.WriteSite, "redirects", []fields{{"path": "/", "destination": "https://www.example.org/home", "code": 301}}, "never end"},
		{rootapi.WriteSite, "redirects", []fields{{"path": "/*", "destination": "http://example.net/$1", "code": 301}}, "never end"},
		{rootapi.WriteSite, "redirects", numbered(51, func(number int) any {
			return fields{"path": "/" + letters(number), "destination": "https://elsewhere.example/", "code": 301}
		}), "at most 50 redirects"},
		{rootapi.WriteSite, "mime_types", []fields{{"type": "application/x-httpd-cgi", "extensions": []string{"txt"}}}, "keeps the types"},
		{rootapi.WriteSite, "mime_types", []fields{{"type": "proxy:unix:/run/php/x.sock|fcgi://localhost", "extensions": []string{"txt"}}}, "Give a type such as"},
		{rootapi.WriteSite, "mime_types", []fields{{"type": "text/plain", "extensions": []string{}}}, "1 to 10 extensions"},
		{rootapi.WriteSite, "mime_types", []fields{{"type": "text/plain", "extensions": []string{".log"}}}, "An extension is"},
		{rootapi.WriteSite, "mime_types", []fields{{"type": "text/plain", "extensions": "log txt"}}, "not valid"},
		{rootapi.WriteSite, "mime_types", []fields{{"type": "text/plain", "extensions": list(11, "log")}}, "1 to 10 extensions"},
		{rootapi.WriteSite, "mime_types", []fields{
			{"type": "text/plain", "extensions": []string{"log"}},
			{"type": "text/plain", "extensions": []string{"txt"}},
		}, "given twice"},
		{rootapi.WriteSite, "mime_types", []fields{
			{"type": "text/plain", "extensions": []string{"log"}},
			{"type": "text/x-log", "extensions": []string{"log"}},
		}, "given twice"},
		{rootapi.WriteSite, "mime_types", numbered(31, func(number int) any {
			return fields{"type": "text/" + letters(number), "extensions": []string{letters(number)}}
		}), "at most 30 mime types"},
		{rootapi.WriteSite, "handlers", []fields{{"handler": "proxy:unix:/run/php/panel-bob.example.sock|fcgi://localhost", "extensions": []string{"txt"}}}, "Choose one from the list"},
		{rootapi.WriteSite, "handlers", []fields{{"handler": "server-parsed", "extensions": []string{"php"}}}, "Leave out php"},
		{rootapi.WriteSite, "handlers", []fields{{"handler": "server-parsed", "extensions": []string{"a|b"}}}, "An extension is"},
		{rootapi.WriteSite, "handlers", []fields{
			{"handler": "server-parsed", "extensions": []string{"html"}},
			{"handler": "server-parsed", "extensions": []string{"htm"}},
		}, "given twice"},
		{rootapi.WriteSite, "handlers", []fields{
			{"handler": "server-parsed", "extensions": []string{"html"}},
			{"handler": "cgi-script", "extensions": []string{"html"}},
		}, "given twice"},
		{rootapi.WriteSite, "cgi", false, "CGI is switched off"},
		{rootapi.WriteSite, "protected", []fields{{"number": 0, "path": "members", "prompt": "Members"}}, "from 1 up"},
		{rootapi.WriteSite, "protected", []fields{{"number": -1, "path": "members", "prompt": "Members"}}, "from 1 up"},
		{rootapi.WriteSite, "protected", []fields{{"number": 1.5, "path": "members", "prompt": "Members"}}, "not valid"},
		{rootapi.WriteSite, "protected", []fields{{"number": "../../../shadow", "path": "members", "prompt": "Members"}}, "not valid"},
		{rootapi.WriteSite, "protected", []fields{{"number": 1, "path": "../../bob12", "prompt": "Members"}}, "Give a folder inside public_html"},
		{rootapi.WriteSite, "protected", []fields{{"number": 1, "path": "members/", "prompt": "Members"}}, "Give a folder inside public_html"},
		{rootapi.WriteSite, "protected", []fields{{"number": 1, "path": "members", "prompt": "Members\"\n    Require all granted"}}, "Use 1 to 64"},
		{rootapi.WriteSite, "protected", []fields{{"number": 1, "path": "members", "prompt": "  "}}, "other than spaces"},
		{rootapi.WriteSite, "protected", []fields{
			{"number": 1, "path": "members", "prompt": "Members"},
			{"number": 1, "path": "staff", "prompt": "Staff"},
		}, "given twice"},
		{rootapi.WriteSite, "protected", []fields{
			{"number": 1, "path": "members", "prompt": "Members"},
			{"number": 2, "path": "members", "prompt": "Staff"},
		}, "given twice"},
		{rootapi.WriteSite, "protected", numbered(31, func(number int) any {
			return fields{"number": number, "path": letters(number), "prompt": "Members"}
		}), "at most 30 protected folders"},

		{rootapi.WriteDefaultSites, "addresses", []string{"0.0.0.0"}, "No site can answer"},
		{rootapi.WriteDefaultSites, "addresses", []string{"203.0.113.10>\nServerName x"}, "IPv4 address"},
		{rootapi.WriteDefaultSites, "addresses", []string{address, address}, "given twice"},
		{rootapi.WriteDefaultSites, "addresses", numbered(257, func(number int) any {
			return "203.0." + string(rune('0'+number/200)) + "." + letters(number)
		}), "at most 256 addresses"},
		{rootapi.WriteDefaultSites, "addresses", address, "not valid"},

		{rootapi.SetDirectoryUser, "number", 0, "from 1 up"},
		{rootapi.SetDirectoryUser, "number", 2, "not protected"},
		{rootapi.SetDirectoryUser, "name", "-D", "Give 1 to 32"},
		{rootapi.SetDirectoryUser, "name", "anna:x", "Give 1 to 32"},
		{rootapi.SetDirectoryUser, "name", "", "Give 1 to 32"},
		{rootapi.SetDirectoryUser, "password", "short", "8 to 72 bytes"},
		{rootapi.SetDirectoryUser, "password", strings.Repeat("p", 73), "8 to 72 bytes"},
		{rootapi.SetDirectoryUser, "password", "two\nlines of it", "one line"},
		{rootapi.RemoveDirectoryUsers, "number", -3, "from 1 up"},
		{rootapi.RemoveDirectoryUsers, "number", 2, "not protected"},
		{rootapi.RemoveDirectoryUsers, "names", []string{"anna", "-D"}, "Give 1 to 32"},
		{rootapi.RemoveDirectoryUsers, "names", []string{"anna", "anna"}, "given twice"},
		{rootapi.RemoveDirectoryUsers, "names", numbered(51, func(number int) any { return letters(number) }), "at most 50 users"},

		{rootapi.ReadErrorPage, "code", 402, "401, 403, 404 or 500"},
		{rootapi.ReadErrorPage, "code", "404", "not valid"},
		{rootapi.RemoveErrorPage, "code", 0, "401, 403, 404 or 500"},
		{rootapi.WriteErrorPage, "code", 200, "401, 403, 404 or 500"},
		{rootapi.WriteErrorPage, "text", "", "Fill this in"},
		{rootapi.WriteErrorPage, "text", strings.Repeat("x", 16385), "at most 16384 bytes"},
		{rootapi.WriteErrorPage, "text", "a line\r\n", "control characters"},
		{rootapi.WriteErrorPage, "text", "\x00", "control characters"},

		{rootapi.ListFolders, "path", "/etc", "Give a folder inside public_html"},
		{rootapi.ListFolders, "path", "..", "Give a folder inside public_html"},
		{rootapi.ListFolders, "path", "a//b", "Give a folder inside public_html"},
		{rootapi.ListFolders, "path", strings.Repeat("a/", 8) + "a", "Give a folder inside public_html"},

		{rootapi.WriteLogRotation, "keep", 0, "from 1 to 99"},
		{rootapi.WriteLogRotation, "keep", 100, "from 1 to 99"},
		{rootapi.WriteLogRotation, "keep", "3\n}", "not valid"},

		{rootapi.WriteZones, "pointers", []string{"www.example.net"}, "Leave out www."},
		{rootapi.WriteZones, "pointers", []string{"example.net\n"}, "Give a name such as"},
		{rootapi.WriteZones, "pointers", []string{"example.net", "example.net"}, "The zone example.net is given twice."},
		{rootapi.WriteZones, "pointers", []string{aliceDomain}, "The zone example.org is given twice."},
		{rootapi.WriteZones, "pointers", numbered(51, func(number int) any { return letters(number) + ".example" }), "at most 50 pointers"},
		{rootapi.WriteZones, "pointers", "example.net", "not valid"},
		{rootapi.WriteZones, "serial", 0, "A serial is a number from 1 to 4294967295."},
		{rootapi.WriteZones, "serial", 4294967296, "A serial is a number from 1 to 4294967295."},
		{rootapi.WriteZones, "serial", "1765400000", "not valid"},
		{rootapi.WriteZones, "records", []fields{}, "A zone needs at least one NS record."},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "", "type": "PTR", "value": "example.org", "priority": 0}), "Choose A, AAAA"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "", "type": "a", "value": address, "priority": 0}), "Choose A, AAAA"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "Www", "type": "A", "value": address, "priority": 0}), "Give labels"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "$INCLUDE /etc/passwd", "type": "A", "value": address, "priority": 0}), "Give labels"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "@", "type": "TXT", "value": "x", "priority": 0}), "Give labels"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "a.*", "type": "A", "value": address, "priority": 0}), "Give labels"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "_x", "type": "A", "value": address, "priority": 0}), "Give labels"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "www", "type": "A", "value": "203.0.113.011", "priority": 0}), "IPv4 address"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "www", "type": "AAAA", "value": "2001:DB8::1", "priority": 0}), "IPv6 address"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "www", "type": "CNAME", "value": "example.net.\n@ A 1.2.3.4", "priority": 0}), "Give the part before the domain"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "", "type": "CNAME", "value": "example.net", "priority": 0}), "The domain itself cannot be a CNAME"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "www", "type": "NS", "value": "ns.example.net", "priority": 0}), "NS records stand at the domain itself only."},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "", "type": "NS", "value": "_x.example.net", "priority": 0}), "Give the part before the domain"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "", "type": "MX", "value": "mail.example.net", "priority": 65536}), "Give a priority"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "", "type": "MX", "value": "mail.example.net", "priority": -1}), "Give a priority"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "www", "type": "A", "value": address, "priority": 10}), "Only an MX record has a priority."},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "", "type": "TXT", "value": "a\"\n@ A 1.2.3.4", "priority": 0}), "without \" or \\"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "", "type": "TXT", "value": "a\\", "priority": 0}), "without \" or \\"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "", "type": "TXT", "value": strings.Repeat("x", 1001), "priority": 0}), "Give 1 to 1000"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "", "type": "TXT", "value": "caf\u00e9", "priority": 0}), "Give 1 to 1000"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "", "type": "A", "value": address, "priority": 0, "ttl": 60}), "unknown"},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "www", "type": "CNAME", "value": "example.net", "priority": 0}), "www is a CNAME and can hold nothing else."},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "www", "type": "A", "value": address, "priority": 0}), "www already has this A record."},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "", "type": "NS", "value": "ns2." + aliceDomain, "priority": 0}), "ns2.example.org is a name server of this zone and needs an address."},
		{rootapi.WriteZones, "records", zoneRecords(fields{"name": "", "type": "NS", "value": "ns2.example.net", "priority": 0}), "In the zone of the pointer example.net: ns2.example.net is a name server of this zone and needs an address."},
		{rootapi.WriteZones, "records", zoneRecords(numbered(20, func(number int) any {
			return fields{"name": "www", "type": "A", "value": "203.0.113." + strconv.Itoa(100+number), "priority": 0}
		})...), "www can hold at most 20 A records."},
		{rootapi.WriteZones, "records", zoneRecords(numbered(299, func(number int) any {
			return fields{"name": "r" + strconv.Itoa(number), "type": "A", "value": address, "priority": 0}
		})...), "A zone holds at most 300 records."},
	}...)

	for _, test := range tests {
		about := string(test.operation) + " with " + test.member + " " + strings.ReplaceAll(cutAfter(fmt.Sprint(test.value), 40), "/", "|")
		t.Run(about, func(t *testing.T) {
			job := prepareMachine(t, twoAccounts())
			filesBefore := filesOf(t, job)
			broken := maps.Clone(acceptedFields[test.operation])
			broken[test.member] = test.value

			err := refused(t, job, test.operation, broken)
			if !strings.Contains(err.Error(), test.wantError) {
				t.Errorf("got error %q, want one with %q", err, test.wantError)
			}
			checkNothingWasDone(t, job, filesBefore)
		})
	}
}

func TestOperationsRefuseAMemberOfAnotherOperation(t *testing.T) {
	for operation, accepted := range acceptedFields {
		t.Run(string(operation), func(t *testing.T) {
			job := prepareMachine(t, twoAccounts())
			filesBefore := filesOf(t, job)
			withOneMore := maps.Clone(accepted)
			withOneMore["shell"] = "/bin/bash"

			err := refused(t, job, operation, withOneMore)
			if !strings.Contains(err.Error(), "unknown") {
				t.Errorf("got error %q, want one about the unknown member", err)
			}
			checkNothingWasDone(t, job, filesBefore)
		})
	}
	for _, operation := range []rootapi.Operation{rootapi.ReloadPHP, rootapi.ReloadWebServer, rootapi.ReloadNameServer} {
		t.Run(string(operation), func(t *testing.T) {
			job := prepareMachine(t, twoAccounts())
			err := refused(t, job, operation, fields{"domain": aliceDomain})
			if !strings.Contains(err.Error(), "unknown") {
				t.Errorf("got error %q, want one about the unknown member", err)
			}
			checkNothingWasDone(t, job, filesOf(t, job))
		})
	}
}

// The operations for one account's home folder and configuration need "a panel account".
func TestOperationsRefuseAUserThatIsNoAccountOfThePanel(t *testing.T) {
	needAnAccount := []rootapi.Operation{
		rootapi.MakeSiteFolders, rootapi.RemoveSiteFolders, rootapi.MakeSubdomainFolder, rootapi.RemoveSubdomainFolder,
		rootapi.WritePHPPool, rootapi.WriteSite, rootapi.RemoveSite, rootapi.SetDirectoryUser, rootapi.RemoveDirectoryUsers,
		rootapi.ReadErrorPages, rootapi.ReadErrorPage, rootapi.WriteErrorPage, rootapi.RemoveErrorPage, rootapi.ListFolders,
		rootapi.WriteZones,
	}
	asCreated := Account{Uid: uidOfFakeAccounts, Gid: uidOfFakeAccounts, Home: "/home/" + alice}
	systems := map[string]func() *fakeSystem{
		"the system has no such user": func() *fakeSystem {
			return &fakeSystem{groupsOf: map[string][]string{bob: {rootapi.AccountsGroup}}}
		},
		"a user outside the panel's group": func() *fakeSystem {
			return &fakeSystem{groupsOf: map[string][]string{alice: {alice, "sudo"}, bob: {rootapi.AccountsGroup}}}
		},
		"a uid of a system service": func() *fakeSystem {
			system := twoAccounts()
			system.accounts = map[string]Account{alice: {Uid: 999, Gid: 999, Home: asCreated.Home}}
			return system
		},
		"a home folder elsewhere": func() *fakeSystem {
			system := twoAccounts()
			system.accounts = map[string]Account{alice: {Uid: asCreated.Uid, Gid: asCreated.Gid, Home: "/var/www"}}
			return system
		},
		"a home folder of another account": func() *fakeSystem {
			system := twoAccounts()
			system.accounts = map[string]Account{alice: {Uid: asCreated.Uid, Gid: asCreated.Gid, Home: "/home/" + bob}}
			return system
		},
	}
	for _, operation := range needAnAccount {
		for about, newSystem := range systems {
			t.Run(string(operation)+", "+about, func(t *testing.T) {
				system := newSystem()
				if system.accounts == nil {
					system.accounts = map[string]Account{}
				}
				job := prepareMachine(t, system)
				filesBefore := filesOf(t, job)

				refused(t, job, operation, acceptedFields[operation])
				checkNothingWasDone(t, job, filesBefore)
			})
		}
	}
}
