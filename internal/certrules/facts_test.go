package certrules

import (
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509/pkix"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
)

func TestFactsOfACertificateSignedByAnAuthority(t *testing.T) {
	root := newAuthority(t, "Root", nil)
	key := newECKey(t, elliptic.P256())
	leaf := issue(t, leafTemplate("example.com", "WWW.Example.COM", "*.shop.example.com"), key.Public(), root.certificate, root.key)

	facts, err := FactsOf(leaf, 1)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := sha256.Sum256(leaf.Raw)
	if facts.Fingerprint != hex.EncodeToString(fingerprint[:]) || len(facts.Fingerprint) != 64 {
		t.Errorf("fingerprint %q, want the SHA-256 of the certificate in 64 hex digits", facts.Fingerprint)
	}
	if facts.IssuedBy != "Root Authority" {
		t.Errorf("issued by %q, want the issuer's first organisation", facts.IssuedBy)
	}
	if want := []string{"example.com", "www.example.com", "*.shop.example.com"}; !slices.Equal(facts.Names, want) {
		t.Errorf("names %q, want %q", facts.Names, want)
	}
	if !facts.ValidFrom.Equal(leaf.NotBefore) || !facts.ValidUntil.Equal(leaf.NotAfter) {
		t.Errorf("valid from %v until %v, want the certificate's", facts.ValidFrom, facts.ValidUntil)
	}
	if facts.IsSelfSigned {
		t.Error("a certificate the authority signed is called self-signed")
	}
	if facts.AuthorityCount != 1 {
		t.Errorf("%d CA certificates, want 1", facts.AuthorityCount)
	}
}

func TestFactsOfASelfSignedCertificate(t *testing.T) {
	key := newECKey(t, elliptic.P256())
	pair := selfSignedPair(t, key, leafTemplate("example.com"))

	facts, err := FactsOf(pair.certificate, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !facts.IsSelfSigned {
		t.Error("a certificate that signed itself is not called self-signed")
	}
	// leafTemplate has a common name only.
	if facts.IssuedBy != "leaf" {
		t.Errorf("issued by %q, want the common name", facts.IssuedBy)
	}
}

func TestIssuedBy(t *testing.T) {
	tests := []struct {
		name   string
		issuer pkix.Name
		want   string
	}{
		{"organisation first", pkix.Name{Organization: []string{"First", "Second"}, CommonName: "Name"}, "First"},
		{"common name without an organisation", pkix.Name{CommonName: "Name"}, "Name"},
		{"common name after an empty organisation", pkix.Name{Organization: []string{""}, CommonName: "Name"}, "Name"},
		{"neither", pkix.Name{Country: []string{"NL"}}, unknownIssuer},
		{"bytes outside ASCII", pkix.Name{Organization: []string{"Société ✓"}}, "Soci??t?? ???"},
		{"control characters", pkix.Name{Organization: []string{"a\tb\x7fc"}}, "a?b?c"},
		{"81 bytes", pkix.Name{Organization: []string{strings.Repeat("a", 80) + "b"}}, strings.Repeat("a", 80)},
		{"a character cut in two at 80 bytes", pkix.Name{Organization: []string{strings.Repeat("a", 79) + "é"}}, strings.Repeat("a", 79) + "?"},
	}
	for _, test := range tests {
		template := authorityTemplate("issuer")
		template.Subject = test.issuer
		key := newECKey(t, elliptic.P256())
		issuer := issue(t, template, key.Public(), nil, key)

		facts, err := FactsOf(issuer, 0)
		if err != nil {
			t.Fatal(err)
		}
		if facts.IssuedBy != test.want {
			t.Errorf("%s: issued by %q, want %q", test.name, facts.IssuedBy, test.want)
		}
	}
}

func TestFactsRefuseNamesThatAreNotStored(t *testing.T) {
	key := newECKey(t, elliptic.P256())
	refused := [][]string{
		{"example.com", "under_score.example.com"},
		{"example.com", "*.com"},
		{"*.*.example.com"},
		{"www.*.example.com"},
		{"example.com."},
		{"localhost"},
		{"203.0.113.11"},
	}
	for _, names := range refused {
		pair := selfSignedPair(t, key, leafTemplate(names...))
		if _, err := FactsOf(pair.certificate, 0); err == nil {
			t.Errorf("FactsOf a certificate for %q was taken", names)
		}
	}
}

func TestCovers(t *testing.T) {
	key := newECKey(t, elliptic.P256())
	certificate := selfSignedPair(t, key, leafTemplate("example.com", "*.example.com")).certificate
	for _, name := range []string{"example.com", "www.example.com", "shop.example.com", "WWW.EXAMPLE.COM"} {
		if !Covers(certificate, name) {
			t.Errorf("Covers(%q) = false", name)
		}
	}
	for _, name := range []string{"a.shop.example.com", "example.org", "badexample.com", ""} {
		if Covers(certificate, name) {
			t.Errorf("Covers(%q) = true", name)
		}
	}
}
