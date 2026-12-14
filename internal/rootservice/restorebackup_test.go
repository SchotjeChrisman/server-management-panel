package rootservice

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/certrules"
	"serverpanel/internal/mariadb"
	"serverpanel/internal/rootapi"
)

func aliceRestoreFields(file string) rootapi.RestoreBackupFields {
	return rootapi.RestoreBackupFields{
		Username: alice, File: file, Parts: aliceBackupFields().Parts, Domains: []string{aliceDomain}, Databases: []rootapi.BackupDatabase{},
	}
}

// restoreFrom runs a whole restore through the client as panel-web does.
func restoreFrom(t *testing.T, machine *homeMachine, fields rootapi.RestoreBackupFields) (rootapi.RestoreResult, []string, error) {
	t.Helper()
	ctx := context.Background()
	job, err := machine.client.StartRestoreBackup(ctx, fields)
	if err != nil {
		return rootapi.RestoreResult{}, nil, err
	}
	return job.FinishRestore(ctx, func(rootapi.BackupProgress) error { return nil })
}

func isRefusedWith(err error, code string) bool {
	var refused *rootapi.RefusedError
	return errors.As(err, &refused) && refused.Reason == code
}

// A restore with the real copy: the files of the backup replace those of their names and the ones
// added since stay; the FTP hashes of the sealed part are put back where the account has the
// name now, a lock's mark kept; the manifest reads back through read_backup_manifest. Without
// the key file the sealed part is not opened, with its mark or without, and no key is made.
func TestABackupIsRestoredByTheRealCopy(t *testing.T) {
	machine := newBackupMachine(t)
	machine.system.startHome = func(Account) (*HomeCopy, error) { return startRealHomeCopy() }
	home := machine.home(alice)
	index := home + "/domains/" + aliceDomain + "/public_html/index.html"
	writeFile(t, index, "<p>hello</p>\n")
	writeFile(t, machine.server.fileRoot+ftpAccountFile, aliceMainLine+aliceAnnaLine)
	backup, _, err := backUp(t, machine, aliceBackupFields())
	if err != nil {
		t.Fatalf("the backup: %v; logged %s", err, machine.logged.String())
	}

	manifest, err := machine.client.ReadBackupManifest(context.Background(), rootapi.BackupFileFields{Username: alice, File: backup.File})
	if err != nil || string(manifest) != string(aliceManifest(t)) {
		t.Errorf("read_backup_manifest answered %q, %v", manifest, err)
	}

	otherHash := "$6$other$" + strings.Repeat("a", 86)
	writeFile(t, index, "changed\n")
	writeFile(t, home+"/domains/"+aliceDomain+"/public_html/new.html", "added since\n")
	changedLines := strings.Replace(aliceMainLine, ftpHash, otherHash, 1) + strings.Replace(aliceAnnaLine, ftpHash, "!"+otherHash, 1)
	writeFile(t, machine.server.fileRoot+ftpAccountFile, changedLines)

	result, output, err := restoreFrom(t, machine, aliceRestoreFields(backup.File))
	if err != nil {
		t.Fatalf("the restore: %v; logged %s", err, machine.logged.String())
	}
	if result.Written.Files != 1 || result.Written.Ending != rootapi.EndedWhole {
		t.Errorf("the restore wrote %+v", result.Written)
	}
	if readFile(t, index) != "<p>hello</p>\n" || readFile(t, home+"/domains/"+aliceDomain+"/public_html/new.html") != "added since\n" {
		t.Error("the restore did not replace index.html, or removed a file added since")
	}
	if want := []string{alice, "anna@example.org"}; result.Secrets.State != rootapi.SecretsOpened || !slices.Equal(result.Secrets.FTP.Set, want) {
		t.Errorf("the secrets put back are %+v, want the FTP hashes of %q", result.Secrets, want)
	}
	if want := aliceMainLine + strings.Replace(aliceAnnaLine, ftpHash, "!"+ftpHash, 1); readFile(t, machine.server.fileRoot+ftpAccountFile) != want {
		t.Errorf("the FTP account file is\n%s, want\n%s", readFile(t, machine.server.fileRoot+ftpAccountFile), want)
	}
	if !slices.ContainsFunc(output, func(line string) bool { return strings.HasPrefix(line, `restored from backups/"`+backup.File+`"`) }) {
		t.Errorf("the output %q does not name the file in Go's quoted form", output)
	}

	for _, hasMark := range []bool{true, false} {
		if err := os.Remove(machine.server.fileRoot + backupKeyFile); err != nil {
			t.Fatal(err)
		}
		if !hasMark {
			os.Remove(machine.server.fileRoot + backupKeyMark)
		}
		result, output, err := restoreFrom(t, machine, aliceRestoreFields(backup.File))
		if err != nil || result.Secrets.State != rootapi.SecretsNotOpened || !slices.Contains(output, rootapi.SecretsNotOpenedSentence) {
			t.Errorf("a restore without the key file, mark %t: %+v, %q, %v", hasMark, result.Secrets, output, err)
		}
		if isThere, _ := exists(machine.server.fileRoot + backupKeyFile); isThere {
			t.Fatalf("a restore made the key file, mark %t", hasMark)
		}
		writeFile(t, machine.server.fileRoot+backupKeyFile, strings.Repeat("k", backupKeyBytes))
	}
}

