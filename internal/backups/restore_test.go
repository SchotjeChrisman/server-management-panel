package backups

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/dbrules"
	"serverpanel/internal/filerules"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
)

const restoredFile = "backup-Dec-10-2026-1.tar.gz"

func (fake *standIn) ReadBackupManifest(ctx context.Context, fields rootapi.BackupFileFields) ([]byte, error) {
	if fields.File != restoredFile {
		return nil, &rootapi.RefusedError{Reason: rootapi.CodeNotBackup}
	}
	return fake.backupFile, nil
}

func (fake *standIn) StartRestoreBackup(ctx context.Context, fields rootapi.RestoreBackupFields) (RestoreRun, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.restoreAsked = append(fake.restoreAsked, fields)
	if fake.startErr != nil {
		return nil, fake.startErr
	}
	return fakeRun{fake}, nil
}

func (run fakeRun) FinishRestore(ctx context.Context, onProgress func(rootapi.BackupProgress) error) (rootapi.RestoreResult, []string, error) {
	run.fake.lock.Lock()
	progress, restore := run.fake.progress, run.fake.restore
	run.fake.lock.Unlock()
	for range progress {
		if err := onProgress(rootapi.BackupProgress{Bytes: 1}); err != nil {
			return rootapi.RestoreResult{}, nil, err
		}
	}
	return restore()
}

// settingsStandIn stands in for the pages' functions: it records what each was called with, in
// order, and answers with refuse, or, without it, that a row named in existing is there.
type settingsStandIn struct {
	lock      sync.Mutex
	calls     []string
	passwords []string
	existing  []string
	refuse    func(call string) error
}

// call is how the stand-in records a call: the function, the domain or database, and the value
// in Go's syntax, so that nothing of it is lost.
func call(function, where string, value any) string {
	return fmt.Sprintf("%s %s %#v", function, where, value)
}

func (fake *settingsStandIn) record(call string, password string) (bool, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.calls = append(fake.calls, call)
	if password != "" {
		fake.passwords = append(fake.passwords, password)
	}
	if fake.refuse != nil {
		if err := fake.refuse(call); err != nil {
			return false, err
		}
	}
	return !slices.Contains(fake.existing, call), nil
}

func (fake *settingsStandIn) Subdomain(ctx context.Context, domain, label string) (bool, error) {
	return fake.record(call("subdomain", domain, label), "")
}

func (fake *settingsStandIn) Mailbox(ctx context.Context, domain string, mailbox backupfile.Mailbox, password string) (bool, error) {
	return fake.record(call("mailbox", domain, mailbox), password)
}

func (fake *settingsStandIn) Forwarder(ctx context.Context, domain string, forwarder backupfile.Forwarder) (bool, error) {
	return fake.record(call("forwarder", domain, forwarder), "")
}

func (fake *settingsStandIn) Autoresponder(ctx context.Context, domain string, autoresponder backupfile.Autoresponder) (bool, error) {
	return fake.record(call("autoresponder", domain, autoresponder), "")
}

func (fake *settingsStandIn) Vacation(ctx context.Context, domain string, vacation backupfile.Vacation) (bool, error) {
	return fake.record(call("vacation", domain, vacation), "")
}

func (fake *settingsStandIn) EmailSettings(ctx context.Context, domain string, settings backupfile.EmailSettings) error {
	_, err := fake.record(call("email settings", domain, settings), "")
	return err
}

func (fake *settingsStandIn) FTPAccount(ctx context.Context, domain string, account backupfile.FTPAccount, password string) (bool, error) {
	return fake.record(call("ftp account", domain, account), password)
}

func (fake *settingsStandIn) FTPSettings(ctx context.Context, domain string, settings backupfile.FTPSettings) error {
	_, err := fake.record(call("ftp settings", domain, settings), "")
	return err
}

func (fake *settingsStandIn) Database(ctx context.Context, database, firstUser, password string) (bool, error) {
	return fake.record(call("database", database, firstUser), password)
}

