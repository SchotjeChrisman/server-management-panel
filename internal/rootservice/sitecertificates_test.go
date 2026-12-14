package rootservice

import (
	"crypto"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json/v2"
	"encoding/pem"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/certrules"
	"serverpanel/internal/rootapi"
)

// The names on the lines of alice's site file as siteCertificateMachine writes it.
var aliceSiteNames = []string{aliceDomain, "www." + aliceDomain, "example.net", "www.example.net", "blog." + aliceDomain}

// siteCertificateMachine is a machine on which alice's domain has its site, with a subdomain and
// a pointer that is an alias, and bob's domain has its own.
func siteCertificateMachine(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	job, system := certificateSystem(t)
	site := aliceSite()
	site.Subdomains = []string{"blog"}
	site.Pointers = []rootapi.Pointer{{Name: "example.net", Alias: true}}
	ask(t, job, rootapi.WriteSite, site)
	ask(t, job, rootapi.WriteSite, rootapi.SiteFields{Username: bob, Domain: bobDomain, Address: address, Certificate: rootapi.CertificateServer})
	system.groupsSet = nil
	job.output = nil
	return job, system
}

func aliceSubject() rootapi.SubjectFields {
	return rootapi.SubjectFields{
		Username: alice, Domain: aliceDomain, Country: "NL", State: "Noord-Holland", City: "Amsterdam",
		Company: "Example BV", Division: "Administration", CommonName: "www." + aliceDomain, Email: "anna@example.net",
	}
}

func alicePaste(text string) rootapi.CertificateTextFields {
	return rootapi.CertificateTextFields{Username: alice, Domain: aliceDomain, Text: text}
}

// testAuthority is a CA certificate with its key, for certificates a test has signed.
type testAuthority struct {
	certificate *x509.Certificate
	key         crypto.Signer
}

