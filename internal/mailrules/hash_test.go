package mailrules

import (
	"strings"
	"testing"
)

func TestHashFromDoveadm(t *testing.T) {
	salt := "abcdefghIJKLMN./"
	digest := strings.Repeat("0123456789./Az", 6) + "xy"
	hash := "$6$" + salt + "$" + digest
	if got, err := HashFromDoveadm("{SHA512-CRYPT}" + hash + "\n"); got != hash || err != nil {
		t.Errorf("HashFromDoveadm of a hash = %q, %v; want %q", got, err, hash)
	}
	refused := []string{
		"",
		"\n",
		hash + "\n",
		"{SHA512-CRYPT}" + hash,
		"{SHA512-CRYPT}" + hash + "\n\n",
		"{SHA512-CRYPT}" + hash + "\r\n",
		"{SHA512-CRYPT}" + hash + "\nPasswords don't match!\n",
		"{SHA256-CRYPT}$5$" + salt + "$" + digest + "\n",
		"{SHA512-CRYPT}$6$" + salt[1:] + "$" + digest + "\n",
		"{SHA512-CRYPT}$6$" + salt + "x$" + digest + "\n",
		"{SHA512-CRYPT}$6$" + salt + "$" + digest[1:] + "\n",
		"{SHA512-CRYPT}$6$" + salt + "$" + digest + "x\n",
		"{SHA512-CRYPT}$6$rounds=5000$" + salt + "$" + digest + "\n",
		"{SHA512-CRYPT}$6$" + salt[:15] + ":$" + digest + "\n",
		"{SHA512-CRYPT}$6$" + salt + "$" + digest[:85] + ":\n",
		"{SHA512-CRYPT}!$6$" + salt + "$" + digest[1:] + "\n",
		" {SHA512-CRYPT}" + hash + "\n",
	}
	for _, output := range refused {
		if got, err := HashFromDoveadm(output); err == nil {
			t.Errorf("HashFromDoveadm(%q) = %q, want it refused", output, got)
		}
	}
}

func TestCheckHash(t *testing.T) {
	hash := "$6$abcdefghIJKLMN./$" + strings.Repeat("0123456789./Az", 6) + "xy"
	if err := CheckHash(hash); err != nil {
		t.Errorf("CheckHash of a hash: got error %v, want none", err)
	}
	for _, refused := range []string{"", "{SHA512-CRYPT}" + hash, hash + "\n", "!" + hash, hash[:len(hash)-1] + ":"} {
		if err := CheckHash(refused); err == nil {
			t.Errorf("CheckHash(%q): got no error, want one", refused)
		}
	}
}
