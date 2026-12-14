package backupfile

import (
	"encoding/json/v2"
	"errors"
	"slices"
	"testing"
)

func TestAManifestReadsBack(t *testing.T) {
	written := Manifest{
		Version: ManifestVersion, Made: testMoment, Username: testUser,
		Parts: []string{PartPOPAccounts, PartDatabases}, Domains: []string{testDomain},
		Mailboxes: map[string][]Mailbox{testDomain: {{Name: "info", Size: "250"}}},
		Databases: []Database{{Name: "alice_site", Users: []string{"alice_web"}}},
	}
	encoded, err := json.Marshal(written)
	if err != nil {
		t.Fatal(err)
	}
	read, err := ReadManifest(encoded, testUser)
	if err != nil {
		t.Fatal(err)
	}
	if !read.Made.Equal(written.Made) || read.Mailboxes[testDomain][0] != written.Mailboxes[testDomain][0] || read.Databases[0].Users[0] != "alice_web" {
		t.Errorf("read %+v, wrote %+v", read, written)
	}
}

// Rule: a manifest is JSON without unknown, repeated or case-variant members, of version 1;
// anything else is no backup made by this panel.
func TestAManifestIsReadStrictly(t *testing.T) {
	refused := map[string]string{
		"unknown member":      `{"version":1,"username":"alice","password":"x"}`,
		"repeated member":     `{"version":1,"username":"alice","username":"alice"}`,
		"case-variant member": `{"version":1,"Username":"alice"}`,
		"repeated domain":     `{"version":1,"username":"alice","subdomains":{"example.com":[],"example.com":[]}}`,
		"unknown row member":  `{"version":1,"username":"alice","mailboxes":{"example.com":[{"name":"info","password":"x"}]}}`,
		"version 2":           `{"version":2,"username":"alice"}`,
		"no version":          `{"username":"alice"}`,
		"no JSON":             `version: 1`,
	}
	for about, encoded := range refused {
		if _, err := ReadManifest([]byte(encoded), testUser); err != ErrNotBackup {
			t.Errorf("%s: got %v, want ErrNotBackup", about, err)
		}
	}
}

// Rule: a manifest made for another account is refused with its name.
func TestAManifestOfAnotherAccountIsRefused(t *testing.T) {
	_, err := ReadManifest([]byte(`{"version":1,"username":"bob"}`), testUser)
	var foreign ForeignBackupError
	if !errors.As(err, &foreign) || err.Error() != "This backup was made for the account bob." {
		t.Errorf("got %v", err)
	}
}

// Rule: the parts a manifest names are shown in the drawn order, and a name that is none of the
// ten is ignored.
func TestKnownPartsKeepTheDrawnOrder(t *testing.T) {
	manifest := Manifest{Parts: []string{PartDatabases, "passwords", PartDomainsDirectory, PartFTPSettings}}
	want := []string{PartDomainsDirectory, PartFTPSettings, PartDatabases}
	if got := manifest.KnownParts(); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if IsPart("passwords") || !IsPart(PartEmailSettings) {
		t.Error("IsPart does not know the ten parts")
	}
}
