package mailserver

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseNamesReadsWhatNamesFileWrote(t *testing.T) {
	lines := []NameLine{
		{Name: domain, Username: username, Domain: domain, Address: address},
		{Name: pointer, Username: username, Domain: domain, Address: address, IsSuspended: true},
	}
	parsed, err := ParseNames(NamesFile(lines))
	if err != nil || !reflect.DeepEqual(parsed, lines) {
		t.Errorf("ParseNames = %+v, %v; want %+v", parsed, err, lines)
	}
	if parsed, err := ParseNames(nil); err != nil || len(parsed) != 0 {
		t.Errorf("ParseNames of an empty file = %+v, %v; want no lines", parsed, err)
	}
}

func TestParseNamesRefusesWhatItWouldNotHaveWritten(t *testing.T) {
	const line = "example.org: user=alice1 domain=example.org address=203.0.113.10 suspended=no\n"
	refused := []string{
		strings.TrimSuffix(line, "\n"),
		line + line,
		"example.org user=alice1 domain=example.org address=203.0.113.10 suspended=no\n",
		"example.org: user=alice1 domain=example.org address=203.0.113.10 suspended=maybe\n",
		"example.org: user=alice1 domain=example.org address=203.0.113.10 suspended=no extra=1\n",
		"example.org: user=alice1 domain=example.org  address=203.0.113.10 suspended=no\n",
		"example.org: domain=example.org user=alice1 address=203.0.113.10 suspended=no\n",
		"Example.org: user=alice1 domain=example.org address=203.0.113.10 suspended=no\n",
		"example.org: user=root domain=example.org address=203.0.113.10 suspended=no\n",
		"example.org: user=alice1 domain=example.org/.. address=203.0.113.10 suspended=no\n",
		"example.org: user=alice1 domain=example.org address=127.0.0.1 suspended=no\n",
		"example.org: user=alice1 domain=example.org address=203.0.113 suspended=no\n",
		"example.org: user=alice1 domain=example.org address=203.0.113.10 suspended=no\r\n",
	}
	for _, content := range refused {
		if lines, err := ParseNames([]byte(content)); err == nil {
			t.Errorf("ParseNames(%q) = %+v, want it refused", content, lines)
		}
	}
}

func TestParseMailboxesReadsWhatLookupFilesWrote(t *testing.T) {
	for _, mailboxes := range [][]Mailbox{nil, fullDomain().Mailboxes} {
		content := LookupFiles(Domain{Username: username, Name: domain, Mailboxes: mailboxes})[0].Content
		parsed, err := ParseMailboxes(content, username, domain)
		if err != nil || len(parsed) != len(mailboxes) || (len(mailboxes) > 0 && !reflect.DeepEqual(parsed, mailboxes)) {
			t.Errorf("ParseMailboxes = %+v, %v; want %+v", parsed, err, mailboxes)
		}
	}
}

func TestParseMailboxesRefusesWhatItWouldNotHaveWritten(t *testing.T) {
	const own = "alice1: quota=0 dir=/home/alice1\n"
	refused := []string{
		"",
		"info: quota=5 dir=/home/alice1/domains/example.org/mail/info\n",
		own + own,
		"alice1: quota=5 dir=/home/alice1\n",
		"bob12: quota=0 dir=/home/bob12\n",
		own + "info: quota=5 dir=/home/bob12/domains/example.org/mail/info\n",
		own + "info: quota=5 dir=/home/alice1/domains/example.net/mail/info\n",
		own + "info: quota=5 dir=/home/alice1/domains/example.org/mail/other\n",
		own + "info: quota=05 dir=/home/alice1/domains/example.org/mail/info\n",
		own + "info: quota=-5 dir=/home/alice1/domains/example.org/mail/info\n",
		own + "info: quota=1000001 dir=/home/alice1/domains/example.org/mail/info\n",
		own + "info: quota=5 dir=/home/alice1/domains/example.org/mail/info extra\n",
		own + "Info: quota=5 dir=/home/alice1/domains/example.org/mail/Info\n",
		own + "alice1: quota=5 dir=/home/alice1/domains/example.org/mail/alice1\n",
		own + "info: quota=5 dir=/home/alice1/domains/example.org/mail/info\n" + "info: quota=6 dir=/home/alice1/domains/example.org/mail/info\n",
		own + "info: quota=5 dir=/home/alice1/domains/example.org/mail/info",
	}
	for _, content := range refused {
		if mailboxes, err := ParseMailboxes([]byte(content), username, domain); err == nil {
			t.Errorf("ParseMailboxes(%q) = %+v, want it refused", content, mailboxes)
		}
	}
}