// Rule: read_backup_manifest reads only a file named as a backup, and says not_backup of one
// that is no gzip tar with a manifest first.
func TestReadBackupManifestRefuses(t *testing.T) {
	machine := newBackupMachine(t)
	machine.system.startHome = func(Account) (*HomeCopy, error) { return startRealHomeCopy() }
	writeFile(t, machine.home(alice)+"/backups/backup-Dec-12-2026-1.tar.gz", "no gzip")
	for file, code := range map[string]string{"backup-Dec-12-2026-1.tar.gz": rootapi.CodeNotBackup, "notes.txt": "", "../backup-Dec-12-2026-1.tar.gz": ""} {
		_, err := machine.client.ReadBackupManifest(context.Background(), rootapi.BackupFileFields{Username: alice, File: file})
		var refused *rootapi.RefusedError
		if !errors.As(err, &refused) || code != "" && refused.Reason != code {
			t.Errorf("%s: %v, want a refusal %s", file, err, code)
		}
	}
}

// Rule: restore_backup checks each field before it starts anything.
func TestRestoreBackupRefusesFieldsThatBreakARule(t *testing.T) {
	machine := newBackupMachine(t)
	machine.system.startHome = func(Account) (*HomeCopy, error) {
		t.Error("the copy was started for a refused request")
		return nil, errors.New("no copy")
	}
	change := func(edit func(fields *rootapi.RestoreBackupFields)) rootapi.RestoreBackupFields {
		fields := aliceRestoreFields("backup-Dec-12-2026-1.tar.gz")
		edit(&fields)
		return fields
	}
	for about, fields := range map[string]rootapi.RestoreBackupFields{
		"no panel account":             change(func(fields *rootapi.RestoreBackupFields) { fields.Username = "root" }),
		"a file not named as a backup": change(func(fields *rootapi.RestoreBackupFields) { fields.File = "notes.txt" }),
		"a file in another folder":     change(func(fields *rootapi.RestoreBackupFields) { fields.File = "../backup-Dec-12-2026-1.tar.gz" }),
		"no file":                      change(func(fields *rootapi.RestoreBackupFields) { fields.File = "" }),
		"no part":                      change(func(fields *rootapi.RestoreBackupFields) { fields.Parts = nil }),
		"a part that is none":          change(func(fields *rootapi.RestoreBackupFields) { fields.Parts = []string{"passwords"} }),
		"a part twice":                 change(func(fields *rootapi.RestoreBackupFields) { fields.Parts = []string{"forwarders", "forwarders"} }),
		"a domain that is not alice's": change(func(fields *rootapi.RestoreBackupFields) { fields.Domains = []string{"example.net"} }),
		"a domain twice":               change(func(fields *rootapi.RestoreBackupFields) { fields.Domains = []string{aliceDomain, aliceDomain} }),
		"databases without the part": change(func(fields *rootapi.RestoreBackupFields) {
			fields.Databases = []rootapi.BackupDatabase{{Name: alice + "_shop", User: alice + "_shop"}}
		}),
		"another account's database": change(func(fields *rootapi.RestoreBackupFields) {
			fields.Parts = []string{backupfile.PartDatabases}
			fields.Databases = []rootapi.BackupDatabase{{Name: "bob_shop", User: alice + "_shop"}}
		}),
	} {
		if _, err := machine.client.StartRestoreBackup(context.Background(), fields); !errors.As(err, new(*rootapi.RefusedError)) {
			t.Errorf("%s: %v, want a refusal", about, err)
		}
	}
}

