package certrules

import (
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"strings"
	"testing"
)

// Rule: a text holds a private key when it holds the BEGIN or END line of a key of any type, or a
// line of a key's base64 body; a certificate, a hex fingerprint, an SSH public key and ordinary
// words do not.
func TestHoldsPrivateKey(t *testing.T) {
	ecKey := newECKey(t, elliptic.P256())
	pkcs8 := pkcs8Text(t, ecKey)
	sec1DER, err := x509.MarshalECPrivateKey(ecKey)
	if err != nil {
		t.Fatal(err)
	}
	bodyLines := strings.Split(pkcs8, "\n")[1:3]
	certificate := certificateText(selfSignedPair(t, ecKey, leafTemplate("example.com")).certificate)
	fingerprint := sha256.Sum256([]byte("a certificate"))
	tests := []struct {
		name  string
		text  string
		holds bool
	}{
		{"a PKCS #8 key", pkcs8, true},
		{"a SEC 1 key", pemText(typeECKey, sec1DER), true},
		{"a PKCS #1 key's BEGIN line alone", "-----BEGIN RSA PRIVATE KEY-----", true},
		{"an encrypted key's END line in a sentence", "see -----END ENCRYPTED PRIVATE KEY----- here", true},
		{"a key as a text box keeps it, its line ends dropped", strings.ReplaceAll(pkcs8, "\n", ""), true},
		{"one line of a key's body", bodyLines[0], true},
		{"a line of a key's body among words", "Example BV\n" + bodyLines[1] + "\nUtrecht", true},
		{"a key's body labelled a certificate", "-----BEGIN CERTIFICATE-----\n" + strings.Join(bodyLines, "\n") + "\n-----END CERTIFICATE-----\n", true},
		{"a certificate", certificate, false},
		{"two certificates with words around them", "CA:\n" + certificate + certificate + "end", false},
		{"a hex fingerprint", hex.EncodeToString(fingerprint[:]), false},
		{"an SSH public key", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGqJTZVyBq3WkA5zkJ8xSxa7ZsUrQqVPh0h4zX0M8hqv anna@example.org", false},
		{"a path", "/shop/winter-sale", false},
		{"63 base64 characters", strings.Repeat("Z", 63), false},
		{"three characters of padding", strings.Repeat("Z", 64) + "===", false},
	}
	for _, test := range tests {
		if holds := HoldsPrivateKey(test.text); holds != test.holds {
			t.Errorf("%s: holds a private key: %v, want %v", test.name, holds, test.holds)
		}
	}
}
