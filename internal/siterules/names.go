package siterules

import (
	"errors"
	"fmt"
	"strings"
)

const (
	maxHostnameBytes  = 253
	maxLabelBytes     = 63
	minHostnameLabels = 2
	// With 80 bytes the path of a domain's PHP socket, /run/php/panel-<domain>.sock, is 100 bytes;
	// a Unix socket address holds 108.
	maxDomainBytes = 80
	// Every domain and pointer answers on "www." plus its name by itself.
	wwwLabel  = "www"
	wwwPrefix = wwwLabel + "."
)

var (
	errNoDomain         = errors.New("Give a name such as example.com: two or more parts joined by dots, each of lower-case letters, digits and hyphens.")
	errDomainTooLong    = fmt.Errorf("Use at most %d characters.", maxDomainBytes)
	errDomainWithWWW    = errors.New("Leave out www. in front: the site answers with and without it.")
	errNoSubdomainLabel = fmt.Errorf("Give 1 to %d lower-case letters, digits and hyphens, without a hyphen at either end.", maxLabelBytes)
	errSubdomainWWW     = errors.New("www is not a subdomain: the domain answers on it already.")
)

// CheckDomain is the rule of a domain and of a domain pointer: a hostname of at most 80 bytes
// whose first label is not "www".
func CheckDomain(name string) error {
	if !isHostname(name) {
		return errNoDomain
	}
	if len(name) > maxDomainBytes {
		return errDomainTooLong
	}
	if strings.HasPrefix(name, wwwPrefix) {
		return errDomainWithWWW
	}
	return nil
}

// CheckSubdomainLabel is the rule of the part a subdomain puts in front of its domain: one label
// that is not "www".
func CheckSubdomainLabel(label string) error {
	if !isLabel(label) {
		return errNoSubdomainLabel
	}
	if label == wwwLabel {
		return errSubdomainWWW
	}
	return nil
}

// SubdomainSiteName returns the name a subdomain's site answers on. A label and a domain that
// pass their rules make at most 144 bytes, so the name is a hostname without a check of its own.
func SubdomainSiteName(label, domain string) string {
	return label + "." + domain
}

// AnsweredNames returns every name the site file of a domain answers on: the domain and each of
// its pointers, with and without "www." in front, and the site name of each subdomain. A name
// that two of them share is in the list twice, so Repeated finds it.
func AnsweredNames(domain string, pointers, subdomainLabels []string) []string {
	names := []string{domain, wwwPrefix + domain}
	for _, pointer := range pointers {
		names = append(names, pointer, wwwPrefix+pointer)
	}
	for _, label := range subdomainLabels {
		names = append(names, SubdomainSiteName(label, domain))
	}
	return names
}

// isHostname is the panel's hostname rule, the one Administrator settings has for the server's
// own name: 1 to 253 bytes in two or more labels joined by dots, a letter in the last label (so
// it is no IP address), lower case only and no dot at the end.
func isHostname(name string) bool {
	if name == "" || len(name) > maxHostnameBytes {
		return false
	}
	labels := strings.Split(name, ".")
	if len(labels) < minHostnameLabels {
		return false
	}
	for _, label := range labels {
		if !isLabel(label) {
			return false
		}
	}
	lastLabel := labels[len(labels)-1]
	return strings.ContainsAny(lastLabel, lowerCaseLetters)
}

// isLabel says whether a text is one label of a hostname: 1 to 63 of a-z, 0-9 and "-", without
// a "-" at either end.
func isLabel(label string) bool {
	if label == "" || len(label) > maxLabelBytes {
		return false
	}
	if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
		return false
	}
	return hasOnly(label, lowerCaseLetters+digits+"-")
}