// Rule: a restore is one of the account's long jobs: refused while a backup of it runs.
func TestARestoreBesideABackupIsBusy(t *testing.T) {
	machine := newBackupMachine(t)
	machine.system.startHome = standIn("read task; sleep 0.2; printf '%s\\n' '" + progressLine + "'; cat >/dev/null")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first, err := machine.client.StartCreateBackup(ctx, aliceBackupFields())
	if err != nil {
		t.Fatal(err)
	}
	firstEnded := make(chan error, 1)
	go func() {
		_, _, err := first.FinishBackup(ctx, aliceManifest(t), func(rootapi.BackupProgress) error { return errors.New("enough") })
		firstEnded <- err
	}()
	if _, err := machine.client.StartRestoreBackup(context.Background(), aliceRestoreFields("backup-Dec-12-2026-1.tar.gz")); !isRefusedWith(err, rootapi.CodeBusy) {
		t.Errorf("a restore beside a backup answered %v, want busy", err)
	}
	<-firstEnded
}

// Rule: the root service takes nothing on trust from the copy's restore: an ending that is none,
// a negative count, a tally with more names than its count, an import of a database it was not
// given; a sealed part over its cap.
func TestARestoreTakesNothingOnTrustFromTheCopy(t *testing.T) {
	for _, lines := range [][]string{
		{`{"ok":true,"result":{"files":1,"ending":"done"}}`},
		{`{"ok":true,"result":{"files":-1,"ending":"whole"}}`},
		{`{"ok":true,"result":{"ending":"whole","bad_names":{"count":0,"names":["x"]}}}`},
		{`{"ok":true,"result":{"ending":"whole","databases":[{"database":"alice1_shop"}]}}`},
		{`{"ok":true,"result":{"ending":"whole","surprise":1}}`},
	} {
		machine := newBackupMachine(t)
		machine.system.startHome = longJobCopy(t, "0", lines...)
		_, _, err := restoreFrom(t, machine, aliceRestoreFields("backup-Dec-12-2026-1.tar.gz"))
		if !isRefusedWith(err, rootapi.CodeFailed) {
			t.Errorf("the copy's %.80s: %v, want failed", lines[0], err)
		}
	}

	// Pieces of 65535 bytes: 64 of them fit the cap of 4 MiB, 65 do not.
	sealedOf := func(pieces int) func(Account) (*HomeCopy, error) {
		return standIn(fmt.Sprintf(`read task; i=0; while [ $i -lt %d ]; do printf '{"data":"'; head -c 65535 /dev/zero | base64 -w0; printf '"}\n'; i=$((i+1)); done; `, pieces) +
			`printf '%s\n' '{"ok":true,"result":{"ending":"whole"}}'; cat >/dev/null`)
	}
	machine := newBackupMachine(t)
	machine.system.startHome = sealedOf(backupfile.MaxSealedBytes / 65535)
	if result, _, err := restoreFrom(t, machine, aliceRestoreFields("backup-Dec-12-2026-1.tar.gz")); err != nil || result.Secrets.State != rootapi.SecretsNotOpened {
		t.Errorf("a sealed part at its cap: %+v, %v, want taken and not opened", result.Secrets, err)
	}
	machine.system.startHome = sealedOf(backupfile.MaxSealedBytes/65535 + 1)
	if _, _, err := restoreFrom(t, machine, aliceRestoreFields("backup-Dec-12-2026-1.tar.gz")); !isRefusedWith(err, rootapi.CodeFailed) {
		t.Errorf("a sealed part over its cap: %v, want failed", err)
	}
}

