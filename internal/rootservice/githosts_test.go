package rootservice

import (
	"os"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

// Host key lines ssh-keygen made, for the git servers of these tests.
const (
	ed25519HostKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDGb/4+0Phn+F+29BtteVvl4hveALr6VEBYeKloQyaC1"
	ecdsaHostKey   = "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBBceU6m78qUlQMuWk76ikK2LG3lywCwOjFjg5YbpXhVrydzKSOwuPcYmaTn9qfMK9aP1++ZjEJBBcik9VQQ2Zlw="
	rsaHostKey     = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAAgQDJfF0Fo+BBKcklx/Ta/6us01WgSZIcVo1+TVVKplTpmeSPGreYxhIDD+htwW1I+tkBsmIpr9ytNIS8JOueX8hWeiizVcS135Ws1SD9Tb4Y4pqUZm3vbnB3e9aki/2gsnWHEqF3e45lgoK1o9vwbL9GD3iVxS37X29fx0LubdDjyQ=="
)

func twoGitHosts() rootapi.GitHostsFields {
	return rootapi.GitHostsFields{Hosts: []rootapi.GitHost{
		{Host: "github.com", Port: 22, Keys: []string{ed25519HostKey, ecdsaHostKey}},
		{Host: "git.example.net", Port: 2222, Keys: []string{rsaHostKey}},
	}}
}

// Rule: write_git_hosts writes ssh_config from its fixed text and known_hosts with a line per
// key, the host alone for port 22 and [host]:port for any other, both root's with mode 0644, and
// runs no program.
func TestWriteGitHosts(t *testing.T) {
	system := twoAccounts()
	job := newJob(t, system)

	ask(t, job, rootapi.WriteGitHosts, twoGitHosts())

	checkGolden(t, "git-ssh-config", []byte(readFile(t, job.path(gitSSHConfigFile))))
	checkGolden(t, "known-hosts", []byte(readFile(t, job.path(gitKnownHostsFile))))
	for _, file := range []string{gitSSHConfigFile, gitKnownHostsFile} {
		info, err := os.Stat(job.path(file))
		if err != nil || info.Mode().Perm() != 0o644 {
			t.Errorf("%s: %v, %v; want mode 0644", file, info, err)
		}
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want no program", commands)
	}
}

// An empty list leaves no git server pinned.
func TestWriteGitHostsWithoutServers(t *testing.T) {
	job := newJob(t, twoAccounts())
	ask(t, job, rootapi.WriteGitHosts, twoGitHosts())

	ask(t, job, rootapi.WriteGitHosts, rootapi.GitHostsFields{Hosts: []rootapi.GitHost{}})

	if content := readFile(t, job.path(gitKnownHostsFile)); content != "" {
		t.Errorf("known_hosts holds %q, want nothing", content)
	}
}

// Rule: write_git_hosts checks every host, port and key line by its rule, no host with the same
// port twice, no line twice and at most 100 servers, and writes nothing for a request that breaks
// one.
func TestWriteGitHostsRefusals(t *testing.T) {
	withHost := func(change func(host *rootapi.GitHost)) rootapi.GitHostsFields {
		fields := twoGitHosts()
		change(&fields.Hosts[0])
		return fields
	}
	tooMany := make([]rootapi.GitHost, 101)
	for position := range tooMany {
		tooMany[position] = rootapi.GitHost{Host: "github.com", Port: position + 1, Keys: []string{ed25519HostKey}}
	}
	sixKeys := []string{ed25519HostKey, ecdsaHostKey, rsaHostKey, ed25519HostKey + "x", ecdsaHostKey + "x", rsaHostKey + "x"}
	tests := map[string]rootapi.GitHostsFields{
		"an address as host":     withHost(func(host *rootapi.GitHost) { host.Host = "192.0.2.10" }),
		"a host with a space":    withHost(func(host *rootapi.GitHost) { host.Host = "git hub.com" }),
		"port 0":                 withHost(func(host *rootapi.GitHost) { host.Port = 0 }),
		"port 65536":             withHost(func(host *rootapi.GitHost) { host.Port = 65536 }),
		"no key":                 withHost(func(host *rootapi.GitHost) { host.Keys = []string{} }),
		"an empty key":           withHost(func(host *rootapi.GitHost) { host.Keys = []string{ed25519HostKey, ""} }),
		"six keys":               withHost(func(host *rootapi.GitHost) { host.Keys = sixKeys }),
		"a key twice":            withHost(func(host *rootapi.GitHost) { host.Keys = []string{ed25519HostKey, ed25519HostKey} }),
		"two lines in one key":   withHost(func(host *rootapi.GitHost) { host.Keys = []string{ed25519HostKey + "\n" + ecdsaHostKey} }),
		"a host in front of key": withHost(func(host *rootapi.GitHost) { host.Keys = []string{"evil.example " + ed25519HostKey} }),
		"a key of no type":       withHost(func(host *rootapi.GitHost) { host.Keys = []string{"ssh-dss AAAA"} }),
		"a host twice": {Hosts: []rootapi.GitHost{
			{Host: "github.com", Port: 22, Keys: []string{ed25519HostKey}}, {Host: "github.com", Port: 22, Keys: []string{rsaHostKey}},
		}},
		"101 servers": {Hosts: tooMany},
	}
	for about, fields := range tests {
		t.Run(about, func(t *testing.T) {
			job := newJob(t, twoAccounts())
			filesBefore := filesOf(t, job)

			wantCode(t, job, rootapi.WriteGitHosts, fields, rootapi.CodeInvalid)
			checkNothingWasDone(t, job, filesBefore)
		})
	}
}

// The same host on two ports is two git servers.
func TestWriteGitHostsTakesAHostOnTwoPorts(t *testing.T) {
	job := newJob(t, twoAccounts())
	ask(t, job, rootapi.WriteGitHosts, rootapi.GitHostsFields{Hosts: []rootapi.GitHost{
		{Host: "github.com", Port: 22, Keys: []string{ed25519HostKey}}, {Host: "github.com", Port: 443, Keys: []string{ed25519HostKey}},
	}})

	lines := strings.Split(strings.TrimSpace(readFile(t, job.path(gitKnownHostsFile))), "\n")
	want := []string{"github.com " + ed25519HostKey, "[github.com]:443 " + ed25519HostKey}
	if !slices.Equal(lines, want) {
		t.Errorf("known_hosts holds %q, want %q", lines, want)
	}
}
