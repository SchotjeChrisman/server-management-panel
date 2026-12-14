package rootservice

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"serverpanel/internal/deployrules"
	"serverpanel/internal/rootapi"
)

// This file holds write_git_hosts: the host keys of the git servers accounts may deploy from, in
// the known_hosts every account's git reads through the ssh_config beside it. A fetch never trusts
// a host key that nobody looked at.

// Where the root service writes the two files; both are root's and everyone reads them.
const (
	gitFolder         = "/etc/server-panel/git"
	gitSSHConfigFile  = gitFolder + "/ssh_config"
	gitKnownHostsFile = gitFolder + "/known_hosts"
)

// gitSSHConfig is the whole ssh_config of every fetch: the same for everyone, and nothing of the
// account's own ~/.ssh/config is read beside it.
const gitSSHConfig = `Host *
    BatchMode yes
    StrictHostKeyChecking yes
    UserKnownHostsFile ` + gitKnownHostsFile + `
    GlobalKnownHostsFile /dev/null
    IdentitiesOnly yes
    IdentityAgent none
    ForwardAgent no
    PreferredAuthentications publickey
    ControlPath none
    UpdateHostKeys no
    CheckHostIP no
    ConnectTimeout 15
    ServerAliveInterval 15
    ServerAliveCountMax 4
`

var errGitHostTwice = errors.New("a git server is there twice")

func (job *job) writeGitHosts(fields rootapi.GitHostsFields) error {
	knownHosts, err := knownHostsOf(fields.Hosts)
	if err != nil {
		return err
	}
	if err := job.makeFolderWhenMissing(gitFolder, configurationDirMode, rootGroup); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if err := job.replaceGroupFile(gitSSHConfigFile, []byte(gitSSHConfig), configurationFileMode, rootGroup); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if err := job.replaceGroupFile(gitKnownHostsFile, []byte(knownHosts), configurationFileMode, rootGroup); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	return nil
}

// knownHostsOf checks the git servers, at most 100, each by its rules, no host with the same port
// twice and no line twice, and returns their known_hosts: a line per key, "<host> <type> <key>".
func knownHostsOf(hosts []rootapi.GitHost) (string, error) {
	if len(hosts) > deployrules.MaxGitServers {
		return "", deployrules.ErrTooManyServers
	}
	var places []deployrules.Place
	var file strings.Builder
	for _, host := range hosts {
		place, keys, err := checkGitHost(host)
		if err != nil {
			return "", fmt.Errorf("%s: %w", host.Host, err)
		}
		if slices.Contains(places, place) {
			return "", errGitHostTwice
		}
		places = append(places, place)
		for _, key := range keys {
			file.WriteString(place.KnownHostsName() + " " + key.Line() + "\n")
		}
	}
	return file.String(), nil
}

func checkGitHost(host rootapi.GitHost) (deployrules.Place, []deployrules.HostKey, error) {
	if err := deployrules.CheckHost(host.Host); err != nil {
		return deployrules.Place{}, nil, err
	}
	// ParsePort takes the port as it was typed, so a number is written back first.
	if _, err := deployrules.ParsePort(fmt.Sprint(host.Port)); err != nil {
		return deployrules.Place{}, nil, err
	}
	keys, err := deployrules.ParseHostKeys(strings.Join(host.Keys, "\n"))
	if err != nil {
		return deployrules.Place{}, nil, err
	}
	if len(keys) != len(host.Keys) {
		return deployrules.Place{}, nil, deployrules.ErrNoHostKeys
	}
	return deployrules.Place{Host: host.Host, Port: host.Port}, keys, nil
}

// isPinned says whether known_hosts, as the root service wrote it, names the place.
func (job *job) isPinned(place deployrules.Place) (bool, error) {
	content, err := os.ReadFile(job.path(gitKnownHostsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for line := range strings.Lines(string(content)) {
		name, _, _ := strings.Cut(line, " ")
		if name == place.KnownHostsName() {
			return true, nil
		}
	}
	return false, nil
}
