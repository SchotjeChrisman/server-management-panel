package passwords

import (
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	tests := []struct {
		name     string
		password string
		want     error
	}{
		{"eleven characters", "abcdefghijk", ErrTooShort},
		{"twelve characters", "abcdefghijkl", nil},
		{"empty", "", ErrTooShort},
		{"twelve characters of several bytes each", "éééééééééééé", nil},
		{"eleven characters that are more than twelve bytes", "ééééééééééé", ErrTooShort},
		{"spaces and signs count", "  ! ? # $ % ^", nil},
		{"twelve bytes that are no characters", strings.Repeat("\xff", 12), ErrNotText},
		{"nine characters and three bytes that are none", "abcdefghi\xff\xfe\xff", ErrNotText},
		{"1024 bytes", strings.Repeat("a", 1024), nil},
		{"1025 bytes", strings.Repeat("a", 1025), ErrTooLong},
	}
	for _, test := range tests {
		if got := Check(test.password); got != test.want {
			t.Errorf("%s: Check = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestHashAndVerify(t *testing.T) {
	const password = "correct horse battery"
	storedForm, err := Hash(password)
	if err != nil {
		t.Fatal(err)
	}

	parts := strings.Split(storedForm, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" || parts[1] != "600000" {
		t.Fatalf("stored form %q is not pbkdf2-sha256$600000$<salt>$<hash>", storedForm)
	}
	_, salt, key, err := parse(storedForm)
	if err != nil || len(salt) != 16 || len(key) != 32 {
		t.Fatalf("salt of %d bytes, hash of %d bytes, error %v; want 16, 32 and none", len(salt), len(key), err)
	}

	if !Verify(storedForm, password) {
		t.Error("the right password is refused")
	}
	if Verify(storedForm, password+"x") {
		t.Error("a wrong password is accepted")
	}

	again, err := Hash(password)
	if err != nil {
		t.Fatal(err)
	}
	if again == storedForm {
		t.Error("two hashes of one password are equal, so the salt is not random")
	}
}

func TestVerifyUsesTheStoredRoundCount(t *testing.T) {
	// PBKDF2-HMAC-SHA256 of "password" with salt "salt" and one round, from RFC 7914 section 11.
	const oneRound = "pbkdf2-sha256$1$c2FsdA$Eg+2z/z4syxD5yJSVsT4N6hlSMkszDVICAWYfLcL4Xs"
	if !Verify(oneRound, "password") {
		t.Error("a hash with another round count is refused")
	}
}

func TestVerifyRefusesMalformedStoredForms(t *testing.T) {
	storedForms := []string{
		"",
		"plain text",
		"pbkdf2-sha256$600000$c2FsdA",
		"bcrypt$1$c2FsdA$Eg+2z/z4syxD5yJSVsT4N6hlSMkszDVICAWYfLcL4Xs",
		"pbkdf2-sha256$many$c2FsdA$Eg+2z/z4syxD5yJSVsT4N6hlSMkszDVICAWYfLcL4Xs",
		"pbkdf2-sha256$0$c2FsdA$Eg+2z/z4syxD5yJSVsT4N6hlSMkszDVICAWYfLcL4Xs",
		"pbkdf2-sha256$1$not base64!$Eg+2z/z4syxD5yJSVsT4N6hlSMkszDVICAWYfLcL4Xs",
		"pbkdf2-sha256$1$c2FsdA$not base64!",
		"pbkdf2-sha256$1$c2FsdA$",
		"pbkdf2-sha256$1$c2FsdA$Eg+2z/z4",
	}
	for _, storedForm := range storedForms {
		if Verify(storedForm, "password") {
			t.Errorf("Verify(%q) accepts a password", storedForm)
		}
	}
}

func TestSpendVerifyTimeMatchesNothing(t *testing.T) {
	if Verify(hashOfNoAccount, "") {
		t.Error("the stand-in hash for unknown accounts matches the empty password")
	}
	SpendVerifyTime("any password at all")
}
