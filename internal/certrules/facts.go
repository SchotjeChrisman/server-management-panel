package certrules

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"serverpanel/internal/siterules"
)

const (
	// unknownIssuer is what "issued by" says of an issuer with neither organisation nor common name.
	unknownIssuer       = "unknown"
	maxIssuedByBytes    = 80
	wildcardPrefix      = "*."
	firstPrintableByte  = 0x20
	lastPrintableByte   = 0x7E
	unprintableStandsIn = '?'
)

var (
	errTooManyNames  = fmt.Errorf("The certificate holds more than %d names.", maxStoredNames)
	errNameNotStored = errors.New("The certificate holds a name that is not a hostname.")
)

// Facts are what a page calls a certificate by.
type Facts struct {
	// Fingerprint is the SHA-256 of the certificate as 64 hex digits.
	Fingerprint string
	// IssuedBy is the issuer's first organisation, else its common name, else "unknown", cut to
	// 80 bytes with every byte outside 0x20 to 0x7E written "?".
	IssuedBy string
	// Names are the certificate's DNS names, lower-cased.
	Names        []string
	ValidFrom    time.Time
	ValidUntil   time.Time
	IsSelfSigned bool
	// AuthorityCount is how many CA certificates lie with it.
	AuthorityCount int
}

// FactsOf works out the facts of a certificate that has authorityCount CA certificates beside it.
// A certificate whose DNS names break the rule of storedNames has none: it is not stored.
func FactsOf(certificate *x509.Certificate, authorityCount int) (Facts, error) {
	names, err := storedNames(certificate)
	if err != nil {
		return Facts{}, err
	}
	fingerprint := sha256.Sum256(certificate.Raw)
	return Facts{
		Fingerprint:    hex.EncodeToString(fingerprint[:]),
		IssuedBy:       issuedBy(certificate),
		Names:          names,
		ValidFrom:      certificate.NotBefore,
		ValidUntil:     certificate.NotAfter,
		IsSelfSigned:   isSelfSigned(certificate),
		AuthorityCount: authorityCount,
	}, nil
}

// storedNames returns the DNS names of a certificate that may be stored, lower-cased: at most 300,
// each a hostname by the panel's rule, or "*." and such a hostname.
func storedNames(certificate *x509.Certificate) ([]string, error) {
	if len(certificate.DNSNames) > maxStoredNames {
		return nil, errTooManyNames
	}
	names := make([]string, 0, len(certificate.DNSNames))
	for _, name := range certificate.DNSNames {
		lowered := lowerASCII(name)
		if !siterules.IsHostname(strings.TrimPrefix(lowered, wildcardPrefix)) {
			return nil, errNameNotStored
		}
		names = append(names, lowered)
	}
	return names, nil
}

func issuedBy(certificate *x509.Certificate) string {
	issuer := certificate.Issuer
	name := unknownIssuer
	if len(issuer.Organization) > 0 && issuer.Organization[0] != "" {
		name = issuer.Organization[0]
	} else if issuer.CommonName != "" {
		name = issuer.CommonName
	}
	if len(name) > maxIssuedByBytes {
		name = name[:maxIssuedByBytes]
	}
	return PrintableASCII(name)
}

// PrintableASCII writes every byte outside 0x20 to 0x7E as "?", so a byte of a character
// outside ASCII becomes one "?" each.
func PrintableASCII(text string) string {
	printable := []byte(text)
	for index, character := range printable {
		if character < firstPrintableByte || character > lastPrintableByte {
			printable[index] = unprintableStandsIn
		}
	}
	return string(printable)
}

// lowerASCII makes A to Z small and leaves every other byte as it is. strings.ToLower would also
// turn signs such as the Kelvin sign U+212A into letters of the hostname rule.
func lowerASCII(text string) string {
	lowered := []byte(text)
	for index, character := range lowered {
		if character >= 'A' && character <= 'Z' {
			lowered[index] = character + ('a' - 'A')
		}
	}
	return string(lowered)
}

// isSelfSigned says whether a certificate names itself as its issuer and its own key made its
// signature. CheckSignatureFrom would not do: it refuses a parent that is no CA, and the panel's
// own self-signed certificates are none.
func isSelfSigned(certificate *x509.Certificate) bool {
	if !bytes.Equal(certificate.RawIssuer, certificate.RawSubject) {
		return false
	}
	return certificate.CheckSignature(certificate.SignatureAlgorithm, certificate.RawTBSCertificate, certificate.Signature) == nil
}

// Covers says whether a certificate is for a name, a wildcard such as *.example.com covering
// www.example.com.
func Covers(certificate *x509.Certificate, name string) bool {
	return certificate.VerifyHostname(name) == nil
}

// coversAny says whether a certificate is for at least one of the names.
func coversAny(certificate *x509.Certificate, names []string) bool {
	for _, name := range names {
		if Covers(certificate, name) {
			return true
		}
	}
	return false
}

// NamesCover says whether a certificate with these DNS names, as its facts hold them, is for a
// name: Covers for a certificate that is known by its facts alone.
func NamesCover(names []string, name string) bool {
	return Covers(&x509.Certificate{DNSNames: names}, name)
}
