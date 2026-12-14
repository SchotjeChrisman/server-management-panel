package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"strings"
	"syscall"
	"testing"

	"serverpanel/internal/rootapi"
)

// aliceDeployKey is the public half of an Ed25519 key, as key.pub holds it in its second field.
const aliceDeployKey = "AAAAC3NzaC1lZDI1NTE5AAAAIDGb/4+0Phn+F+29BtteVvl4hveALr6VEBYeKloQyaC1"

// withGit makes the files that say git is installed under the stand-in /.
func withGit(t *testing.T, job *job) {
	t.Helper()
	for _, file := range []string{gitProgram, sshKeygenProgram, deployUnitFile} {
		writeFile(t, job.path(file), "")
	}
	if err := os.MkdirAll(job.path(deployTasksFolder), 0o711); err != nil {
		t.Fatal(err)
	}
}

// deployKeyMachine is prepareMachine's with alice's site, so the root service's record names
// her domain, and with git installed.
func deployKeyMachine(t *testing.T, system *fakeSystem) *job {
	t.Helper()
	job := prepareMachine(t, system)
	ask(t, job, rootapi.WriteSite, aliceSite())
	withGit(t, job)
	system.groupsSet = nil
	return job
}

func aliceKeyFields(replace bool) rootapi.DeployKeyFields {
	return rootapi.DeployKeyFields{Username: alice, Domain: aliceDomain, Replace: replace}
}

// Rule: make_deploy_key has the account-work copy make the key in the domain's deploy folder
// and answers the public half it read back.
func TestMakeDeployKey(t *testing.T) {
	skipBelowAccountUids(t)
	for _, replace := range []bool{false, true} {
		system := twoAccounts()
		system.workResult = jsontext.Value(`{"public_key":"` + aliceDeployKey + `"}`)
		job := deployKeyMachine(t, system)

		result := ask(t, job, rootapi.MakeDeployKey, aliceKeyFields(replace))

		var key rootapi.DeployKey
		if err := json.Unmarshal(result, &key); err != nil || key.PublicKey != aliceDeployKey {
			t.Errorf("answered %s, %v", result, err)
		}
		tasks := system.tasksGiven()
		if len(tasks) != 1 || tasks[0].Operation != rootapi.MakeDeployKey || tasks[0].Domain != aliceDomain || tasks[0].Replace != replace {
			t.Errorf("gave the copy %+v, want the deploy key of %s with replace %t", tasks, aliceDomain, replace)
		}
	}
}

// Rule: make_deploy_key wants a panel account, a domain the record names as that account's and
// git installed, and takes from the copy only the public half of an Ed25519 key.
func TestMakeDeployKeyRefusals(t *testing.T) {
	skipBelowAccountUids(t)
	tests := []struct {
		about      string
		fields     rootapi.DeployKeyFields
		workResult string
		withoutGit bool
		code       string
	}{
		{about: "another account's domain", fields: rootapi.DeployKeyFields{Username: alice, Domain: bobDomain}, code: rootapi.CodeInvalid},
		{about: "a domain without a record", fields: rootapi.DeployKeyFields{Username: alice, Domain: "other.example"}, code: rootapi.CodeInvalid},
		{about: "a domain that is no domain", fields: rootapi.DeployKeyFields{Username: alice, Domain: "../etc"}, code: rootapi.CodeInvalid},
		{about: "no account", fields: rootapi.DeployKeyFields{Username: "carol123", Domain: aliceDomain}, code: rootapi.CodeInvalid},
		{about: "git not installed", fields: aliceKeyFields(false), withoutGit: true, code: rootapi.CodeUnreachable},
		{about: "an RSA key from the copy", fields: aliceKeyFields(false), workResult: `{"public_key":"` + strings.Fields(rsaHostKey)[1] + `"}`, code: rootapi.CodeFailed},
		{about: "a key with more from the copy", fields: aliceKeyFields(false), workResult: `{"public_key":"` + aliceDeployKey + `","x":1}`, code: rootapi.CodeFailed},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			system := twoAccounts()
			system.workResult = jsontext.Value(test.workResult)
			job := prepareMachine(t, system)
			ask(t, job, rootapi.WriteSite, aliceSite())
			if !test.withoutGit {
				withGit(t, job)
			}

			wantCode(t, job, rootapi.MakeDeployKey, test.fields, test.code)
			if test.workResult == "" && len(system.tasksGiven()) != 0 {
				t.Errorf("gave the copy %+v, want nothing", system.tasksGiven())
			}
		})
	}
}

// The copy's part, with the real ssh-keygen: the deploy folder with mode 0700, a key that stays
// until it is replaced, and the public half from key.pub.
func TestMakeDeployKeyInHome(t *testing.T) {
	if _, err := os.Stat(sshKeygenProgram); err != nil {
		t.Skipf("%s is not here", sshKeygenProgram)
	}
	homePath := t.TempDir()
	if err := os.MkdirAll(homePath+"/domains/"+aliceDomain, 0o755); err != nil {
		t.Fatal(err)
	}
	home, err := os.OpenRoot(homePath)
	if err != nil {
		t.Fatal(err)
	}
	defer home.Close()

	first, err := makeDeployKeyInHome(home, homePath, aliceDomain, false)
	if err != nil {
		t.Fatal(err)
	}
	again, err := makeDeployKeyInHome(home, homePath, aliceDomain, false)
	if err != nil || again != first {
		t.Errorf("a second make without replace answered %v, %v; want the same key %v", again, err, first)
	}
	replaced, err := makeDeployKeyInHome(home, homePath, aliceDomain, true)
	if err != nil || replaced == first {
		t.Errorf("a make with replace answered %v, %v; want a new key", replaced, err)
	}
	info, err := os.Stat(homePath + "/" + deployFolder(aliceDomain))
	if err != nil || info.Mode().Perm() != deployFolderMode {
		t.Errorf("the deploy folder: %v, %v; want mode 0700", info, err)
	}
	publicKey := readFile(t, homePath+"/"+deployFolder(aliceDomain)+"/key.pub")
	if want := "ssh-ed25519 " + replaced.PublicKey + " " + aliceDomain + " deploy key\n"; publicKey != want {
		t.Errorf("key.pub holds %q, want %q", publicKey, want)
	}
}

// A key.pub the account made a named pipe is refused without waiting for a writer.
func TestReadPublicKeyRefusesAPipe(t *testing.T) {
	homePath := t.TempDir()
	if err := syscall.Mkfifo(homePath+"/key.pub", 0o600); err != nil {
		t.Fatal(err)
	}
	home, err := os.OpenRoot(homePath)
	if err != nil {
		t.Fatal(err)
	}
	defer home.Close()

	if _, err := readPublicKey(home, "key.pub"); err == nil {
		t.Error("a pipe was read as key.pub")
	}
}
