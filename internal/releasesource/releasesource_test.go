package releasesource

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestTheReleaseKeyFileIsEmptyOrOneKey fails the build's tests when the file built into both
// programs holds anything but nothing or one Ed25519 public key.
func TestTheReleaseKeyFileIsEmptyOrOneKey(t *testing.T) {
	if _, err := ParseKey(embeddedKey); err != nil {
		t.Fatal(err)
	}
}

func publicKeyPEM(t *testing.T, key any) []byte {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
}

func TestParseKey(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	good := publicKeyPEM(t, public)
	key, err := ParseKey(good)
	if err != nil || !key.Equal(public) {
		t.Fatalf("a good key: %v", err)
	}
	if key, err := ParseKey(nil); key != nil || err != nil {
		t.Errorf("an empty file: %v, %v", key, err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	refused := map[string][]byte{
		"two keys":                 append(append([]byte{}, good...), good...),
		"text before":              append([]byte("x\n"), good...),
		"text after":               append(append([]byte{}, good...), "x\n"...),
		"a line feed only":         []byte("\n"),
		"no final line feed":       good[:len(good)-1],
		"an RSA key":               publicKeyPEM(t, &rsaKey.PublicKey),
		"a private key":            pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER}),
		"a public key named wrong": pem.EncodeToMemory(&pem.Block{Type: "ED25519 PUBLIC KEY", Bytes: good}),
		"a header":                 pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Headers: map[string]string{"x": "y"}, Bytes: []byte{1}}),
	}
	for name, content := range refused {
		if _, err := ParseKey(content); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

// buildScript is the script that builds and signs a release.
const buildScript = "../../deploy/release/build.sh"

// buildScriptRefusal is how build.sh refuses a repository that is not one.
const buildScriptRefusal = "not <owner>/<name>"

// runBuildScriptToSign runs build.sh with a signing key and the repository, and returns what it
// wrote. The repository is checked before the key and before anything is built.
func runBuildScriptToSign(t *testing.T, repository string) string {
	t.Helper()
	command := exec.Command(buildScript, "0.99.0", t.TempDir())
	command.Env = append(os.Environ(), "RELEASE_SIGNING_KEY=not a key", "GITHUB_REPOSITORY="+repository)
	output, err := command.CombinedOutput()
	if err == nil {
		t.Fatalf("build.sh signed with the key %q and the repository %q", "not a key", repository)
	}
	return string(output)
}

// Rule 22: build.sh signs only for a GITHUB_REPOSITORY that is <owner>/<name> as a whole, with
// nothing before or after it, a line feed included.
func TestBuildScriptSignsOnlyForOwnerSlashName(t *testing.T) {
	for _, repository := range []string{"", "owner", "owner/", "a/b/c", "owner/name ", "owner/name\n", "\nowner/name", "owner/name\nother/name"} {
		if output := runBuildScriptToSign(t, repository); !strings.Contains(output, buildScriptRefusal) {
			t.Errorf("GITHUB_REPOSITORY %q passed the check: %s", repository, output)
		}
	}
	if output := runBuildScriptToSign(t, "owner/name"); strings.Contains(output, buildScriptRefusal) {
		t.Errorf("GITHUB_REPOSITORY owner/name was refused: %s", output)
	}
}
