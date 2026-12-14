package rootservice

import (
	"encoding/json/v2"
	"errors"
	"os"
	"slices"
	"testing"

	"serverpanel/internal/rootapi"
)

// storagePublicKey is the public half of an Ed25519 key, as a .pub file holds it in its second
// field.
const storagePublicKey = aliceDeployKey

// withTransfers makes the files and folders that say transfers are installed under the stand-in /.
func withTransfers(t *testing.T, job *job) {
	t.Helper()
	for _, file := range []string{sftpProgram, sshKeygenProgram, transferUnitFile} {
		writeFile(t, job.path(file), "")
	}
	for _, folder := range []string{storageKeysFolder, transferFolder, runsFolder} {
		if err := os.MkdirAll(job.path(folder), 0o750); err != nil {
			t.Fatal(err)
		}
	}
}

// storageKeyMachine is a machine with transfers installed whose ssh-keygen writes the key and its
// public half where -f names, and notes how often it ran.
func storageKeyMachine(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	system := twoAccounts()
	job := newJob(t, system)
	withTransfers(t, job)
	system.answerCommand = func(command Command) ([]byte, error) {
		key := command.Arguments[len(command.Arguments)-1]
		writeFile(t, key, "private")
		writeFile(t, key+".pub", "ssh-ed25519 "+storagePublicKey+" server-panel backup storage 2\n")
		return nil, nil
	}
	return job, system
}

func storageKeyOf(t *testing.T, job *job, fields rootapi.StorageKeyFields) string {
	t.Helper()
	var key rootapi.DeployKey
	if err := json.Unmarshal(ask(t, job, rootapi.MakeStorageKey, fields), &key); err != nil {
		t.Fatal(err)
	}
	return key.PublicKey
}

// Rule: make_storage_key runs ssh-keygen as root for a key without a passphrase at
// keys/<number>, gives the key to panel-backup with mode 0600 and answers its public half.
func TestMakeStorageKey(t *testing.T) {
	job, system := storageKeyMachine(t)

	if key := storageKeyOf(t, job, rootapi.StorageKeyFields{Storage: 2}); key != storagePublicKey {
		t.Errorf("answered %q, want %q", key, storagePublicKey)
	}

	key := job.path("/var/lib/server-panel-backups/keys/2")
	want := [][]string{{"/usr/bin/ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "server-panel backup storage 2", "-f", key}}
	if commands := system.commandsRun(); !slices.EqualFunc(commands, want, slices.Equal) {
		t.Errorf("ran %q, want %q", commands, want)
	}
	if !slices.Contains(system.ownersSet, key+" panel-backup") {
		t.Errorf("gave %q, want the key to panel-backup", system.ownersSet)
	}
	if info, err := os.Stat(key); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the key is %v, %v; want mode 0600", info, err)
	}
}

// Rule: a key that is there is kept, and with replace a new one is made.
func TestMakeStorageKeyKeepsOrReplaces(t *testing.T) {
	job, system := storageKeyMachine(t)
	storageKeyOf(t, job, rootapi.StorageKeyFields{Storage: 2})

	storageKeyOf(t, job, rootapi.StorageKeyFields{Storage: 2})
	if commands := system.commandsRun(); len(commands) != 1 {
		t.Errorf("ran %q, want ssh-keygen once for a key that was there", commands)
	}

	storageKeyOf(t, job, rootapi.StorageKeyFields{Storage: 2, Replace: true})
	if commands := system.commandsRun(); len(commands) != 2 {
		t.Errorf("ran %q, want ssh-keygen again for a new key", commands)
	}
}

// Rule: make_storage_key takes a storage from 2 to 2147483647, answers unreachable on a server
// without transfers and failed when ssh-keygen fails or its public half is no Ed25519 key.
func TestMakeStorageKeyRefusals(t *testing.T) {
	for _, storage := range []int64{-1, 0, 1, 2147483648} {
		job, _ := storageKeyMachine(t)
		filesBefore := filesOf(t, job)
		wantCode(t, job, rootapi.MakeStorageKey, rootapi.StorageKeyFields{Storage: storage}, rootapi.CodeInvalid)
		checkNothingWasDone(t, job, filesBefore)
	}

	job, _ := storageKeyMachine(t)
	os.Remove(job.path(sftpProgram))
	wantCode(t, job, rootapi.MakeStorageKey, rootapi.StorageKeyFields{Storage: 2}, rootapi.CodeUnreachable)

	job, system := storageKeyMachine(t)
	system.answerCommand = func(Command) ([]byte, error) { return []byte("Saving key failed"), errors.New("exit status 1") }
	wantCode(t, job, rootapi.MakeStorageKey, rootapi.StorageKeyFields{Storage: 2}, rootapi.CodeFailed)

	job, system = storageKeyMachine(t)
	system.answerCommand = func(command Command) ([]byte, error) {
		key := command.Arguments[len(command.Arguments)-1]
		writeFile(t, key, "private")
		writeFile(t, key+".pub", "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAAgQDJ comment\n")
		return nil, nil
	}
	wantCode(t, job, rootapi.MakeStorageKey, rootapi.StorageKeyFields{Storage: 2}, rootapi.CodeFailed)
}

// Rule: remove_storage_key removes the key and its public half, and a key that is not there is
// fine.
func TestRemoveStorageKey(t *testing.T) {
	job, _ := storageKeyMachine(t)
	storageKeyOf(t, job, rootapi.StorageKeyFields{Storage: 2})

	ask(t, job, rootapi.RemoveStorageKey, rootapi.StorageNumberFields{Storage: 2})
	for _, file := range []string{storageKeyFile(2), storageKeyFile(2) + ".pub"} {
		if isThere, _ := exists(job.path(file)); isThere {
			t.Errorf("%s is still there", file)
		}
	}

	ask(t, job, rootapi.RemoveStorageKey, rootapi.StorageNumberFields{Storage: 2})
	wantCode(t, job, rootapi.RemoveStorageKey, rootapi.StorageNumberFields{Storage: 1}, rootapi.CodeInvalid)
}
