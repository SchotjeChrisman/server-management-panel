package certrules

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"time"
)

const (
	// A certificate counts from an hour before it is made, so a client whose clock runs behind
	// takes it.
	backdating         = time.Hour
	selfSignedLifetime = 365 * 24 * time.Hour
	serialBytes        = 16
)

// NewSelfSigned makes a certificate for the key, signed with it: with the subject, for the DNS
// names and addresses, for server authentication only, valid from an hour before now for 365
// days, with a random serial of 128 bits. It returns the certificate in DER.
func NewSelfSigned(key *ecdsa.PrivateKey, subject pkix.Name, dnsNames []string, addresses []net.IP, now time.Time, random io.Reader) ([]byte, error) {
	serial := make([]byte, serialBytes)
	if _, err := io.ReadFull(random, serial); err != nil {
		return nil, fmt.Errorf("make a serial number: %w", err)
	}
	begin := now.Add(-backdating)
	template := &x509.Certificate{
		SerialNumber:          new(big.Int).SetBytes(serial),
		Subject:               subject,
		NotBefore:             begin,
		NotAfter:              begin.Add(selfSignedLifetime),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
		IPAddresses:           addresses,
	}
	certificate, err := x509.CreateCertificate(random, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("make a certificate: %w", err)
	}
	return certificate, nil
}

// NewRequest makes a certificate request (PKCS #10) for the key with the subject and the DNS
// names, and returns it as PEM text. A request for Let's Encrypt has an empty subject.
func NewRequest(key *ecdsa.PrivateKey, subject pkix.Name, dnsNames []string, random io.Reader) ([]byte, error) {
	template := &x509.CertificateRequest{Subject: subject, DNSNames: dnsNames}
	request, err := x509.CreateCertificateRequest(random, template, key)
	if err != nil {
		return nil, fmt.Errorf("make a certificate request: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: typeCertificateRequest, Bytes: request}), nil
}

var errUnreadableRequest = errors.New("The certificate request cannot be read.")

// RequestKey returns the public key of a certificate request as NewRequest writes it, which is
// the key a certificate pasted for the request must carry.
func RequestKey(text string) (crypto.PublicKey, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil || block.Type != typeCertificateRequest {
		return nil, errUnreadableRequest
	}
	request, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, errUnreadableRequest
	}
	return request.PublicKey, nil
}
