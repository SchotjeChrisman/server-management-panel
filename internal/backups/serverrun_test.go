package backups

import (
	"errors"
	"slices"
	"testing"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/rootapi"
)

const testRun = "20261212-030000"

func neverStop() bool { return false }

// Rule: an account's backup for a run asks for every part into the run, without a threshold,
// says how many domains and databases the file holds, notes "Last backup" of each database it
// dumped, and leaves the account's own row alone.
func TestABackupForARunHasEveryPart(t *testing.T) {
	fixture := shopFixture(t)
	fixture.rootService.finish = func() (rootapi.BackupResult, []string, error) {
		return rootapi.BackupResult{File: "alice.tar.gz", Size: 2048}, []string{"wrote"}, nil
	}
	backup, err := fixture.service.BackUpForRun(ctx, "alice", testRun, neverStop)
	if err != nil {
		t.Fatal(err)
	}
	asked := fixture.rootService.asked[0]
	if asked.Destination != rootapi.DestinationRun || asked.Run != testRun || !slices.Equal(asked.Parts, backupfile.Parts) || asked.MaxHomeBytes != 0 {
		t.Errorf("the root service was asked %+v, want every part into the run without a threshold", asked)
	}
	if backup.Domains != 1 || backup.Databases != 1 || backup.Result.Size != 2048 || backup.IsWithoutDatabases || !slices.Equal(backup.Output, []string{"wrote"}) {
		t.Errorf("the backup is %+v, want 1 domain and the 1 database with a user", backup)
	}
	if backedUp := fixture.lastBackups(); !backedUp["alice_shop"] || len(backedUp) != 1 {
		t.Errorf("last backups %v, want alice_shop", backedUp)
	}
	if _, found, _ := fixture.service.Job(ctx, "alice"); found {
		t.Error("the account's own row was written")
	}
}

// Rule: a kept-out account is backed up without its databases, and the result says so.
func TestAKeptOutAccountIsBackedUpWithoutItsDatabases(t *testing.T) {
	fixture := shopFixture(t)
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'alice'")
	backup, err := fixture.service.BackUpForRun(ctx, "alice", testRun, neverStop)
	if err != nil {
		t.Fatal(err)
	}
	asked := fixture.rootService.asked[0]
	if slices.Contains(asked.Parts, backupfile.PartDatabases) || len(asked.Databases) != 0 || len(asked.Parts) != len(backupfile.Parts)-1 {
		t.Errorf("the root service was asked %+v, want every part but the databases", asked)
	}
	if !backup.IsWithoutDatabases || backup.Databases != 0 {
		t.Errorf("the backup is %+v, want it without databases", backup)
	}
}

// Rule: an account the root service has no room for answers ErrBusy, which a run asks again.
func TestABusyAccountInARunAnswersBusy(t *testing.T) {
	fixture := shopFixture(t)
	fixture.rootService.startErr = &rootapi.RefusedError{Reason: rootapi.CodeBusy}
	if _, err := fixture.service.BackUpForRun(ctx, "alice", testRun, neverStop); !errors.Is(err, ErrBusy) {
		t.Errorf("answered %v, want ErrBusy", err)
	}
}

// Rule: a stop asked while the backup runs ends it.
func TestAStopEndsABackupForARun(t *testing.T) {
	fixture := shopFixture(t)
	fixture.rootService.progress = 1
	backup, err := fixture.service.BackUpForRun(ctx, "alice", testRun, func() bool { return true })
	if !errors.Is(err, errStopped) || !slices.Contains(backup.Output, stoppedSentence) {
		t.Errorf("answered %+v, %v, want stopped", backup, err)
	}
}
