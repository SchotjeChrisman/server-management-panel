package mailrules

import (
	"errors"
	"strings"
)

const (
	doveadmScheme    = "{SHA512-CRYPT}"
	hashStart        = "$6$"
	hashSplitter     = "$"
	hashSaltBytes    = 16
	hashDigestBytes  = 86
	hashCharacters   = "./" + digits + letters
	doveadmOutputEnd = "\n"
)

var errNoHash = errors.New("doveadm pw printed no SHA512-CRYPT hash")

// HashFromDoveadm returns the hash that `doveadm pw -s SHA512-CRYPT` printed, without the scheme
// in braces. The output must be exactly one line: the scheme, "$6$", 16 characters of salt, "$"
// and 86 characters, each of "./0-9A-Za-z". So the hash holds no ":" and no line break, and it
// is written into Dovecot's passwd file as it is.
func HashFromDoveadm(output string) (string, error) {
	line, hasOutputEnd := strings.CutSuffix(output, doveadmOutputEnd)
	hash, hasScheme := strings.CutPrefix(line, doveadmScheme)
	if !hasOutputEnd || !hasScheme || !isHash(hash) {
		return "", errNoHash
	}
	return hash, nil
}

// CheckHash is the rule of a hash as Dovecot's passwd file holds it: what HashFromDoveadm
// returns.
func CheckHash(hash string) error {
	if !isHash(hash) {
		return errNoHash
	}
	return nil
}

func isHash(hash string) bool {
	saltAndDigest, hasStart := strings.CutPrefix(hash, hashStart)
	salt, digest, hasSplitter := strings.Cut(saltAndDigest, hashSplitter)
	if !hasStart || !hasSplitter || len(salt) != hashSaltBytes || len(digest) != hashDigestBytes {
		return false
	}
	return hasOnly(salt+digest, hashCharacters)
}
