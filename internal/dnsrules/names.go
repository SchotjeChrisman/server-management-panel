package dnsrules

import (
	"errors"
	"fmt"
	"strings"

	"serverpanel/internal/siterules"
)

const (
	maxLabelBytes = 63
	starLabel     = "*"
	serviceMark   = "_"
	// A full name, typed or shown, ends in a period; a name without one lies under the domain.
	fullNameEnd = "."
)

var (
	errNoName       = errors.New("Give labels of lower-case letters, digits and hyphens joined by dots, such as ftp or shop.eu; a * can only stand first.")
	errNoTextName   = errors.New("Give labels of lower-case letters, digits and hyphens joined by dots, such as ftp or _dmarc; a label may begin with _, and a * can only stand first.")
	errNameTooLong  = fmt.Errorf("The name has more than %d characters with the domain.", MaxNameBytes)
	errCNAMEAtTop   = errors.New("The domain itself cannot be a CNAME: it holds the NS records of its zone.")
	errNSUnderTop   = errors.New("NS records stand at the domain itself only.")
	errNameNotGiven = errors.New("Give a name: the part before the domain, or the domain with a period at the end for the domain itself.")
)

// ParseName reads a typed name into the part before the domain and checks it by the rule of the
// type. Typed is the part itself ("ftp") or the full name with a period at the end
// ("ftp.example.com.", "example.com." for the domain itself). Nothing is trimmed or lower-cased.
func ParseName(recordType Type, typed, domain string) (string, error) {
	name, err := partBeforeDomain(typed, domain)
	if err != nil {
		return "", err
	}
	if err := checkName(recordType, name, domain); err != nil {
		return "", err
	}
	return name, nil
}

// ShownName returns a kept name as it is shown: the part, or the domain with its period.
func ShownName(name, domain string) string {
	if name == "" {
		return domain + fullNameEnd
	}
	return name
}

func partBeforeDomain(typed, domain string) (string, error) {
	if typed == "" {
		return "", errNameNotGiven
	}
	fullName, isFullName := strings.CutSuffix(typed, fullNameEnd)
	if !isFullName {
		return typed, nil
	}
	if fullName == domain {
		return "", nil
	}
	part, isUnderDomain := strings.CutSuffix(fullName, "."+domain)
	if !isUnderDomain || part == "" {
		return "", fmt.Errorf("A full name must be %s. or end in .%s. with the period.", domain, domain)
	}
	return part, nil
}

// checkName is the rule of a kept name for a record of the type: plain labels with a star label
// first allowed, service labels as well for CNAME and TXT, the domain itself for every type but
// CNAME, and nothing but the domain itself for NS.
func checkName(recordType Type, name, domain string) error {
	if name == "" {
		if recordType == CNAME {
			return errCNAMEAtTop
		}
		return nil
	}
	if recordType == NS {
		return errNSUnderTop
	}
	if !fitsUnder(name, domain) {
		return errNameTooLong
	}
	allowsServiceLabels := recordType == CNAME || recordType == TXT
	for position, label := range strings.Split(name, ".") {
		isFirstStar := position == 0 && label == starLabel
		if isFirstStar || siterules.IsLabel(label) || (allowsServiceLabels && isServiceLabel(label)) {
			continue
		}
		if allowsServiceLabels {
			return errNoTextName
		}
		return errNoName
	}
	return nil
}

// fitsUnder says whether a name is within the cap with the name of a zone it stands under.
func fitsUnder(name, zone string) bool {
	return name == "" || len(name)+len(".")+len(zone) <= MaxNameBytes
}

// isServiceLabel says whether a label is "_" followed by a plain label, at most 63 bytes together.
func isServiceLabel(label string) bool {
	plainLabel, hasServiceMark := strings.CutPrefix(label, serviceMark)
	return hasServiceMark && len(label) <= maxLabelBytes && siterules.IsLabel(plainLabel)
}
