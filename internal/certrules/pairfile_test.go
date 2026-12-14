package certrules

import (
	"crypto/elliptic"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"slices"
	"testing"
)

func blockTypes(t *testing.T, text []byte) []string {
	t.Helper()
	var types []string
	for {
		block, rest := pem.Decode(text)
		if block == nil {
			if len(rest) != 0 {
				t.Fatalf("not PEM after the blocks: %q", rest)
			}
			return types
		}
		types = append(types, block.Type)
		text = rest
	}
}

func TestPairFileLoads(t *testing.T) {
	theChain := newChain(t)
	key := newECKey(t, elliptic.P256())
	leaf := issue(t, leafTemplate("example.com"), key.Public(), theChain.intermediate.certificate, theChain.intermediate.key)

	file, err := PairFile(key, leaf.Raw, [][]byte{theChain.intermediate.certificate.Raw, theChain.root.certificate.Raw})
	if err != nil {
		t.Fatal(err)
	}
	if types := blockTypes(t, file); !slices.Equal(types, []string{typePKCS8Key, typeCertificate, typeCertificate, typeCertificate}) {
		t.Errorf("blocks %q, want the key, the certificate and the two CA certificates", types)
	}
	pair, err := tls.X509KeyPair(file, file)
	if err != nil {
		t.Fatal(err)
	}
	if len(pair.Certificate) != 3 || !pair.Leaf.Equal(leaf) {
		t.Errorf("loaded %d certificates, want the certificate first and its two CA certificates", len(pair.Certificate))
	}
}

func TestPairFileOfAPastedRSAKey(t *testing.T) {
	key := newRSAKey(t, 2048)
	pair := selfSignedPair(t, key, leafTemplate("example.com"))
	pasted, err := ReadPasted(pemText(typeRSAKey, x509.MarshalPKCS1PrivateKey(key))+certificateText(pair.certificate), nil, theDomainNames, now)
	if err != nil {
		t.Fatal(err)
	}

	file, err := PairFile(pasted.Key, pasted.Certificate.Raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if types := blockTypes(t, file); !slices.Equal(types, []string{typePKCS8Key, typeCertificate}) {
		t.Errorf("blocks %q, want the key as PKCS #8 and the certificate", types)
	}
}

func TestPairFileRefusesAKeyThatDoesNotFit(t *testing.T) {
	pair := selfSignedPair(t, newECKey(t, elliptic.P256()), leafTemplate("example.com"))
	if _, err := PairFile(newECKey(t, elliptic.P256()), pair.certificate.Raw, nil); err == nil {
		t.Error("wrote a pair whose key does not fit its certificate")
	}
}