func (fake *settingsStandIn) DatabaseUser(ctx context.Context, database, user, password string) (bool, error) {
	return fake.record(call("database user", database, user), password)
}

func (fake *settingsStandIn) Certificate(ctx context.Context, restored rootapi.RestoredCertificate) error {
	_, err := fake.record(call("certificate", restored.Domain, restored.HasPair), "")
	return err
}

func (fake *settingsStandIn) recorded() []string {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return slices.Clone(fake.calls)
}

// backupFileOf is the manifest of a backup of alice that holds the parts.
func backupFileOf(t *testing.T, manifest backupfile.Manifest) []byte {
	t.Helper()
	manifest.Version = backupfile.ManifestVersion
	if manifest.Username == "" {
		manifest.Username = "alice"
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func restoredWell(result rootapi.RestoreResult) func() (rootapi.RestoreResult, []string, error) {
	return func() (rootapi.RestoreResult, []string, error) { return result, nil, nil }
}

func (fixture *fixture) restore(parts []string, told Watcher, settings Settings) {
	fixture.t.Helper()
	if err := fixture.service.Restore(ctx, fixture.session("alice", ""), restoredFile, parts, told, settings); err != nil {
		fixture.t.Fatal(err)
	}
	fixture.service.Wait()
}

// A restore: the ticked parts that the manifest names, the domains of the backup that are the
// account's now and the rest named as skipped, the settings through the pages' functions in the
// plan's order, restore_backup with the databases the account has, each with its first user, the
// stored certificates served, the entry's four steps and the row done with what it did.
func TestARestoreRunsItsFourSteps(t *testing.T) {
	contents := reader{databases: []backupfile.Database{{Name: "alice_shop", Users: []string{"alice_admin", "alice_shop"}}, {Name: "alice_new", Users: []string{"alice_new"}}}}
	fixture := newFixture(t, contents)
	fixture.rootService.backupFile = backupFileOf(t, backupfile.Manifest{
		Parts:      []string{backupfile.PartDatabases, backupfile.PartPOPAccounts, backupfile.PartSubdomainLists, backupfile.PartDomainsDirectory, "passwords"},
		Domains:    []string{"alice.example", "gone.example"},
		Subdomains: map[string][]string{"alice.example": {"blog"}, "gone.example": {"shop"}},
		Mailboxes:  map[string][]backupfile.Mailbox{"alice.example": {{Name: "info", Size: "100"}}, "gone.example": {{Name: "sales", Size: "5"}}},
		Databases:  []backupfile.Database{{Name: "alice_shop", Users: []string{"alice_admin", "alice_shop"}}},
	})
	written := rootapi.RestoredFiles{Files: 4, Folders: 2, Ending: rootapi.EndedWhole, Databases: []rootapi.DatabaseImport{{Database: "alice_shop"}}}
	secrets := rootapi.RestoredSecrets{
		State: rootapi.SecretsOpened, Mail: rootapi.PutBack{Set: []string{"info@alice.example"}},
		Certificates: []rootapi.RestoredCertificate{{Domain: "alice.example", HasPair: true}},
	}
	fixture.rootService.restore = restoredWell(rootapi.RestoreResult{Written: written, Secrets: secrets})
	settings := &settingsStandIn{existing: []string{call("database", "alice_shop", "alice_admin")}}
	told := &watcher{}
	ticked := []string{backupfile.PartFTPAccounts, backupfile.PartDatabases, backupfile.PartPOPAccounts, backupfile.PartSubdomainLists, backupfile.PartDomainsDirectory}
	fixture.restore(ticked, told, settings)

	wantFields := rootapi.RestoreBackupFields{
		Username: "alice", File: restoredFile,
		Parts:     []string{backupfile.PartDomainsDirectory, backupfile.PartSubdomainLists, backupfile.PartPOPAccounts, backupfile.PartDatabases},
		Domains:   []string{"alice.example"},
		Databases: []rootapi.BackupDatabase{{Name: "alice_shop", User: "alice_admin"}},
	}
	if asked := fixture.rootService.restoreAsked; len(asked) != 1 || fmt.Sprint(asked[0]) != fmt.Sprint(wantFields) {
		t.Errorf("the root service was asked\n%+v, want\n%+v", asked, wantFields)
	}
	wantCalls := []string{
		call("subdomain", "alice.example", "blog"),
		call("mailbox", "alice.example", backupfile.Mailbox{Name: "info", Size: "100"}),
		call("database", "alice_shop", "alice_admin"),
		call("database user", "alice_shop", "alice_admin"),
		call("database user", "alice_shop", "alice_shop"),
		call("certificate", "alice.example", true),
	}
	if got := settings.recorded(); !slices.Equal(got, wantCalls) {
		t.Errorf("the pages' functions were called with\n%q, want\n%q", got, wantCalls)
	}
	notes := told.notes()
	if want := "begin alice: Read backup, Restore settings, Restore files and databases, Restore passwords and certificates; start 0; ended 0 failed=false [\"read backups/\\\"" + restoredFile + "\\\"\"]"; !strings.HasPrefix(notes, want) {
		t.Errorf("the entry was told\n%s, want it to begin with\n%s", notes, want)
	}
	if !strings.HasSuffix(notes, "start 3; ended 3 failed=false [\"Mail passwords put back: info@alice.example.\" \"Certificates put back: alice.example.\"]; end failed=false") {
		t.Errorf("the entry was told %s", notes)
	}
	job := fixture.job("alice")
	wantLines := []string{
		"Restored from " + restoredFile + ".",
		"Skipped, since they are not finished domains of this account now: gone.example.",
		"Subdomain lists: 0 set, 1 created, 0 left out.",
		"POP accounts: 0 set, 1 created, 0 left out.",
		"All user databases: 1 set, 2 created, 0 left out.",
		"Written: 4 files, 2 folders and 0 links.",
		"The database alice_shop was imported.",
		"Mail passwords put back: info@alice.example.",
		"Certificates put back: alice.example.",
	}
	if job.Kind != KindRestore || job.State != Done || job.File != restoredFile || !slices.Equal(job.ResultLines(), wantLines) {
		t.Errorf("the row is %+v with\n%q, want\n%q", job, job.ResultLines(), wantLines)
	}
}

// Rule (the manifest): every row's value goes to the feature's own function as the backup holds
// it, however wrong, and the function's refusal is what counts it as left out with its reason. A
// refused row stops nothing else; a database that is refused gets no users.
func TestEveryRowValueGoesToTheFeaturesRule(t *testing.T) {
	fixture := newFixture(t, reader{})
	domain := "alice.example"
	long := strings.Repeat("x", 300)
	manifest := backupfile.Manifest{
		Parts:          backupfile.Parts,
		Domains:        []string{domain},
		Subdomains:     map[string][]string{domain: {"../etc", long}},
		Mailboxes:      map[string][]backupfile.Mailbox{domain: {{Name: "a b", Size: "-1"}}},
		Forwarders:     map[string][]backupfile.Forwarder{domain: {{Name: "<script>", Destination: "not an address"}}},
		Autoresponders: map[string][]backupfile.Autoresponder{domain: {{Name: "x\n", Text: long, CC: "@"}}},
		Vacations:      map[string][]backupfile.Vacation{domain: {{Mailbox: "nobody", StartPart: "night", StartDate: "2026-13-40", EndPart: "?", EndDate: ""}}},
		EmailSettings:  map[string]backupfile.EmailSettings{domain: {CatchAllKind: "elsewhere", CatchAllAddress: "a@b@c", Blocks: []backupfile.SpamBlock{{Kind: "nothing", Value: "*"}}}},
		FTPAccounts:    map[string][]backupfile.FTPAccount{domain: {{Local: "-root", Access: "/../.."}}},
		FTPSettings:    map[string]backupfile.FTPSettings{domain: {IsOn: true, Upload: true, Welcome: long}},
		Databases:      []backupfile.Database{{Name: "bob_shop", Users: []string{"bob_admin"}}},
	}
	fixture.rootService.backupFile = backupFileOf(t, manifest)
	fixture.rootService.restore = restoredWell(rootapi.RestoreResult{})
	settings := &settingsStandIn{refuse: func(call string) error { return &accounts.FieldError{Message: "Refused by the page."} }}
	told := &watcher{}
	fixture.restore(backupfile.Parts, told, settings)

	wantCalls := []string{
		call("subdomain", domain, "../etc"),
		call("subdomain", domain, long),
		call("mailbox", domain, manifest.Mailboxes[domain][0]),
		call("forwarder", domain, manifest.Forwarders[domain][0]),
		call("autoresponder", domain, manifest.Autoresponders[domain][0]),
		call("vacation", domain, manifest.Vacations[domain][0]),
		call("email settings", domain, manifest.EmailSettings[domain]),
		call("ftp account", domain, manifest.FTPAccounts[domain][0]),
		call("ftp settings", domain, manifest.FTPSettings[domain]),
		call("database", "bob_shop", "bob_admin"),
	}
	if got := settings.recorded(); !slices.Equal(got, wantCalls) {
		t.Errorf("the pages' functions were called with\n%q\nwant\n%q", got, wantCalls)
	}
	job := fixture.job("alice")
	if job.State != Done || len(fixture.rootService.restoreAsked) != 1 {
		t.Fatalf("the row is %+v; refused rows must not end the restore", job)
	}
	outcomes := job.Result.Restore.Settings
	if len(outcomes) != len(partRestorers) {
		t.Fatalf("the outcomes are %+v, want one per part of rows", outcomes)
	}
	for _, outcome := range outcomes {
		if outcome.Set+outcome.Created != 0 || outcome.LeftOut != len(outcome.Reasons) || outcome.LeftOut == 0 {
			t.Errorf("the part %s counts %+v", outcome.Part, outcome)
		}
		for _, problem := range outcome.Reasons {
			if problem.Reason != "Refused by the page." {
				t.Errorf("%s was left out for %q", problem.Row, problem.Reason)
			}
		}
	}
	if !slices.Contains(job.ResultLines(), "<script>@alice.example was left out: Refused by the page.") {
		t.Errorf("the card says %q", job.ResultLines())
	}
}

// Rule: an error of the panel's own is counted with a sentence of its own, not its text.
func TestAFailureOfThePanelIsCountedWithoutItsText(t *testing.T) {
	outcome := PartOutcome{}
	outcome.count("info@alice.example", false, errors.New("database is locked"))
	if outcome.LeftOut != 1 || outcome.Reasons[0].Reason != panelFailedReason {
		t.Errorf("the outcome is %+v", outcome)
	}
}

// Rule: the password a created mailbox, FTP account or database user gets is 24 characters of
// a-z, A-Z and 0-9, which each of the three password rules takes, and no two are alike.
func TestTheRestorePasswordsPassEveryRule(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		password := newPassword()
		if len(password) != passwordLength || strings.Trim(password, passwordCharacters) != "" {
			t.Fatalf("the password %q is not 24 characters of a-z, A-Z and 0-9", password)
		}
		for rule, check := range map[string]func(string) error{"mail": mailrules.CheckPassword, "FTP": filerules.CheckFTPPassword, "database": dbrules.CheckPassword} {
			if err := check(password); err != nil {
				t.Errorf("the %s rule refuses %q: %v", rule, password, err)
			}
		}
		if seen[password] {
			t.Fatalf("the password %q came twice", password)
		}
		seen[password] = true
	}
}

// Rule: a backup made for another account, and a file that is no backup, end the restore at its
// first step with the sentence, before anything is changed.
func TestAForeignOrBrokenBackupChangesNothing(t *testing.T) {
	for _, test := range []struct {
		backupFile []byte
		want       string
	}{
		{backupFileOf(t, backupfile.Manifest{Username: "bob", Parts: backupfile.Parts}), "This backup was made for the account bob."},
		{[]byte(`{"version": 1, "username": "alice", "Username": "alice"}`), backupfile.ErrNotBackup.Error()},
		{backupFileOf(t, backupfile.Manifest{Parts: []string{backupfile.PartFTPSettings}}), errNoTickedPartInBackup.Error()},
	} {
		fixture := newFixture(t, reader{})
		fixture.rootService.backupFile = test.backupFile
		settings := &settingsStandIn{}
		told := &watcher{}
		fixture.restore([]string{backupfile.PartDatabases}, told, settings)
		job := fixture.job("alice")
		if job.State != Failed || !slices.Equal(job.ResultLines(), []string{test.want}) {
			t.Errorf("the row is %+v with %q, want %q", job, job.ResultLines(), test.want)
		}
		if len(settings.recorded()) != 0 || len(fixture.rootService.restoreAsked) != 0 {
			t.Errorf("a refused backup changed something: %q, %+v", settings.recorded(), fixture.rootService.restoreAsked)
		}
		if !strings.HasSuffix(told.notes(), "end failed=true") {
			t.Errorf("the entry was told %s", told.notes())
		}
	}
}

// Rule: the manifest's not_backup and too_large are ErrNotBackup for 112.
func TestTheManifestOfAFileThatIsNoBackup(t *testing.T) {
	fixture := newFixture(t, reader{})
	if _, err := fixture.service.Manifest(ctx, "alice", "notes.txt"); !errors.Is(err, backupfile.ErrNotBackup) {
		t.Errorf("a file that is no backup answered %v", err)
	}
}

// Rule: a restore is a long job of the account: refused while a backup runs, and its own row
// keeps the next one out until it ends.
func TestARestoreIsOneOfTheLongJobs(t *testing.T) {
	fixture := newFixture(t, reader{})
	fixture.rootService.release = make(chan struct{})
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), []string{backupfile.PartFTPSettings}, &watcher{}); err != nil {
		t.Fatal(err)
	}
	err := fixture.service.Restore(ctx, fixture.session("alice", ""), restoredFile, []string{backupfile.PartFTPSettings}, &watcher{}, &settingsStandIn{})
	if !errors.Is(err, ErrBusy) {
		t.Errorf("a restore beside a backup answered %v, want busy", err)
	}
	close(fixture.rootService.release)
	fixture.service.Wait()
	if err := fixture.service.Restore(ctx, fixture.session("alice", "hostco"), restoredFile, []string{backupfile.PartFTPSettings}, &watcher{}, &settingsStandIn{}); err != nil {
		t.Errorf("a restore by hostco acting answered %v while resellers may", err)
	}
	fixture.service.Wait()
}

