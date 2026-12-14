package releaserules

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
)

const sumHex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func newKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return public, private
}

func TestSumsFile(t *testing.T) {
	public, private := newKey(t)
	const name = "server-panel-0.11.0-linux-amd64.tar.gz"
	cases := []struct {
		name string
		sums string
		want error
	}{
		{"right", sumHex + "  " + name + "\nbuilt 1765380000\ndeploy 1\n", nil},
		{"one line", sumHex + "  " + name + "\n", ErrSumsForm},
		{"four lines", sumHex + "  " + name + "\nbuilt 1765380000\ndeploy 1\nmore\n", ErrSumsForm},
		{"no built", sumHex + "  " + name + "\ndeploy 1\nx\n", ErrSumsForm},
		{"no deploy", sumHex + "  " + name + "\nbuilt 1765380000\nx\n", ErrSumsForm},
		{"no final line feed", sumHex + "  " + name + "\nbuilt 1765380000\ndeploy 1", ErrSumsForm},
		{"CR LF", sumHex + "  " + name + "\r\nbuilt 1765380000\r\ndeploy 1\r\n", ErrSumsForm},
		{"one space", sumHex + " " + name + "\nbuilt 1765380000\ndeploy 1\n", ErrSumsForm},
		{"uppercase hex", strings.ToUpper(sumHex) + "  " + name + "\nbuilt 1765380000\ndeploy 1\n", ErrSumsForm},
		{"short sum", sumHex[2:] + "  " + name + "\nbuilt 1765380000\ndeploy 1\n", ErrSumsForm},
		{"another version", sumHex + "  server-panel-0.10.0-linux-amd64.tar.gz\nbuilt 1765380000\ndeploy 1\n", ErrOtherVersion},
		{"a name with a slash", sumHex + "  x/" + name + "\nbuilt 1765380000\ndeploy 1\n", ErrSumsForm},
		{"a name with ..", sumHex + "  ../" + name + "\nbuilt 1765380000\ndeploy 1\n", ErrSumsForm},
		{"built with a leading zero", sumHex + "  " + name + "\nbuilt 01765380000\ndeploy 1\n", ErrSumsForm},
		{"built of 12 digits", sumHex + "  " + name + "\nbuilt 176538000000\ndeploy 1\n", ErrSumsForm},
		{"deploy 0", sumHex + "  " + name + "\nbuilt 1765380000\ndeploy 0\n", ErrSumsForm},
	}
	for _, c := range cases {
		sums := []byte(c.sums)
		checked, err := CheckSums(public, sums, ed25519.Sign(private, sums), "0.11.0")
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
			continue
		}
		if c.want == nil && (checked.Build != Build{Version: "0.11.0", Built: 1765380000, Deploy: 1} || checked.TarballSum[0] != 0x01) {
			t.Errorf("%s: read %+v", c.name, checked)
		}
	}
}

func TestSignature(t *testing.T) {
	public, private := newKey(t)
	otherPublic, _ := newKey(t)
	sums := SumsText(bytes.Repeat([]byte{1}, sha256.Size), "0.11.0", 1765380000, 1)
	signature := ed25519.Sign(private, sums)
	changed := bytes.Clone(sums)
	changed[3] ^= 1
	cases := []struct {
		name      string
		key       ed25519.PublicKey
		sums      []byte
		signature []byte
		want      error
	}{
		{"right", public, sums, signature, nil},
		{"another key", otherPublic, sums, signature, ErrSignature},
		{"63 bytes", public, sums, signature[:63], ErrSignature},
		{"65 bytes", public, sums, append(bytes.Clone(signature), 0), ErrSignature},
		{"one byte of the sums changed", public, changed, signature, ErrSignature},
		{"a byte added after the last line", public, append(bytes.Clone(sums), 'x'), signature, ErrSignature},
		{"no key", nil, sums, signature, ErrSignature},
		{"too large", public, bytes.Repeat([]byte{'a'}, MaxSumsBytes+1), signature, ErrTooLarge},
	}
	for _, c := range cases {
		if _, err := CheckSums(c.key, c.sums, c.signature, "0.11.0"); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

func TestTarballSum(t *testing.T) {
	tarball := []byte("the tarball")
	sum := sha256.Sum256(tarball)
	sums, err := parseSums(SumsText(sum[:], "0.11.0", 1, 1), "0.11.0")
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckTarballSum(sums, bytes.NewReader(tarball)); err != nil {
		t.Errorf("the right tarball: %v", err)
	}
	tarball[0] ^= 1
	if err := CheckTarballSum(sums, bytes.NewReader(tarball)); !errors.Is(err, ErrSum) {
		t.Errorf("a changed tarball: %v", err)
	}
}
