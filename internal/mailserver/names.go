package mailserver

import (
	"fmt"
	"strings"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// NameLine is a line of names, and of local, for a domain or a pointer: Exim looks the name up
// and goes on with the account, the domain whose mail it is (for a pointer the domain it points
// at), the address the domain's mail leaves from, and whether the domain is suspended.
type NameLine struct {
	Name        string
	Username    string
	Domain      string
	Address     string
	IsSuspended bool
}

const (
	suspendedYes = "yes"
	suspendedNo  = "no"
)

func (line NameLine) String() string {
	suspended := suspendedNo
	if line.IsSuspended {
		suspended = suspendedYes
	}
	return fmt.Sprintf("%s: user=%s domain=%s address=%s suspended=%s\n", line.Name, line.Username, line.Domain, line.Address, suspended)
}

// NamesFile returns the file names, or local, with the lines in the order given.
func NamesFile(lines []NameLine) []byte {
	return joinLines(lines, NameLine.String)
}

// ParseNames reads a file NamesFile wrote, with no name twice.
func ParseNames(content []byte) ([]NameLine, error) {
	texts, err := splitLines(content)
	if err != nil {
		return nil, err
	}
	var lines []NameLine
	isListed := map[string]bool{}
	for _, text := range texts {
		line, err := parseNameLine(text)
		if err != nil || isListed[line.Name] {
			return nil, errNotAsWritten
		}
		isListed[line.Name] = true
		lines = append(lines, line)
	}
	return lines, nil
}

func parseNameLine(text string) (NameLine, error) {
	fields := strings.Split(text, " ")
	if len(fields) != 5 {
		return NameLine{}, errNotAsWritten
	}
	name, hasColon := strings.CutSuffix(fields[0], ":")
	username, hasUser := strings.CutPrefix(fields[1], "user=")
	domain, hasDomain := strings.CutPrefix(fields[2], "domain=")
	address, hasAddress := strings.CutPrefix(fields[3], "address=")
	suspended, hasSuspended := strings.CutPrefix(fields[4], "suspended=")
	if !hasColon || !hasUser || !hasDomain || !hasAddress || !hasSuspended {
		return NameLine{}, errNotAsWritten
	}
	if suspended != suspendedYes && suspended != suspendedNo {
		return NameLine{}, errNotAsWritten
	}
	line := NameLine{Name: name, Username: username, Domain: domain, Address: address, IsSuspended: suspended == suspendedYes}
	if !siterules.IsHostname(name) || rootapi.ValidUsername(username) != nil || siterules.CheckDomain(domain) != nil {
		return NameLine{}, errNotAsWritten
	}
	if siterules.CheckAddress(address) != nil {
		return NameLine{}, errNotAsWritten
	}
	return line, nil
}