// Rule: an admin's stop is seen between parts, and at a progress line of restore_backup.
func TestAStopOfARestore(t *testing.T) {
	fixture := newFixture(t, reader{})
	fixture.rootService.backupFile = backupFileOf(t, backupfile.Manifest{Parts: backupfile.Parts, Domains: []string{"alice.example"}})
	told := &watcher{isStopAsked: true}
	settings := &settingsStandIn{}
	fixture.restore([]string{backupfile.PartFTPSettings}, told, settings)
	if job := fixture.job("alice"); job.State != Stopped || job.Result.Problem != restoreStoppedSentence {
		t.Errorf("the row is %+v", job)
	}
	if !strings.HasSuffix(told.notes(), `ended 1 failed=true ["The restore was stopped."]; end stopped`) || len(settings.recorded()) != 0 {
		t.Errorf("the entry was told %s, the pages %q", told.notes(), settings.recorded())
	}

	fixture.rootService.progress = 1
	fixture.restore([]string{backupfile.PartDomainsDirectory}, told, settings)
	if job := fixture.job("alice"); job.State != Stopped {
		t.Errorf("a stop at a progress line left the row %+v", job)
	}
}

// Rule: when the connection of a restore with a database breaks before the answer, the doors are
// closed until the root service answers; what the settings step did stays in the row.
func TestABrokenRestoreClosesTheDoors(t *testing.T) {
	fixture := newFixture(t, reader{databases: []backupfile.Database{{Name: "alice_shop", Users: []string{"alice_shop"}}}})
	fixture.rootService.backupFile = backupFileOf(t, backupfile.Manifest{
		Parts: []string{backupfile.PartDatabases}, Databases: []backupfile.Database{{Name: "alice_shop", Users: []string{"alice_shop"}}},
	})
	fixture.rootService.restore = func() (rootapi.RestoreResult, []string, error) { return rootapi.RestoreResult{}, nil, errNotAnswered }
	fixture.rootService.doorAnswers = []error{errNotAnswered, nil}
	fixture.restore([]string{backupfile.PartDatabases}, &watcher{}, &settingsStandIn{})
	if fixture.rootService.doorsAsked != 2 {
		t.Errorf("the doors were asked to be closed %d times, want until answered", fixture.rootService.doorsAsked)
	}
	job := fixture.job("alice")
	if job.State != Failed || job.Result.Problem != noAnswerSentence || len(job.Result.Restore.Settings) != 1 {
		t.Errorf("the row is %+v", job)
	}
}

