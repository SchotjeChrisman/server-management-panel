// Package totp is the time-based one-time password of RFC 6238 with HMAC-SHA-1 and steps of 30
// seconds, as authenticator apps compute it. It keeps nothing and reads no clock.
package totp

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	// KeyBytes is the length of a key: the size of a SHA-1 sum, as RFC 4226 recommends.
	KeyBytes = 20
	// Digits is the length of a code as a person types it.
	Digits = 6

	stepSeconds = 30
)

// Step returns the number of the 30-second step a moment lies in.
func Step(moment time.Time) int64 {
	return moment.Unix() / stepSeconds
}

// Code returns the code of a key for one step, with this many digits.
func Code(key []byte, step int64, digits int) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(counter[:])
	sum := mac.Sum(nil)

	// RFC 4226 section 5.3: the last four bits say where in the sum the number starts.
	offset := sum[len(sum)-1] & 0x0f
	number := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	modulus := uint32(1)
	for range digits {
		modulus *= 10
	}
	return fmt.Sprintf("%0*d", digits, number%modulus)
}

// AcceptedStep returns the step a typed code belongs to. A code counts for the step of now, the
// one before and the one after, which allows for a clock that is half a minute off, and for no
// step at or before lastAccepted, so a code that was used once is not taken again.
// typed is as the person typed it: six ASCII digits once its spaces are taken out.
func AcceptedStep(key []byte, typed string, now time.Time, lastAccepted int64) (step int64, isAccepted bool) {
	code := strings.ReplaceAll(typed, " ", "")
	if !isDigits(code) {
		return 0, false
	}
	current := Step(now)
	// Every step is compared, in constant time, so the time taken does not tell which one matched.
	for candidate := current - 1; candidate <= current+1; candidate++ {
		matches := subtle.ConstantTimeCompare([]byte(Code(key, candidate, Digits)), []byte(code)) == 1
		if matches && candidate > lastAccepted {
			step, isAccepted = candidate, true
		}
	}
	return step, isAccepted
}

func isDigits(code string) bool {
	if len(code) != Digits {
		return false
	}
	for _, character := range []byte(code) {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

var keyEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// EncodeKey returns a key as a person types it into an authenticator app: base32 without padding.
func EncodeKey(key []byte) string {
	return keyEncoding.EncodeToString(key)
}

// Link returns the otpauth:// address an authenticator app opens to take the key over, in the
// Key Uri Format: the issuer and the account as the label, the key and the issuer again as
// parameters. SHA-1, six digits and 30 seconds are that format's defaults.
func Link(issuer, account string, key []byte) string {
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	return "otpauth://totp/" + label + "?secret=" + EncodeKey(key) + "&issuer=" + url.PathEscape(issuer)
}
