package certrules

import (
	"crypto/elliptic"
	"crypto/x509"
	"fmt"
	"strings"
	"testing"
)

// chain is a site's certificate under two authorities: root signed intermediate, which signed
// the site's certificate.
type chain struct {
	root, intermediate authority
	leaf               *x509.Certificate
}

func newChain(t *testing.T) chain {
	t.Helper()
	root := newAuthority(t, "Root", nil)
	intermediate := newAuthority(t, "Intermediate", &root)
	key := newECKey(t, elliptic.P256())
	leaf := issue(t, leafTemplate("example.com"), key.Public(), intermediate.certificate, intermediate.key)
	return chain{root, intermediate, leaf}
}

func textOf(authorities ...authority) string {
	var text strings.Builder
	for _, authority := range authorities {
		text.WriteString(certificateText(authority.certificate))
	}
	return text.String()
}

func TestReadAuthoritiesPutsThemInOrder(t *testing.T) {
	theChain := newChain(t)
	for _, text := range []string{
		textOf(theChain.intermediate, theChain.root),
		textOf(theChain.root, theChain.intermediate),
		"\n" + textOf(theChain.root) + " \r\n" + textOf(theChain.intermediate) + "\t",
	} {
		ordered, err := ReadAuthorities(text, theChain.leaf, now)
		if err != nil {
			t.Fatal(err)
		}
		if len(ordered) != 2 || !ordered[0].Equal(theChain.intermediate.certificate) || !ordered[1].Equal(theChain.root.certificate) {
			t.Errorf("not the intermediate, then the root")
		}
	}
	ordered, err := ReadAuthorities(textOf(theChain.intermediate), theChain.leaf, now)
	if err != nil || len(ordered) != 1 {
		t.Errorf("the intermediate alone: %d, %v", len(ordered), err)
	}
}

func TestReadAuthoritiesTakesEightAndNoMore(t *testing.T) {
	authorities := []authority{newAuthority(t, "CA 1", nil)}
	for number := 2; number <= MaxAuthorities+1; number++ {
		authorities = append(authorities, newAuthority(t, fmt.Sprintf("CA %d", number), &authorities[len(authorities)-1]))
	}
	signer := authorities[len(authorities)-1]
	key := newECKey(t, elliptic.P256())
	leaf := issue(t, leafTemplate("example.com"), key.Public(), signer.certificate, signer.key)

	eight := authorities[1:]
	ordered, err := ReadAuthorities(textOf(eight...), leaf, now)
	if err != nil || len(ordered) != MaxAuthorities {
		t.Errorf("eight in a row: %d, %v", len(ordered), err)
	}
	_, err = ReadAuthorities(textOf(authorities...), leaf, now)
	errorIs(t, "nine in a row", err, "Paste at most 8 CA certificates.")
}

func TestReadAuthoritiesRefuses(t *testing.T) {
	theChain := newChain(t)
	stranger := newAuthority(t, "Stranger", nil)
	expiredTemplate := authorityTemplate("Expired")
	expiredTemplate.NotAfter = now.Add(-day24)
	expiredKey := newECKey(t, elliptic.P256())
	expired := issue(t, expiredTemplate, expiredKey.Public(), theChain.root.certificate, theChain.root.key)
	key := newECKey(t, elliptic.P256())
	notAnAuthority := selfSignedPair(t, key, leafTemplate("example.org")).certificate
	selfSignedLeaf := selfSignedPair(t, key, leafTemplate("example.com")).certificate

	tests := []struct {
		name string
		text string
		leaf *x509.Certificate
		want string
	}{
		{"an empty box", "", theChain.leaf, "Paste the text"},
		{"one byte over the size", textOf(theChain.intermediate) + strings.Repeat(" ", MaxAuthoritiesBytes+1-len(textOf(theChain.intermediate))), theChain.leaf, "Paste at most 32768 bytes."},
		{"a key among them", textOf(theChain.intermediate) + pkcs8Text(t, key), theChain.leaf, errOnlyCertificates.Error()},
		{"text between them", textOf(theChain.intermediate) + "root:\n" + textOf(theChain.root), theChain.leaf, errNotPEM.Error()},
		{"one that does not read", textOf(theChain.intermediate) + pemText(typeCertificate, []byte{1}), theChain.leaf, "CA certificate 2 cannot be read."},
		{"one that is no CA", certificateText(notAnAuthority) + textOf(theChain.intermediate), theChain.leaf, "CA certificate 1 is no CA certificate."},
		{"one that ended", textOf(theChain.intermediate) + certificateText(expired), theChain.leaf, "CA certificate 2 ended on 11 December 2026."},
		{"a stranger among them", textOf(theChain.intermediate, stranger, theChain.root), theChain.leaf, "CA certificate 2 does not belong to this certificate."},
		{"a row that does not start at the certificate", textOf(theChain.root), theChain.leaf, "CA certificate 1 does not belong to this certificate."},
		{"the root twice", textOf(theChain.intermediate, theChain.root, theChain.root), theChain.leaf, "CA certificate 3 does not belong to this certificate."},
		{"for a certificate that signed itself", textOf(theChain.root), selfSignedLeaf, "CA certificate 1 does not belong to this certificate."},
	}
	for _, test := range tests {
		_, err := ReadAuthorities(test.text, test.leaf, now)
		errorIs(t, test.name, err, test.want)
	}
}

func TestOrderAuthoritiesOfNoneIsNone(t *testing.T) {
	ordered, err := OrderAuthorities(newChain(t).leaf, nil)
	if err != nil || len(ordered) != 0 {
		t.Errorf("OrderAuthorities(none) = %d, %v", len(ordered), err)
	}
}
