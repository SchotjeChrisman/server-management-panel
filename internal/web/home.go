package web

import (
	"strconv"

	"serverpanel/internal/accounts"
)

// This file holds what the three home pages share. Each level's home page is in the file of
// its level; all three use the page "level-home".

// signedInAs is the line under the title of a home page.
func signedInAs(actor accounts.Account) string {
	if actor.PackageName == "" {
		return "Signed in as " + actor.Username
	}
	return "Signed in as " + actor.Username + " · package " + actor.PackageName
}

// figure is one line of a home page's panel.
func figure(term, value string) Detail {
	return Detail{Term: term, Value: Cell{Text: value}}
}

func countText(listed []accounts.Account) string {
	return strconv.Itoa(len(listed))
}

const unlimitedText = "Unlimited"

// limitText is a limit as a page shows it. A form field holds limit.String() instead, where
// unlimited is the empty text.
func limitText(limit accounts.Limit) string {
	if limit.Unlimited {
		return unlimitedText
	}
	return limit.String()
}

// megabytesText is limitText for the two limits counted in megabytes.
func megabytesText(limit accounts.Limit) string {
	if limit.Unlimited {
		return unlimitedText
	}
	return limit.String() + " MB"
}
