package certrules

import (
	"crypto/elliptic"
	"strings"
	"testing"
)

// Rule: the answer to a request is taken only as 1 to 9 CERTIFICATE blocks of at most 65536
// bytes whose first is for the request's key, for exactly the names asked for and valid at now,
// each further one the signer of the one before.
func TestReadIssued(t *testing.T) {
	root := newAuthority(t, "Root", nil)
	intermediate := newAuthority(t, "Intermediate", &root)
	key := newECKey(t, elliptic.P256())
	asked := []string{"example.com", "www.example.com"}
	leafFor := func(names ...string) string {
		return certificateText(issue(t, leafTemplate(names...), key.Public(), intermediate.certificate, intermediate.key))
	}
	leaf := leafFor("www.example.com", "example.com")
	expired := leafTemplate(asked...)
	expired.NotAfter = now.Add(-day24)
	otherKey := newECKey(t, elliptic.P256())

	tests := []struct {
		name, text, want string
	}{
		{"the certificate with its CA certificate", leaf + textOf(intermediate), ""},
		{"the whole row up to the root", leaf + textOf(intermediate, root), ""},
		{"the certificate alone", leaf, ""},
		{"names in capitals", leafFor("Example.com", "WWW.example.com"), ""},
		{"nothing", "", "Paste the text"},
		{"one byte over the size", leaf + strings.Repeat(" ", MaxIssuedBytes+1-len(leaf)), "at most 65536 bytes"},
		{"ten certificates", strings.Repeat(leaf, 10), "more than 9"},
		{"a key among them", leaf + pkcs8Text(t, key), "no CERTIFICATE"},
		{"another key", certificateText(issue(t, leafTemplate(asked...), otherKey.Public(), intermediate.certificate, intermediate.key)), "not for the key"},
		{"a name too few", leafFor("example.com"), "exactly the names"},
		{"a name too many", leafFor("example.com", "www.example.com", "shop.example.com"), "exactly the names"},
		{"ended", certificateText(issue(t, expired, key.Public(), intermediate.certificate, intermediate.key)), "ended on"},
		{"the CA certificates out of order", leaf + textOf(root, intermediate), "did not sign"},
		{"a stranger among them", leaf + textOf(newAuthority(t, "Stranger", nil)), "did not sign"},
	}
	for _, test := range tests {
		issued, err := ReadIssued(test.text, key.Public(), asked, now)
		errorIs(t, test.name, err, test.want)
		if err == nil && strings.Count(test.text, "BEGIN CERTIFICATE") != 1+len(issued.Authorities) {
			t.Errorf("%s: kept %d CA certificates", test.name, len(issued.Authorities))
		}
	}
}
