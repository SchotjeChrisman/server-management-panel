package tlscert

import (
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"net"
	"slices"
	"time"

	"serverpanel/internal/certrules"
)

const (
	// renewBefore is how long before its end the self-signed certificate is made again.
	renewBefore = 30 * 24 * time.Hour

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
// names than these, which are sorted, or within 30 days of its end.
func MustBeMade(leaf *x509.Certificate, names []string, now time.Time) bool {
	holds := slices.Clone(leaf.DNSNames)
	slices.Sort(holds)
	if !slices.Equal(holds, names) {
		return true
	}
	return !now.Before(leaf.NotAfter.Add(-renewBefore))
}

// NewPair makes the panel's kind of key and a certificate signed with it by certrules, valid
// from an hour before now for 365 days. Both come back PEM encoded.
func NewPair(dnsNames []string, addresses []net.IP, now time.Time) (certificatePEM, keyPEM []byte, err error) {
	key, err := certrules.NewKey(rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("make a key: %w", err)
	}
	certificate, err := certrules.NewSelfSigned(key, pkix.Name{CommonName: "Server Panel"}, dnsNames, addresses, now, rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	encodedKey, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, fmt.Errorf("write down the key: %w", err)
	}
	certificatePEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encodedKey})
	return certificatePEM, keyPEM, nil
}
