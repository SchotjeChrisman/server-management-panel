package rootservice

import (
	"encoding/json/jsontext"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/logparse"
	"serverpanel/internal/rootapi"
)

// This file holds read_ssh and write_ssh_server: what the SSH server does, and the panel's part
// of its configuration. On Ubuntu 26.04 the socket unit listens, not the server, so the ports of
// both are read: a change of the server's port reaches the socket only after a daemon-reload and
// a restart of the socket.

const (
	sshdProgram     = "/usr/sbin/sshd"
	sshServerFolder = "/etc/ssh/sshd_config.d"
	// sshServerFileName ends in .conf, which the server's Include takes; what is kept beside it
	// and the new copy do not.
	sshServerFileName = "00-server-panel.conf"
	sshServerFile     = sshServerFolder + "/" + sshServerFileName
	sshServerTemplate = "sshd.conf.tmpl"
	sshServerUnit     = "ssh.service"
	sshSocketUnit     = "ssh.socket"
	sshQuickLimit     = 10 * time.Second
	keyUsesLimit      = 20 * time.Second

	maxRootKeyFileBytes = 65536
	maxRootKeys         = 50
	maxKeyCommentBytes  = 64
	maxKeyUses          = 500
	maxJournalBytes     = 4194304
	rootLogin           = "root"
	// keyUsesPattern is one argument of journalctl, spaces and all.
	keyUsesPattern = "--grep=^Accepted publickey for "
	listenPrefix   = "Listen="
	listenSuffix   = " (Stream)"
)

// rootKeyFiles are root's own key files, which the server reads beside the panel's and the panel
// never changes.
var rootKeyFiles = []string{"/root/.ssh/authorized_keys", "/root/.ssh/authorized_keys2"}

var (
	errSSHNotInstalled  = errors.New("there is no SSH server on this server")
	errNoPasswordLogins = errors.New("password_logins is empty, on or off")
	errSSHNotAccepted   = errors.New("the SSH server did not accept the panel's file; the file that was there was put back")
)

// sshServerView is what the template writes.
type sshServerView struct {
	// PasswordAuthentication is yes, no, or empty for no line.
	PasswordAuthentication string
	KeyboardInteractiveOff bool
	RootKeyFile            string
	AccountKeysFolder      string
	AccountsGroup          string
}

func (job *job) checkSSHServerIsInstalled() error {
	return job.checkInstalled(errSSHNotInstalled, sshdProgram)
}

// readSSH answers the server's ports and password setting, the keys of root's own files and the
// logins with a key of the last 30 days.
func (job *job) readSSH(rootapi.NoFields) (jsontext.Value, error) {
	if err := job.checkSSHServerIsInstalled(); err != nil {
		return nil, err
	}
	server, err := job.readSSHServerSettings()
	if err != nil {
		return nil, err
	}
	socketPorts, err := job.readSSHSocketPorts()
	if err != nil {
		return nil, err
	}
	server.Ports = append(server.Ports, socketPorts...)
	slices.Sort(server.Ports)
	server.Ports = slices.Compact(server.Ports)
	server.RootKeys = job.readRootKeys()
	server.KeyUses = job.readKeyUses()
	return marshalResult(server)
}

// readSSHServerSettings takes the port lines and the password line of sshd -T.
func (job *job) readSSHServerSettings() (rootapi.SSHServer, error) {
	output, err := job.system.Run(Command{Program: sshdProgram, Arguments: []string{"-T"}, Timeout: sshQuickLimit})
	if err != nil {
		job.sayOutputOf(output)
		return rootapi.SSHServer{}, withCode(rootapi.CodeFailed, err)
	}
	server := rootapi.SSHServer{Ports: []int{}}
	for line := range strings.Lines(string(output)) {
		name, value, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		switch name {
		case "port":
			if port, isPort := carerules.ParsePort(value); isPort {
				server.Ports = append(server.Ports, port)
			}
		case "passwordauthentication":
			if value == "yes" || value == "no" {
				server.PasswordAuthentication = value
			}
		}
	}
	return server, nil
}

// readSSHSocketPorts takes the port of every stream the socket unit listens on, when it is loaded.
func (job *job) readSSHSocketPorts() ([]int, error) {
	output, err := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{"show", sshSocketUnit, "--property=LoadState,Listen"}, Timeout: sshQuickLimit})
	if err != nil {
		job.sayOutputOf(output)
		return nil, withCode(rootapi.CodeFailed, err)
	}
	lines := strings.Split(string(output), "\n")
	if !slices.Contains(lines, "LoadState=loaded") {
		return nil, nil
	}
	var ports []int
	for _, line := range lines {
		listened, isStream := strings.CutSuffix(strings.TrimPrefix(line, listenPrefix), listenSuffix)
		colon := strings.LastIndexByte(listened, ':')
		if !strings.HasPrefix(line, listenPrefix) || !isStream || colon < 0 {
			continue
		}
		if port, isPort := carerules.ParsePort(listened[colon+1:]); isPort {
			ports = append(ports, port)
		}
	}
	return ports, nil
}

