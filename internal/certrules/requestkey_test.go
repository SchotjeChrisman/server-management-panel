package certrules

import (
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509/pkix"
	"testing"
)

func TestKeyFileReadsBack(t *testing.T) {
	key, err := NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	file, err := KeyFile(key)
	if err != nil {
		t.Fatal(err)
	}
	read, err := ReadKeyFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !isSameKey(read.Public(), key.Public()) {
		t.Error("the key read back is another key")
	}
}

func TestReadKeyFileTakesOnlyAKeyOfAKindTaken(t *testing.T) {
	for name, file := range map[string]string{
		"no PEM":         "a key",
		"a certificate":  certificateText(selfSignedPair(t, newECKey(t, elliptic.P256()), leafTemplate("example.com")).certificate),
		"a P-521 key":    pkcs8Text(t, newECKey(t, elliptic.P521())),
		"a PKCS #1 form": pemText(typeRSAKey, []byte("not a key")),
	} {
		if _, err := ReadKeyFile([]byte(file)); err == nil {
			t.Errorf("%s was read as a key", name)
		}
	}
}

func TestRequestKeyIsTheKeyOfTheRequest(t *testing.T) {
	key, err := NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	request, err := NewRequest(key, pkix.Name{}, []string{"www.example.com"}, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	public, err := RequestKey(string(request))
	if err != nil {
		t.Fatal(err)
	}
	if !isSameKey(public, key.Public()) {
		t.Error("the request's key is another key")
	}
	for name, text := range map[string]string{
		"no PEM":        "a request",
		"a certificate": certificateText(selfSignedPair(t, key, leafTemplate("example.com")).certificate),
		"broken bytes":  pemText(typeCertificateRequest, []byte("not a request")),
	} {
		if _, err := RequestKey(text); err == nil {
			t.Errorf("%s gave a request's key", name)
		}
	}
}

func TestNamesCoverAsTheCertificateWould(t *testing.T) {
	names := []string{"example.com", "*.example.com"}
	for name, want := range map[string]bool{
		"example.com": true, "www.example.com": true, "WWW.Example.com": true,
		"a.b.example.com": false, "example.org": false,
	} {
		if got := NamesCover(names, name); got != want {
			t.Errorf("NamesCover(%q, %q) = %t, want %t", names, name, got, want)
		}
	}
}
