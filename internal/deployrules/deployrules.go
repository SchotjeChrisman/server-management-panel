// Package deployrules holds the rules of a deployment: the address of a git repository over SSH,
// a branch, a commit, a deploy script, the host key lines of a git server and the output a
// deployment keeps. The web part checks what a person typed with these functions; the root
// service and its deploy-work mode check every field of a request with the same ones again. All
// of them are pure, and the package uses nothing of the panel.
//
// The rules are there so that an address, a branch and a commit stay one argument of git each,
// and so that a host key line stays one line of known_hosts: none of them allows a space, a
// quote, a line break or a control character. An error is a sentence to show at the field.
package deployrules

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxAddressBytes = 300
	MaxBranchBytes  = 100
	MaxScriptBytes  = 8192
	// MaxDeployTime is how long one deployment runs at most; its unit stops it then.
	MaxDeployTime = 900 * time.Second
	// KeptDeployments is how many deployments a domain keeps in its history.
	KeptDeployments = 20
	// DefaultPort is the port of SSH, which an address and a git server without one use.
	DefaultPort = 22

	maxUserBytes = 32
	maxPathBytes = 200
	maxPort      = 65535
	commitDigits = 40
	sshPrefix    = "ssh://"
)

var (
	ErrNoAddress     = errors.New("Give an SSH address such as git@github.com:example/site.git or ssh://git@git.example.net:2222/example/site.git.")
	ErrAddressLong   = fmt.Errorf("Use at most %d characters.", MaxAddressBytes)
	ErrNoBranch      = errors.New("Give a branch such as main: letters, digits, '.', '_', '-' and '/', with no empty part, no part that begins with '.' or '-' or ends in '.lock', and no '..'.")
	ErrBranchLong    = fmt.Errorf("Use at most %d characters.", MaxBranchBytes)
	ErrNoCommit      = fmt.Errorf("A commit is %d lower-case hexadecimal digits.", commitDigits)
	ErrScriptLong    = fmt.Errorf("A deploy script is at most %d bytes.", MaxScriptBytes)
	ErrScriptNotText = errors.New("A deploy script is text.")
	ErrNoPort        = fmt.Errorf("Give a port from 1 to %d, or leave it empty for %d.", maxPort, DefaultPort)
	ErrNoHost        = errors.New("Give a name such as git.example.net: two or more parts joined by dots, each of lower-case letters, digits and hyphens.")
)

// Address is a repository address that passed ParseAddress. Text is the address as typed, which
// is what git gets.
type Address struct {
	Text string
	User string
	Place
	Path string
}

// ParseAddress reads a repository address in one of its two forms, <user>@<host>:<path> and
// ssh://<user>@<host>[:<port>]/<path>. The user is 1 to 32 of A-Z, a-z, 0-9, '_', '.' and '-',
// not beginning with '-' or '.'; the host follows the hostname rule, so it is a name and no
// address; the port is 1 to 65535 without a leading zero; the path is 1 to 200 of A-Z, a-z, 0-9,
// '.', '_', '-', '/' and '~', not beginning with '-'.
func ParseAddress(text string) (Address, error) {
	if len(text) > MaxAddressBytes {
		return Address{}, ErrAddressLong
	}
	address, isAddress := parseAddress(text)
	if !isAddress {
		return Address{}, ErrNoAddress
	}
	return address, nil
}

func parseAddress(text string) (Address, bool) {
	address := Address{Text: text}
	rest, isURL := strings.CutPrefix(text, sshPrefix)
	user, rest, hasUser := strings.Cut(rest, "@")
	if !hasUser || !isUser(user) {
		return Address{}, false
	}
	address.User = user
	var hostAndPort string
	var hasPath bool
	if isURL {
		hostAndPort, address.Path, hasPath = strings.Cut(rest, "/")
	} else {
		address.Host, address.Path, hasPath = strings.Cut(rest, ":")
		hostAndPort = address.Host
	}
	if !hasPath || !isPath(address.Path) {
		return Address{}, false
	}
	place, isPlace := parsePlace(hostAndPort, isURL)
	if !isPlace {
		return Address{}, false
	}
	address.Place = place
	return address, true
}

// parsePlace reads a host with, when a port may follow, ":<port>" behind it.
func parsePlace(text string, mayHavePort bool) (Place, bool) {
	host, port, hasPort := strings.Cut(text, ":")
	if hasPort && !mayHavePort {
		return Place{}, false
	}
	place := Place{Host: host, Port: DefaultPort}
	if hasPort {
		number, err := ParsePort(port)
		if err != nil {
			return Place{}, false
		}
		place.Port = number
	}
	return place, IsHost(host)
}

func isUser(user string) bool {
	if user == "" || len(user) > maxUserBytes || strings.HasPrefix(user, "-") || strings.HasPrefix(user, ".") {
		return false
	}
	return hasOnly(user, letters+digits+"_.-")
}

func isPath(path string) bool {
	if path == "" || len(path) > maxPathBytes || strings.HasPrefix(path, "-") {
		return false
	}
	return hasOnly(path, letters+digits+"._-/~")
}

// ParsePort reads a port: 1 to 65535 in decimal digits without a sign or a leading zero.
func ParsePort(text string) (int, error) {
	if text == "" || strings.HasPrefix(text, "0") || !hasOnly(text, digits) {
		return 0, ErrNoPort
	}
	port, err := strconv.Atoi(text)
	if err != nil || port > maxPort {
		return 0, ErrNoPort
	}
	return port, nil
}

// CheckHost is the rule of a git server's host: the panel's hostname rule.
func CheckHost(host string) error {
	if !IsHost(host) {
		return ErrNoHost
	}
	return nil
}

// CheckBranch is the rule of a branch: 1 to 100 of A-Z, a-z, 0-9, '.', '_', '-' and '/'; no part
// between slashes is empty, begins with '.' or '-', or ends in ".lock"; no ".." anywhere and no
// '.' at the end, which git's check-ref-format refuses too.
func CheckBranch(branch string) error {
	if len(branch) > MaxBranchBytes {
		return ErrBranchLong
	}
	if branch == "" || !hasOnly(branch, letters+digits+"._-/") || strings.Contains(branch, "..") || strings.HasSuffix(branch, ".") {
		return ErrNoBranch
	}
	for part := range strings.SplitSeq(branch, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasPrefix(part, "-") || strings.HasSuffix(part, ".lock") {
			return ErrNoBranch
		}
	}
	return nil
}

// CheckCommit is the rule of a commit: 40 lower-case hexadecimal digits.
func CheckCommit(commit string) error {
	if len(commit) != commitDigits || !hasOnly(commit, digits+"abcdef") {
		return ErrNoCommit
	}
	return nil
}

// CheckScript is the rule of a deploy script: text of at most 8192 bytes. What it holds is the
// account's own code, which runs as the account.
func CheckScript(script string) error {
	if len(script) > MaxScriptBytes {
		return ErrScriptLong
	}
	if !utf8.ValidString(script) || strings.ContainsRune(script, 0) {
		return ErrScriptNotText
	}
	return nil
}

const (
	letters          = lowerCaseLetters + "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	lowerCaseLetters = "abcdefghijklmnopqrstuvwxyz"
	digits           = "0123456789"
)

func hasOnly(text, allowed string) bool {
	return !strings.ContainsFunc(text, func(character rune) bool { return !strings.ContainsRune(allowed, character) })
}
