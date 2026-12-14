package certrules

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
)

// The sizes of RSA key that are taken, in bits.
const (
	minRSABits = 2048
	maxRSABits = 4096
)

var (
	errUnreadableKey = errors.New("The private key cannot be read.")
	errKeyKind       = errors.New("Use an RSA key of 2048 to 4096 bits or an ECDSA key on the curve P-256 or P-384.")
)

// isKeyType says whether a PEM block type is one of the three a key is taken in.
func isKeyType(blockType string) bool {
	return blockType == typePKCS8Key || blockType == typeRSAKey || blockType == typeECKey
}

// parseKey reads a key block by its type and takes it only when it is of a kind and size this
// package allows.
func parseKey(block *pem.Block) (crypto.Signer, error) {
	var parsed any
	var err error
	switch block.Type {
	case typePKCS8Key:
		parsed, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	case typeRSAKey:
		parsed, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	case typeECKey:
		parsed, err = x509.ParseECPrivateKey(block.Bytes)
	default:
		return nil, errUnreadableKey
	}
	if err != nil {
		return nil, errUnreadableKey
	}
	key, isSigner := parsed.(crypto.Signer)
	if !isSigner || !isTakenKind(key) {
		return nil, errKeyKind
	}
	return key, nil
}

// isTakenKind says whether a key is RSA of 2048 to 4096 bits or ECDSA on P-256 or P-384.
func isTakenKind(key crypto.Signer) bool {
	switch key := key.(type) {
	case *rsa.PrivateKey:
		bits := key.N.BitLen()
		return bits >= minRSABits && bits <= maxRSABits
	case *ecdsa.PrivateKey:
		return key.Curve == elliptic.P256() || key.Curve == elliptic.P384()
	}
	return false
}

// isSameKey says whether two public keys are the same.
func isSameKey(one, other crypto.PublicKey) bool {
	comparable, isComparable := one.(interface{ Equal(crypto.PublicKey) bool })
	return isComparable && comparable.Equal(other)
}

// NewKey makes the kind of key the panel makes, ECDSA on P-256. Since Go 1.26 the key comes from
// Go's own secure source whatever random is.
func NewKey(random io.Reader) (*ecdsa.PrivateKey, error) {
	return ecdsa.GenerateKey(elliptic.P256(), random)
}
