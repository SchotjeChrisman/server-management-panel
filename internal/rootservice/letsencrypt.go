package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// This file holds request_certificate: a certificate from Let's Encrypt as a domain's own pair.
// An account gets one only for names its domain's site file answers on, which the root service
// wrote itself, whatever the web part sent; and the file is read again before the pair is stored,
// since the domain may change while certbot runs.

var (
	errRequestedNameCount     = fmt.Errorf("ask for 1 to %d names", rootapi.MaxRequestedNames)
	errFirstNameNotDomain     = errors.New("the first name asked for is not the domain")
	errNameAskedTwice         = errors.New("a name is asked for twice")
	errNameNotHostname        = errors.New("a name asked for is not a hostname")
	errNameNotOnSiteFile      = errors.New("a name asked for is not one the domain's site file answers on")
	errDomainChangedMeanwhile = errors.New("the domain changed while certbot ran")
)

// orderSiteCertificate checks a request for a certificate of a domain and returns its order.
func (job *job) orderSiteCertificate(fields rootapi.RequestCertificateFields) (certbotOrder, error) {
	if err := job.checkSiteCertificateRequest(fields); err != nil {
		return certbotOrder{}, err
	}
	store := func(pairFile []byte) (jsontext.Value, error) {
		if err := job.checkSiteCertificateRequest(fields); err != nil {
			return nil, withCode(rootapi.CodeFailed, fmt.Errorf("%w: %w", errDomainChangedMeanwhile, err))
		}
		facts, err := job.storeSitePair(fields.Domain, pairFile)
		if err != nil {
			return nil, err
		}
		return json.Marshal(facts)
	}
	return certbotOrder{names: fields.Names, starts: job.siteCertbotStarts, store: store}, nil
}

// checkSiteCertificateRequest holds a request for a domain's certificate to its rules: the domain
// is the account's, and the names are the domain first and then names of its site file, each
// once.
func (job *job) checkSiteCertificateRequest(fields rootapi.RequestCertificateFields) error {
	if _, err := job.accountOwningDomain(fields.Username, fields.Domain); err != nil {
		return err
	}
	if err := checkRequestedNames(fields.Names, fields.Domain); err != nil {
		return err
	}
	onSiteFile, err := job.namesOfDomain(fields.Domain)
	if err != nil {
		return err
	}
	for _, name := range fields.Names {
		if !slices.Contains(onSiteFile, name) {
			return errNameNotOnSiteFile
		}
	}
	return nil
}

func checkRequestedNames(names []string, domain string) error {
	if len(names) == 0 || len(names) > rootapi.MaxRequestedNames {
		return errRequestedNameCount
	}
	if names[0] != domain {
		return errFirstNameNotDomain
	}
	for index, name := range names {
		if !siterules.IsHostname(name) {
			return errNameNotHostname
		}
		if slices.Contains(names[:index], name) {
			return errNameAskedTwice
		}
	}
	return nil
}
