package certrules

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/asn1"
	"encoding/pem"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestReadPasted(t *testing.T) {
	ecKey := newECKey(t, elliptic.P256())
	ecPair := selfSignedPair(t, ecKey, leafTemplate("example.com", "www.example.com"))
	ecPKCS8 := pkcs8Text(t, ecKey)
	ecCertificate := certificateText(ecPair.certificate)

	rsaKey := newRSAKey(t, 2048)
	rsaPair := selfSignedPair(t, rsaKey, leafTemplate("www.example.com"))
	rsaPKCS1 := pemText(typeRSAKey, x509.MarshalPKCS1PrivateKey(rsaKey))

	rsa4096Key := newRSAKey(t, 4096)
	rsa4096Pair := selfSignedPair(t, rsa4096Key, leafTemplate("example.com"))

	p384Key := newECKey(t, elliptic.P384())
	p384Pair := selfSignedPair(t, p384Key, leafTemplate("shop.example.com"))
	p384DER, err := x509.MarshalECPrivateKey(p384Key)
	if err != nil {
		t.Fatal(err)
	}
	p384SEC1 := pemText(typeECKey, p384DER)
	p256Parameters, err := asn1.Marshal(asn1.ObjectIdentifier{1, 2, 840, 10045, 3, 1, 7})
	if err != nil {
		t.Fatal(err)
	}

	rsa8192, err := os.ReadFile("testdata/rsa-8192.pem")
	if err != nil {
		t.Fatal(err)
	}
	_, ed25519Key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	encryptedRSA := string(pem.EncodeToMemory(&pem.Block{
		Type:    typeRSAKey,
		Headers: map[string]string{"Proc-Type": "4,ENCRYPTED", "DEK-Info": "AES-128-CBC,00112233445566778899AABBCCDDEEFF"},
		Bytes:   x509.MarshalPKCS1PrivateKey(rsaKey),
	}))

	notYetTemplate := leafTemplate("example.com")
	notYetTemplate.NotBefore = now.Add(day24)
	notYet := selfSignedPair(t, ecKey, notYetTemplate)
	endedTemplate := leafTemplate("example.com")
	endedTemplate.NotAfter = now.Add(-day24)
	ended := selfSignedPair(t, ecKey, endedTemplate)

	manyNames := func(count int) []string {
		names := []string{"example.com"}
		for number := 1; len(names) < count; number++ {
			names = append(names, fmt.Sprintf("n%d.example.com", number))
		}
		return names
	}
	withNames := func(names ...string) string {
		return ecPKCS8 + certificateText(selfSignedPair(t, ecKey, leafTemplate(names...)).certificate)
	}
	paddedTo := func(size int) string {
		text := ecPKCS8 + ecCertificate
		return text + strings.Repeat(" ", size-len(text))
	}

	tests := []struct {
		name       string
		text       string
		requestKey crypto.PublicKey
		// want is empty when the text is taken, else a part of the sentence it is refused with.
		want string
	}{
		{"PKCS #8 key, then certificate", ecPKCS8 + ecCertificate, nil, ""},
		{"certificate, then PKCS #8 key", ecCertificate + ecPKCS8, nil, ""},
		{"RSA key of PKCS #1", rsaPKCS1 + certificateText(rsaPair.certificate), nil, ""},
		{"RSA key of 4096 bits", pkcs8Text(t, rsa4096Key) + certificateText(rsa4096Pair.certificate), nil, ""},
		{"EC key on P-384", p384SEC1 + certificateText(p384Pair.certificate), nil, ""},
		{"EC PARAMETERS first", pemText(typeECParameters, p256Parameters) + ecPKCS8 + ecCertificate, nil, ""},
		{"spaces, tabs and line ends around blocks", " \r\n\t" + ecPKCS8 + "\r\n \t\n" + ecCertificate + "\n\n ", nil, ""},
		{"blocks with CR LF", strings.ReplaceAll(ecPKCS8+ecCertificate, "\n", "\r\n"), nil, ""},
		{"a wildcard", withNames("*.example.com"), nil, ""},
		{"capitals in a name", withNames("WWW.Example.COM"), nil, ""},
		{"300 names", withNames(manyNames(300)...), nil, ""},
		{"exactly the most bytes", paddedTo(MaxPastedBytes), nil, ""},
		{"certificate alone for the waiting request", ecCertificate, ecKey.Public(), ""},

		{"empty", "", nil, "Paste the text"},
		{"spaces only", " \n\t", nil, "Paste the text"},
		{"one byte over the size", paddedTo(MaxPastedBytes + 1), nil, "Paste at most 16384 bytes."},
		{"text before the blocks", "my key\n" + ecPKCS8 + ecCertificate, nil, errNotPEM.Error()},
		{"text between the blocks", ecPKCS8 + "and\n" + ecCertificate, nil, errNotPEM.Error()},
		{"text after the blocks", ecPKCS8 + ecCertificate + "thanks", nil, errNotPEM.Error()},
		{"a broken block before one that reads", "-----BEGIN CERTIFICATE-----\n!!\n" + ecPKCS8 + ecCertificate, nil, errNotPEM.Error()},
		{"a block without its end", ecPKCS8 + strings.TrimSuffix(ecCertificate, "-----END CERTIFICATE-----\n"), nil, errNotPEM.Error()},
		{"a key protected by PKCS #8", pemText(typeEncryptedKey, []byte{1, 2, 3}) + ecCertificate, nil, errProtectedKey.Error()},
		{"a key protected by headers", encryptedRSA + certificateText(rsaPair.certificate), nil, errProtectedKey.Error()},
		{"a certificate request", pemText(typeCertificateRequest, []byte{1}) + ecPKCS8 + ecCertificate, nil, errNotKeyOrCertificate.Error()},
		{"two keys", ecPKCS8 + ecPKCS8 + ecCertificate, nil, errShape.Error()},
		{"two certificates", ecPKCS8 + ecCertificate + ecCertificate, nil, errShape.Error()},
		{"a key alone", ecPKCS8, nil, errShape.Error()},
		{"a certificate alone with no request waiting", ecCertificate, nil, errShape.Error()},
		{"a certificate alone for another request", ecCertificate, newECKey(t, elliptic.P256()).Public(), errLeafNotOfRequest.Error()},
		{"a key that does not read", pemText(typePKCS8Key, []byte{1, 2, 3}) + ecCertificate, nil, errUnreadableKey.Error()},
		{"a key of the wrong type label", pemText(typeRSAKey, pkcs8DER(t, ecKey)) + ecCertificate, nil, errUnreadableKey.Error()},
		{"RSA of 1024 bits", pkcs8Text(t, newRSAKey(t, 1024)) + ecCertificate, nil, errKeyKind.Error()},
		{"RSA of 8192 bits", string(rsa8192) + ecCertificate, nil, errKeyKind.Error()},
		{"Ed25519", pkcs8Text(t, ed25519Key) + ecCertificate, nil, errKeyKind.Error()},
		{"P-521", pkcs8Text(t, newECKey(t, elliptic.P521())) + ecCertificate, nil, errKeyKind.Error()},
		{"a certificate that does not read", ecPKCS8 + pemText(typeCertificate, []byte{1, 2, 3}), nil, errUnreadableLeaf.Error()},
		{"the key of another certificate", pkcs8Text(t, newECKey(t, elliptic.P256())) + ecCertificate, nil, errKeyNotOfLeaf.Error()},
		{"a certificate before its validity", ecPKCS8 + certificateText(notYet.certificate), nil, "The certificate is valid from 13 December 2026 on."},
		{"a certificate after its validity", ecPKCS8 + certificateText(ended.certificate), nil, "The certificate ended on 11 December 2026."},
		{"a certificate for another name", withNames("example.org", "www.example.org"), nil, errNoNameOfDomain.Error()},
		{"a wildcard of another level", withNames("*.shop.example.com"), nil, errNoNameOfDomain.Error()},
		{"a name that is no hostname", withNames("example.com", "under_score.example.com"), nil, errNameNotStored.Error()},
		{"a wildcard on a top-level domain", withNames("example.com", "*.com"), nil, errNameNotStored.Error()},
		{"301 names", withNames(manyNames(301)...), nil, errTooManyNames.Error()},
	}
	for _, test := range tests {
		pasted, err := ReadPasted(test.text, test.requestKey, theDomainNames, now)
		errorIs(t, test.name, err, test.want)
		if err != nil && quotesText(err.Error(), test.text) {
			t.Errorf("%s: the sentence %q quotes the pasted text", test.name, err)
		}
		if err == nil && pasted.IsForRequest() != (test.requestKey != nil) {
			t.Errorf("%s: IsForRequest() = %v", test.name, pasted.IsForRequest())
		}
	}
}

