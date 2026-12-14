package carerules

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"
)

// The keys and fingerprints below were made with ssh-keygen and printed by ssh-keygen -l.
const (
	ed25519Line         = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBOOgMQE8R5i3aKzCqL13rfJCWwJuXS0w/wLSwA3udIC chris@laptop"
	ed25519Fingerprint  = "SHA256:lWm9zZzsjSahhzoq895R0sYMUDWlAkbDPOBhb1VFdJ0"
	rsa2048Line         = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQC5g2v6IUeyP2Z1Zza2Jbu4ftpcQUIBU+v9wLZ6wmTMYJPy9rmAva/ZC3y2busIYRDLUmQKWo+30dM91KneFjh78wks2NwTo1isEuGXfVA7Y8uaUmhmoH2G9W/+Aw5+4CxGEYFEojbHDlngsf9o14OA1l0mOWHZ1sL9Mjtjt7QQz/rBH9DGJ2DKoaPaaWkbH753f9rl2WzEGqCeiLiwPNkClp16YaSx1q8NyZMY6J7xLvLNSKZNMEw8FX81FlbQHmFQ1ByIoXVB2yX66hQdo7w+qofygSEhee/WMaQWc9Ml8u53lAqtoYLn5OfYf2EIEuxqiOUUGwQL0C6mUZ/67GFr r2048"
	rsa2048Fingerprint  = "SHA256:6NL0bnRkydW8QundxuAjw8cPgvv3RgRh3xvL4cbK3M0"
	rsa1024Line         = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAAgQDGrqO+fg4SIOk/bQS4AfjN67hOfVUTjGloKJeHejoujLmfTu09mTlFyeHYDSZunubUcuwKLOHSdLQO4bizH1a9KQV82QuZ8kNvk23vKTBfBIdvc7Joop3qong8StTKvJaJEri3Oo4gVVf7LVcOn9o3y793j6OCz51RE/ALduq6SQ=="
	ecdsa384Line        = "ecdsa-sha2-nistp384 AAAAE2VjZHNhLXNoYTItbmlzdHAzODQAAAAIbmlzdHAzODQAAABhBAdSX5FFhb41WCJGkbRyX9QvuImroMBEeAIKeiyOmfY4R4tM5po8twzWMANeqXjYKIo3vtTrG7Mw1VXw6KAQsEO3vV/hiM1CkhVUBePhV8bS49yEu54RM4zpUWvozvHMvg== e"
	ecdsa384Fingerprint = "SHA256:su5FV/WhNAe+owve3SYOvn7SSWTlnZAsKbBzRrCXijM"
)

// keyBlob writes fields as a decoded SSH key holds them: each a four-byte length and its bytes.
func keyBlob(fields ...string) string {
	var blob []byte
	for _, field := range fields {
		blob = binary.BigEndian.AppendUint32(blob, uint32(len(field)))
		blob = append(blob, field...)
	}
	return base64.StdEncoding.EncodeToString(blob)
}

func fieldsOf(line string) (keyType, encoded string) {
	fields := strings.Fields(line)
	return fields[0], fields[1]
}

