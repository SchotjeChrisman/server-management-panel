package mariadb

import (
	"crypto/sha1"
	"encoding/hex"
	"strings"
)

// Hash is what MariaDB keeps for a password of mysql_native_password: "*" and 40 of 0-9 and A-F.
// Only HashPassword makes one, so a statement never holds a password.
type Hash struct {
	text string
}

func (hash Hash) String() string {
	return hash.text
}

// HashPassword works out the hash MariaDB's own PASSWORD() gives: the SHA-1 of the SHA-1 of the
// password's bytes, in upper-case hexadecimal. It has no salt and is fast to try; it is the one
// way of signing in both MariaDB as installed and PHP's own client speak.
func HashPassword(password string) Hash {
	inner := sha1.Sum([]byte(password))
	outer := sha1.Sum(inner[:])
	return Hash{text: "*" + strings.ToUpper(hex.EncodeToString(outer[:]))}
}