func TestParsePasswdReadsWhatPasswdFileWrote(t *testing.T) {
	lines := []PasswdLine{
		{SignInName: username, Hash: hash, Uid: 1000, Gid: 60000, Folder: "/home/alice1"},
		{SignInName: "info@" + domain, Hash: hash, Uid: 60000, Gid: 1000, Folder: "/home/alice1/domains/example.org/mail/info", QuotaMB: 1000000},
	}
	parsed, err := ParsePasswd(PasswdFile(lines))
	if err != nil || !reflect.DeepEqual(parsed, lines) {
		t.Errorf("ParsePasswd = %+v, %v; want %+v", parsed, err, lines)
	}
}

func TestParsePasswdRefusesWhatItWouldNotHaveWritten(t *testing.T) {
	const own = "alice1:" + hash + ":1001:1001::/home/alice1::userdb_quota_storage_size=0\n"
	const mailbox = "info@example.org:" + hash + ":1001:1001::/home/alice1/domains/example.org/mail/info::userdb_quota_storage_size=5M\n"
	broken := func(old, replacement string) string { return strings.Replace(mailbox, old, replacement, 1) }
	refused := []string{
		strings.TrimSuffix(own, "\n"),
		own + own,
		strings.Replace(own, hash, "!"+hash, 1),
		strings.Replace(own, hash, "", 1),
		strings.Replace(own, ":1001:1001:", ":999:1001:", 1),
		strings.Replace(own, ":1001:1001:", ":1001:60001:", 1),
		strings.Replace(own, ":1001:1001:", ":01001:1001:", 1),
		strings.Replace(own, "/home/alice1", "/home/bob12", 1),
		strings.Replace(own, "=0\n", "=0M\n", 1),
		strings.Replace(own, "::userdb", ":/bin/sh:userdb", 1),
		broken("=5M", "=5"),
		broken("=5M", "=1000001M"),
		broken("info@", "Info@"),
		broken("info@", "alice1@"),
		broken("/mail/info", "/mail/other"),
		broken("domains/example.org", "domains/example.net"),
		broken("/home/alice1/", "/home/root/"),
		broken("\n", ":\n"),
	}
	for _, content := range refused {
		if lines, err := ParsePasswd([]byte(content)); err == nil {
			t.Errorf("ParsePasswd(%q) = %+v, want it refused", content, lines)
		}
	}
}

func TestParseLocked(t *testing.T) {
	names := []string{"alice1", "info@example.org"}
	if parsed, err := ParseLocked(LockedFile(names)); err != nil || !reflect.DeepEqual(parsed, names) {
		t.Errorf("ParseLocked = %q, %v; want %q", parsed, err, names)
	}
	for _, content := range []string{"alice1", "alice1\nalice1\n", "root\n", "Info@example.org\n", "info@\n", "info@example.org \n", "*\n"} {
		if parsed, err := ParseLocked([]byte(content)); err == nil {
			t.Errorf("ParseLocked(%q) = %q, want it refused", content, parsed)
		}
	}
}

func TestParseKeptOut(t *testing.T) {
	lines := []KeptOutLine{{Uid: 1001, Username: "alice1"}, {Uid: 1002, Username: "bob12"}}
	if parsed, err := ParseKeptOut(KeptOutFile(lines)); err != nil || !reflect.DeepEqual(parsed, lines) {
		t.Errorf("ParseKeptOut = %+v, %v; want %+v", parsed, err, lines)
	}
	for _, content := range []string{
		"1001: alice1", "1001: alice1\n1001: bob12\n", "1001: alice1\n1002: alice1\n", "1001:alice1\n", "01001: alice1\n",
		"-1: alice1\n", "4294967296: alice1\n", "1001: root\n", "1001: alice1 \n", "alice1\n",
	} {
		if parsed, err := ParseKeptOut([]byte(content)); err == nil {
			t.Errorf("ParseKeptOut(%q) = %+v, want it refused", content, parsed)
		}
	}
}

// Rule: the held file names each account by its username and by uid<uid>, and reads back only
// as HeldFile wrote it.
func TestParseHeld(t *testing.T) {
	accounts := []HeldAccount{{Uid: 1001, Username: "alice1"}, {Uid: 1002, Username: "bob12"}}
	if parsed, err := ParseHeld(HeldFile(accounts)); err != nil || !reflect.DeepEqual(parsed, accounts) {
		t.Errorf("ParseHeld = %+v, %v; want %+v", parsed, err, accounts)
	}
	if parsed, err := ParseHeld(nil); err != nil || len(parsed) != 0 {
		t.Errorf("the empty file: %+v, %v", parsed, err)
	}
	refused := []string{
		"alice1: held\n",
		"alice1: held\nuid1001: held",
		"alice1: held\n1001: held\n",
		"alice1: held\nuid01001: held\n",
		"Alice: held\nuid1001: held\n",
		"alice1: yes\nuid1001: held\n",
		"alice1: held\nuid1001: held\nalice1: held\nuid1002: held\n",
		"alice1: held\nuid1001: held\nbob12: held\nuid1001: held\n",
	}
	for _, content := range refused {
		if parsed, err := ParseHeld([]byte(content)); err == nil {
			t.Errorf("ParseHeld(%q) = %+v, want it refused", content, parsed)
		}
	}
}
