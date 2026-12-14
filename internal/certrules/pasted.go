package certrules

import (
	"crypto"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"time"
)

var (
	errNotKeyOrCertificate = errors.New("Paste only a private key and a certificate.")
	errShape               = errors.New("Paste one private key and one certificate.")
	errUnreadableLeaf      = errors.New("The certificate cannot be read.")
	errKeyNotOfLeaf        = errors.New("The key does not belong to the certificate.")
	errLeafNotOfRequest    = errors.New("The certificate is not for the key of the waiting request. Paste its own key with it.")
	errNoNameOfDomain      = errors.New("The certificate is for none of this domain's names.")
)

// Pasted is a key and certificate that passed the rules of the paste.
type Pasted struct {
	// Key is nil when the certificate was pasted alone for the waiting request's key.
	Key         crypto.Signer
	Certificate *x509.Certificate
}

// IsForRequest says whether the certificate came alone, for the key of the waiting request.
func (pasted Pasted) IsForRequest() bool {
	return pasted.Key == nil
}

// ReadPasted reads a text pasted as a certificate and key. Taken are one key and one certificate
// in either order, or, while a request waits, one certificate alone whose public key is the
// request's; requestKey is nil while none waits. The key must be RSA of 2048 to 4096 bits or
// ECDSA on P-256 or P-384 and belong to the certificate; the certificate must be valid at now, have DNS names a stored
// certificate may have, and cover at least one of the domain's names.
func ReadPasted(text string, requestKey crypto.PublicKey, domainNames []string, now time.Time) (Pasted, error) {
	blocks, err := readBlocks(text, MaxPastedBytes)
	if err != nil {
		return Pasted{}, err
	}
	keyBlocks, certificateBlocks, err := sortPastedBlocks(blocks)
	if err != nil {
		return Pasted{}, err
	}
	pasted, err := pairOf(keyBlocks, certificateBlocks, requestKey)
	if err != nil {
		return Pasted{}, err
	}
	if err := checkLeaf(pasted.Certificate, domainNames, now); err != nil {
		return Pasted{}, err
	}
	return pasted, nil
}

// sortPastedBlocks parts the blocks into keys and certificates. EC PARAMETERS is skipped:
// openssl ecparam -genkey writes one before the key.
func sortPastedBlocks(blocks []*pem.Block) (keyBlocks, certificateBlocks []*pem.Block, err error) {
	for _, block := range blocks {
		switch {
		case block.Type == typeEncryptedKey:
			return nil, nil, errProtectedKey
		case block.Type == typeECParameters:
		case block.Type == typeCertificate:
			certificateBlocks = append(certificateBlocks, block)
		case isKeyType(block.Type):
			keyBlocks = append(keyBlocks, block)
		default:
			return nil, nil, errNotKeyOrCertificate
		}
	}
	return keyBlocks, certificateBlocks, nil
}

// pairOf takes exactly one of the two shapes and returns the key and certificate it makes.
func pairOf(keyBlocks, certificateBlocks []*pem.Block, requestKey crypto.PublicKey) (Pasted, error) {
	isPastedPair := len(keyBlocks) == 1 && len(certificateBlocks) == 1
	isForRequest := len(keyBlocks) == 0 && len(certificateBlocks) == 1 && requestKey != nil
	if !isPastedPair && !isForRequest {
		return Pasted{}, errShape
	}
	var key crypto.Signer
	if isPastedPair {
		parsed, err := parseKey(keyBlocks[0])
		if err != nil {
			return Pasted{}, err
		}
		key = parsed
	}
	certificate, err := x509.ParseCertificate(certificateBlocks[0].Bytes)
	if err != nil {
		return Pasted{}, errUnreadableLeaf
	}
	if isPastedPair && !isSameKey(key.Public(), certificate.PublicKey) {
		return Pasted{}, errKeyNotOfLeaf
	}
	if isForRequest && !isSameKey(requestKey, certificate.PublicKey) {
		return Pasted{}, errLeafNotOfRequest
	}
	return Pasted{Key: key, Certificate: certificate}, nil
}

// checkLeaf holds a site's certificate to the rules it is stored by.
func checkLeaf(certificate *x509.Certificate, domainNames []string, now time.Time) error {
	if err := checkValidity("The certificate", certificate, now); err != nil {
		return err
	}
	if _, err := storedNames(certificate); err != nil {
		return err
	}
	if !coversAny(certificate, domainNames) {
		return errNoNameOfDomain
	}
	return nil
}

// checkValidity refuses a certificate that is not yet or no longer valid at now, naming it as
// called in the sentence.
func checkValidity(called string, certificate *x509.Certificate, now time.Time) error {
	if now.Before(certificate.NotBefore) {
		return fmt.Errorf("%s is valid from %s on.", called, day(certificate.NotBefore, now))
	}
	if now.After(certificate.NotAfter) {
		return fmt.Errorf("%s ended on %s.", called, day(certificate.NotAfter, now))
	}
	return nil
}