func TestReadPastedReturnsThePair(t *testing.T) {
	key := newECKey(t, elliptic.P256())
	pair := selfSignedPair(t, key, leafTemplate("www.example.com"))

	pasted, err := ReadPasted(certificateText(pair.certificate)+pkcs8Text(t, key), nil, theDomainNames, now)
	if err != nil {
		t.Fatal(err)
	}
	if !pasted.Key.(*ecdsa.PrivateKey).Equal(key) {
		t.Error("the key that came back is not the pasted one")
	}
	if !pasted.Certificate.Equal(pair.certificate) {
		t.Error("the certificate that came back is not the pasted one")
	}

	alone, err := ReadPasted(certificateText(pair.certificate), key.Public(), theDomainNames, now)
	if err != nil {
		t.Fatal(err)
	}
	if alone.Key != nil || !alone.Certificate.Equal(pair.certificate) {
		t.Errorf("for the request: key %v, want none, and the pasted certificate", alone.Key)
	}
}

func TestReadPastedWritesTheDayInTheServersZone(t *testing.T) {
	key := newECKey(t, elliptic.P256())
	template := leafTemplate("example.com")
	template.NotAfter = time.Date(2026, 12, 11, 23, 0, 0, 0, time.UTC)
	ended := selfSignedPair(t, key, template)
	anHourEast := time.FixedZone("UTC+1", 60*60)

	_, err := ReadPasted(pkcs8Text(t, key)+certificateText(ended.certificate), nil, theDomainNames, now.In(anHourEast))
	errorIs(t, "ended at 23:00 UTC", err, "The certificate ended on 12 December 2026.")
}