// Rule: a backup without its sealed part, or with an empty one, restored with a part that needs
// secrets says that they cannot be read, as a sealed part that does not open; with no such part
// ticked it says nothing of them.
func TestAMissingSealedPartCannotBeRead(t *testing.T) {
	machine := newBackupMachine(t)
	machine.system.startHome = longJobCopy(t, "0", `{"ok":true,"result":{"ending":"whole"}}`)
	result, output, err := restoreFrom(t, machine, aliceRestoreFields("backup-Dec-12-2026-1.tar.gz"))
	if err != nil || result.Secrets.State != rootapi.SecretsNotOpened || !slices.Contains(output, rootapi.SecretsNotOpenedSentence) {
		t.Errorf("no sealed part with ftp_accounts ticked: %+v, %q, %v, want not opened with the sentence", result.Secrets, output, err)
	}

	withoutSecrets := aliceRestoreFields("backup-Dec-12-2026-1.tar.gz")
	withoutSecrets.Parts, withoutSecrets.Domains = []string{backupfile.PartForwarders}, nil
	result, _, err = restoreFrom(t, machine, withoutSecrets)
	if err != nil || result.Secrets.State != rootapi.SecretsNone {
		t.Errorf("no sealed part with only forwarders ticked: %+v, %v, want none", result.Secrets, err)
	}
}

// Rule: a pair of the backup is stored through the checks of a paste against the names of the
// domain's site file now, and a request with its key only when none waits, its signature holds
// and it is that key's. A domain that is not in the request is left alone.
func TestTheCertificatesOfABackupAreStoredThroughTheirChecks(t *testing.T) {
	job, _ := siteCertificateMachine(t)
	authority := newTestAuthority(t, "Some Authority")
	pair, _ := pastedPair(t, authority, "www."+aliceDomain)
	request, requestKey := madeRequest(t, job)
	restore := checkedRestore{checkedBackup: checkedBackup{username: alice, fields: rootapi.CreateBackupFields{Domains: []string{aliceDomain}}}}

	stored, notStored := job.putBackCertificates(restore, map[string]sealedCertificate{
		aliceDomain: {Pair: []byte(pair + certificatePEM(authority.certificate.Raw)), RequestKey: requestKey, Request: request},
		bobDomain:   {Pair: []byte(pair)},
	})
	if len(stored) != 1 || !stored[0].HasPair || stored[0].Request != string(request) || stored[0].Facts.AuthorityCount != 1 || len(notStored) != 0 {
		t.Fatalf("stored %+v, not stored %q", stored, notStored)
	}
	if loadedPair(t, job, sitePairFile(aliceDomain)).Leaf.DNSNames[0] != "www."+aliceDomain {
		t.Error("the pair was not stored")
	}
	if isThere, _ := exists(job.path(sitePairFile(bobDomain))); isThere {
		t.Error("a domain not in the request got a pair")
	}

	foreignPair, _ := pastedPair(t, authority, "example.com")
	otherRequest, _ := madeRequest(t, job)
	stored, notStored = job.putBackCertificates(restore, map[string]sealedCertificate{
		aliceDomain: {Pair: []byte(foreignPair), RequestKey: requestKey, Request: otherRequest},
	})
	if len(stored) != 0 || !slices.Equal(notStored, []string{aliceDomain}) {
		t.Errorf("a pair for another name and a request of another key: stored %+v, not stored %q", stored, notStored)
	}
}

