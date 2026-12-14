package carerules

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"serverpanel/internal/plaintext"
)

const (
	MaxKeyLineBytes = 8192
	// MinRSABits is the panel's bar for an ssh-rsa key; the SSH server's own is 1024.
	MinRSABits           = 2048
	MaxKeysPerLogin      = 20
	MaxKeyNameCharacters = 64

	// RSAKeyType is the one type whose keys the panel bars below MinRSABits.
	RSAKeyType = "ssh-rsa"
	// fieldLengthBytes is the length in front of each field of a decoded key: its type, and for
	// ssh-rsa the exponent and the modulus.
	fieldLengthBytes  = 4
	fingerprintPrefix = "SHA256:"
)

// KeyTypes are the types of public key the panel takes.
var KeyTypes = []string{
	"ssh-ed25519", RSAKeyType, "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521",
	"sk-ssh-ed25519@openssh.com", "sk-ecdsa-sha2-nistp256@openssh.com",
}

var (
	ErrKeyTwice    = errors.New("This key is there already.")
	ErrTooManyKeys = fmt.Errorf("One login has at most %d keys.", MaxKeysPerLogin)
	errNoKey       = errors.New("Paste one public key line, such as the content of id_ed25519.pub: a key type such as ssh-ed25519, one space and the key, and optionally a comment.")
	errKeyLineLong = fmt.Errorf("A key line has at most %d bytes.", MaxKeyLineBytes)
	errShortRSAKey = fmt.Errorf("This RSA key has fewer than %d bits. Use a longer one, or an Ed25519 key.", MinRSABits)
	keyNameRule    = plaintext.Rule{MinLength: 1, MaxLength: MaxKeyNameCharacters}
)

// PublicKey is an SSH public key that passed ParseKey: its type and its decoded bytes.
type PublicKey struct {
	Type    string
	Decoded []byte
}

// Base64 is the key's bytes encoded anew, with padding.
func (key PublicKey) Base64() string {
	return base64.StdEncoding.EncodeToString(key.Decoded)
}

// Line is the key as a key file holds it: the type, one space and the base64, without comment or
// option.
func (key PublicKey) Line() string {
	return key.Type + " " + key.Base64()
}

// Fingerprint is "SHA256:" and the SHA-256 of the decoded key in base64 without padding, the form
// ssh-keygen -l prints.
func (key PublicKey) Fingerprint() string {
	sum := sha256.Sum256(key.Decoded)
	return fingerprintPrefix + base64.RawStdEncoding.EncodeToString(sum[:])
}

// ParseKeyLine reads a key as an admin pasted it: one line of at most 8192 bytes, a type, one
// space, the base64, and optionally one space and a comment, which is thrown away. So no option
// such as command="..." can come before the type.
func ParseKeyLine(line string) (PublicKey, error) {
	if len(line) > MaxKeyLineBytes {
		return PublicKey{}, errKeyLineLong
	}
	if strings.ContainsAny(line, "\r\n") {
		return PublicKey{}, errNoKey
	}
	keyType, rest, _ := strings.Cut(line, " ")
	encoded, _, _ := strings.Cut(rest, " ")
	return ParseKey(keyType, encoded)
}

// ParseKey reads a key from its type and its base64, as a request to the root service carries
// them: a type of the list; base64 of the standard alphabet with padding that decodes to bytes
// beginning with a four-byte length and the same type, as every SSH public key does; for ssh-rsa
// a modulus of 2048 bits or more.
func ParseKey(keyType, encoded string) (PublicKey, error) {
	// The decoder passes over line breaks, which must not reach a key file.
	if !slices.Contains(KeyTypes, keyType) || encoded == "" || !hasOnly(encoded, base64Characters) {
		return PublicKey{}, errNoKey
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return PublicKey{}, errNoKey
	}
	fields := splitKeyFields(decoded)
	if len(fields) == 0 || string(fields[0]) != keyType {
		return PublicKey{}, errNoKey
	}
	if keyType == RSAKeyType && rsaModulusBits(fields) < MinRSABits {
		return PublicKey{}, errShortRSAKey
	}
	return PublicKey{Type: keyType, Decoded: decoded}, nil
}

// splitKeyFields reads the fields at the front of a decoded key, each a four-byte length and that
// many bytes, until the bytes end or a length runs past them.
func splitKeyFields(decoded []byte) [][]byte {
	var fields [][]byte
	for len(decoded) >= fieldLengthBytes {
		length := binary.BigEndian.Uint32(decoded)
		decoded = decoded[fieldLengthBytes:]
		if uint64(length) > uint64(len(decoded)) {
			break
		}
		fields = append(fields, decoded[:length])
		decoded = decoded[length:]
	}
	return fields
}

// rsaModulusBits is the length of an ssh-rsa key's modulus, its third field after the type and
// the exponent, or 0 when the key has none.
func rsaModulusBits(fields [][]byte) int {
	const modulusField = 2
	if len(fields) <= modulusField {
		return 0
	}
	return new(big.Int).SetBytes(fields[modulusField]).BitLen()
}

// CheckKeys checks the keys of one login: at most 20, none twice.
func CheckKeys(keys []PublicKey) error {
	if len(keys) > MaxKeysPerLogin {
		return ErrTooManyKeys
	}
	for index, key := range keys {
		if slices.ContainsFunc(keys[:index], func(earlier PublicKey) bool { return earlier.Line() == key.Line() }) {
			return ErrKeyTwice
		}
	}
	return nil
}

// CheckKeyName is the rule of a key's name: 1 to 64 characters on one line.
func CheckKeyName(name string) error {
	_, err := keyNameRule.Check(name)
	return err
}
