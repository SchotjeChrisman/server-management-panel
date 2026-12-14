package web

import (
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/services"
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

// barFigure is a figure with a bar that shows how much of all is used.
func barFigure(term, value string, used, all float64) Detail {
	detail := figure(term, value)
	detail.HasBar = true
	if all > 0 {
		detail.BarPercent = int(min(100, max(0, 100*used/all)))
	}
	return detail
}

// loadFigure is the load of the last minute on the processors: "1.31 on 4 cores", the bar full
// at one waiting process per processor.
func loadFigure(machine services.SystemInfo) Detail {
	return barFigure("Load", loadText(machine.Load[0])+" on "+processorsText(machine.Processors), machine.Load[0], float64(machine.Processors))
}

func memoryFigure(machine services.SystemInfo) Detail {
	return barFigure("Memory", memoryText(machine), float64(machine.MemoryUsedBytes), float64(machine.MemoryTotalBytes))
}

// total adds up what each account has of something, such as its domains.
func total(counts map[string]int) int {
	sum := 0
	for _, count := range counts {
		sum += count
	}
	return sum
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

// usedOfLimit is how much of a limit is used, as the drawings have it: "2 of 3", and "2 of
// Unlimited" where there is no number to stay under.
func usedOfLimit(used int, limit accounts.Limit) string {
	return strconv.Itoa(used) + " of " + limitText(limit)
}

// megabytesText is limitText for the two limits counted in megabytes.
func megabytesText(limit accounts.Limit) string {
	if limit.Unlimited {
		return unlimitedText
	}
	return limit.String() + " MB"
}
