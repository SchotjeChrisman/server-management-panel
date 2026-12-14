package rootservice

import (
	"crypto"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"slices"
	"time"

	"serverpanel/internal/certrules"
	"serverpanel/internal/rootapi"
)

// This file holds the operations that make or store what a domain has of its own: a self-signed
// pair, a certificate request with its key, a pasted pair and the pair's CA certificates. Each
// names the domain of a panel account whose record it is. The names a certificate may be for are
// those on the lines of the domain's site file, which the root service wrote itself, whatever the
// web part sends. A pair is written only from parsed values, by certrules.PairFile.

var (
	errNoPairOfDomain = errors.New("the domain has no pair of its own")
	errKeyCannotSign  = errors.New("the stored key cannot sign")
)

func (job *job) makeSelfSignedCertificate(fields rootapi.SubjectFields) (jsontext.Value, error) {
	subject, names, err := job.checkSubject(fields)
	if err != nil {
		return nil, err
	}
	facts, err := job.makeSelfSignedSitePair(fields.Domain, subject, names)
	if err != nil {
		return nil, failedUnlessCoded(err)
	}
	return json.Marshal(facts)
}

func (job *job) makeSelfSignedSitePair(domain string, subject certrules.Subject, names []string) (rootapi.CertificateFacts, error) {
	key, err := certrules.NewKey(rand.Reader)
	if err != nil {
		return rootapi.CertificateFacts{}, err
	}
	certificate, err := certrules.NewSelfSigned(key, subject.Name(), names, nil, time.Now(), rand.Reader)
	if err != nil {
		return rootapi.CertificateFacts{}, err
	}
	content, err := certrules.PairFile(key, certificate, nil)
	if err != nil {
		return rootapi.CertificateFacts{}, err
	}
	return job.storeSitePair(domain, content)
}

// makeCertificateRequest writes a new key and a request for the common name in place of a
// request that waited. Nothing the domain serves changes.
func (job *job) makeCertificateRequest(fields rootapi.SubjectFields) (jsontext.Value, error) {
	subject, _, err := job.checkSubject(fields)
	if err != nil {
		return nil, err
	}
	request, err := job.writeSiteRequest(fields.Domain, subject)
	if err != nil {
		return nil, failedUnlessCoded(err)
	}
	return json.Marshal(rootapi.CertificateRequest{Text: string(request)})
}

func (job *job) writeSiteRequest(domain string, subject certrules.Subject) ([]byte, error) {
	key, err := certrules.NewKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	request, err := certrules.NewRequest(key, subject.Name(), []string{subject.CommonName}, rand.Reader)
	if err != nil {
		return nil, err
	}
	keyFile, err := certrules.KeyFile(key)
	if err != nil {
		return nil, err
	}
	if err := job.makeSiteCertificatesFolder(domain); err != nil {
		return nil, err
	}
	if err := job.storeFile(siteRequestKeyFile(domain), keyFile); err != nil {
		return nil, err
	}
	if err := job.storeFile(siteRequestFile(domain), request); err != nil {
		return nil, err
	}
	job.say("made a certificate request for %s", subject.CommonName)
	return request, nil
}

// checkSubject holds the fields of the two makers to their rules: the domain is the account's,
// and every field passes its rule, the common name being one of the names of the domain's site
// file. It returns the subject and those names.
func (job *job) checkSubject(fields rootapi.SubjectFields) (certrules.Subject, []string, error) {
	if _, err := job.accountOwningDomain(fields.Username, fields.Domain); err != nil {
		return certrules.Subject{}, nil, err
	}
	names, err := job.namesOfDomain(fields.Domain)
	if err != nil {
		return certrules.Subject{}, nil, err
	}
	subject := certrules.Subject{
		Country: fields.Country, State: fields.State, City: fields.City, Company: fields.Company,
		Division: fields.Division, CommonName: fields.CommonName, Email: fields.Email,
	}
	return subject, names, subject.Check(names)
}

// storeCertificate stores a pasted key and certificate, or a certificate pasted alone for the key
// of the waiting request, as the domain's pair. The CA certificates of the pair it replaces stay
// when they signed the new certificate.
func (job *job) storeCertificate(fields rootapi.CertificateTextFields) (jsontext.Value, error) {
	if _, err := job.accountOwningDomain(fields.Username, fields.Domain); err != nil {
		return nil, err
	}
	names, err := job.namesOfDomain(fields.Domain)
	if err != nil {
		return nil, err
	}
	requestKey, err := job.loadRequestKey(fields.Domain)
	if err != nil {
		return nil, failedUnlessCoded(err)
	}
	pasted, err := certrules.ReadPasted(fields.Text, publicKeyOrNone(requestKey), names, time.Now())
	if err != nil {
		return nil, err
	}
	stored, err := job.storePasted(fields.Domain, pasted, requestKey)
	if err != nil {
		return nil, failedUnlessCoded(err)
	}
	return json.Marshal(stored)
}

