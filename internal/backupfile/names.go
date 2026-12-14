package backupfile

import (
	"slices"
	"strings"
	"unicode/utf8"

	"serverpanel/internal/filerules"
)

const nameSeparator = "/"

// namesOf splits an entry's name into its names when it keeps the rule of an entry: valid UTF-8
// of at most 4096 bytes, at most 255 names deep, every name between the slashes a file name by
// milestone 5's rule. So no name is empty, "." or "..", and no entry's name begins with "/".
func namesOf(name string) ([]string, bool) {
	if !utf8.ValidString(name) || len(name) > MaxEntryNameBytes {
		return nil, false
	}
	names := strings.Split(name, nameSeparator)
	if len(names) > MaxEntryNames {
		return nil, false
	}
	for _, part := range names {
		if !filerules.IsFileName(part) {
			return nil, false
		}
	}
	return names, true
}

// A placing says what a name of the home is to a backup with the ticked parts.
type placing int

const (
	// outside: the name and everything under it are not in the backup.
	outside placing = iota
	// inside: the name is in the backup, whatever it is.
	inside
	// onTheWay: the name is in the backup only as a folder that leads to names that are.
	onTheWay
)

// ticked is the set of ticked parts the home's names depend on.
type ticked struct {
	domainsDirectory bool
	popAccounts      bool
}

func tickedOf(parts []string) ticked {
	return ticked{
		domainsDirectory: slices.Contains(parts, PartDomainsDirectory),
		popAccounts:      slices.Contains(parts, PartPOPAccounts),
	}
}

// placingOf places a name of the home, given as its names, by the ticked parts:
// domains_directory takes everything under domains but each domain's mail and deploy folders;
// pop_accounts takes each domain's mail folder and the account's own Maildir. isAllowed says which
// names of the second and fourth level may stand there: every one when the writer asks, the
// request's domains and the mailboxes of the domain when the reader asks.
func (parts ticked) placingOf(names []string, isAllowed func(names []string) bool) placing {
	if names[0] == ownMaildirFolder {
		return insideWhen(parts.popAccounts)
	}
	if names[0] != domainsFolder {
		return outside
	}
	if len(names) == 1 {
		return onTheWayWhen(parts.domainsDirectory || parts.popAccounts)
	}
	if !isAllowed(names[:2]) {
		return outside
	}
	if len(names) == 2 {
		if parts.domainsDirectory {
			return inside
		}
		return onTheWayWhen(parts.popAccounts)
	}
	switch names[2] {
	case deployFolder:
		return outside
	case mailFolder:
		if len(names) == 3 {
			return onTheWayWhen(parts.popAccounts)
		}
		return insideWhen(parts.popAccounts && isAllowed(names[:4]))
	}
	return insideWhen(parts.domainsDirectory)
}

func insideWhen(yes bool) placing {
	if yes {
		return inside
	}
	return outside
}

func onTheWayWhen(yes bool) placing {
	if yes {
		return onTheWay
	}
	return outside
}
