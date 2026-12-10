package rootapi

import (
	"errors"
	"fmt"
	"slices"
)

const (
	minUsernameLength = 4
	maxUsernameLength = 8
)

var errReservedUsername = errors.New("this username is reserved for the system")

// reservedNames are system and service account names that fit the username rule.
// A name the system already has is refused when the user is created; this list also keeps names free
// for services that are installed later and expect to make an account of that name themselves.
var reservedNames = []string{
	// Root-like and general system names.
	"root", "toor", "admin", "sudo", "wheel", "staff", "users", "nobody", "nogroup", "daemon", "operator",
	"system", "sysadmin", "shadow", "ubuntu",
	// Accounts and groups of an Ubuntu base system.
	"sync", "games", "mail", "news", "uucp", "proxy", "backup", "list", "syslog", "sshd", "tcpdump", "polkitd",
	"crontab", "docker",
	// The panel's own. "create" is the address of the create forms, where an account's own page would be.
	"panel", "create",
	// Web servers.
	"nginx", "apache", "apache2", "httpd", "wwwdata", "caddy", "haproxy", "varnish", "lighttpd", "tomcat",
	// Mail servers.
	"postfix", "postdrop", "dovecot", "dovenull", "exim", "sendmail", "mailman", "opendkim", "clamav", "amavis",
	"spamd", "rspamd", "vmail", "sasl",
	// FTP servers.
	"proftpd", "vsftpd", "pureftpd",
	// DNS servers.
	"named", "bind", "unbound", "pdns", "knot",
	// Database servers.
	"mysql", "mariadb", "postgres", "redis", "mongodb", "memcache",
}

// ValidUsername says why name cannot be the username of an account, or returns nil.
// The name is checked exactly as given: trimming or lower-casing it here would let a name pass
// that is not the one the system user gets.
func ValidUsername(name string) error {
	if len(name) < minUsernameLength || len(name) > maxUsernameLength {
		return fmt.Errorf("a username has %d to %d characters", minUsernameLength, maxUsernameLength)
	}
	if !isLowerCaseLetter(name[0]) {
		return errors.New("a username starts with a lower-case letter")
	}
	for _, character := range []byte(name) {
		if !isLowerCaseLetter(character) && !isDigit(character) {
			return errors.New("a username has only lower-case letters and digits")
		}
	}
	if slices.Contains(reservedNames, name) {
		return errReservedUsername
	}
	return nil
}

func isLowerCaseLetter(character byte) bool {
	return character >= 'a' && character <= 'z'
}

func isDigit(character byte) bool {
	return character >= '0' && character <= '9'
}
