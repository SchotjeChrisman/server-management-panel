package logparse

import (
	"net/netip"
	"strings"
	"time"
)

// FTPTransfer is a line of ProFTPD's transfer log (xferlog): when, how many bytes, and whose home
// the file lies in. HomeName is the folder under /home the path names, DomainName the folder under
// its domains folder or empty; the caller checks them by the username and domain rules.
type FTPTransfer struct {
	Moment     time.Time
	Bytes      int64
	HomeName   string
	DomainName string
}

const (
	// xferMomentLayout is the moment in the first five fields: Fri Dec 11 02:47:32 2026.
	xferMomentLayout = "Mon Jan 2 15:04:05 2006"
	xferMomentFields = 5
	xferBytesField   = 7
	xferPathField    = 8
	// xferDirectionField is the last of the three fields after the path: i (in) or o (out).
	xferDirectionField = 11

	homesPrefix   = "/home/"
	domainsFolder = "domains/"
)

// ParseFTPTransfer reads a line of the transfer log, split at spaces: five fields of the moment
// in the server's time zone, the seconds, the client, the bytes, the path, and three more of
// which the last is i or o. What follows them is not read: for an anonymous visitor it is the
// password typed, spaces and all. ProFTPD writes the real path and a space in a file name as "_".
func ParseFTPTransfer(line string, location *time.Location) (FTPTransfer, bool) {
	if isTooLong(line) {
		return FTPTransfer{}, false
	}
	fields := splitAtSpaces(line)
	if len(fields) <= xferDirectionField {
		return FTPTransfer{}, false
	}
	direction := fields[xferDirectionField]
	if direction != "i" && direction != "o" {
		return FTPTransfer{}, false
	}
	moment, err := time.ParseInLocation(xferMomentLayout, strings.Join(fields[:xferMomentFields], " "), location)
	if err != nil {
		return FTPTransfer{}, false
	}
	bytes, isCount := parseCount(fields[xferBytesField])
	if !isCount {
		return FTPTransfer{}, false
	}
	homeName, domainName, isInHome := splitHomePath(fields[xferPathField])
	if !isInHome {
		return FTPTransfer{}, false
	}
	return FTPTransfer{Moment: moment, Bytes: bytes, HomeName: homeName, DomainName: domainName}, true
}

// splitHomePath reads /home/<name>/... and, when it goes on with domains/<domain>/, the domain.
func splitHomePath(path string) (homeName, domainName string, isInHome bool) {
	rest, isUnderHomes := strings.CutPrefix(path, homesPrefix)
	if !isUnderHomes {
		return "", "", false
	}
	homeName, rest, isFolder := strings.Cut(rest, "/")
	if !isFolder || homeName == "" {
		return "", "", false
	}
	rest, isUnderDomains := strings.CutPrefix(rest, domainsFolder)
	if !isUnderDomains {
		return homeName, "", true
	}
	domainName, _, isFolder = strings.Cut(rest, "/")
	if !isFolder {
		return homeName, "", true
	}
	return homeName, domainName, true
}

// FTPSignInFailure is a failed sign-in in ProFTPD's own log: when, from which address, and the
// name typed as the line has it, which the caller keeps only by its rule.
type FTPSignInFailure struct {
	Moment  time.Time
	Address netip.Addr
	Name    string
}

const (
	// proftpdMomentLayout begins every line of ProFTPD's log: 2026-12-11 02:46:03,077.
	proftpdMomentLayout = "2006-01-02 15:04:05,000"
	userMarker          = "): USER "
	loginFailedMarker   = " (Login failed): "
	noSuchUserMarker    = ": no such user found from "
)

// ParseFTPSignInFailure reads a line of ProFTPD's log that tells of a failed sign-in: a moment in
// the server's time zone at its start, then "): USER " and after it " (Login failed): " or ": no
// such user found from ". The address stands between "[" and "]" directly before the first
// "): USER ": what follows it is the name the client typed, which can hold the same marks. The
// name is what stands between that "): USER " and the last of the two marks after it.
func ParseFTPSignInFailure(line string, location *time.Location) (FTPSignInFailure, bool) {
	momentBytes := len(proftpdMomentLayout)
	if isTooLong(line) || len(line) <= momentBytes || line[momentBytes] != ' ' {
		return FTPSignInFailure{}, false
	}
	moment, err := time.ParseInLocation(proftpdMomentLayout, line[:momentBytes], location)
	if err != nil {
		return FTPSignInFailure{}, false
	}
	beforeUser, afterUser, hasUser := strings.Cut(line, userMarker)
	if !hasUser || !(strings.Contains(afterUser, loginFailedMarker) || strings.Contains(afterUser, noSuchUserMarker)) {
		return FTPSignInFailure{}, false
	}
	bracketed, isBracketed := strings.CutSuffix(beforeUser, "]")
	opening := strings.LastIndexByte(bracketed, '[')
	if !isBracketed || opening < 0 {
		return FTPSignInFailure{}, false
	}
	address, err := netip.ParseAddr(bracketed[opening+1:])
	if err != nil {
		return FTPSignInFailure{}, false
	}
	nameEnd := max(strings.LastIndex(afterUser, loginFailedMarker), strings.LastIndex(afterUser, noSuchUserMarker))
	return FTPSignInFailure{Moment: moment, Address: address, Name: afterUser[:nameEnd]}, true
}
