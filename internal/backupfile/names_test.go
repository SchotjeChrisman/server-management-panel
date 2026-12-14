package backupfile

import (
	"strings"
	"testing"
)

// Rule: an entry's name is valid UTF-8 of at most 4096 bytes and 255 names, each a file name by
// milestone 5's rule.
func TestTheRuleOfAnEntryName(t *testing.T) {
	deepest := strings.Repeat("a/", MaxEntryNames-1) + "a"
	longest := strings.Repeat(strings.Repeat("a", 240)+"/", 16) + strings.Repeat("a", 240)
	kept := []string{"domains", "domains/example.com/public_html/index.php", "Maildir/a b", "d/-x", deepest, longest}
	for _, name := range kept {
		if _, ok := namesOf(name); !ok {
			t.Errorf("%.40q... (%d bytes) refused", name, len(name))
		}
	}
	refused := []string{
		"", "/etc/passwd", "domains/../../etc", "domains/./x", "domains//x", "domains/x/", "..", ".",
		"domains/a\x01b", "domains/a\tb", "domains/\xff", deepest + "/a", longest + "a",
		"domains/" + strings.Repeat("a", 256),
	}
	for _, name := range refused {
		if _, ok := namesOf(name); ok {
			t.Errorf("%.40q... (%d bytes) taken", name, len(name))
		}
	}
}

// Rule: domains_directory takes everything under domains but each domain's mail and deploy;
// pop_accounts takes each domain's mail folder and the account's own Maildir, and the folders on
// the way to them; nothing else of the home is in a backup.
func TestWhichNamesTheTickedPartsTake(t *testing.T) {
	files, mail := ticked{domainsDirectory: true}, ticked{popAccounts: true}
	both := ticked{domainsDirectory: true, popAccounts: true}
	cases := []struct {
		name              string
		files, mail, both placing
	}{
		{"domains", onTheWay, onTheWay, onTheWay},
		{"domains/example.com", inside, onTheWay, inside},
		{"domains/example.com/public_html/a", inside, outside, inside},
		{"domains/example.com/deploy", outside, outside, outside},
		{"domains/example.com/deploy/key", outside, outside, outside},
		{"domains/example.com/mail", outside, onTheWay, onTheWay},
		{"domains/example.com/mail/info/cur/1", outside, inside, inside},
		{"Maildir", outside, inside, inside},
		{"Maildir/cur/1", outside, inside, inside},
		{"backups", outside, outside, outside},
		{"backups/backup-Dec-12-2026-1.tar.gz", outside, outside, outside},
		{".bashrc", outside, outside, outside},
	}
	for _, each := range cases {
		names := strings.Split(each.name, "/")
		for parts, want := range map[ticked]placing{files: each.files, mail: each.mail, both: each.both} {
			if got := parts.placingOf(names, everyName); got != want {
				t.Errorf("%s with %+v: got %d, want %d", each.name, parts, got, want)
			}
		}
		if got := (ticked{}).placingOf(names, everyName); got != outside {
			t.Errorf("%s with no part: got %d", each.name, got)
		}
	}
}
