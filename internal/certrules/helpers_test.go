package certrules

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const day24 = 24 * time.Hour

// now is the moment every test checks at.
var now = time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

// theDomainNames are the names of the domain example.com with one subdomain.
var theDomainNames = []string{"example.com", "www.example.com", "shop.example.com"}

var lastSerial atomic.Int64

func newECKey(t *testing.T, curve elliptic.Curve) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func newRSAKey(t *testing.T, bits int) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// leafTemplate is a site's certificate for the names, valid from a day before now for 90 days.
func leafTemplate(names ...string) *x509.Certificate {
	return &x509.Certificate{
		SerialNumber: big.NewInt(lastSerial.Add(1)),
		Subject:      pkix.Name{CommonName: "leaf"},
		NotBefore:    now.Add(-day24),
		NotAfter:     now.Add(90 * day24),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     names,
	}
}

// authorityTemplate is a CA certificate called by the name, valid from a day before now for a year.
func authorityTemplate(name string) *x509.Certificate {
	return &x509.Certificate{
		SerialNumber:          big.NewInt(lastSerial.Add(1)),
		Subject:               pkix.Name{CommonName: name, Organization: []string{name + " Authority"}},
		NotBefore:             now.Add(-day24),
		NotAfter:              now.Add(365 * day24),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
}

// issue makes a certificate for the public key from the template, signed by the parent with its
// key, or by itself when parent is nil.
func issue(t *testing.T, template *x509.Certificate, public crypto.PublicKey, parent *x509.Certificate, signer crypto.Signer) *x509.Certificate {
	t.Helper()
	if parent == nil {
		parent = template
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, public, signer)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return certificate
}

// signedPair is a key and a certificate for it, signed by the key itself.
type signedPair struct {
	key         crypto.Signer
	certificate *x509.Certificate
}

func selfSignedPair(t *testing.T, key crypto.Signer, template *x509.Certificate) signedPair {
	t.Helper()
	return signedPair{key, issue(t, template, key.Public(), nil, key)}
}

// authority is a CA certificate and its key.
type authority struct {
	certificate *x509.Certificate
	key         crypto.Signer
}

// newAuthority makes a CA called by the name, signed by parent, or by itself when parent is nil.
func newAuthority(t *testing.T, name string, parent *authority) authority {
	t.Helper()
	key := newECKey(t, elliptic.P256())
	if parent == nil {
		return authority{issue(t, authorityTemplate(name), key.Public(), nil, key), key}
	}
	return authority{issue(t, authorityTemplate(name), key.Public(), parent.certificate, parent.key), key}
}

func pemText(blockType string, der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der}))
}

func certificateText(certificate *x509.Certificate) string {
	return pemText(typeCertificate, certificate.Raw)
}

func pkcs8DER(t *testing.T, key any) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func pkcs8Text(t *testing.T, key any) string {
	t.Helper()
	return pemText(typePKCS8Key, pkcs8DER(t, key))
}

// errorIs checks an outcome against what a test wants: taken when want is empty, else refused
// with a sentence that holds want.
func errorIs(t *testing.T, name string, err error, want string) {
	t.Helper()
	switch {
	case want == "" && err != nil:
		t.Errorf("%s: refused with %q, want it taken", name, err)
	case want != "" && err == nil:
		t.Errorf("%s: taken, want it refused with %q", name, want)
	case want != "" && !strings.Contains(err.Error(), want):
		t.Errorf("%s: refused with %q, want %q", name, err, want)
	}
}

// quotesText says whether a sentence holds a line of a pasted text, which none may.
func quotesText(sentence, text string) bool {
	for _, line := range strings.Split(text, "\n") {
		if len(line) >= 16 && strings.Contains(sentence, line) {
			return true
		}
	}
	return false
}
