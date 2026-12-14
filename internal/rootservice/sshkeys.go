package rootservice

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
)

// This file holds the key files the SSH server reads for root and for the panel's accounts,
// write_account_ssh, which also sets an account's shell, and lock_system_user. Only the root
// service writes these files: a key in an account's own home counts for nothing, because the
// panel's part of the server's configuration points the server at them alone. A key file holds
// one line "<type> <base64>" per key, both written anew from the parsed key, so no option and no
// comment reaches it.

const (
	usermodProgram = "/usr/sbin/usermod"
	panelSSHFolder = "/etc/server-panel/ssh"
	rootKeyFile    = panelSSHFolder + "/root"
	// accountKeysFolder holds a file per account with shell access, named after it. The server
	// reads it as the account, through the account's group.
	accountKeysFolder = panelSSHFolder + "/accounts"
	shellWithAccess   = "/bin/bash"
	passwdFile        = "/etc/passwd"
	shadowFile        = "/etc/shadow"
	// shadowExpiryField is the field of a line of /etc/shadow with the day the account expires;
	// expiredIn1970 is what usermod --expiredate 1 writes there.
	shadowExpiryField = 7
	passwdShellField  = 6
	expiredIn1970     = "1"
	keygenLimit       = 10 * time.Second

	rootKeyFileMode    fs.FileMode = 0o644
	accountKeyFileMode fs.FileMode = 0o640
)

var (
	errKeysWithoutShell = errors.New("keys are only given to an account with shell access")
	errKeyFileNotRead   = errors.New("ssh-keygen did not read every key of the file as it was written")
	errNoSuchUserLine   = errors.New("the system's user files have no line of that user")
)

func accountKeyFile(username string) string {
	return accountKeysFolder + "/" + username
}

// parseKeys checks every key of a request by the key rule and the keys of one login together.
func parseKeys(sent []rootapi.SSHKey) ([]carerules.PublicKey, error) {
	keys := make([]carerules.PublicKey, len(sent))
	for index, key := range sent {
		parsed, err := carerules.ParseKey(key.Type, key.Key)
		if err != nil {
			return nil, err
		}
		keys[index] = parsed
	}
	return keys, carerules.CheckKeys(keys)
}

// writeRootKeys writes the panel's key file of root whole, or removes it when there are no keys.
func (job *job) writeRootKeys(fields rootapi.RootKeysFields) error {
	keys, err := parseKeys(fields.Keys)
	if err != nil {
		return err
	}
	if err := job.checkSSHServerIsInstalled(); err != nil {
		return err
	}
	return failedUnlessCoded(job.writeKeyFile(rootKeyFile, keys, rootKeyFileMode, rootGroup))
}

// writeAccountSSH sets the account's shell from whether it has shell access, then writes its key
// file. Without an SSH server the key file is left out: the shell is all there is to set.
func (job *job) writeAccountSSH(fields rootapi.AccountSSHFields) error {
	if _, err := job.panelAccount(fields.Username); err != nil {
		return err
	}
	keys, err := parseKeys(fields.Keys)
	if err != nil {
		return err
	}
	if len(keys) > 0 && !fields.ShellAccess {
		return errKeysWithoutShell
	}
	if err := job.setShell(fields.Username, fields.ShellAccess); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if len(keys) > 0 {
		if err := job.checkSSHServerIsInstalled(); err != nil {
			job.say("left the key file of %s out: %v", fields.Username, err)
			return nil
		}
	}
	return failedUnlessCoded(job.writeKeyFile(accountKeyFile(fields.Username), keys, accountKeyFileMode, fields.Username))
}

// setShell gives the user the shell of its access, and runs nothing for a shell that is right.
func (job *job) setShell(username string, hasShellAccess bool) error {
	wanted := noLoginShell
	if hasShellAccess {
		wanted = shellWithAccess
	}
	shell, err := job.userFileField(passwdFile, username, passwdShellField)
	if err != nil {
		return err
	}
	if shell == wanted {
		return nil
	}
	if err := job.run(Command{Program: usermodProgram, Arguments: []string{"--shell", wanted, "--", username}}); err != nil {
		return err
	}
	job.say("gave %s the shell %s", username, wanted)
	return nil
}