func newTestAuthority(t *testing.T, name string) testAuthority {
	t.Helper()
	key, err := certrules.NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{Organization: []string{name}},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(365 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return testAuthority{certificate: certificate, key: key}
}

// sign makes a certificate for the public key and the names, valid from an hour ago for 90 days.
func (authority testAuthority) sign(t *testing.T, public crypto.PublicKey, names ...string) []byte {
	t.Helper()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), DNSNames: names,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(90 * 24 * time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, authority.certificate, public, authority.key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// pastedPair is a new key and a certificate the authority signed for it, as an account pastes
// them, with the key.
func pastedPair(t *testing.T, authority testAuthority, names ...string) (text string, key crypto.Signer) {
	t.Helper()
	key, err := certrules.NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyFile, err := certrules.KeyFile(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(keyFile) + certificatePEM(authority.sign(t, key.Public(), names...)), key
}

func storedFor(t *testing.T, job *job, text string) rootapi.StoredCertificate {
	t.Helper()
	var stored rootapi.StoredCertificate
	if err := json.Unmarshal(ask(t, job, rootapi.StoreCertificate, alicePaste(text)), &stored); err != nil {
		t.Fatal(err)
	}
	return stored
}

// Rule: make_self_signed_certificate makes a key and a certificate with the subject for every
// name of the domain's site file and stores them as the domain's pair, root's with mode 0600 in
// the domain's folder of mode 0700, the group set before the rename.
func TestMakeSelfSignedCertificateStoresAPairForEveryName(t *testing.T) {
	job, system := siteCertificateMachine(t)

	var facts rootapi.CertificateFacts
	if err := json.Unmarshal(ask(t, job, rootapi.MakeSelfSignedCertificate, aliceSubject()), &facts); err != nil {
		t.Fatal(err)
	}

	pair := loadedPair(t, job, sitePairFile(aliceDomain))
	if !slices.Equal(pair.Leaf.DNSNames, aliceSiteNames) || !slices.Equal(facts.Names, aliceSiteNames) {
		t.Errorf("the certificate is for %q and the facts say %q, want %q", pair.Leaf.DNSNames, facts.Names, aliceSiteNames)
	}
	if pair.Leaf.Subject.CommonName != "www."+aliceDomain || !slices.Equal(pair.Leaf.Subject.Organization, []string{"Example BV"}) {
		t.Errorf("the subject is %v", pair.Leaf.Subject)
	}
	if !facts.IsSelfSigned || facts.Fingerprint != fingerprintOf(pair.Leaf) || facts.AuthorityCount != 0 {
		t.Errorf("the facts are %+v", facts)
	}
	if mode := modeOf(t, job.path(sitePairFile(aliceDomain))).Perm(); mode != 0o600 {
		t.Errorf("the pair has mode %v, want 0600", mode)
	}
	if mode := modeOf(t, job.path(siteCertificatesFolderOf(aliceDomain))).Perm(); mode != 0o700 {
		t.Errorf("the domain's folder has mode %v, want 0700", mode)
	}
	if want := job.path(sitePairFile(aliceDomain)) + ".new root"; !slices.Contains(system.groupsSet, want) {
		t.Errorf("set the groups %q, want %q among them", system.groupsSet, want)
	}
}

// Rule: make_certificate_request writes a key and a request for the common name alone, in place
// of a request that waited, and leaves what the domain serves alone.
func TestMakeCertificateRequestReplacesTheWaitingOne(t *testing.T) {
	job, _ := siteCertificateMachine(t)
	requestOf := func() (rootapi.CertificateRequest, crypto.Signer) {
		t.Helper()
		var request rootapi.CertificateRequest
		if err := json.Unmarshal(ask(t, job, rootapi.MakeCertificateRequest, aliceSubject()), &request); err != nil {
			t.Fatal(err)
		}
		key, err := certrules.ReadKeyFile([]byte(readFile(t, job.path(siteRequestKeyFile(aliceDomain)))))
		if err != nil {
			t.Fatal(err)
		}
		return request, key
	}

	first, firstKey := requestOf()
	second, secondKey := requestOf()

	block, _ := pem.Decode([]byte(second.Text))
	parsed, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(parsed.DNSNames, []string{"www." + aliceDomain}) || parsed.Subject.CommonName != "www."+aliceDomain {
		t.Errorf("the request is for %q with the subject %v", parsed.DNSNames, parsed.Subject)
	}
	if !secondKey.Public().(interface{ Equal(crypto.PublicKey) bool }).Equal(parsed.PublicKey) {
		t.Error("the stored key is not the request's")
	}
	if first.Text == second.Text || firstKey.Public().(interface{ Equal(crypto.PublicKey) bool }).Equal(secondKey.Public()) {
		t.Error("the second request did not replace the first with a key of its own")
	}
	if readFile(t, job.path(siteRequestFile(aliceDomain))) != second.Text {
		t.Error("the stored request is not the one answered")
	}
	for _, file := range []string{siteRequestFile(aliceDomain), siteRequestKeyFile(aliceDomain)} {
		if mode := modeOf(t, job.path(file)).Perm(); mode != 0o600 {
			t.Errorf("%s has mode %v, want 0600", file, mode)
		}
	}
	if isThere, _ := exists(job.path(sitePairFile(aliceDomain))); isThere {
		t.Error("a request stored a pair")
	}
}

// Rule: store_certificate takes one key and one certificate that covers a name of the domain,
// and stores them from the parsed values.
func TestStoreCertificateTakesAPastedPair(t *testing.T) {
	job, _ := siteCertificateMachine(t)
	text, key := pastedPair(t, newTestAuthority(t, "Some Authority"), "*."+aliceDomain)

	stored := storedFor(t, job, text)

	pair := loadedPair(t, job, sitePairFile(aliceDomain))
	if !publicKeyOf(pair).Equal(key.Public()) || stored.IsForRequest {
		t.Errorf("stored %+v with another key or the wrong shape", stored)
	}
	if stored.Facts.IssuedBy != "Some Authority" || !slices.Equal(stored.Facts.Names, []string{"*." + aliceDomain}) {
		t.Errorf("the facts are %+v", stored.Facts)
	}
}

// Rule: a certificate pasted alone is taken while a request waits and it carries the request's
// key; the pair is that key and the certificate, and the request is gone once it is stored.
func TestStoreCertificateTakesTheCertificateOfTheWaitingRequest(t *testing.T) {
	job, _ := siteCertificateMachine(t)
	authority := newTestAuthority(t, "Some Authority")
	alone := certificatePEM(authority.sign(t, mustReadKey(t, job).Public(), "www."+aliceDomain))
	wantCode(t, job, rootapi.StoreCertificate, alicePaste(alone), rootapi.CodeInvalid)

	ask(t, job, rootapi.MakeCertificateRequest, aliceSubject())
	requestKey := mustReadKey(t, job)
	for _, foreign := range []string{alone, certificatePEM(authority.sign(t, mustNewKey(t).Public(), "www."+aliceDomain))} {
		wantCode(t, job, rootapi.StoreCertificate, alicePaste(foreign), rootapi.CodeInvalid)
	}

	stored := storedFor(t, job, certificatePEM(authority.sign(t, requestKey.Public(), "www."+aliceDomain)))

	if !stored.IsForRequest || !publicKeyOf(loadedPair(t, job, sitePairFile(aliceDomain))).Equal(requestKey.Public()) {
		t.Errorf("stored %+v, want the request's key with the certificate", stored)
	}
	for _, file := range []string{siteRequestFile(aliceDomain), siteRequestKeyFile(aliceDomain)} {
		if isThere, _ := exists(job.path(file)); isThere {
			t.Errorf("%s is still there", file)
		}
	}
}

// mustReadKey reads the key of alice's waiting request; without one it is a new key.
func mustReadKey(t *testing.T, job *job) crypto.Signer {
	t.Helper()
	key, err := job.loadRequestKey(aliceDomain)
	if err != nil {
		t.Fatal(err)
	}
	if key == nil {
		return mustNewKey(t)
	}
	return key
}

func mustNewKey(t *testing.T) crypto.Signer {
	t.Helper()
	key, err := certrules.NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// Rule: the CA certificates of the old pair stay with a new pasted pair when they signed it, and
// are dropped otherwise.
func TestStoreCertificateKeepsTheCACertificatesThatSignedIt(t *testing.T) {
	job, _ := siteCertificateMachine(t)
	authority := newTestAuthority(t, "Some Authority")
	first, _ := pastedPair(t, authority, aliceDomain)
	storedFor(t, job, first)
	ask(t, job, rootapi.StoreCACertificates, alicePaste(certificatePEM(authority.certificate.Raw)))

	again, _ := pastedPair(t, authority, aliceDomain)
	if stored := storedFor(t, job, again); stored.Facts.AuthorityCount != 1 {
		t.Errorf("a certificate of the same authority stored %+v, want its CA certificate kept", stored)
	}
	other, _ := pastedPair(t, newTestAuthority(t, "Other Authority"), aliceDomain)
	if stored := storedFor(t, job, other); stored.Facts.AuthorityCount != 0 {
		t.Errorf("a certificate of another authority stored %+v, want the CA certificate dropped", stored)
	}
}

// Rule: store_ca_certificates writes the pair anew with the same key and certificate and the CA
// certificates in their order, removes them for an empty text, and refuses without a pair.
func TestStoreCACertificates(t *testing.T) {
	job, _ := siteCertificateMachine(t)
	authority := newTestAuthority(t, "Some Authority")
	wantCode(t, job, rootapi.StoreCACertificates, alicePaste(certificatePEM(authority.certificate.Raw)), rootapi.CodeMissing)
	text, key := pastedPair(t, authority, aliceDomain)
	storedFor(t, job, text)
	leaf := loadedPair(t, job, sitePairFile(aliceDomain)).Leaf

	ask(t, job, rootapi.StoreCACertificates, alicePaste(certificatePEM(authority.certificate.Raw)))
	withAuthority := loadedPair(t, job, sitePairFile(aliceDomain))
	if len(withAuthority.Certificate) != 2 || !withAuthority.Leaf.Equal(leaf) || !publicKeyOf(withAuthority).Equal(key.Public()) {
		t.Errorf("the pair holds %d certificates, want its own with the CA certificate behind it", len(withAuthority.Certificate))
	}
	stranger := certificatePEM(newTestAuthority(t, "Stranger").certificate.Raw)
	wantCode(t, job, rootapi.StoreCACertificates, alicePaste(stranger), rootapi.CodeInvalid)

	ask(t, job, rootapi.StoreCACertificates, alicePaste(""))
	if without := loadedPair(t, job, sitePairFile(aliceDomain)); len(without.Certificate) != 1 || !without.Leaf.Equal(leaf) {
		t.Errorf("the pair holds %d certificates, want its own alone", len(without.Certificate))
	}
}

// Rule: each operation refuses every field that breaks its rule, another account's domain and a
// name that is not on the lines of the domain's site file, and touches nothing then.
func TestSiteCertificateOperationsRefuseAndTouchNothing(t *testing.T) {
	authority := newTestAuthority(t, "Some Authority")
	withSubject := func(change func(*rootapi.SubjectFields)) rootapi.SubjectFields {
		fields := aliceSubject()
		change(&fields)
		return fields
	}
	forOtherName, _ := pastedPair(t, authority, "shop."+aliceDomain)
	valid, _ := pastedPair(t, authority, aliceDomain)
	keyBlock, _ := pem.Decode([]byte(valid))
	otherCertificate, _ := pastedPair(t, authority, aliceDomain)
	_, otherCertificateBlock := pem.Decode([]byte(otherCertificate))
	tests := []struct {
		about     string
		operation rootapi.Operation
		fields    any
	}{
		{"bob's domain", rootapi.MakeSelfSignedCertificate, withSubject(func(fields *rootapi.SubjectFields) { fields.Domain = bobDomain })},
		{"a domain without a record", rootapi.MakeCertificateRequest, withSubject(func(fields *rootapi.SubjectFields) { fields.Domain = "nobody.example" })},
		{"a user who is no account", rootapi.MakeSelfSignedCertificate, withSubject(func(fields *rootapi.SubjectFields) { fields.Username = "root" })},
		{"a country in small letters", rootapi.MakeSelfSignedCertificate, withSubject(func(fields *rootapi.SubjectFields) { fields.Country = "nl" })},
		{"a state of 65 bytes", rootapi.MakeCertificateRequest, withSubject(func(fields *rootapi.SubjectFields) { fields.State = strings.Repeat("a", 65) })},
		{"a city on two lines", rootapi.MakeCertificateRequest, withSubject(func(fields *rootapi.SubjectFields) { fields.City = "Amster\ndam" })},
		{"no company", rootapi.MakeSelfSignedCertificate, withSubject(func(fields *rootapi.SubjectFields) { fields.Company = "" })},
		{"a common name not on the site file", rootapi.MakeSelfSignedCertificate, withSubject(func(fields *rootapi.SubjectFields) { fields.CommonName = "shop." + aliceDomain })},
		{"a common name of bob's", rootapi.MakeCertificateRequest, withSubject(func(fields *rootapi.SubjectFields) { fields.CommonName = bobDomain })},
		{"an address of this server's own", rootapi.MakeCertificateRequest, withSubject(func(fields *rootapi.SubjectFields) { fields.Email = "anna" })},
		{"a pasted pair for bob's domain", rootapi.StoreCertificate, rootapi.CertificateTextFields{Username: alice, Domain: bobDomain, Text: valid}},
		{"a certificate for a name not on the site file", rootapi.StoreCertificate, alicePaste(forOtherName)},
		{"a key of another certificate", rootapi.StoreCertificate, alicePaste(string(pem.EncodeToMemory(keyBlock)) + string(otherCertificateBlock))},
		{"one byte over the size", rootapi.StoreCertificate, alicePaste(valid + strings.Repeat(" ", certrules.MaxPastedBytes-len(valid)+1))},
		{"CA certificates without a pair", rootapi.StoreCACertificates, alicePaste(certificatePEM(authority.certificate.Raw))},
		{"CA certificates for bob's domain", rootapi.StoreCACertificates, rootapi.CertificateTextFields{Username: alice, Domain: bobDomain, Text: ""}},
		{"reading bob's domain", rootapi.ReadCertificate, rootapi.DomainFields{Username: alice, Domain: bobDomain}},
		{"removing bob's domain's", rootapi.RemoveCertificate, rootapi.RemoveCertificateFields{Username: alice, Domain: bobDomain, WithRequest: true}},
		{"removing a domain that breaks its rule", rootapi.RemoveCertificate, rootapi.RemoveCertificateFields{Username: alice, Domain: "../" + aliceDomain, WithRequest: true}},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, _ := siteCertificateMachine(t)
			filesBefore := filesOf(t, job)

			refused(t, job, test.operation, test.fields)

			checkNothingWasDone(t, job, filesBefore)
		})
	}
}

// Rule: remove_certificate removes the domain's pair, or with with_request its whole folder; it
// is fine when nothing is there or the record is gone, and refused while the site file names the
// pair.
func TestRemoveCertificate(t *testing.T) {
	job, _ := siteCertificateMachine(t)
	ask(t, job, rootapi.MakeCertificateRequest, aliceSubject())
	ask(t, job, rootapi.MakeSelfSignedCertificate, aliceSubject())
	alicesOwn := func(withRequest bool) rootapi.RemoveCertificateFields {
		return rootapi.RemoveCertificateFields{Username: alice, Domain: aliceDomain, WithRequest: withRequest}
	}

	writeFile(t, job.path(modSSLFile), "")
	servingOwn := aliceSite()
	servingOwn.SSL, servingOwn.Certificate = true, rootapi.CertificateOwn
	ask(t, job, rootapi.WriteSite, servingOwn)
	wantCode(t, job, rootapi.RemoveCertificate, alicesOwn(true), rootapi.CodeExists)
	if isThere, _ := exists(job.path(sitePairFile(aliceDomain))); !isThere {
		t.Fatal("a refused remove_certificate removed the pair")
	}

	ask(t, job, rootapi.WriteSite, aliceSite())
	ask(t, job, rootapi.RemoveCertificate, alicesOwn(false))
	for file, wantThere := range map[string]bool{sitePairFile(aliceDomain): false, siteRequestFile(aliceDomain): true, siteRequestKeyFile(aliceDomain): true} {
		if isThere, _ := exists(job.path(file)); isThere != wantThere {
			t.Errorf("%s is there: %v, want %v", file, isThere, wantThere)
		}
	}
	ask(t, job, rootapi.RemoveCertificate, alicesOwn(false))

	ask(t, job, rootapi.RemoveSite, rootapi.DomainFields{Username: alice, Domain: aliceDomain})
	ask(t, job, rootapi.RemoveCertificate, alicesOwn(true))
	if isThere, _ := exists(job.path(siteCertificatesFolderOf(aliceDomain))); isThere {
		t.Error("the domain's folder of the store is still there")
	}
	ask(t, job, rootapi.RemoveCertificate, alicesOwn(true))
}

// Rule: read_certificate answers the facts of the pair, its CA certificates and the waiting
// request as text, and never a key.
func TestReadCertificate(t *testing.T) {
	job, _ := siteCertificateMachine(t)
	read := func() rootapi.SiteCertificate {
		t.Helper()
		var certificate rootapi.SiteCertificate
		if err := json.Unmarshal(ask(t, job, rootapi.ReadCertificate, rootapi.DomainFields{Username: alice, Domain: aliceDomain}), &certificate); err != nil {
			t.Fatal(err)
		}
		return certificate
	}
	if nothing := read(); nothing.HasPair || nothing.Request != "" || nothing.Authorities != "" {
		t.Errorf("read %+v from an empty store", nothing)
	}
	authority := newTestAuthority(t, "Some Authority")
	text, _ := pastedPair(t, authority, aliceDomain)
	stored := storedFor(t, job, text)
	ask(t, job, rootapi.StoreCACertificates, alicePaste(certificatePEM(authority.certificate.Raw)))
	var request rootapi.CertificateRequest
	if err := json.Unmarshal(ask(t, job, rootapi.MakeCertificateRequest, aliceSubject()), &request); err != nil {
		t.Fatal(err)
	}

	certificate := read()

	if !certificate.HasPair || certificate.Facts.Fingerprint != stored.Facts.Fingerprint || certificate.Facts.AuthorityCount != 1 {
		t.Errorf("read %+v, want the stored pair with its CA certificate", certificate.Facts)
	}
	if certificate.Authorities != certificatePEM(authority.certificate.Raw) || certificate.Request != request.Text {
		t.Errorf("read the CA certificates %q and the request %q", certificate.Authorities, certificate.Request)
	}
}

// Rule: no answer, no output and no log line of an operation on a domain's certificates holds a
// private key or any part of one, for requests that pass and requests that fail.
func TestSiteCertificateOperationsAnswerNoKey(t *testing.T) {
	server, logged := newTestServer(t, twoAccounts())
	job := &job{system: server.system, fileRoot: server.fileRoot}
	site := aliceSite()
	ask(t, job, rootapi.WriteSite, site)
	authority := newTestAuthority(t, "Some Authority")
	pasted, pastedKey := pastedPair(t, authority, aliceDomain)
	forOtherName, otherKey := pastedPair(t, authority, "shop."+aliceDomain)
	alicesDomain := rootapi.DomainFields{Username: alice, Domain: aliceDomain}
	requests := []rootapi.Request{
		requestFor(t, rootapi.MakeCertificateRequest, aliceSubject()),
		requestFor(t, rootapi.MakeSelfSignedCertificate, aliceSubject()),
		requestFor(t, rootapi.StoreCertificate, alicePaste(forOtherName)),
		requestFor(t, rootapi.StoreCertificate, alicePaste(pasted)),
		requestFor(t, rootapi.StoreCACertificates, alicePaste(certificatePEM(authority.certificate.Raw))),
		requestFor(t, rootapi.StoreCACertificates, alicePaste(forOtherName)),
		requestFor(t, rootapi.ReadCertificate, alicesDomain),
		requestFor(t, rootapi.RemoveCertificate, rootapi.RemoveCertificateFields{Username: alice, Domain: aliceDomain}),
	}
	var answers []string
	for _, request := range requests {
		answers = append(answers, string(mustMarshal(t, server.operateOneAtATime(request))))
	}

	keys := []string{keyLine(t, pastedKey), keyLine(t, otherKey), keyLine(t, mustReadKey(t, job))}
	for _, text := range append(answers, logged.String()) {
		if strings.Contains(text, "PRIVATE KEY") {
			t.Errorf("%q names a private key", text)
		}
		for _, key := range keys {
			if strings.Contains(text, key) {
				t.Errorf("%q holds a part of a key", text)
			}
		}
	}
}

// keyLine is a line of a key's base64 text, which no other text holds by chance.
func keyLine(t *testing.T, key crypto.Signer) string {
	t.Helper()
	keyFile, err := certrules.KeyFile(key)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(keyFile), "\n")[1]
}
