package rootservice

import (
	"cmp"
	"fmt"
	"os"
	"slices"

	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
)

// This file holds write_mail_holds and the held file's other two writers: write_mail_server makes
// an empty one, which Exim's lookups need, and delete_user takes the account out. What reaches the
// file is usernames after their rule and uids the root service looked up itself.

var errNoMailHolds = fmt.Errorf("name at most %d accounts, none twice", rootapi.MaxMailHolds)

// writeMailHolds writes the held file with every account that is held from sending; Exim reads it
// at each message, so no reload is needed.
func (job *job) writeMailHolds(fields rootapi.MailHoldsFields) error {
	if len(fields.Usernames) > rootapi.MaxMailHolds || len(slices.Compact(slices.Sorted(slices.Values(fields.Usernames)))) != len(fields.Usernames) {
		return errNoMailHolds
	}
	held := []mailserver.HeldAccount{}
	for _, username := range fields.Usernames {
		account, err := job.panelAccount(username)
		if err != nil {
			return fmt.Errorf("%s: %w", username, err)
		}
		held = append(held, mailserver.HeldAccount{Uid: account.Uid, Username: username})
	}
	if err := job.checkMailServerIsInstalled(); err != nil {
		return err
	}
	slices.SortFunc(held, func(one, other mailserver.HeldAccount) int { return cmp.Compare(one.Username, other.Username) })
	return failedUnlessCoded(job.writeHeld(held))
}

// makeHeldWhenMissing writes an empty held file when there is none: Exim puts every message of a
// script off whose lookup finds no file.
func (job *job) makeHeldWhenMissing() error {
	isThere, err := exists(job.path(mailHeldFile))
	if err != nil || isThere {
		return err
	}
	return job.writeHeld(nil)
}

// removeHoldOf takes the account's two lines out of the held file, so a new account of the same
// username or uid is not held. A server without the file holds nobody.
func (job *job) removeHoldOf(username string) error {
	content, err := os.ReadFile(job.path(mailHeldFile))
	if isMissing(err) {
		return nil
	}
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	held, err := mailserver.ParseHeld(content)
	if err != nil {
		return withCode(rootapi.CodeFailed, fmt.Errorf("%s: %w", mailHeldFile, err))
	}
	return job.writeHeld(slices.DeleteFunc(held, func(account mailserver.HeldAccount) bool { return account.Username == username }))
}

func (job *job) writeHeld(held []mailserver.HeldAccount) error {
	return job.writeMailFileWhenChanged(mailHeldFile, mailserver.HeldFile(held), eximGroup)
}
