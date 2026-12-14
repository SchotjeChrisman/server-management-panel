package certrules

import (
	"bytes"
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
)

// PairFile writes the bytes of a pair file from parsed values: the key as one PRIVATE KEY block
// (PKCS #8), then the certificate, then its CA certificates, each as a CERTIFICATE block. The
// certificate and the CA certificates are in DER. It returns the bytes only when the whole text
// loads with tls.X509KeyPair, so that no file that Apache, a mail server or the panel would
// refuse is ever written.
func PairFile(key crypto.Signer, certificate []byte, authorities [][]byte) ([]byte, error) {
	encodedKey, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("write down the key: %w", err)
	}
	var file bytes.Buffer
	blocks := []*pem.Block{{Type: typePKCS8Key, Bytes: encodedKey}, {Type: typeCertificate, Bytes: certificate}}
	for _, authority := range authorities {
		blocks = append(blocks, &pem.Block{Type: typeCertificate, Bytes: authority})
	}
	for _, block := range blocks {
		if err := pem.Encode(&file, block); err != nil {
			return nil, fmt.Errorf("write a pair file: %w", err)
		}
	}
	if _, err := tls.X509KeyPair(file.Bytes(), file.Bytes()); err != nil {
		return nil, fmt.Errorf("the pair does not load: %w", err)
	}
	return file.Bytes(), nil
}

// KeyFile writes the key of a waiting certificate request as one PRIVATE KEY block (PKCS #8).
func KeyFile(key crypto.Signer) ([]byte, error) {
	encodedKey, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("write down the key: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: typePKCS8Key, Bytes: encodedKey}), nil
}

// ReadKeyFile reads back the key KeyFile wrote.
func ReadKeyFile(content []byte) (crypto.Signer, error) {
	block, _ := pem.Decode(content)
	if block == nil || block.Type != typePKCS8Key {
		return nil, errUnreadableKey
	}
	return parseKey(block)
}
