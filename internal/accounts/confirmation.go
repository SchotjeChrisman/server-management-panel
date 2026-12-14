package accounts

import "slices"

// wordForSeveral is what is typed to confirm that several things are deleted at once.
const wordForSeveral = "delete"

// ConfirmationWord is the word a person types before the things of these names are deleted
// for good: the name itself for one, "delete" for several. A name that is given twice counts once.
func ConfirmationWord(names []string) string {
	distinct := slices.Compact(slices.Sorted(slices.Values(names)))
	if len(distinct) == 1 {
		return distinct[0]
	}
	return wordForSeveral
}