// Rule: a restore left "running" at a start reads failed, as a backup does.
func TestARestoreLeftRunningAtTheStart(t *testing.T) {
	fixture := newFixture(t, reader{})
	fixture.exec(`INSERT INTO account_jobs (username, kind, state, started, ended, file, result) VALUES ('alice', 'restore', 'running', 1, 0, ?, '{}')`, restoredFile)
	if err := fixture.service.FailRunning(ctx); err != nil {
		t.Fatal(err)
	}
	if job := fixture.job("alice"); job.Kind != KindRestore || job.State != Failed || !slices.Equal(job.ResultLines(), []string{"The panel was restarted."}) {
		t.Errorf("the row is %+v with %q", job, job.ResultLines())
	}
}

// The sentences of what restore_backup wrote and put back.
func TestTheRestoreSentences(t *testing.T) {
	written := rootapi.RestoredFiles{
		Files: 1, BadNames: rootapi.Tally{Count: 2, Names: []string{"a\x01"}}, Outside: rootapi.Tally{Count: 1}, Ending: rootapi.EndedBroken,
		Databases: []rootapi.DatabaseImport{{Database: "alice_shop", Problem: "ERROR 1064 (42000) at line 3"}},
	}
	want := []string{
		"Written: 1 files, 0 folders and 0 links.",
		"Skipped for their name: 2, among them a\x01.",
		"Skipped as outside the chosen parts: 1.",
		"The backup file broke off; what was restored before that stays.",
		"The import of the database alice_shop stopped: ERROR 1064 (42000) at line 3",
	}
	if got := writtenLines(written); !slices.Equal(got, want) {
		t.Errorf("the written lines are\n%q, want\n%q", got, want)
	}
	if got := secretsLines(rootapi.RestoredSecrets{State: rootapi.SecretsNotOpened}, nil); !slices.Equal(got, []string{rootapi.SecretsNotOpenedSentence}) {
		t.Errorf("a sealed part that does not open says %q", got)
	}
	opened := rootapi.RestoredSecrets{
		State: rootapi.SecretsOpened, FTP: rootapi.PutBack{NotSet: []string{"web@alice.example"}},
		Certificates: []rootapi.RestoredCertificate{{Domain: "alice.example"}, {Domain: "shop.example"}}, NotStored: []string{"old.example"},
	}
	want = []string{
		"FTP passwords not put back, since the names are not on this server: web@alice.example.",
		"Certificates put back: alice.example.",
		"Certificates not put back: old.example, shop.example.",
	}
	if got := secretsLines(opened, []string{"shop.example"}); !slices.Equal(got, want) {
		t.Errorf("the secrets lines are\n%q, want\n%q", got, want)
	}
}
