package monitorrules

import (
	"strings"
	"testing"
)

// Rule: a message's number is 6, 11 and 4 characters of 0-9, A-Z and a-z joined by "-".
func TestIsMessageID(t *testing.T) {
	for _, text := range []string{"1xbrX5-0000000010w-0Xh5", "1xbrX5-0000000011L-0lHE", "ZZZZZZ-zzzzzzzzzzz-0000"} {
		if !IsMessageID(text) {
			t.Errorf("IsMessageID(%q) = false, want true", text)
		}
	}
	refused := map[string]string{
		"the form of older versions": "1tKx3f-0003Ab-2Q",
		"6-11-5":                     "1xbrX5-0000000010w-0Xh55",
		"6-11-3":                     "1xbrX5-0000000010w-0Xh",
		"a slash":                    "1xbrX5-0000000010w-0X/5",
		"two dots":                   "..brX5-0000000010w-0Xh5",
		"a path":                     "../../etc/passwd",
		"a space":                    "1xbrX5-0000000010w-0X 5",
		"a newline":                  "1xbrX5-0000000010w-0Xh5\n",
		"an underscore":              "1xbrX5-0000000010w-0X_5",
		"a fourth part":              "1xbrX5-0000000010w-0Xh5-",
		"no separators":              "1xbrX500000000010w0Xh5",
		"a letter outside ASCII":     "1xbrXé-0000000010w-0Xh",
		"nothing":                    "",
	}
	for what, text := range refused {
		if IsMessageID(text) {
			t.Errorf("%s: IsMessageID(%q) = true, want false", what, text)
		}
	}
}

// Rule: a kept sign-in name is 1 to 64 bytes of a-z, 0-9, ".", "_", "-" and "@".
func TestIsKeptSignInName(t *testing.T) {
	for _, name := range []string{"bobby", "info@example.com", "web_1.shop-x", "a", strings.Repeat("a", 64)} {
		if !IsKeptSignInName(name) {
			t.Errorf("IsKeptSignInName(%q) = false, want true", name)
		}
	}
	refused := map[string]string{
		"a space":                       "no such",
		"a less-than sign":              "a<b",
		"a newline":                     "bobby\n",
		"65 bytes":                      strings.Repeat("a", 65),
		"capitals":                      "Bobby",
		"the SSH line's typed name":     "no such from 9.9.9.9 port 1",
		"the Dovecot line's typed name": "no such, rip=9.9.9.9, x",
		"Exim's typed name":             "x] A=y (set_id=z) [9.9.9.9",
		"a password-like name":          "Hunter2!",
		"nothing":                       "",
	}
	for what, name := range refused {
		if IsKeptSignInName(name) {
			t.Errorf("%s: IsKeptSignInName(%q) = true, want false", what, name)
		}
	}
}

// Rule: a check's name and a rule's name are 1 to 64 characters of one line.
func TestCheckName(t *testing.T) {
	for _, name := range []string{"Shop answers", "x", strings.Repeat("é", 64), "<script>alert(1)</script>"} {
		if got, err := CheckName(name); err != nil || got != name {
			t.Errorf("CheckName(%q) = %q, %v; want it kept", name, got, err)
		}
	}
	for _, name := range []string{"", strings.Repeat("a", 65), "two\nlines", "a\ttab", "   "} {
		if _, err := CheckName(name); err == nil {
			t.Errorf("CheckName(%q) taken, want it refused", name)
		}
	}
}
