package rootservice

import (
	"encoding/json/jsontext"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

// The stand-in machine of these tests: the fake system for users, programs and account work, and
// a temporary folder in place of / with the folders the install step and Ubuntu's packages make.

const (
	alice       = "alice1"
	bob         = "bob12"
	aliceDomain = "example.org"
	bobDomain   = "bob.example"
	address     = "203.0.113.10"
)

// twoAccounts returns a system with the accounts alice1 and bob12 as create_user makes them.
func twoAccounts() *fakeSystem {
	return &fakeSystem{groupsOf: map[string][]string{
		alice: {alice, rootapi.AccountsGroup},
		bob:   {bob, rootapi.AccountsGroup},
	}}
}

func newFileRoot(t *testing.T) string {
	t.Helper()
	fileRoot := t.TempDir()
	folders := []string{
		sitesAvailableFolder, sitesEnabledFolder, poolsFolder, recordsFolder, passwordsFolder, siteLogsFolder,
		filepath.Dir(logRotationFile), homeFolders, zonesFolder,
	}
	for _, folder := range folders {
		if err := os.MkdirAll(fileRoot+folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return fileRoot
}

func newJob(t *testing.T, system System) *job {
	t.Helper()
	return &job{system: system, fileRoot: newFileRoot(t), panelMail: &panelMailCount{}}
}

// ask runs one operation as a request of the web part and fails the test when it is refused.
func ask(t *testing.T, job *job, operation rootapi.Operation, fields any) jsontext.Value {
	t.Helper()
	result, err := operate(job, requestFor(t, operation, fields))
	if err != nil {
		t.Fatalf("%s: got error %v, want none", operation, err)
	}
	return result
}

// refused runs one operation and returns the error it was refused with.
func refused(t *testing.T, job *job, operation rootapi.Operation, fields any) error {
	t.Helper()
	_, err := operate(job, requestFor(t, operation, fields))
	if err == nil {
		t.Fatalf("%s: got no error, want one", operation)
	}
	return err
}

// filesOf returns every file, folder and link under the stand-in /, with what files hold and
// where links lead, so a test can tell whether an operation touched anything.
func filesOf(t *testing.T, job *job) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(job.fileRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path, job.fileRoot)
		switch {
		case entry.IsDir():
			files[name] = "folder"
		case entry.Type() == fs.ModeSymlink:
			target, err := os.Readlink(path)
			files[name] = "link to " + target
			return err
		default:
			content, err := os.ReadFile(path)
			files[name] = "file: " + string(content)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// aliceSite is a request for the plainest site there is.
func aliceSite() rootapi.SiteFields {
	return rootapi.SiteFields{Username: alice, Domain: aliceDomain, Address: address, Certificate: rootapi.CertificateServer}
}

func alicePool() rootapi.PHPPoolFields {
	return rootapi.PHPPoolFields{Username: alice, Domain: aliceDomain, MemoryMB: 256, UploadMB: 64, RunSeconds: 60, OPcache: true}
}
