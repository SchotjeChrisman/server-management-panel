package certrules

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
)

// The PEM block types this package reads or writes.
const (
	typeCertificate        = "CERTIFICATE"
	typePKCS8Key           = "PRIVATE KEY"
	typeRSAKey             = "RSA PRIVATE KEY"
	typeECKey              = "EC PRIVATE KEY"
	typeEncryptedKey       = "ENCRYPTED PRIVATE KEY"
	typeECParameters       = "EC PARAMETERS"
	typeCertificateRequest = "CERTIFICATE REQUEST"
)

const (
	pemWhiteSpace = " \t\r\n"
	pemBlockStart = "-----BEGIN "
)

var (
	errNotPEM       = errors.New("Paste PEM text: blocks that begin with -----BEGIN and end with -----END, with nothing but spaces and line ends between them.")
	errProtectedKey = errors.New("The key is protected by a passphrase. Take the passphrase off first.")
	errNothing      = errors.New("Paste the text into the box.")
)

// readBlocks reads a text of at most maxBytes as PEM blocks. Only spaces, tabs and line ends may
// stand between and around them. A block with headers is how the older form protects a key with
// a passphrase, so it is refused as such.
func readBlocks(text string, maxBytes int) ([]*pem.Block, error) {
	if len(text) > maxBytes {
		return nil, fmt.Errorf("Paste at most %d bytes.", maxBytes)
	}
	var blocks []*pem.Block
	rest := []byte(text)
	for {
		rest = bytes.TrimLeft(rest, pemWhiteSpace)
		if len(rest) == 0 {
			break
		}
		block, after := pem.Decode(rest)
		consumed := rest[:len(rest)-len(after)]
		// pem.Decode skips what it cannot read up to a block that it can, so what it used up
		// must be one block from its first byte.
		if block == nil || !bytes.HasPrefix(consumed, []byte(pemBlockStart)) || bytes.Count(consumed, []byte(pemBlockStart)) != 1 {
			return nil, errNotPEM
		}
		if len(block.Headers) > 0 {
			return nil, errProtectedKey
		}
		blocks = append(blocks, block)
		rest = after
	}
	if len(blocks) == 0 {
		return nil, errNothing
	}
	return blocks, nil
}

const (
	// privateKeyLabelEnd ends the BEGIN and the END line of a private key of every type: PKCS #8,
	// PKCS #1, SEC 1, encrypted and OpenSSH's.
	privateKeyLabelEnd = "PRIVATE KEY-----"
	certificateBegin   = pemBlockStart + typeCertificate + "-----"
	// pemBodyLineLength is how long a whole line of a PEM body is: RFC 7468 has writers break the
	// base64 after 64 characters.
	pemBodyLineLength = 64
	base64Characters  = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	hexDigits         = "0123456789abcdefABCDEF"
)

// HoldsPrivateKey says whether a text holds a private key, or a whole line of one: the BEGIN or
// END line of a key of any type, or a line of at least 64 base64 characters, which is a whole
// line of a PEM body or several joined, outside the certificates the text holds. CA certificates
// are shown again on purpose, and a line of hex digits is a fingerprint, not base64. A piece
// shorter than a line is not caught.
func HoldsPrivateKey(text string) bool {
	if strings.Contains(text, privateKeyLabelEnd) {
		return true
	}
	for line := range strings.Lines(withoutCertificates(text)) {
		if isPEMBodyLine(strings.TrimSpace(line)) {
			return true
		}
	}
	return false
}

// withoutCertificates returns the text with every CERTIFICATE block taken out that holds a
// certificate. A block is taken out only when pem.Decode read it from its own BEGIN line, as
// readBlocks checks, so that no line in front of it is skipped unseen.
func withoutCertificates(text string) string {
	var kept strings.Builder
	rest := text
	for {
		begin := strings.Index(rest, certificateBegin)
		if begin < 0 {
			break
		}
		block, after := pem.Decode([]byte(rest[begin:]))
		consumed := rest[begin : len(rest)-len(after)]
		if block == nil || block.Type != typeCertificate || strings.Count(consumed, pemBlockStart) != 1 || !isCertificate(block.Bytes) {
			// Kept to be looked at, as a key labelled a certificate would be.
			skipped := begin + len(certificateBegin)
			kept.WriteString(rest[:skipped])
			rest = rest[skipped:]
			continue
		}
		kept.WriteString(rest[:begin])
		rest = string(after)
	}
	kept.WriteString(rest)
	return kept.String()
}

func isCertificate(der []byte) bool {
	_, err := x509.ParseCertificate(der)
	return err == nil
}

// isPEMBodyLine says whether a line is base64 of a whole PEM line or more: at least 64 characters
// of base64 with at most two of padding, and not hex digits alone.
func isPEMBodyLine(line string) bool {
	body := strings.TrimRight(line, "=")
	if len(line) < pemBodyLineLength || len(line)-len(body) > 2 {
		return false
	}
	return strings.Trim(body, base64Characters) == "" && strings.Trim(body, hexDigits) != ""
}
