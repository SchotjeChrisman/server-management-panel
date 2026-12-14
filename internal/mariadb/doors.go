package mariadb

import (
	"fmt"

	"serverpanel/internal/dbrules"
)

// A door is a second way in that a database user has for the length of one long job: sign-in
// over the socket for exactly the system user of its account, so that a dump or an import runs as
// that user without a password. Opening and closing set the user's own hash again, read just
// before, so the password is the same before, during and after.

// NativePlugin is the plugin of a user the panel made, the only one whose door is opened.
const NativePlugin = "mysql_native_password"

// HashStatements read the plugin and the hash of every user. Like the picture they have no
// variable part and every value comes back in hexadecimal; a user without either reads as empty.
const HashStatements = "SELECT 'hash', HEX(User), HEX(Host), HEX(IFNULL(JSON_VALUE(Priv, '$.plugin'), '')), " +
	"HEX(IFNULL(JSON_VALUE(Priv, '$.authentication_string'), '')) FROM mysql.global_priv;"

// UserHash is a user with the plugin and the authentication string MariaDB keeps for it, as
// text from the server: Hash says whether it has the form the panel takes.
type UserHash struct {
	Account
	Plugin               string
	AuthenticationString string
}

// Hash returns the user's hash when the user signs in by the panel's plugin and the string has
// the form HashPassword makes.
func (user UserHash) Hash() (Hash, bool) {
	if user.Plugin != NativePlugin {
		return Hash{}, false
	}
	return ParseHash(user.AuthenticationString)
}

// hashTextBytes is "*" and 40 hexadecimal digits.
const hashTextBytes = 41

// ParseHash takes text as a hash only in the form HashPassword makes: "*" and 40 of 0-9 and
// A-F. A hash of that form holds nothing a statement's quotes could end at.
func ParseHash(text string) (Hash, bool) {
	if len(text) != hashTextBytes || text[0] != '*' || !consistsOf(text[1:], hexadecimalDigits) {
		return Hash{}, false
	}
	return Hash{text: text}, true
}

// ReadHashes reads the answer to HashStatements. A line that is not "hash" followed by four
// fields of upper-case hexadecimal fails the whole reading.
func ReadHashes(output string) ([]UserHash, error) {
	var users []UserHash
	for _, fields := range answerLines(output) {
		names, err := decodeAll(fields[1:])
		if err != nil || fields[0] != "hash" || len(names) != 4 {
			return nil, unexpectedLine(fields)
		}
		users = append(users, UserHash{Account: Account{User: names[0], Host: names[1]}, Plugin: names[2], AuthenticationString: names[3]})
	}
	return users, nil
}

// OpenDoor gives the user the second way in, for the system user that owns it.
func OpenDoor(user dbrules.UserName, hash Hash) string {
	return fmt.Sprintf("ALTER USER %s IDENTIFIED VIA %s USING '%s' OR unix_socket AS '%s';", account(user), NativePlugin, hash, user.Owner())
}

// CloseDoor sets the user to its own hash alone again. For a user whose door was never open it
// changes nothing.
func CloseDoor(user dbrules.UserName, hash Hash) string {
	return SetPassword(user, hash)
}