func (job *job) storePasted(domain string, pasted certrules.Pasted, requestKey crypto.Signer) (rootapi.StoredCertificate, error) {
	key := pasted.Key
	if pasted.IsForRequest() {
		key = requestKey
	}
	authorities, err := job.authoritiesKeptFor(domain, pasted.Certificate)
	if err != nil {
		return rootapi.StoredCertificate{}, err
	}
	content, err := certrules.PairFile(key, pasted.Certificate.Raw, authorities)
	if err != nil {
		return rootapi.StoredCertificate{}, err
	}
	facts, err := job.storeSitePair(domain, content)
	if err != nil {
		return rootapi.StoredCertificate{}, err
	}
	if pasted.IsForRequest() {
		if err := job.removeSiteRequest(domain); err != nil {
			return rootapi.StoredCertificate{}, err
		}
	}
	return rootapi.StoredCertificate{Facts: facts, IsForRequest: pasted.IsForRequest()}, nil
}

// loadRequestKey returns the key of the domain's waiting request, or nil while none waits.
func (job *job) loadRequestKey(domain string) (crypto.Signer, error) {
	content, err := os.ReadFile(job.path(siteRequestKeyFile(domain)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return certrules.ReadKeyFile(content)
}

// publicKeyOrNone is the public key of a request's key, or no key at all while none waits.
func publicKeyOrNone(requestKey crypto.Signer) crypto.PublicKey {
	if requestKey == nil {
		return nil
	}
	return requestKey.Public()
}

// authoritiesKeptFor returns the CA certificates of the domain's stored pair, in DER, when they
// signed the new certificate, and none otherwise.
func (job *job) authoritiesKeptFor(domain string, certificate *x509.Certificate) ([][]byte, error) {
	pair, err := job.loadPair(sitePairFile(domain))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	stored := pair.Certificate[1:]
	parsed := make([]*x509.Certificate, len(stored))
	for index, der := range stored {
		if parsed[index], err = x509.ParseCertificate(der); err != nil {
			return nil, err
		}
	}
	if _, err := certrules.OrderAuthorities(certificate, parsed); err != nil {
		return nil, nil
	}
	return stored, nil
}

// storeCACertificates writes the domain's pair anew with the same key and certificate and the
// pasted CA certificates, or none when the text is empty.
func (job *job) storeCACertificates(fields rootapi.CertificateTextFields) (jsontext.Value, error) {
	if _, err := job.accountOwningDomain(fields.Username, fields.Domain); err != nil {
		return nil, err
	}
	pair, err := job.loadPair(sitePairFile(fields.Domain))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, withCode(rootapi.CodeMissing, errNoPairOfDomain)
	}
	if err != nil {
		return nil, failedUnlessCoded(err)
	}
	var authorities [][]byte
	if fields.Text != "" {
		read, err := certrules.ReadAuthorities(fields.Text, pair.Leaf, time.Now())
		if err != nil {
			return nil, err
		}
		for _, authority := range read {
			authorities = append(authorities, authority.Raw)
		}
	}
	facts, err := job.storeWithAuthorities(fields.Domain, pair, authorities)
	if err != nil {
		return nil, failedUnlessCoded(err)
	}
	return json.Marshal(facts)
}

func (job *job) storeWithAuthorities(domain string, pair tls.Certificate, authorities [][]byte) (rootapi.CertificateFacts, error) {
	key, canSign := pair.PrivateKey.(crypto.Signer)
	if !canSign {
		return rootapi.CertificateFacts{}, errKeyCannotSign
	}
	content, err := certrules.PairFile(key, pair.Leaf.Raw, authorities)
	if err != nil {
		return rootapi.CertificateFacts{}, err
	}
	return job.storeSitePair(domain, content)
}

// storeSitePair stores the bytes of a pair file as the domain's pair, once its certificate has
// facts, and returns them.
func (job *job) storeSitePair(domain string, content []byte) (rootapi.CertificateFacts, error) {
	pair, err := tls.X509KeyPair(content, content)
	if err != nil {
		return rootapi.CertificateFacts{}, err
	}
	facts, err := factsOf(pair)
	if err != nil {
		return rootapi.CertificateFacts{}, withCode(rootapi.CodeInvalid, err)
	}
	if err := job.makeSiteCertificatesFolder(domain); err != nil {
		return rootapi.CertificateFacts{}, err
	}
	if err := job.storeFile(sitePairFile(domain), content); err != nil {
		return rootapi.CertificateFacts{}, err
	}
	job.say("stored the certificate of %s", domain)
	return facts, nil
}

func (job *job) makeSiteCertificatesFolder(domain string) error {
	if err := job.makeStore(); err != nil {
		return err
	}
	return job.makeFolderWhenMissing(siteCertificatesFolderOf(domain), privateFolderMode, rootGroup)
}

// namesOfDomain returns the names on the ServerName and ServerAlias lines of the domain's site
// file as it is at this moment, each once; none while there is no file.
func (job *job) namesOfDomain(domain string) ([]string, error) {
	content, err := os.ReadFile(job.path(siteFile(domain)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, name := range namesOfSiteFile(string(content)) {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names, nil
}
