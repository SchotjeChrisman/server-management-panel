// Package passwords holds the one password rule of the panel and how a password is stored and checked.
package passwords

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	MinCharacters = 12
	MaxBytes      = 1024

	scheme    = "pbkdf2-sha256"
	rounds    = 600_000
	saltBytes = 16
	keyBytes  = sha256.Size
)

// The texts are written for the person filling in a form.
var (
	ErrTooShort = fmt.Errorf("A password has %d or more characters.", MinCharacters)
	ErrTooLong  = fmt.Errorf("A password is at most %d bytes long.", MaxBytes)
	ErrNotText  = errors.New("A password is text. This one holds bytes that are no characters.")
)

// Check says whether a new password follows the rule. Any characters are allowed.
func Check(password string) error {
	// Counting characters means nothing for bytes that are none: each would count as one.
	if !utf8.ValidString(password) {
		return ErrNotText
	}
	if utf8.RuneCountInString(password) < MinCharacters {
		return ErrTooShort
	}
	if len(password) > MaxBytes {
		return ErrTooLong
	}
	return nil
}

// Hash returns the form a password is stored in: pbkdf2-sha256$<rounds>$<salt>$<hash>,
// salt and hash in base64 without padding.
func Hash(password string) (string, error) {
	salt := make([]byte, saltBytes)
	rand.Read(salt)
	key, err := pbkdf2.Key(sha256.New, password, salt, rounds, keyBytes)
	if err != nil {
		return "", fmt.Errorf("hash the password: %w", err)
	}
	return stored(rounds, salt, key), nil
}

// Verify says whether the password is the one the stored form was made from.
// It uses the round count in the stored form, so older hashes keep working when the count is raised.
func Verify(storedForm, password string) bool {
	storedRounds, salt, want, err := parse(storedForm)
	if err != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, storedRounds, keyBytes)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// hashOfNoAccount is a well-formed stored form that no password is expected to match.
var hashOfNoAccount = stored(rounds, make([]byte, saltBytes), make([]byte, keyBytes))

// SpendVerifyTime does the work of Verify for a name that has no account,
// so the time an answer takes does not tell whether the name exists.
func SpendVerifyTime(password string) {
	Verify(hashOfNoAccount, password)
}

func stored(rounds int, salt, key []byte) string {
	encoding := base64.RawStdEncoding
	return fmt.Sprintf("%s$%d$%s$%s", scheme, rounds, encoding.EncodeToString(salt), encoding.EncodeToString(key))
}

func parse(storedForm string) (storedRounds int, salt, key []byte, err error) {
	parts := strings.Split(storedForm, "$")
	if len(parts) != 4 || parts[0] != scheme {
		return 0, nil, nil, errors.New("not a pbkdf2-sha256 hash")
	}
	storedRounds, err = strconv.Atoi(parts[1])
	if err != nil || storedRounds < 1 {
		return 0, nil, nil, errors.New("not a round count")
	}
	salt, err = base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return 0, nil, nil, err
	}
	key, err = base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return 0, nil, nil, err
	}
	// A shorter key would match a shorter derived one, down to the empty key that matches everything.
	if len(key) != keyBytes {
		return 0, nil, nil, errors.New("hash of the wrong length")
	}
	return storedRounds, salt, key, nil
}
