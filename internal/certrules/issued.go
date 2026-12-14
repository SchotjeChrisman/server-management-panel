package certrules

import (
	"crypto"
	"crypto/x509"
	"errors"
	"fmt"
	"slices"
	"time"
)

// The most the file of certificates an authority hands back for a request may hold: the site's
// certificate and its CA certificates.
const (
	MaxIssuedBytes        = 65536
	maxIssuedCertificates = 9
)

var (
	errIssuedCount          = fmt.Errorf("The answer holds no certificate or more than %d.", maxIssuedCertificates)
	errIssuedNotOfKey       = errors.New("The certificate is not for the key of the request.")
	errIssuedOtherNames     = errors.New("The certificate is not for exactly the names asked for.")
	errIssuedUnreadable     = errors.New("A certificate of the answer cannot be read.")
	errIssuedOutOfOrder     = errors.New("A CA certificate of the answer did not sign the certificate before it.")
	errIssuedNotCertificate = errors.New("The answer holds a block that is no CERTIFICATE.")
)

// Issued is what an authority issued for a request: the site's certificate, and the CA
// certificates that came with it in DER, each one the signer of the one before it.
type Issued struct {
	Certificate *x509.Certificate
	Authorities [][]byte
}

// ReadIssued reads the file of certificates an authority handed back for a request: at most
// 65536 bytes of 1 to 9 CERTIFICATE blocks. The first must be for the request's key, for exactly
// the names asked for and valid at now; each one after it must have signed the one before it.
// Whoever wrote the file had no part in the key, so a file that passes holds nothing but a
// certificate for that key and those names.
func ReadIssued(text string, requestKey crypto.PublicKey, names []string, now time.Time) (Issued, error) {
	blocks, err := readBlocks(text, MaxIssuedBytes)
	if err != nil {
		return Issued{}, err
	}
	if len(blocks) > maxIssuedCertificates {
		return Issued{}, errIssuedCount
	}
	certificates := make([]*x509.Certificate, len(blocks))
	for index, block := range blocks {
		if block.Type != typeCertificate {
			return Issued{}, errIssuedNotCertificate
		}
		if certificates[index], err = x509.ParseCertificate(block.Bytes); err != nil {
			return Issued{}, errIssuedUnreadable
		}
	}
	if err := checkIssuedLeaf(certificates[0], requestKey, names, now); err != nil {
		return Issued{}, err
	}
	issued := Issued{Certificate: certificates[0]}
	for index, authority := range certificates[1:] {
		if certificates[index].CheckSignatureFrom(authority) != nil {
			return Issued{}, errIssuedOutOfOrder
		}
		issued.Authorities = append(issued.Authorities, authority.Raw)
	}
	return issued, nil
}

func checkIssuedLeaf(certificate *x509.Certificate, requestKey crypto.PublicKey, names []string, now time.Time) error {
	if !isSameKey(requestKey, certificate.PublicKey) {
		return errIssuedNotOfKey
	}
	if !hasExactlyTheNames(certificate, names) {
		return errIssuedOtherNames
	}
	return checkValidity("The certificate", certificate, now)
}

// hasExactlyTheNames says whether a certificate's DNS names are the names asked for, in any order
// and capitals.
func hasExactlyTheNames(certificate *x509.Certificate, names []string) bool {
	held := make([]string, len(certificate.DNSNames))
	for index, name := range certificate.DNSNames {
		held[index] = lowerASCII(name)
	}
	asked := make([]string, len(names))
	for index, name := range names {
		asked[index] = lowerASCII(name)
	}
	slices.Sort(held)
	slices.Sort(asked)
	return slices.Equal(held, asked)
}
