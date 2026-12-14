package deployrules

import (
	"strings"
	"testing"
)

// hostKeysOfEveryType are lines ssh-keygen made, one of each type, with the fingerprint
// ssh-keygen -l printed for each.
var hostKeysOfEveryType = []struct {
	line, fingerprint string
}{
	{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDGb/4+0Phn+F+29BtteVvl4hveALr6VEBYeKloQyaC1", "SHA256:iBW11Dnx+4YgmS/d6mr81PCpOFNCL27oDvqfPRZUhps"},
	{"ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBBceU6m78qUlQMuWk76ikK2LG3lywCwOjFjg5YbpXhVrydzKSOwuPcYmaTn9qfMK9aP1++ZjEJBBcik9VQQ2Zlw=", "SHA256:cLgCeEvF0mzfUx5HZxIe5bFW9pZORW+BANrBMr4Yl8g"},
	{"ecdsa-sha2-nistp384 AAAAE2VjZHNhLXNoYTItbmlzdHAzODQAAAAIbmlzdHAzODQAAABhBO5yBj4bQetRPwL5CK18RszNMTnkOG5H0KsO75ma9Yi7CKmHLvLH+Nx2SAKwoiGOKg4GOHm9LuB5Q94Nll0JElNu8Qikwmd+qnqGwXtoI0I1J4pB9DC0GPc4V9OR797S1A==", "SHA256:pGBZW/gCiDsNfoTFFn/kjvm+mZ1cwzgc9E9ymCxgG04"},
	{"ecdsa-sha2-nistp521 AAAAE2VjZHNhLXNoYTItbmlzdHA1MjEAAAAIbmlzdHA1MjEAAACFBADW1xxyHJBRrWw3jUNY5y1A9jF4eHwAuoJnirbHek9K7lul16KsivAlCnT8M552EisXWygdX/JtmlZdPp08RLiCDwCV1eNfaNjTtO0x1ChvhwwzEpo/BFafmnoaJ06cr9SsRrR78chFs9CWR1Zm7NJ/cSAFmmC6kTpwBUzlQUQ6I1VJzw==", "SHA256:1OtuD9CPvUnkOs/zuD+yX7X6E5egoXAV3uzxiZ2UEks"},
	{"ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAAgQDJfF0Fo+BBKcklx/Ta/6us01WgSZIcVo1+TVVKplTpmeSPGreYxhIDD+htwW1I+tkBsmIpr9ytNIS8JOueX8hWeiizVcS135Ws1SD9Tb4Y4pqUZm3vbnB3e9aki/2gsnWHEqF3e45lgoK1o9vwbL9GD3iVxS37X29fx0LubdDjyQ==", "SHA256:eOIIfrZA6ZdGZdqGfKWs7xgkkwyXy+e6ysYKBtOM1WE"},
}

// Rule: a host key line is a known type, one space and the key in base64, at most 1000 bytes,
// whose decoded bytes begin with that type's name; its fingerprint is what ssh-keygen -l prints.
func TestHostKeyLines(t *testing.T) {
	for _, example := range hostKeysOfEveryType {
		key, isKey := ParseHostKey(example.line)
		if !isKey {
			t.Errorf("%.30s: refused, want it taken", example.line)
			continue
		}
		if key.Line() != example.line {
			t.Errorf("%.30s: the line is %q", example.line, key.Line())
		}
		if got := key.Fingerprint(); got != example.fingerprint {
			t.Errorf("%.30s: fingerprint %s, want %s", example.line, got, example.fingerprint)
		}
	}
	ed25519 := hostKeysOfEveryType[0].line
	_, ed25519Key, _ := strings.Cut(ed25519, " ")
	refused := map[string]string{
		"a type that does not match its bytes": "ssh-rsa " + ed25519Key,
		"an unknown type":                      "ssh-dss " + ed25519Key,
		"broken base64":                        "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDGb/4+0Phn+F+29BtteVvl4hveALr6VEBYeKloQyaC",
		"base64 with a character too many":     ed25519 + "=",
		"a second space":                       ed25519 + " comment",
		"the host in front":                    "github.com " + ed25519,
		"two spaces":                           "ssh-ed25519  " + ed25519Key,
		"1001 bytes":                           "ssh-rsa " + strings.Repeat("A", 993),
		"a type alone":                         "ssh-ed25519",
		"a key too short for its type":         "ssh-ed25519 AAAAC3Nz",
		"a line feed in the key":               "ssh-ed25519 AAAAC3NzaC1lZDI1\nNTE5AAAAIDGb",
	}
	for what, line := range refused {
		if _, isKey := ParseHostKey(line); isKey {
			t.Errorf("%s: taken, want it refused", what)
		}
	}
}

// Rule: a git server has 1 to 5 host key lines, none twice; empty lines and the carriage return a
// browser sends are left out.
func TestPastedHostKeys(t *testing.T) {
	pasted := hostKeysOfEveryType[0].line + "\r\n\r\n" + hostKeysOfEveryType[4].line + "\r\n"
	keys, err := ParseHostKeys(pasted)
	if err != nil || len(keys) != 2 || keys[1].Type != "ssh-rsa" {
		t.Errorf("two lines from a browser: got %v, %v", keys, err)
	}
	var all []string
	for _, example := range hostKeysOfEveryType {
		all = append(all, example.line)
	}
	if keys, err := ParseHostKeys(strings.Join(all, "\n")); err != nil || len(keys) != MaxHostKeys {
		t.Errorf("five lines: got %d keys, %v", len(keys), err)
	}
	refused := map[string]string{
		"nothing":          "",
		"empty lines":      "\n\r\n",
		"six lines":        strings.Join(append(all, all[0]+"x"), "\n"),
		"a line twice":     all[0] + "\n" + all[0],
		"a line of no key": all[0] + "\nhello",
	}
	for what, text := range refused {
		if _, err := ParseHostKeys(text); err == nil {
			t.Errorf("%s: taken, want it refused", what)
		}
	}
	if _, err := ParseHostKeys(all[0] + "\nhello"); err == nil || !strings.Contains(err.Error(), "Line 2") {
		t.Errorf("a broken second line: got %v, want it named", err)
	}
}

// Rule: a deploy key is the base64 of 51 bytes that begin with the name ssh-ed25519.
func TestDeployKeys(t *testing.T) {
	_, ed25519Key, _ := strings.Cut(hostKeysOfEveryType[0].line, " ")
	if _, err := ParseDeployKey(ed25519Key); err != nil {
		t.Errorf("an Ed25519 key: got %v", err)
	}
	_, rsaKey, _ := strings.Cut(hostKeysOfEveryType[4].line, " ")
	for what, key := range map[string]string{"an RSA key": rsaKey, "nothing": "", "a comment behind": ed25519Key + " c"} {
		if _, err := ParseDeployKey(key); err == nil {
			t.Errorf("%s: taken, want it refused", what)
		}
	}
}

// Rule: known_hosts names a place by its host for port 22 and as [host]:port for any other.
func TestKnownHostsNames(t *testing.T) {
	if got := (Place{Host: "github.com", Port: 22}).KnownHostsName(); got != "github.com" {
		t.Errorf("port 22: got %q", got)
	}
	if got := (Place{Host: "git.example.net", Port: 2222}).KnownHostsName(); got != "[git.example.net]:2222" {
		t.Errorf("port 2222: got %q", got)
	}
}

// Rule: a host follows the hostname rule.
func TestHosts(t *testing.T) {
	for _, host := range []string{"github.com", "git.example.net", "a-b.c1"} {
		if err := CheckHost(host); err != nil {
			t.Errorf("%q: got %v", host, err)
		}
	}
	for _, host := range []string{"", "localhost", "192.0.2.1", "GitHub.com", "-a.com", "a-.com", "a..com", "a.com.", strings.Repeat("a", 64) + ".com", "a b.com"} {
		if err := CheckHost(host); err == nil {
			t.Errorf("%q: taken, want it refused", host)
		}
	}
}
