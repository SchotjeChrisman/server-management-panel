package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"serverpanel/internal/deployrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// This file holds make_deploy_key: the key a domain's deployments fetch with. It belongs to the
// domain and lies in the account's home, so it opens only what that account's repository lets it
// open. The account-work copy makes it with ssh-keygen, as the account.

// What tells whether git is installed: the programs, the deploy unit's file and the folder of
// the deployments' tasks, which the install step makes.
const (
	gitProgram        = "/usr/bin/git"
	sshKeygenProgram  = "/usr/bin/ssh-keygen"
	deployUnitFile    = "/etc/systemd/system/server-panel-deploy@.service"
	deployTasksFolder = "/var/lib/server-panel-deploy"
)

// The deploy folder of a domain, in the account's home, and what is in it.
const (
	deployFolderMode      = 0o700
	deployKeyName         = "key"
	deployPublicKeyName   = "key.pub"
	deployRepositoryName  = "repo"
	deployScriptName      = "script"
	maxPublicKeyFileBytes = 1000
)

// copyProgramEnvironment is all a program the account-work copy starts gets to see.
var copyProgramEnvironment = []string{"LANG=C", "PATH=/usr/bin:/bin"}

var (
	errGitNotInstalled = errors.New("git is not installed on this server")
	errNoPublicKey     = errors.New("key.pub holds no public key")
)

// deployFolder is the deploy folder of a domain, counted from the home.
func deployFolder(domain string) string {
	return "domains/" + domain + "/deploy"
}

func (job *job) makeDeployKey(fields rootapi.DeployKeyFields) (jsontext.Value, error) {
	account, err := job.deployAccount(fields.Username, fields.Domain)
	if err != nil {
		return nil, err
	}
	if err := job.checkGitIsInstalled(); err != nil {
		return nil, err
	}
	answer, err := job.accountWork(account, AccountTask{Operation: rootapi.MakeDeployKey, Domain: fields.Domain, Replace: fields.Replace})
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	// The copy runs as the account, so its answer is taken only in the form of a deploy key.
	var key rootapi.DeployKey
	if err := json.Unmarshal(answer, &key, json.RejectUnknownMembers(true)); err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	if _, err := deployrules.ParseDeployKey(key.PublicKey); err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	job.say("the deploy key of %s is there", fields.Domain)
	return json.Marshal(key)
}

// deployAccount checks the two fields every deploy operation has: a panel account whose home is
// a folder of its own, and a domain the root service's record names as that account's.
func (job *job) deployAccount(username, domain string) (Account, error) {
	if err := siterules.CheckDomain(domain); err != nil {
		return Account{}, err
	}
	account, err := job.homeAccount(username)
	if err != nil {
		return Account{}, err
	}
	return account, job.checkDomainIsTheAccounts(username, domain)
}

func (job *job) checkGitIsInstalled() error {
	for _, path := range []string{gitProgram, sshKeygenProgram, deployUnitFile, deployTasksFolder} {
		isThere, err := exists(job.path(path))
		if err != nil {
			return withCode(rootapi.CodeUnreachable, err)
		}
		if !isThere {
			return withCode(rootapi.CodeUnreachable, errGitNotInstalled)
		}
	}
	return nil
}

// makeDeployKeyInHome is the copy's part of make_deploy_key, as the account: the deploy folder
// when it is missing, the key when it is not there, with replace a new one, and the public half
// read back from key.pub.
func makeDeployKeyInHome(home *os.Root, homePath, domain string, replace bool) (rootapi.DeployKey, error) {
	folder := deployFolder(domain)
	if err := home.Mkdir(folder, deployFolderMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return rootapi.DeployKey{}, err
	}
	key := folder + "/" + deployKeyName
	publicKey := folder + "/" + deployPublicKeyName
	if replace {
		for _, name := range []string{key, publicKey} {
			if err := home.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return rootapi.DeployKey{}, err
			}
		}
	}
	_, err := home.Lstat(key)
	if errors.Is(err, fs.ErrNotExist) {
		err = runSSHKeygen(homePath+"/"+key, domain)
	}
	if err != nil {
		return rootapi.DeployKey{}, err
	}
	return readPublicKey(home, publicKey)
}

// runSSHKeygen makes an Ed25519 key without a passphrase. The comment is the panel's own words;
// a page never reads it from the file.
func runSSHKeygen(path, domain string) error {
	program := exec.Command(sshKeygenProgram, "-q", "-t", "ed25519", "-N", "", "-C", domain+" deploy key", "-f", path)
	program.Env = copyProgramEnvironment
	written := &boundedBuffer{maxBytes: maxPublicKeyFileBytes}
	program.Stdout = written
	program.Stderr = written
	if err := program.Run(); err != nil {
		return fmt.Errorf("ssh-keygen: %w: %s", err, strings.TrimSpace(written.content.String()))
	}
	return nil
}

// readPublicKey returns the second field of key.pub, a regular file of at most 1000 bytes. It
// is opened without waiting, as the copy opens every file the account could have put there.
func readPublicKey(home *os.Root, name string) (rootapi.DeployKey, error) {
	file, err := home.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return rootapi.DeployKey{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return rootapi.DeployKey{}, err
	}
	if !info.Mode().IsRegular() {
		return rootapi.DeployKey{}, errNotRegularFile
	}
	content, err := io.ReadAll(io.LimitReader(file, maxPublicKeyFileBytes+1))
	if err != nil {
		return rootapi.DeployKey{}, err
	}
	fields := strings.Fields(string(content))
	if len(content) > maxPublicKeyFileBytes || len(fields) < 2 {
		return rootapi.DeployKey{}, errNoPublicKey
	}
	return rootapi.DeployKey{PublicKey: fields[1]}, nil
}
