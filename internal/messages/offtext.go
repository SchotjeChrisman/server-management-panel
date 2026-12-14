package messages

import "regexp"

// TextPart is a piece of the text shown while tickets are off: words, or a link when LinkTo is set.
type TextPart struct {
	Text   string
	LinkTo string
}

// linkInText is the one piece of markup the text shown while tickets are off may hold:
// <a href="U">W</a>, where U begins with https:// or http:// and holds no quote, space or angle
// bracket, and W holds no angle bracket.
var linkInText = regexp.MustCompile(`<a href="(https?://[^"' <>]*)">([^<>]+)</a>`)

// TextParts cuts the text shown while tickets are off into words and links. The text is never
// written out as HTML: a page writes each part through its template, which escapes both the
// words and the address. Everything that is not exactly a link stays words, as typed.
func TextParts(text string) []TextPart {
	var parts []TextPart
	rest := 0
	for _, found := range linkInText.FindAllStringSubmatchIndex(text, -1) {
		whole, address, words := found[0:2], found[2:4], found[4:6]
		if whole[0] > rest {
			parts = append(parts, TextPart{Text: text[rest:whole[0]]})
		}
		parts = append(parts, TextPart{Text: text[words[0]:words[1]], LinkTo: text[address[0]:address[1]]})
		rest = whole[1]
	}
	if rest < len(text) {
		parts = append(parts, TextPart{Text: text[rest:]})
	}
	return parts
}
