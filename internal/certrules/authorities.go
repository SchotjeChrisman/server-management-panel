package certrules

import (
	"crypto/x509"
	"errors"
	"fmt"
	"time"
)

var (
	errOnlyCertificates   = errors.New("Paste only CERTIFICATE blocks.")
	errTooManyAuthorities = fmt.Errorf("Paste at most %d CA certificates.", MaxAuthorities)
)

// ReadAuthorities reads the CA certificates pasted for a site's certificate: 1 to 8 CERTIFICATE
// blocks, each a CA certificate valid at now. It returns them in the order OrderAuthorities
// puts them in.
func ReadAuthorities(text string, certificate *x509.Certificate, now time.Time) ([]*x509.Certificate, error) {
	blocks, err := readBlocks(text, MaxAuthoritiesBytes)
	if err != nil {
		return nil, err
	}
	if len(blocks) > MaxAuthorities {
		return nil, errTooManyAuthorities
	}
	authorities := make([]*x509.Certificate, 0, len(blocks))
	for index, block := range blocks {
		if block.Type != typeCertificate {
			return nil, errOnlyCertificates
		}
		authority, err := readAuthority(block.Bytes, authorityCalled(index), now)
		if err != nil {
			return nil, err
		}
		authorities = append(authorities, authority)
	}
	return OrderAuthorities(certificate, authorities)
}

// authorityCalled is how a sentence names a pasted CA certificate: by its place in the text,
// which quotes nothing of it.
func authorityCalled(index int) string {
	return fmt.Sprintf("CA certificate %d", index+1)
}

func readAuthority(der []byte, called string, now time.Time) (*x509.Certificate, error) {
	authority, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read.", called)
	}
	if !authority.IsCA {
		return nil, fmt.Errorf("%s is no CA certificate.", called)
	}
	return authority, checkValidity(called, authority, now)
}

// OrderAuthorities puts CA certificates in the order a pair file holds them: first the one that
// signed the certificate, then the one that signed that one, and so on. A row ends at a
// certificate that signed itself. One that finds no place in the row refuses them all, as does
// a row that does not start at the certificate.
func OrderAuthorities(certificate *x509.Certificate, authorities []*x509.Certificate) ([]*x509.Certificate, error) {
	ordered := make([]*x509.Certificate, 0, len(authorities))
	isPlaced := make([]bool, len(authorities))
	signed := certificate
	for len(ordered) < len(authorities) {
		signer, isFound := signerAmong(signed, authorities, isPlaced)
		if !isFound {
			return nil, fmt.Errorf("%s does not belong to this certificate.", authorityCalled(firstUnplaced(isPlaced)))
		}
		isPlaced[signer] = true
		ordered = append(ordered, authorities[signer])
		signed = authorities[signer]
	}
	return ordered, nil
}

// signerAmong returns the place of the certificate not yet placed that signed this one. A
// certificate that signed itself has none, so a second copy of a root finds no place.
func signerAmong(signed *x509.Certificate, authorities []*x509.Certificate, isPlaced []bool) (index int, isFound bool) {
	if isSelfSigned(signed) {
		return 0, false
	}
	for index, authority := range authorities {
		if !isPlaced[index] && signed.CheckSignatureFrom(authority) == nil {
			return index, true
		}
	}
	return 0, false
}

func firstUnplaced(isPlaced []bool) int {
	for index, placed := range isPlaced {
		if !placed {
			return index
		}
	}
	return 0
}