// writeKeyFile writes a key file whole: as a new file with its mode and group, which ssh-keygen
// must read key for key, then renamed over the old one. Without keys it removes the file.
func (job *job) writeKeyFile(file string, keys []carerules.PublicKey, mode fs.FileMode, group string) error {
	if len(keys) == 0 {
		return job.removeKeyFile(file)
	}
	var content strings.Builder
	for _, key := range keys {
		content.WriteString(key.Line() + "\n")
	}
	newFile, err := job.writeNewGroupFile(file, []byte(content.String()), mode, group)
	if err != nil {
		return err
	}
	if err := job.checkKeyFile(newFile, keys); err != nil {
		return errors.Join(err, os.Remove(newFile))
	}
	return job.renameNewGroupFile(file)
}

func (job *job) removeKeyFile(file string) error {
	err := os.Remove(job.path(file))
	if isMissing(err) {
		return nil
	}
	if err != nil {
		return err
	}
	job.say("removed %s", file)
	return nil
}

// checkKeyFile has ssh-keygen read the file. It skips a line it cannot read and still exits 0, so
// it must print exactly one line per key, in order, each with that key's fingerprint and, for an
// RSA key, enough bits.
func (job *job) checkKeyFile(path string, keys []carerules.PublicKey) error {
	output, err := job.system.Run(Command{Program: sshKeygenProgram, Arguments: []string{"-l", "-f", path}, Timeout: keygenLimit})
	if err != nil {
		job.sayOutputOf(output)
		return err
	}
	lines := strings.Split(strings.TrimSuffix(string(output), "\n"), "\n")
	if len(lines) != len(keys) {
		job.sayOutputOf(output)
		return errKeyFileNotRead
	}
	for index, line := range lines {
		if !isKeygenLineOf(line, keys[index]) {
			job.say("%s", line)
			return errKeyFileNotRead
		}
	}
	return nil
}

// isKeygenLineOf says whether a line of ssh-keygen -l, "<bits> <fingerprint> <comment> (<type>)",
// is of the key.
func isKeygenLineOf(line string, key carerules.PublicKey) bool {
	fields := strings.Fields(line)
	if len(fields) < 2 || fields[1] != key.Fingerprint() {
		return false
	}
	bits, err := strconv.Atoi(fields[0])
	return err == nil && (key.Type != carerules.RSAKeyType || bits >= carerules.MinRSABits)
}

// userFileField returns a field of the user's line in /etc/passwd or /etc/shadow.
func (job *job) userFileField(file, username string, field int) (string, error) {
	content, err := os.ReadFile(job.path(file))
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(content)) {
		fields := strings.Split(strings.TrimSuffix(line, "\n"), ":")
		if fields[0] == username && len(fields) > field {
			return fields[field], nil
		}
	}
	return "", fmt.Errorf("%w: %s", errNoSuchUserLine, username)
}

// lockSystemUser expires the account's system user, which closes SSH with a key, su and
// everything else that asks PAM whether the account is valid, or clears the expiry date. A user
// already in step runs no program.
func (job *job) lockSystemUser(fields rootapi.LockSystemUserFields) error {
	if _, err := job.panelAccount(fields.Username); err != nil {
		return err
	}
	expiry, err := job.userFileField(shadowFile, fields.Username, shadowExpiryField)
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	wanted, done := "", "unlocked"
	if fields.Locked {
		wanted, done = expiredIn1970, "locked"
	}
	if expiry == wanted {
		job.say("%s is %s already", fields.Username, done)
		return nil
	}
	if err := job.run(Command{Program: usermodProgram, Arguments: []string{"--expiredate", wanted, "--", fields.Username}}); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	job.say("%s %s", done, fields.Username)
	return nil
}
