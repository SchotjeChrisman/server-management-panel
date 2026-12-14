package certrules

import (
	"bytes"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"slices"
	"testing"
	"time"
)

func TestNewKeyIsP256(t *testing.T) {
	key, err := NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if key.Curve != elliptic.P256() {
		t.Errorf("curve %s, want P-256", key.Curve.Params().Name)
	}
}

func TestNewSelfSignedParsesBack(t *testing.T) {
	key, err := NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial := bytes.Repeat([]byte{0xA5}, serialBytes)
	random := io.MultiReader(bytes.NewReader(serial), rand.Reader)
	names := []string{"example.com", "www.example.com"}
	addresses := []net.IP{net.IPv4(127, 0, 0, 1).To4()}

	der, err := NewSelfSigned(key, validSubject().Name(), names, addresses, now, random)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	if certificate.SerialNumber.Cmp(new(big.Int).SetBytes(serial)) != 0 {
		t.Errorf("serial %x, want the 128 random bits", certificate.SerialNumber)
	}
	begin := now.Add(-time.Hour)
	if !certificate.NotBefore.Equal(begin) || !certificate.NotAfter.Equal(begin.Add(365*day24)) {
		t.Errorf("valid from %v until %v, want from an hour before now for 365 days", certificate.NotBefore, certificate.NotAfter)
	}
	if !slices.Equal(certificate.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}) || certificate.KeyUsage != x509.KeyUsageDigitalSignature {
		t.Errorf("usage %v and %v, want server authentication only", certificate.ExtKeyUsage, certificate.KeyUsage)
	}
	if certificate.IsCA {
		t.Error("the certificate is a CA")
	}
	if !slices.Equal(certificate.DNSNames, names) || len(certificate.IPAddresses) != 1 || !certificate.IPAddresses[0].Equal(addresses[0]) {
		t.Errorf("for %q and %v", certificate.DNSNames, certificate.IPAddresses)
	}
	if !isSameKey(certificate.PublicKey, key.Public()) || !isSelfSigned(certificate) {
		t.Error("the certificate is not for the key, signed with it")
	}
	if certificate.Subject.Organization[0] != "Example BV" || certificate.Subject.CommonName != "www.example.com" {
		t.Errorf("subject %v", certificate.Subject)
	}
}

func TestNewSelfSignedNeedsRandomness(t *testing.T) {
	key, err := NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewSelfSigned(key, pkix.Name{}, []string{"example.com"}, nil, now, bytes.NewReader(nil)); err == nil {
		t.Error("made a certificate without random bytes for its serial")
	}
}

func TestNewRequestParsesBack(t *testing.T) {
	key, err := NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subject := validSubject()

	text, err := NewRequest(key, subject.Name(), []string{subject.CommonName}, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	request := parseRequest(t, text)
	want := pkix.Name{
		Country:            []string{"NL"},
		Province:           []string{"Noord-Holland"},
		Locality:           []string{"Amsterdam"},
		Organization:       []string{"Example BV"},
		OrganizationalUnit: []string{"Administration"},
		CommonName:         "www.example.com",
	}
	got := request.Subject
	if !slices.Equal(got.Country, want.Country) || !slices.Equal(got.Province, want.Province) || !slices.Equal(got.Locality, want.Locality) ||
		!slices.Equal(got.Organization, want.Organization) || !slices.Equal(got.OrganizationalUnit, want.OrganizationalUnit) || got.CommonName != want.CommonName {
		t.Errorf("subject %v, want %v", got, want)
	}
	if !slices.Equal(request.DNSNames, []string{"www.example.com"}) {
		t.Errorf("DNS names %q, want the common name alone", request.DNSNames)
	}
	if !isSameKey(request.PublicKey, key.Public()) {
		t.Error("the request is not for the key")
	}
	emailAsIA5String := append([]byte{asn1.TagIA5String, byte(len(subject.Email))}, subject.Email...)
	if !bytes.Contains(request.RawSubject, emailAsIA5String) {
		t.Error("the subject does not hold the e-mail address as an IA5String")
	}
	if !hasEmailAddress(got, subject.Email) {
		t.Errorf("the subject's attributes %v hold no emailAddress %q", got.Names, subject.Email)
	}
}

func TestNewRequestWithoutASubject(t *testing.T) {
	key, err := NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"example.org", "www.example.org"}

	text, err := NewRequest(key, pkix.Name{}, names, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	request := parseRequest(t, text)
	if len(request.Subject.Names) != 0 || !slices.Equal(request.DNSNames, names) {
		t.Errorf("subject %v and names %q, want no subject and the names", request.Subject, request.DNSNames)
	}
}

func parseRequest(t *testing.T, text []byte) *x509.CertificateRequest {
	t.Helper()
	block, rest := pem.Decode(text)
	if block == nil || block.Type != typeCertificateRequest || len(rest) != 0 {
		t.Fatalf("not one CERTIFICATE REQUEST block: %q", text)
	}
	request, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if err := request.CheckSignature(); err != nil {
		t.Fatalf("the request's own signature: %v", err)
	}
	return request
}

func hasEmailAddress(name pkix.Name, email string) bool {
	for _, attribute := range name.Names {
		if attribute.Type.Equal(emailAddressAttribute) && attribute.Value == email {
			return true
		}
	}
	return false
}

func TestNewSelfSignedSerialIs128BitsLong(t *testing.T) {
	key, err := NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	allOnes := bytes.NewReader(bytes.Repeat([]byte{0xFF}, 64))

	der, err := NewSelfSigned(key, validSubject().Name(), []string{"example.com"}, nil, now, io.MultiReader(allOnes, rand.Reader))
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	if bits := certificate.SerialNumber.BitLen(); bits != 128 {
		t.Errorf("the serial is %d bits long, want 128", bits)
	}
}
