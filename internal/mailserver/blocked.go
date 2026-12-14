package mailserver

import (
	"slices"
	"strings"

	"serverpanel/internal/mailrules"
)

// blockedPattern is the one pattern Exim matches against a message's subject and the start of
// its text: any word block, and with the adult filter any of its words, each as a whole word with
// capitals ignored, so a block "ab" catches "ab" and not "about". Without either it is empty, and
// the settings file has no blocked line. A word that passed its rule holds no character that means
// something in a pattern.
func blockedPattern(words []string, isAdultFilterOn bool) string {
	alternatives := slices.Clone(words)
	if isAdultFilterOn {
		alternatives = append(alternatives, mailrules.AdultWords...)
	}
	if len(alternatives) == 0 {
		return ""
	}
	return `(?i)\b(?:` + strings.Join(alternatives, "|") + `)\b`
}