// readRootKeys reads the keys of root's own files. A file that is not there, or cannot be read
// as a regular file, holds none.
func (job *job) readRootKeys() []rootapi.RootKey {
	keys := []rootapi.RootKey{}
	for _, file := range rootKeyFiles {
		text, err := readHead(job.path(file), maxRootKeyFileBytes)
		if err != nil {
			if !isMissing(err) {
				job.say("%s was not read: %v", file, err)
			}
			continue
		}
		for line := range strings.Lines(text) {
			key, isKey := rootKeyOf(strings.TrimSuffix(line, "\n"), file)
			if !isKey {
				continue
			}
			if len(keys) == maxRootKeys {
				return keys
			}
			keys = append(keys, key)
		}
	}
	return keys
}

// rootKeyOf reads a line of root's own files: a field that is a type of the list and the next one
// base64 by the key rule, options before them allowed; the comment is the rest of the line.
func rootKeyOf(line, file string) (rootapi.RootKey, bool) {
	fields := strings.Fields(line)
	for index := 0; index+1 < len(fields); index++ {
		key, err := carerules.ParseKey(fields[index], fields[index+1])
		if err != nil {
			continue
		}
		return rootapi.RootKey{
			SSHKey:      rootapi.SSHKey{Type: key.Type, Key: key.Base64()},
			Fingerprint: key.Fingerprint(),
			Comment:     safeComment(strings.Join(fields[index+2:], " ")),
			File:        file,
		}, true
	}
	return rootapi.RootKey{}, false
}

// safeComment cuts a key's comment at 64 bytes and makes every byte outside printable ASCII "?".
func safeComment(comment string) string {
	cut := []byte(comment[:min(len(comment), maxKeyCommentBytes)])
	for index, character := range cut {
		if character < ' ' || character > '~' {
			cut[index] = '?'
		}
	}
	return string(cut)
}

// readKeyUses reads the SSH server's logins with a key of the last 30 days and keeps the newest
// per login and fingerprint. journalctl's exit is not trusted to tell "no line" from a failure,
// so what it printed is read either way.
func (job *job) readKeyUses() []rootapi.KeyUse {
	output, err := job.system.Run(Command{Program: journalctlProgram, Arguments: []string{
		"--unit=" + sshServerUnit, "--since=-30days", "--output=short-unix", "--no-pager", "--quiet", keyUsesPattern,
	}, Timeout: keyUsesLimit})
	if err != nil {
		job.say("journalctl: %v", err)
	}
	return newestKeyUses(lastBytes(output, maxJournalBytes))
}

// newestKeyUses keeps the newest login per login and fingerprint, at most the cap, in the order
// of login and fingerprint.
func newestKeyUses(journal string) []rootapi.KeyUse {
	newest := map[[2]string]int64{}
	for line := range strings.Lines(journal) {
		accepted, isAccepted := logparse.ParseAcceptedKey(strings.TrimSuffix(line, "\n"))
		if !isAccepted || (accepted.Login != rootLogin && rootapi.ValidUsername(accepted.Login) != nil) {
			continue
		}
		pair := [2]string{accepted.Login, accepted.Fingerprint}
		moment, isKnown := newest[pair]
		if !isKnown && len(newest) == maxKeyUses {
			continue
		}
		newest[pair] = max(moment, accepted.Moment.Unix())
	}
	uses := []rootapi.KeyUse{}
	for pair, moment := range newest {
		uses = append(uses, rootapi.KeyUse{Login: pair[0], Fingerprint: pair[1], MomentUnix: moment})
	}
	slices.SortFunc(uses, func(one, other rootapi.KeyUse) int {
		return strings.Compare(one.Login+" "+one.Fingerprint, other.Login+" "+other.Fingerprint)
	})
	return uses
}

// writeSSHServer writes the panel's file, has the server test the whole configuration, and
// reloads it when the test passes; otherwise the file that was there is put back.
func (job *job) writeSSHServer(fields rootapi.SSHServerFields) error {
	view, err := sshServerViewOf(fields.PasswordLogins)
	if err != nil {
		return err
	}
	if err := job.checkSSHServerIsInstalled(); err != nil {
		return err
	}
	content, err := render(sshServerTemplate, view)
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if err := job.stage(sshServerFile, content); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	kept, err := job.keptFiles(filepath.Dir(sshServerFile), func(fileName string) bool { return fileName == sshServerFileName })
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if output, err := job.system.Run(Command{Program: sshdProgram, Arguments: []string{"-t"}, Timeout: sshQuickLimit}); err != nil {
		job.sayOutputOf(output)
		return withCode(rootapi.CodeFailed, errors.Join(errSSHNotAccepted, job.putBackKept(kept)))
	}
	if err := job.dropKept(kept); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if err := job.run(Command{Program: systemctlProgram, Arguments: []string{"try-reload-or-restart", sshServerUnit}}); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	job.say("reloaded %s", sshServerUnit)
	return nil
}

// sshServerViewOf turns the setting into the file's lines: on writes the first line with yes, off
// the first two with no, the empty word neither.
func sshServerViewOf(passwordLogins string) (sshServerView, error) {
	view := sshServerView{RootKeyFile: rootKeyFile, AccountKeysFolder: accountKeysFolder, AccountsGroup: rootapi.AccountsGroup}
	switch passwordLogins {
	case rootapi.PasswordLoginsUnset:
	case rootapi.PasswordLoginsOn:
		view.PasswordAuthentication = "yes"
	case rootapi.PasswordLoginsOff:
		view.PasswordAuthentication = "no"
		view.KeyboardInteractiveOff = true
	default:
		return sshServerView{}, errNoPasswordLogins
	}
	return view, nil
}
