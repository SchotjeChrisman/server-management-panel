package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"io/fs"
	"os"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// This file holds the two operations that read or remove what the store holds of a domain. No
// answer holds a key.

var errSiteFileNamesPair = errors.New("the domain's site file names its pair")

// readCertificate answers the facts of the domain's pair, its CA certificates as text and the
// text of a waiting request.
func (job *job) readCertificate(fields rootapi.DomainFields) (jsontext.Value, error) {
	if _, err := job.accountOwningDomain(fields.Username, fields.Domain); err != nil {
		return nil, err
	}
	certificate, err := job.siteCertificate(fields.Domain)
	if err != nil {
		return nil, failedUnlessCoded(err)
	}
	return json.Marshal(certificate)
}

func (job *job) siteCertificate(domain string) (rootapi.SiteCertificate, error) {
	var certificate rootapi.SiteCertificate
	request, err := os.ReadFile(job.path(siteRequestFile(domain)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return rootapi.SiteCertificate{}, err
	}
	certificate.Request = string(request)
	pair, err := job.loadPair(sitePairFile(domain))
	if errors.Is(err, fs.ErrNotExist) {
		return certificate, nil
	}
	if err != nil {
		return rootapi.SiteCertificate{}, err
	}
	if certificate.Facts, err = factsOf(pair); err != nil {
		return rootapi.SiteCertificate{}, err
	}
	certificate.HasPair = true
	for _, authority := range pair.Certificate[1:] {
		certificate.Authorities += string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: authority}))
	}
	return certificate, nil
}

// removeCertificate removes the domain's pair, and with with_request the domain's whole folder of
// the store. The domain may have no record any more, since the last step of deleting a domain
// comes after its record went, but no other account's. While the domain's site file names its
// pair nothing is removed: Apache would fail to load the site.
func (job *job) removeCertificate(fields rootapi.RemoveCertificateFields) error {
	if err := rootapi.ValidUsername(fields.Username); err != nil {
		return err
	}
	if err := siterules.CheckDomain(fields.Domain); err != nil {
		return err
	}
	if err := job.checkDomainIsNotAnothers(fields.Username, fields.Domain); err != nil {
		return err
	}
	namesPair, err := job.siteFileNamesOwnPair(fields.Domain)
	if err != nil {
		return failedUnlessCoded(err)
	}
	if namesPair {
		return withCode(rootapi.CodeExists, errSiteFileNamesPair)
	}
	return failedUnlessCoded(job.removeSiteCertificates(fields.Domain, fields.WithRequest))
}

func (job *job) removeSiteCertificates(domain string, isWithRequest bool) error {
	if isWithRequest {
		if err := os.RemoveAll(job.path(siteCertificatesFolderOf(domain))); err != nil {
			return err
		}
		job.say("removed the certificates of %s", domain)
		return nil
	}
	if err := removeIfThere(job.path(sitePairFile(domain))); err != nil {
		return err
	}
	job.say("removed the certificate of %s", domain)
	return nil
}

// removeSiteRequest removes the domain's waiting request and its key, the key first.
func (job *job) removeSiteRequest(domain string) error {
	if err := removeIfThere(job.path(siteRequestKeyFile(domain))); err != nil {
		return err
	}
	return removeIfThere(job.path(siteRequestFile(domain)))
}

func removeIfThere(path string) error {
	err := os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
