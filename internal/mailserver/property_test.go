package mailserver

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// The property: no values that pass their rules make a file with a line break inside a line, a
// line whose first ":" does not stand right after its key, or a line that does not read back, as
// Exim or Dovecot reads it, to the values that went in.

const propertyRounds = 300

// values makes random values that pass their rules, from alphabets that hold every character a
// rule allows and some it does not.
type values struct {
	random *rand.Rand
}

const (
	hostileCharacters  = ":|/\\${}\",;*!^ \t\n\r#@"
	nameAlphabet       = "abcdefghijklmnopqrstuvwxyz0123456789._-" + "AZ" + hostileCharacters
	localPartAlphabet  = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._+-=" + hostileCharacters
	labelAlphabet      = "abcdefghijklmnopqrstuvwxyz0123456789-"
	wordAlphabet       = "abcdefghijklmnopqrstuvwxyz0123456789- " + hostileCharacters
	usernameAlphabet   = "abcdefghijklmnopqrstuvwxyz0123456789"
	hashAlphabet       = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	maxTriesForOneRule = 100000
)

func (values values) text(alphabet string, minLength, maxLength int) string {
	length := minLength + values.random.IntN(maxLength-minLength+1)
	var text strings.Builder
	for range length {
		text.WriteByte(alphabet[values.random.IntN(len(alphabet))])
	}
	return text.String()
}

// passing makes values until one passes the rule.
func passing(t *testing.T, make func() string, rule func(string) error) string {
	t.Helper()
	for range maxTriesForOneRule {
		if value := make(); rule(value) == nil {
			return value
		}
	}
	t.Fatal("no value passed the rule")
	return ""
}

func (values values) name(t *testing.T, username string) string {
	return passing(t, func() string { return values.text(nameAlphabet, 1, 32) }, func(name string) error {
		return mailrules.CheckMailboxOrForwarderName(name, username)
	})
}

func (values values) username(t *testing.T) string {
	return passing(t, func() string { return values.text(usernameAlphabet, 4, 8) }, rootapi.ValidUsername)
}

func (values values) domain(t *testing.T) string {
	return passing(t, func() string {
		labels := make([]string, 2+values.random.IntN(3))
		for index := range labels {
			labels[index] = values.text(labelAlphabet, 1, 20)
		}
		return strings.Join(labels, ".")
	}, siterules.CheckDomain)
}

func (values values) outsideAddress(t *testing.T) string {
	return passing(t, func() string { return values.text(localPartAlphabet, 1, 64) + "@" + values.domain(t) }, mailrules.CheckOutsideAddress)
}

func (values values) ipv4Address(t *testing.T) string {
	return passing(t, func() string {
		return fmt.Sprintf("%d.%d.%d.%d", values.random.IntN(256), values.random.IntN(256), values.random.IntN(256), values.random.IntN(256))
	}, siterules.CheckAddress)
}

func (values values) destination(t *testing.T) string {
	switch values.random.IntN(4) {
	case 0:
		return mailrules.DestinationFail
	case 1:
		return mailrules.DestinationBlackhole
	}
	return passing(t, func() string {
		addresses := make([]string, 1+values.random.IntN(mailrules.MaxDestinationAddresses))
		for index := range addresses {
			addresses[index] = values.outsideAddress(t)
		}
		return strings.Join(addresses, ",")
	}, mailrules.CheckDestination)
}

func (values values) blockedWord(t *testing.T) string {
	return passing(t, func() string { return values.text(wordAlphabet, 2, 40) }, mailrules.CheckBlockedWord)
}

func (values values) hash() string {
	return "$6$" + values.text(hashAlphabet, 16, 16) + "$" + values.text(hashAlphabet, 86, 86)
}

func (values values) some(maxCount int) int {
	return values.random.IntN(maxCount + 1)
}

// distinctNames makes names that pass the mailbox and forwarder rule, none twice.
func (values values) distinctNames(t *testing.T, username string, count int) []string {
	isTaken := map[string]bool{}
	var names []string
	for len(names) < count {
		if name := values.name(t, username); !isTaken[name] {
			isTaken[name] = true
			names = append(names, name)
		}
	}
	return names
}

