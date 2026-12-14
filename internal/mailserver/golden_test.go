package mailserver

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update", false, "write the golden files anew from what the package makes now")

// The golden files in testdata were read line by line against the plan when they were made; run
// the tests with -update only after a change of the plan, and read the difference again.
func checkGolden(t *testing.T, name string, content []byte) {
	t.Helper()
	golden := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != string(want) {
		t.Errorf("%s is not what the package makes now:\n%s", golden, content)
	}
}

const (
	hostname = "server.example.net"
	username = "alice1"
	domain   = "example.org"
	pointer  = "example.net"
	address  = "203.0.113.10"
	hash     = "$6$abcdefghIJKLMN./$0123456789./Az0123456789./Az0123456789./Az0123456789./Az0123456789./Az0123456789./Azxy"
)

// fullDomain has something in each of its six files.
func fullDomain() Domain {
	return Domain{
		Username:  username,
		Name:      domain,
		Mailboxes: []Mailbox{{Name: "info", QuotaMB: 500}, {Name: "sales.team", QuotaMB: 0}},
		Forwarders: []Forwarder{
			{Name: "orders", Destination: "anna@elsewhere.example,Bob.Smith+shop@other.example"},
			{Name: "gone", Destination: ":fail:"},
			{Name: "nobody", Destination: ":blackhole:"},
		},
		Autoresponders:   []Autoresponder{{Name: "info", CC: "boss@elsewhere.example"}, {Name: "away", CC: ""}},
		Vacations:        []Vacation{{Name: "info", Start: 1796000000, End: 1796600000}, {Name: username, Start: 1, End: 4294967295}},
		CatchAll:         "catch@elsewhere.example",
		MaxKB:            10240,
		BlockedAddresses: []string{"spammer@bad.example", "sales@worse.example"},
		BlockedDomains:   []string{"worst.example"},
		BlockedWords:     []string{"cheap pills", "casino"},
		IsAdultFilterOn:  true,
	}
}

func TestConfigurationsAgainstGoldenFiles(t *testing.T) {
	checkGolden(t, "exim4.conf", EximConfiguration(hostname))
	checkGolden(t, "dovecot.conf", DovecotConfiguration())
}

func TestTheHostnameIsTheOneValueOfEximsConfiguration(t *testing.T) {
	if count := strings.Count(eximTemplate, hostnamePlaceholder); count != 1 {
		t.Fatalf("the template names %s %d times, want once", hostnamePlaceholder, count)
	}
	configuration := string(EximConfiguration(hostname))
	if !strings.Contains(configuration, "\nprimary_hostname = "+hostname+"\n") {
		t.Error("the hostname is not Exim's primary_hostname")
	}
	if strings.Count(configuration, hostname) != 1 {
		t.Error("the hostname stands somewhere else too")
	}
}

func TestLookupFilesAgainstGoldenFiles(t *testing.T) {
	tests := []struct {
		folder string
		domain Domain
	}{
		{"full-domain", fullDomain()},
		{"empty-domain", Domain{Username: username, Name: domain}},
	}
	wantNames := []string{"mailboxes", "forwarders", "autoresponders", "vacations", "settings", "blocked_senders"}
	for _, test := range tests {
		t.Run(test.folder, func(t *testing.T) {
			files := LookupFiles(test.domain)
			if len(files) != len(wantNames) {
				t.Fatalf("got %d files, want the six", len(files))
			}
			for index, file := range files {
				if file.Name != wantNames[index] {
					t.Errorf("file %d is %q, want %q", index, file.Name, wantNames[index])
				}
				checkGolden(t, filepath.Join(test.folder, file.Name), file.Content)
			}
		})
	}
}

func TestADomainWithNothingInItHasFiveEmptyFiles(t *testing.T) {
	for _, file := range LookupFiles(Domain{Username: username, Name: domain}) {
		want := ""
		if file.Name == MailboxesFileName {
			want = "alice1: quota=0 dir=/home/alice1\n"
		}
		if string(file.Content) != want {
			t.Errorf("%s holds %q, want %q", file.Name, file.Content, want)
		}
	}
}

func TestNamesPasswdLockedKeptOutAndTextAgainstGoldenFiles(t *testing.T) {
	checkGolden(t, "names", NamesFile([]NameLine{
		{Name: domain, Username: username, Domain: domain, Address: address},
		{Name: pointer, Username: username, Domain: domain, Address: address},
		{Name: "bob.example", Username: "bob12", Domain: "bob.example", Address: "198.51.100.7", IsSuspended: true},
	}))
	checkGolden(t, "passwd", PasswdFile([]PasswdLine{
		{SignInName: username, Hash: hash, Uid: 1001, Gid: 1001, Folder: "/home/alice1"},
		{SignInName: "info@" + domain, Hash: hash, Uid: 1001, Gid: 1001, Folder: "/home/alice1/domains/example.org/mail/info", QuotaMB: 500},
	}))
	checkGolden(t, "locked", LockedFile([]string{"bob12", "info@bob.example"}))
	checkGolden(t, "kept_out", KeptOutFile([]KeptOutLine{{Uid: 1002, Username: "bob12"}, {Uid: 1005, Username: "carol1"}}))
	checkGolden(t, "held", HeldFile([]HeldAccount{{Uid: 1002, Username: "bob12"}, {Uid: 1005, Username: "carol1"}}))
	checkGolden(t, "autoresponder.txt", TextFile("Thank you for your message.\nWe answer within a day.\n\nThe team"))
}