// Rule: a key line is a type of the list, one space, base64 that decodes to bytes beginning with
// the same type, and optionally a comment, which is thrown away; its fingerprint is what
// ssh-keygen -l prints.
func TestParseKeyLine(t *testing.T) {
	taken := map[string]string{
		ed25519Line:  ed25519Fingerprint,
		rsa2048Line:  rsa2048Fingerprint,
		ecdsa384Line: ecdsa384Fingerprint,
		strings.TrimSuffix(ed25519Line, " chris@laptop"): ed25519Fingerprint,
		ed25519Line + " with more words\tand a tab":      ed25519Fingerprint,
	}
	for line, fingerprint := range taken {
		key, err := ParseKeyLine(line)
		if err != nil {
			t.Errorf("ParseKeyLine(%q) = %v", line, err)
			continue
		}
		if key.Fingerprint() != fingerprint {
			t.Errorf("fingerprint of %q = %s, want %s", line, key.Fingerprint(), fingerprint)
		}
		keyType, encoded := fieldsOf(line)
		if key.Line() != keyType+" "+encoded {
			t.Errorf("Line() = %q, want the type and the base64 alone", key.Line())
		}
	}
	for _, keyType := range []string{"sk-ssh-ed25519@openssh.com", "sk-ecdsa-sha2-nistp256@openssh.com", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp521"} {
		if _, err := ParseKeyLine(keyType + " " + keyBlob(keyType, "key bytes", "ssh:")); err != nil {
			t.Errorf("a key of type %s: %v", keyType, err)
		}
	}
	_, ed25519Base64 := fieldsOf(ed25519Line)
	padded := ed25519Line + " " + strings.Repeat("c", MaxKeyLineBytes-len(ed25519Line)-1)
	if _, err := ParseKeyLine(padded); err != nil {
		t.Errorf("a line of 8192 bytes: %v", err)
	}
	refused := map[string]string{
		"8193 bytes":                    padded + "c",
		"an option before the type":     `command="x" ` + ed25519Line,
		"restrict before the type":      "restrict " + ed25519Line,
		"another type inside":           "ssh-rsa " + ed25519Base64,
		"a type outside the list":       "ssh-dss " + keyBlob("ssh-dss", "p", "q", "g", "y"),
		"a type in capitals":            "SSH-ED25519 " + ed25519Base64,
		"a line break in the base64":    "ssh-ed25519 " + ed25519Base64[:20] + "\n" + ed25519Base64[20:],
		"a carriage return":             ed25519Line + "\r",
		"a line feed at the end":        ed25519Line + "\n",
		"a second key on a second line": ed25519Line + "\n" + rsa2048Line,
		"two spaces":                    "ssh-ed25519  " + ed25519Base64,
		"a tab":                         "ssh-ed25519\t" + ed25519Base64,
		"no base64":                     "ssh-ed25519",
		"base64 without padding":        "ssh-ed25519 " + strings.TrimRight(base64.StdEncoding.EncodeToString([]byte("\x00\x00\x00\x0bssh-ed25519x")), "="),
		"URL base64":                    "ssh-ed25519 " + strings.NewReplacer("+", "-", "/", "_").Replace(ed25519Base64),
		"base64 of text":                "ssh-ed25519 " + base64.StdEncoding.EncodeToString([]byte("ssh-ed25519")),
		"a length past the end":         "ssh-ed25519 " + base64.StdEncoding.EncodeToString([]byte("\x00\x00\x00\xffssh-ed25519")),
		"a 1024-bit RSA key":            rsa1024Line,
		"an RSA key without modulus":    "ssh-rsa " + keyBlob("ssh-rsa", "\x01\x00\x01"),
		"nothing":                       "",
	}
	for what, line := range refused {
		if _, err := ParseKeyLine(line); err == nil {
			t.Errorf("%s: taken, want it refused", what)
		}
	}
	if _, err := ParseKeyLine(rsa1024Line); err != errShortRSAKey {
		t.Errorf("a 1024-bit RSA key: got %v, want %v", err, errShortRSAKey)
	}
}

// Rule: the root service gets a key as its type and its base64, and takes nothing else in the
// base64 field.
func TestParseKey(t *testing.T) {
	keyType, encoded := fieldsOf(ed25519Line)
	if _, err := ParseKey(keyType, encoded); err != nil {
		t.Fatalf("ParseKey = %v", err)
	}
	for what, field := range map[string]string{
		"a comment behind it": encoded + " chris@laptop",
		"a line feed":         encoded[:20] + "\n" + encoded[20:],
		"a second key":        encoded + "\nssh-ed25519 " + encoded,
		"nothing":             "",
	} {
		if _, err := ParseKey(keyType, field); err == nil {
			t.Errorf("%s: taken, want it refused", what)
		}
	}
}

// Rule: one login has at most 20 keys, none twice.
func TestCheckKeys(t *testing.T) {
	ed25519, _ := ParseKeyLine(ed25519Line)
	sameWithoutComment, _ := ParseKeyLine(strings.TrimSuffix(ed25519Line, " chris@laptop"))
	rsa, _ := ParseKeyLine(rsa2048Line)
	if err := CheckKeys([]PublicKey{ed25519, rsa}); err != nil {
		t.Errorf("two keys: %v", err)
	}
	if err := CheckKeys([]PublicKey{ed25519, rsa, sameWithoutComment}); err != ErrKeyTwice {
		t.Errorf("a key twice: got %v, want %v", err, ErrKeyTwice)
	}
	var keys []PublicKey
	for number := range MaxKeysPerLogin + 1 {
		key, err := ParseKey("ssh-ed25519", keyBlob("ssh-ed25519", strings.Repeat("k", number+1)))
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, key)
	}
	if err := CheckKeys(keys[:MaxKeysPerLogin]); err != nil {
		t.Errorf("20 keys: %v", err)
	}
	if err := CheckKeys(keys); err != ErrTooManyKeys {
		t.Errorf("21 keys: got %v, want %v", err, ErrTooManyKeys)
	}
}

// Rule: a key's name is 1 to 64 characters on one line.
func TestCheckKeyName(t *testing.T) {
	for _, name := range []string{"a", "Chris's laptop", strings.Repeat("ü", MaxKeyNameCharacters)} {
		if err := CheckKeyName(name); err != nil {
			t.Errorf("CheckKeyName(%q) = %v", name, err)
		}
	}
	for _, name := range []string{"", " ", "a\nb", "a\x00", strings.Repeat("a", MaxKeyNameCharacters+1)} {
		if err := CheckKeyName(name); err == nil {
			t.Errorf("CheckKeyName(%q) taken", name)
		}
	}
}
