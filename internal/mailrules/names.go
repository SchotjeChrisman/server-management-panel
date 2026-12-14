package mailrules

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"serverpanel/internal/filerules"
)

const (
	maxNameBytes       = 32
	nameEndCharacters  = lowerCaseLetters + digits
	nameCharacters     = nameEndCharacters + "._-"
	twoPeriods         = ".."
	signInNameSplitter = "@"
	homeFolders        = "/home/"

	// MaxMailboxMB is the largest mailbox size; 0 means no limit.
	MaxMailboxMB = 1000000
)

// routeWords end the routes of a list, such as /forwarders/create, so no row can be named so.
var routeWords = []string{"create", "delete"}

var (
	errNoName        = fmt.Errorf("Give 1 to %d lower-case letters, digits, . _ and -, beginning and ending with a letter or digit, without two periods in a row.", maxNameBytes)
	errRouteWordName = errors.New("create and delete cannot be names. Choose another.")
	errUsernameName  = errors.New("This is the name of the account's own mailbox. Choose another.")
	errNoMailboxSize = fmt.Errorf("Give a whole number of megabytes from 0 to %d.", MaxMailboxMB)
)

// CheckName is the rule of the name of a mailbox, a forwarder and an autoresponder: 1 to 32 of
// a-z, 0-9, ".", "_" and "-", beginning and ending with a letter or digit, without two periods in
// a row, and not a word that ends a route.
func CheckName(name string) error {
	if name == "" || len(name) > maxNameBytes || !hasOnly(name, nameCharacters) {
		return errNoName
	}
	if !strings.ContainsRune(nameEndCharacters, rune(name[0])) || !strings.ContainsRune(nameEndCharacters, rune(name[len(name)-1])) {
		return errNoName
	}
	if strings.Contains(name, twoPeriods) {
		return errNoName
	}
	if slices.Contains(routeWords, name) {
		return errRouteWordName
	}
	return nil
}

// TypedName makes the capitals of a typed name small and checks it by the name rule.
func TypedName(typed string) (string, error) {
	name := lowerASCII(typed)
	if err := CheckName(name); err != nil {
		return "", err
	}
	return name, nil
}

// CheckMailboxOrForwarderName is the name rule for a mailbox or a forwarder, which may not have
// the account's username as its name: that is the name of the account's own mailbox in every
// domain.
func CheckMailboxOrForwarderName(name, username string) error {
	if err := CheckName(name); err != nil {
		return err
	}
	if name == username {
		return errUsernameName
	}
	return nil
}

// SignInName returns the name a mailbox of a domain signs in with. A name and a domain that pass
// their rules make at most 113 bytes. The account's own mailbox signs in with the username alone.
func SignInName(name, domain string) string {
	return name + signInNameSplitter + domain
}

// SplitSignInName is SignInName turned around: the name and the domain of a mailbox's sign-in
// name. isDomains is false for a name without "@", which is an account's own mailbox.
func SplitSignInName(signInName string) (name, domain string, isDomains bool) {
	position := strings.LastIndex(signInName, signInNameSplitter)
	if position < 0 {
		return "", "", false
	}
	return signInName[:position], signInName[position+len(signInNameSplitter):], true
}

// MailboxFolder returns the folder a mailbox's Maildir lies in. Every part must have passed its
// rule.
func MailboxFolder(username, domain, name string) string {
	return homeFolders + username + "/domains/" + domain + "/mail/" + name
}

// MainMailboxFolder returns the folder the Maildir of the account's own mailbox lies in: the home.
func MainMailboxFolder(username string) string {
	return homeFolders + username
}

// CheckPassword is the rule of a mail password, which is the rule of an FTP password: 12 to 128
// bytes, each from 0x21 to 0x7E. So it holds no line break, and doveadm reads it from one line of
// its standard input.
func CheckPassword(password string) error {
	return filerules.CheckFTPPassword(password)
}

// ParseMailboxSize reads a typed mailbox size in megabytes by the size rule.
func ParseMailboxSize(typed string) (int, error) {
	megabytes, isNumber := wholeNumber(typed)
	if !isNumber {
		return 0, errNoMailboxSize
	}
	if err := CheckMailboxSize(megabytes); err != nil {
		return 0, err
	}
	return megabytes, nil
}

// CheckMailboxSize is the rule of a mailbox size: a whole number of megabytes from 0 to 1000000,
// 0 meaning no limit.
func CheckMailboxSize(megabytes int) error {
	if megabytes < 0 || megabytes > MaxMailboxMB {
		return errNoMailboxSize
	}
	return nil
}