// madeRequest is a request make_certificate_request stored with its key; both are taken away
// again, so that none waits.
func madeRequest(t *testing.T, job *job) (request, keyFile []byte) {
	t.Helper()
	ask(t, job, rootapi.MakeCertificateRequest, aliceSubject())
	request, keyFile = []byte(readFile(t, job.path(siteRequestFile(aliceDomain)))), []byte(readFile(t, job.path(siteRequestKeyFile(aliceDomain))))
	for _, file := range []string{siteRequestFile(aliceDomain), siteRequestKeyFile(aliceDomain)} {
		if err := os.Remove(job.path(file)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := certrules.ReadKeyFile(keyFile); err != nil {
		t.Fatal(err)
	}
	return request, keyFile
}

// Rule: a request of the backup is not stored over one that waits.
func TestARestoredRequestDoesNotReplaceAWaitingOne(t *testing.T) {
	job, _ := siteCertificateMachine(t)
	request, keyFile := madeRequest(t, job)
	ask(t, job, rootapi.MakeCertificateRequest, aliceSubject())
	waiting := readFile(t, job.path(siteRequestFile(aliceDomain)))
	if _, err := job.restoreRequest(aliceDomain, keyFile, request); err == nil {
		t.Error("a request was stored over one that waits")
	}
	if readFile(t, job.path(siteRequestFile(aliceDomain))) != waiting {
		t.Error("the waiting request changed")
	}
}

// Rule: an FTP hash of the backup is put back only on a line of the account: a login name that is
// another account's is not set, whatever the backup says.
func TestAnFTPHashOfAnotherAccountsLoginIsNotPutBack(t *testing.T) {
	job, _ := ftpSystem(t)
	setAccountFile(t, job, aliceMainLine, bobMainLine)
	otherHash := "$6$other$" + strings.Repeat("a", 86)

	put := job.putBackFTP(alice, map[string]string{alice: otherHash, bob: otherHash})

	if !slices.Equal(put.Set, []string{alice}) || !slices.Equal(put.NotSet, []string{bob}) {
		t.Errorf("set %q, not set %q, want only %q set", put.Set, put.NotSet, alice)
	}
	if want := strings.Replace(aliceMainLine, ftpHash, otherHash, 1) + bobMainLine; accountFileOf(t, job) != want {
		t.Errorf("the account file is\n%s, want\n%s", accountFileOf(t, job), want)
	}
}

// Rule: a database user's hash is put back only for a user of the account that is at the server
// itself with the panel's plugin, and only that user's statements run.
func TestADatabaseHashIsPutBackOnlyForAUserWithThePanelsPlugin(t *testing.T) {
	plugin := aliceShop + "x"
	server := &playedDatabaseServer{picture: asInstalled(
		databaseLine(aliceShop), userLine(aliceShop, "localhost"), userLine(plugin, "localhost"),
	)}
	server.output = hashLine(aliceShop, "localhost", mariadb.NativePlugin, nativeHash) + hashLine(plugin, "localhost", "ed25519", "x")
	job, system := databaseSystem(t, server)
	system.answerCommand = func(command Command) ([]byte, error) {
		if command.Input == mariadb.HashStatements+"\n" {
			return []byte(server.output), nil
		}
		return server.answer(command)
	}

	put := job.putBackDatabaseHashes(alice, map[string]string{aliceShop: nativeHash, plugin: nativeHash})

	if !slices.Equal(put.Set, []string{aliceShop}) || !slices.Equal(put.NotSet, []string{plugin}) {
		t.Errorf("set %q, not set %q, want only %q set", put.Set, put.NotSet, aliceShop)
	}
}