func (values values) mailDomain(t *testing.T) Domain {
	username := values.username(t)
	domain := Domain{Username: username, Name: values.domain(t)}
	names := values.distinctNames(t, username, values.some(4)+values.some(4))
	mailboxCount := values.some(len(names))
	for _, name := range names[:mailboxCount] {
		domain.Mailboxes = append(domain.Mailboxes, Mailbox{Name: name, QuotaMB: values.random.IntN(mailrules.MaxMailboxMB + 1)})
		start := 1 + values.random.Int64N(4294967294)
		domain.Vacations = append(domain.Vacations, Vacation{Name: name, Start: start, End: start + 1 + values.random.Int64N(4294967295-start)})
	}
	for _, name := range names[mailboxCount:] {
		domain.Forwarders = append(domain.Forwarders, Forwarder{Name: name, Destination: values.destination(t)})
	}
	for _, name := range names {
		cc := ""
		if values.random.IntN(2) == 0 {
			cc = values.outsideAddress(t)
		}
		domain.Autoresponders = append(domain.Autoresponders, Autoresponder{Name: name, CC: cc})
	}
	switch values.random.IntN(3) {
	case 0:
		domain.CatchAll = mailrules.DestinationBlackhole
	case 1:
		domain.CatchAll = values.outsideAddress(t)
	}
	if values.random.IntN(2) == 0 {
		domain.MaxKB = 1 + values.random.IntN(mailrules.MaxMessageKB)
	}
	for range values.some(3) {
		domain.BlockedAddresses = append(domain.BlockedAddresses, strings.ToLower(values.outsideAddress(t)))
		domain.BlockedDomains = append(domain.BlockedDomains, values.domain(t))
		domain.BlockedWords = append(domain.BlockedWords, values.blockedWord(t))
	}
	domain.IsAdultFilterOn = values.random.IntN(2) == 0
	return domain
}

// lookupLine splits a line of a lookup file as Exim's lsearch does with the keys the panel
// writes: the key up to the colon, the data after it without the spaces in front. It fails the
// test when the line holds a line break of its own or its first colon is not right after the key.
func lookupLine(t *testing.T, line, wantKey string) (data string) {
	t.Helper()
	if strings.ContainsAny(line, "\r\n") {
		t.Fatalf("the line %q holds a line break", line)
	}
	key, data, hasColon := strings.Cut(line, ":")
	if !hasColon || key != wantKey {
		t.Fatalf("the line %q has the key %q before its first colon, want %q", line, key, wantKey)
	}
	return strings.TrimLeft(data, " ")
}

// extracted reads the data of a line as Exim's extract reads it: key=value pairs between spaces.
func extracted(t *testing.T, data string) map[string]string {
	t.Helper()
	pairs := map[string]string{}
	for pair := range strings.SplitSeq(data, " ") {
		key, value, hasEquals := strings.Cut(pair, "=")
		if !hasEquals || pairs[key] != "" {
			t.Fatalf("the data %q is not key=value pairs", data)
		}
		pairs[key] = value
	}
	return pairs
}

// linesOf returns the lines of a file and fails the test when its last line has no line feed.
func linesOf(t *testing.T, file File) []string {
	t.Helper()
	lines, err := splitLines(file.Content)
	if err != nil {
		t.Fatalf("%s does not end in a line feed: %q", file.Name, file.Content)
	}
	return lines
}

func TestLookupFilesReadBackToTheValuesThatWentIn(t *testing.T) {
	values := values{random: rand.New(rand.NewPCG(7, 2026))}
	for range propertyRounds {
		domain := values.mailDomain(t)
		files := LookupFiles(domain)

		mailboxes := linesOf(t, files[0])
		own := extracted(t, lookupLine(t, mailboxes[0], domain.Username))
		if own["quota"] != "0" || own["dir"] != "/home/"+domain.Username {
			t.Errorf("the account's own mailbox reads back as %q", own)
		}
		for index, mailbox := range domain.Mailboxes {
			pairs := extracted(t, lookupLine(t, mailboxes[index+1], mailbox.Name))
			want := map[string]string{"quota": fmt.Sprint(mailbox.QuotaMB), "dir": mailrules.MailboxFolder(domain.Username, domain.Name, mailbox.Name)}
			if !reflect.DeepEqual(pairs, want) {
				t.Errorf("mailbox %+v reads back as %q", mailbox, pairs)
			}
		}
		if parsed, err := ParseMailboxes(files[0].Content, domain.Username, domain.Name); err != nil || len(parsed) != len(domain.Mailboxes) {
			t.Errorf("ParseMailboxes = %+v, %v; want %+v", parsed, err, domain.Mailboxes)
		}

		for index, forwarder := range domain.Forwarders {
			data := lookupLine(t, linesOf(t, files[1])[index], forwarder.Name)
			want := forwarder.Destination
			switch {
			case want == mailrules.DestinationFail:
				want = ":fail: No such person here"
			case want != mailrules.DestinationBlackhole:
				data = strings.ReplaceAll(data, ", ", ",")
			}
			if data != want {
				t.Errorf("forwarder %+v reads back as %q", forwarder, data)
			}
		}
		for index, autoresponder := range domain.Autoresponders {
			if cc := lookupLine(t, linesOf(t, files[2])[index], autoresponder.Name); cc != autoresponder.CC {
				t.Errorf("autoresponder %+v reads back with the CC %q", autoresponder, cc)
			}
		}
		for index, vacation := range domain.Vacations {
			pairs := extracted(t, lookupLine(t, linesOf(t, files[3])[index], vacation.Name))
			if want := map[string]string{"start": fmt.Sprint(vacation.Start), "end": fmt.Sprint(vacation.End)}; !reflect.DeepEqual(pairs, want) {
				t.Errorf("vacation %+v reads back as %q", vacation, pairs)
			}
		}
		checkSettingsReadBack(t, domain, linesOf(t, files[4]))

		var wantSenders []string
		wantSenders = append(wantSenders, domain.BlockedAddresses...)
		for _, blocked := range domain.BlockedDomains {
			wantSenders = append(wantSenders, "*@"+blocked)
		}
		if senders := linesOf(t, files[5]); len(senders) != len(wantSenders) || (len(senders) > 0 && !reflect.DeepEqual(senders, wantSenders)) {
			t.Errorf("blocked_senders reads back as %q, want %q", senders, wantSenders)
		}
	}
}

