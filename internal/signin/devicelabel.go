package signin

import "strings"

// namedWord is a word to look for in a User-Agent header and what it stands for.
type namedWord struct {
	word string
	name string
}

// The order matters: Edge and Opera also say Chrome, every one of them says Safari, an iPhone
// says Mac OS X and Android says Linux.
var (
	browserWords = []namedWord{
		{"Edg", "Edge"},
		{"OPR/", "Opera"},
		{"Firefox/", "Firefox"},
		{"FxiOS/", "Firefox"},
		{"Chrome/", "Chrome"},
		{"CriOS/", "Chrome"},
		{"Safari/", "Safari"},
		{"curl/", "curl"},
	}
	systemWords = []namedWord{
		{"iPhone", "iPhone"},
		{"iPad", "iPad"},
		{"Android", "Android"},
		{"Windows", "Windows"},
		{"Macintosh", "macOS"},
		{"Linux", "Linux"},
	}
)

const unknownBrowser = "Browser"

// DeviceLabel returns what a browser is called in the list of signed-in devices, such as
// "Firefox on Linux": a browser and, where one is named, a system, picked from the User-Agent
// header by fixed words. Nothing of the header itself is kept or shown.
func DeviceLabel(userAgent string) string {
	browser := nameIn(userAgent, browserWords)
	if browser == "" {
		browser = unknownBrowser
	}
	system := nameIn(userAgent, systemWords)
	if system == "" {
		return browser
	}
	return browser + " on " + system
}

// nameIn returns what the first of the words that the header holds stands for, or "".
func nameIn(userAgent string, words []namedWord) string {
	for _, named := range words {
		if strings.Contains(userAgent, named.word) {
			return named.name
		}
	}
	return ""
}
