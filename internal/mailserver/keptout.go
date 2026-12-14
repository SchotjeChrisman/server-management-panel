package mailserver

import (
	"strconv"
	"strings"

	"serverpanel/internal/rootapi"
)

// KeptOutLine is a line of Exim's kept_out file: an account that is kept out, under the uid its
// scripts hand mail to Exim with. Exim refuses mail from that uid; the username is for the
// reader.
type KeptOutLine struct {
	Uid      uint32
	Username string
}

func (line KeptOutLine) String() string {
	return strconv.FormatUint(uint64(line.Uid), 10) + ": " + line.Username + lineEnd
}

// KeptOutFile returns Exim's kept_out file with the lines in the order given.
func KeptOutFile(lines []KeptOutLine) []byte {
	return joinLines(lines, KeptOutLine.String)
}

// ParseKeptOut reads a file KeptOutFile wrote, with no uid and no username twice.
func ParseKeptOut(content []byte) ([]KeptOutLine, error) {
	texts, err := splitLines(content)
	if err != nil {
		return nil, err
	}
	var lines []KeptOutLine
	isUidListed, isUsernameListed := map[uint32]bool{}, map[string]bool{}
	for _, text := range texts {
		uidText, username, hasSeparator := strings.Cut(text, ": ")
		uid, err := parseNumber(uidText, 32)
		if !hasSeparator || err != nil || rootapi.ValidUsername(username) != nil {
			return nil, errNotAsWritten
		}
		line := KeptOutLine{Uid: uint32(uid), Username: username}
		if isUidListed[line.Uid] || isUsernameListed[line.Username] {
			return nil, errNotAsWritten
		}
		isUidListed[line.Uid], isUsernameListed[line.Username] = true, true
		lines = append(lines, line)
	}
	return lines, nil
}