func checkSettingsReadBack(t *testing.T, domain Domain, lines []string) {
	t.Helper()
	settings := map[string]string{}
	for _, line := range lines {
		key, _, _ := strings.Cut(line, ":")
		settings[key] = lookupLine(t, line, key)
	}
	want := map[string]string{}
	if domain.CatchAll != "" {
		want["catch_all"] = domain.CatchAll
	}
	if domain.MaxKB > 0 {
		want["max_kb"] = fmt.Sprint(domain.MaxKB)
	}
	if pattern := blockedPattern(domain.BlockedWords, domain.IsAdultFilterOn); pattern != "" {
		want["blocked"] = pattern
	}
	if !reflect.DeepEqual(settings, want) {
		t.Errorf("settings read back as %q, want %q", settings, want)
	}
}

func TestNamesPasswdAndLockedReadBackToTheValuesThatWentIn(t *testing.T) {
	values := values{random: rand.New(rand.NewPCG(11, 2026))}
	for range propertyRounds {
		username := values.username(t)
		domain := values.domain(t)
		nameLine := NameLine{Name: values.domain(t), Username: username, Domain: domain, Address: values.ipv4Address(t), IsSuspended: values.random.IntN(2) == 0}
		names := NamesFile([]NameLine{nameLine})
		pairs := extracted(t, lookupLine(t, strings.TrimSuffix(string(names), "\n"), nameLine.Name))
		wantPairs := map[string]string{"user": username, "domain": domain, "address": nameLine.Address, "suspended": map[bool]string{true: "yes", false: "no"}[nameLine.IsSuspended]}
		if !reflect.DeepEqual(pairs, wantPairs) {
			t.Errorf("the line of %+v reads back as %q", nameLine, pairs)
		}
		if parsed, err := ParseNames(names); err != nil || !reflect.DeepEqual(parsed, []NameLine{nameLine}) {
			t.Errorf("ParseNames = %+v, %v; want %+v", parsed, err, nameLine)
		}

		name := values.name(t, username)
		uid := uint32(1000 + values.random.IntN(59001))
		lines := []PasswdLine{
			{SignInName: username, Hash: values.hash(), Uid: uid, Gid: uid, Folder: mailrules.MainMailboxFolder(username)},
			{SignInName: mailrules.SignInName(name, domain), Hash: values.hash(), Uid: uid, Gid: uid, Folder: mailrules.MailboxFolder(username, domain, name), QuotaMB: values.random.IntN(mailrules.MaxMailboxMB + 1)},
		}
		passwd := PasswdFile(lines)
		for index, line := range linesOf(t, File{Name: "passwd", Content: passwd}) {
			if fields := strings.Split(line, ":"); len(fields) != passwdFields || fields[0] != lines[index].SignInName {
				t.Errorf("the passwd line %q does not have its %d fields with the sign-in name first", line, passwdFields)
			}
		}
		if parsed, err := ParsePasswd(passwd); err != nil || !reflect.DeepEqual(parsed, lines) {
			t.Errorf("ParsePasswd = %+v, %v; want %+v", parsed, err, lines)
		}
		locked := []string{lines[0].SignInName, lines[1].SignInName}
		if parsed, err := ParseLocked(LockedFile(locked)); err != nil || !reflect.DeepEqual(parsed, locked) {
			t.Errorf("ParseLocked = %q, %v; want %q", parsed, err, locked)
		}
	}
}
