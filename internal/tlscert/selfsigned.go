package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"slices"
	"time"
)

const (
	// The certificate counts from an hour ago, so a browser whose clock runs behind takes it.
	backdating         = time.Hour
	selfSignedLifetime = 365 * 24 * time.Hour
	// renewBefore is how long before its end the self-signed certificate is made again.
	renewBefore = 30 * 24 * time.Hour

	serialBytes = 16

	loopbackName = "localhost"
)

// loopbackAddresses are the addresses the self-signed certificate is always for, so the panel
// can be opened through an SSH tunnel whatever its hostname is.
var loopbackAddresses = []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}

// selfSignedNames returns the DNS names the self-signed certificate is to be for, in the order
// they are compared in: the hostnames the panel answers under, and localhost.
func selfSignedNames(hostnames []string) []string {
	names := append([]string{loopbackName}, hostnames...)
	slices.Sort(names)
	return slices.Compact(names)
}

// MustBeMade says whether a self-signed certificate is no longer the one wanted: it is for other
// names than these, which are sorted, or within 30 days of its end. The root service asks it of
// the mail servers' pair too.
func MustBeMade(leaf *x509.Certificate, names []string, now time.Time) bool {
	holds := slices.Clone(leaf.DNSNames)
	slices.Sort(holds)
	if !slices.Equal(holds, names) {
		return true
	}
	return !now.Before(leaf.NotAfter.Add(-renewBefore))
}

// NewPair makes an ECDSA P-256 key and a certificate signed with it, for server authentication
// only, valid from an hour before now for 365 days. Both come back PEM encoded. The root service
// makes the mail servers' pair with it too.
func NewPair(dnsNames []string, addresses []net.IP, now time.Time) (certificatePEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("make a key: %w", err)
	}
	serial := make([]byte, serialBytes)
	rand.Read(serial)
	begin := now.Add(-backdating)
	template := &x509.Certificate{
		SerialNumber:          new(big.Int).SetBytes(serial),
		Subject:               pkix.Name{CommonName: "Server Panel"},
		NotBefore:             begin,
		NotAfter:              begin.Add(selfSignedLifetime),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
		IPAddresses:           addresses,
	}
	certificate, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("make a certificate: %w", err)
	}
	encodedKey, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, fmt.Errorf("write down the key: %w", err)
	}
	certificatePEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encodedKey})
	return certificatePEM, keyPEM, nil
}
