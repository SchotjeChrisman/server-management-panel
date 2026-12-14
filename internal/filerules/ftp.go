package filerules

import (
	"errors"
	"fmt"
	"strings"
)

const (
	maxLocalPartBytes = 32
	minPasswordBytes  = 12
	maxPasswordBytes  = 128
	// A password is printable ASCII without the space: FTP has no agreed character set for one.
	firstPasswordByte = 0x21
	lastPasswordByte  = 0x7E

	localPartFirstCharacters = "abcdefghijklmnopqrstuvwxyz0123456789"
	localPartCharacters      = localPartFirstCharacters + "._-"
	homeFolders              = "/home/"
)

// The names ProFTPD gives an anonymous visitor; no FTP account may have them.
var anonymousNames = []string{"anonymous", "ftp"}

var (
	errNoLocalPart        = fmt.Errorf("Give 1 to %d lower-case letters, digits, . _ and -, beginning with a letter or digit.", maxLocalPartBytes)
	errAnonymousLocalPart = errors.New("anonymous and ftp are the names of anonymous FTP. Choose another.")
	errPasswordLength     = fmt.Errorf("An FTP password has %d to %d characters.", minPasswordBytes, maxPasswordBytes)
	errPasswordCharacters = errors.New("Use only letters, digits and signs of an English keyboard, without spaces.")
	errNoAccess           = errors.New("Choose Domain, FTP or User.")
)

// CheckFTPLocalPart is the rule of the part of an FTP account's sign-in name in front of "@": 1 to
// 32 of a-z, 0-9, ".", "_" and "-", beginning with a letter or digit, and not a name of anonymous
// FTP. So it holds no ":", which parts the fields of the FTP account file.
func CheckFTPLocalPart(local string) error {
	if local == "" || len(local) > maxLocalPartBytes || !hasOnly(local, localPartCharacters) {
		return errNoLocalPart
	}
	if !strings.ContainsRune(localPartFirstCharacters, rune(local[0])) {
		return errNoLocalPart
	}
	for _, name := range anonymousNames {
		if local == name {
			return errAnonymousLocalPart
		}
	}
	return nil
}

// FTPSignInName returns the name an FTP account of a domain signs in with. A local part and a
// domain that pass their rules make at most 113 bytes.
func FTPSignInName(local, domain string) string {
	return local + "@" + domain
}

// CheckFTPPassword is the rule of an FTP password: 12 to 128 bytes, each one printable ASCII and
// no space. It reaches ftpasswd on one line of its standard input.
func CheckFTPPassword(password string) error {
	for index := range len(password) {
		if password[index] < firstPasswordByte || password[index] > lastPasswordByte {
			return errPasswordCharacters
		}
	}
	if len(password) < minPasswordBytes || len(password) > maxPasswordBytes {
		return errPasswordLength
	}
	return nil
}

// Access says which folder an FTP account works in.
type Access string

const (
	// AccessMain is the account named after the user, in the whole home folder. Nobody chooses it.
	AccessMain   Access = "main"
	AccessDomain Access = "domain"
	AccessFTP    Access = "ftp"
	AccessUser   Access = "user"
)

// ChoosableAccesses are the accesses of a domain's FTP account, in the order the form lists them.
var ChoosableAccesses = []Access{AccessDomain, AccessFTP, AccessUser}

// CheckAccess is the rule of the access chosen for a domain's FTP account.
func CheckAccess(access Access) error {
	for _, choosable := range ChoosableAccesses {
		if access == choosable {
			return nil
		}
	}
	return errNoAccess
}

// Folder returns the folder an FTP account of the access works in. Every part must have passed its
// rule: the username, the domain and the local part. The account named after the user takes no
// domain and no local part.
func (access Access) Folder(username, domain, local string) (string, error) {
	home := homeFolders + username
	domainFolder := home + "/domains/" + domain
	switch access {
	case AccessMain:
		return home, nil
	case AccessDomain:
		return domainFolder, nil
	case AccessFTP:
		return domainFolder + "/public_ftp", nil
	case AccessUser:
		return domainFolder + "/public_html/" + local, nil
	}
	return "", errNoAccess
}

// hasOnly says whether every character of the text is one of the allowed ones. A byte that is no
// UTF-8 is none of them.
func hasOnly(text, allowed string) bool {
	return !strings.ContainsFunc(text, func(character rune) bool {
		return !strings.ContainsRune(allowed, character)
	})
}
