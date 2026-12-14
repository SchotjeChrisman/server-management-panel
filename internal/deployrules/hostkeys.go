package deployrules

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	// MaxGitServers is how many git servers the panel pins host keys for at most, and
	// MaxHostKeys how many host key lines one of them has.
	MaxGitServers   = 100
	MaxHostKeys     = 5
	maxHostKeyBytes = 1000

	maxHostnameBytes  = 253
	maxLabelBytes     = 63
	minHostnameLabels = 2

	// deployKeyType is the type of a deploy key, which ssh-keygen makes as Ed25519, and
	// deployKeyBytes the length of its decoded public half.
	deployKeyType  = "ssh-ed25519"
	deployKeyBytes = 51
	// typeLengthBytes is the length in front of the type's name inside a decoded key.
	typeLengthBytes = 4

	base64Characters = letters + digits + "+/="
)

// HostKeyTypes are the types of host key ssh takes from known_hosts here.
var HostKeyTypes = []string{"ssh-ed25519", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521", "ssh-rsa"}

var (
	ErrNoHostKeys      = fmt.Errorf("Paste 1 to %d host key lines.", MaxHostKeys)
	ErrHostKeyTwice    = errors.New("A host key line is there twice.")
	ErrTooManyServers  = fmt.Errorf("The panel pins the host keys of at most %d git servers.", MaxGitServers)
	errNoDeployKey     = errors.New("it is no Ed25519 public key")
	errHostKeyTemplate = "Line %d is no host key line: a key type such as ssh-ed25519, one space and the key, as ssh-keyscan prints it without the host in front."
)

// Place is where a git server is: its host and its port.
type Place struct {
	Host string
	Port int
}

// KnownHostsName is how known_hosts names the place: the host alone for port 22, and
// "[<host>]:<port>" for any other, which ssh does not take for port 22.
func (place Place) KnownHostsName() string {
	if place.Port == DefaultPort {
		return place.Host
	}
	return "[" + place.Host + "]:" + strconv.Itoa(place.Port)
}

// HostKey is a host key line that passed ParseHostKey.
type HostKey struct {
	Type string
	// Key is the key in base64, as the line has it.
	Key     string
	decoded []byte
}

// Line is the key as a line of known_hosts has it behind the host.
func (key HostKey) Line() string {
	return key.Type + " " + key.Key
}

// Fingerprint is "SHA256:" and the SHA-256 of the decoded key in base64 without padding, the
// form ssh-keygen -l prints.
func (key HostKey) Fingerprint() string {
	sum := sha256.Sum256(key.decoded)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// ParseHostKey reads a host key line: a known type, one space and the key in base64, at most
// 1000 bytes, whose decoded bytes begin with the length and the name of that type, as every SSH
// public key does.
func ParseHostKey(line string) (HostKey, bool) {
	if len(line) > maxHostKeyBytes || strings.Count(line, " ") != 1 {
		return HostKey{}, false
	}
	keyType, key, _ := strings.Cut(line, " ")
	// The decoder passes over line breaks, which must not reach known_hosts.
	if !slices.Contains(HostKeyTypes, keyType) || !hasOnly(key, base64Characters) {
		return HostKey{}, false
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(key)
	if err != nil || !beginsWithType(decoded, keyType) {
		return HostKey{}, false
	}
	return HostKey{Type: keyType, Key: key, decoded: decoded}, true
}

func beginsWithType(decoded []byte, keyType string) bool {
	if len(decoded) < typeLengthBytes+len(keyType) {
		return false
	}
	length := binary.BigEndian.Uint32(decoded)
	return length == uint32(len(keyType)) && string(decoded[typeLengthBytes:typeLengthBytes+len(keyType)]) == keyType
}

// ParseHostKeys reads the host key lines of one git server as they were pasted, one per line:
// 1 to 5 lines that pass ParseHostKey, none twice. Empty lines and a carriage return at the end
// of a line, which a browser sends, are left out.
func ParseHostKeys(pasted string) ([]HostKey, error) {
	var keys []HostKey
	for number, line := range strings.Split(pasted, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		key, isKey := ParseHostKey(line)
		if !isKey {
			return nil, fmt.Errorf(errHostKeyTemplate, number+1)
		}
		if slices.ContainsFunc(keys, func(earlier HostKey) bool { return earlier.Line() == key.Line() }) {
			return nil, ErrHostKeyTwice
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 || len(keys) > MaxHostKeys {
		return nil, ErrNoHostKeys
	}
	return keys, nil
}

// ParseDeployKey reads the public half of a deploy key, the second field of key.pub that
// ssh-keygen wrote: the base64 of 51 bytes that begin with the name ssh-ed25519.
func ParseDeployKey(key string) (HostKey, error) {
	parsed, isKey := ParseHostKey(deployKeyType + " " + key)
	if !isKey || len(parsed.decoded) != deployKeyBytes {
		return HostKey{}, errNoDeployKey
	}
	return parsed, nil
}

// IsHost is the panel's hostname rule: 1 to 253 bytes in two or more labels joined by dots, each
// 1 to 63 of a-z, 0-9 and '-' without a '-' at either end, a letter in the last label (so it is
// no IP address), and no dot at the end.
func IsHost(name string) bool {
	if name == "" || len(name) > maxHostnameBytes {
		return false
	}
	labels := strings.Split(name, ".")
	if len(labels) < minHostnameLabels {
		return false
	}
	for _, label := range labels {
		if label == "" || len(label) > maxLabelBytes || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		if !hasOnly(label, lowerCaseLetters+digits+"-") {
			return false
		}
	}
	return strings.ContainsAny(labels[len(labels)-1], lowerCaseLetters)
}
