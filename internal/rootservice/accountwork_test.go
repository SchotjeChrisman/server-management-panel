package rootservice

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"serverpanel/internal/rootapi"
)

// The account work is done here for real, as whoever runs the tests, in a temporary folder that
// stands in for the account's home. The one piece of work that is never done here is ending the
// account's processes: it would end the tests and everything else their user runs.

func neverEndProcesses() error {
	return errors.New("a test must not end the processes of its own user")
}

// work does one task in the home folder and returns the result as the copy would answer it.
func work[Result any](t *testing.T, home string, task AccountTask) (Result, error) {
	t.Helper()
	var result Result
	task.Home = home
	answered, err := doAccountTask(task, neverEndProcesses)
	if err != nil || answered == nil {
		return result, err
	}
	return answered.(Result), nil
}

func mustWork(t *testing.T, home string, task AccountTask) {
	t.Helper()
	if _, err := work[any](t, home, task); err != nil {
		t.Fatalf("%s: got error %v, want none", task.Operation, err)
	}
}

func modeOf(t *testing.T, path string) fs.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode()
}

// treeOf names everything under a folder, without following links, so a test can tell whether
// work left it as it was.
func treeOf(t *testing.T, folder string) []string {
	t.Helper()
	var names []string
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		names = append(names, strings.TrimPrefix(path, folder))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func TestAccountWorkMakesTheFoldersOfASite(t *testing.T) {
	// The modes must not hang on the umask the root service happens to run with.
	previousUmask := syscall.Umask(0o077)
	defer syscall.Umask(previousUmask)
	home := t.TempDir()

	mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain})

	wantModes := map[string]fs.FileMode{
		"domains":                                 fs.ModeDir | 0o755,
		"domains/example.org":                     fs.ModeDir | 0o755,
		"domains/example.org/public_html":         fs.ModeDir | 0o755,
		"domains/example.org/public_html/cgi-bin": fs.ModeDir | 0o755,
		"tmp":             fs.ModeDir | 0o700,
		"tmp/example.org": fs.ModeDir | 0o700,
		"domains/example.org/public_html/index.html": 0o644,
	}
	for name, wantMode := range wantModes {
		if mode := modeOf(t, filepath.Join(home, name)); mode != wantMode {
			t.Errorf("%s has mode %v, want %v", name, mode, wantMode)
		}
	}
	if index := readFile(t, filepath.Join(home, "domains/example.org/public_html/index.html")); index != firstIndexLine {
		t.Errorf("the index page holds %q, want the one fixed line", index)
	}
}

func TestAccountWorkLeavesWhatASiteAlreadyHas(t *testing.T) {
	home := t.TempDir()
	public := filepath.Join(home, "domains/example.org/public_html")
	if err := os.MkdirAll(public, 0o711); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "tmp"), 0o750); err != nil {
		t.Fatal(err)
	}

	mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain})
	// A second domain of the account, and the first one asked for again.
	mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: "second.example"})
	mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain})

	if mode := modeOf(t, public); mode != fs.ModeDir|0o711 {
		t.Errorf("the public_html that was there has mode %v, want it left at 0711", mode)
	}
	if mode := modeOf(t, filepath.Join(home, "tmp")); mode != fs.ModeDir|0o750 {
		t.Errorf("the tmp that was there has mode %v, want it left at 0750", mode)
	}
	if _, err := os.Lstat(filepath.Join(public, "index.html")); err == nil {
		t.Error("an index page was put into a public_html that was there already")
	}
	if _, err := os.Lstat(filepath.Join(public, "cgi-bin")); err != nil {
		t.Errorf("cgi-bin was not made in the public_html that was there: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(home, "domains/second.example/public_html/index.html")); err != nil {
		t.Errorf("the second domain has no index page: %v", err)
	}
}

// What the account put where a folder goes, a link above all, is never followed.
func TestAccountWorkRefusesWhatStandsWhereAFolderGoes(t *testing.T) {
	outside := t.TempDir()
	tests := []struct {
		about   string
		prepare func(home string) error
		task    AccountTask
	}{
		{"a link named public_html that points outside the home", func(home string) error {
			return os.Symlink(outside, filepath.Join(home, "domains/example.org/public_html"))
		}, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain}},
		{"a link named public_html that points into the home", func(home string) error {
			return os.Symlink("../../tmp", filepath.Join(home, "domains/example.org/public_html"))
		}, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain}},
		{"a link named domains that points outside the home", func(home string) error {
			if err := os.RemoveAll(filepath.Join(home, "domains")); err != nil {
				return err
			}
			return os.Symlink(outside, filepath.Join(home, "domains"))
		}, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain}},
		{"a file named tmp", func(home string) error {
			return os.WriteFile(filepath.Join(home, "tmp"), nil, 0o644)
		}, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain}},
		{"a file named tmp/<domain>", func(home string) error {
			if err := os.Mkdir(filepath.Join(home, "tmp"), 0o700); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(home, "tmp", aliceDomain), nil, 0o644)
		}, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain}},
		{"a file where a subdomain's folder should be", func(home string) error {
			return os.WriteFile(filepath.Join(home, "domains/example.org/public_html/blog"), nil, 0o644)
		}, AccountTask{Operation: rootapi.MakeSubdomainFolder, Domain: aliceDomain, Label: "blog"}},
		{"a link to outside where a subdomain's folder should be", func(home string) error {
			return os.Symlink(outside, filepath.Join(home, "domains/example.org/public_html/blog"))
		}, AccountTask{Operation: rootapi.MakeSubdomainFolder, Domain: aliceDomain, Label: "blog"}},
		{"a subdomain of a domain that has no folders", func(home string) error {
			return os.RemoveAll(filepath.Join(home, "domains"))
		}, AccountTask{Operation: rootapi.MakeSubdomainFolder, Domain: aliceDomain, Label: "blog"}},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			home := t.TempDir()
			if err := os.MkdirAll(filepath.Join(home, "domains/example.org"), 0o755); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(test.about, "subdomain") {
				if err := os.Mkdir(filepath.Join(home, "domains/example.org/public_html"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := test.prepare(home); err != nil {
				t.Fatal(err)
			}
			before := treeOf(t, home)

			if _, err := work[any](t, home, test.task); err == nil {
				t.Error("got no error, want one")
			}
			if entries, _ := os.ReadDir(outside); len(entries) != 0 {
				t.Errorf("something was made outside the home: %v", entries)
			}
			if after := treeOf(t, home); !slices.Equal(after, before) {
				t.Errorf("the refused work left the home as %q, want it as it was: %q", after, before)
			}
		})
	}
}

func TestAccountWorkMakesASubdomainFolderOrUsesTheOneThatIsThere(t *testing.T) {
	home := t.TempDir()
	mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain})
	blog := filepath.Join(home, "domains/example.org/public_html/blog")

	mustWork(t, home, AccountTask{Operation: rootapi.MakeSubdomainFolder, Domain: aliceDomain, Label: "blog"})
	if mode := modeOf(t, blog); mode != fs.ModeDir|0o755 {
		t.Errorf("the subdomain's folder has mode %v, want 0755", mode)
	}
	writeFile(t, filepath.Join(blog, "index.html"), "the blog\n")

	mustWork(t, home, AccountTask{Operation: rootapi.MakeSubdomainFolder, Domain: aliceDomain, Label: "blog"})
	if page := readFile(t, filepath.Join(blog, "index.html")); page != "the blog\n" {
		t.Errorf("the folder that was there holds %q, want it as it was", page)
	}
}

func TestAccountWorkMakesTheFolderOfAnFTPAccountOrUsesTheOneThatIsThere(t *testing.T) {
	for _, folder := range []string{"domains/example.org/public_ftp", "domains/example.org/public_html/anna"} {
		t.Run(folder, func(t *testing.T) {
			home := t.TempDir()
			mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain})
			task := AccountTask{Operation: rootapi.SetFTPAccount, Path: folder}

			mustWork(t, home, task)
			if mode := modeOf(t, filepath.Join(home, folder)); mode != fs.ModeDir|0o755 {
				t.Errorf("the folder has mode %v, want 0755", mode)
			}
			writeFile(t, filepath.Join(home, folder, "kept"), "kept\n")

			mustWork(t, home, task)
			if kept := readFile(t, filepath.Join(home, folder, "kept")); kept != "kept\n" {
				t.Errorf("the folder that was there holds %q, want it as it was", kept)
			}
		})
	}
}

// The account may have renamed public_html in the file manager.
func TestAccountWorkMakesTheFoldersAboveAnFTPAccountsFolder(t *testing.T) {
	home := t.TempDir()

	mustWork(t, home, AccountTask{Operation: rootapi.SetFTPAccount, Path: "domains/example.org/public_html/anna"})

	if info, err := os.Lstat(filepath.Join(home, "domains/example.org/public_html/anna")); err != nil || !info.IsDir() {
		t.Errorf("the folder is not there: %v", err)
	}
}

func TestAccountWorkRefusesWhatStandsWhereAnFTPAccountsFolderGoes(t *testing.T) {
	outside := t.TempDir()
	tests := []struct {
		about   string
		prepare func(folder string) error
	}{
		{"a file", func(folder string) error { return os.WriteFile(folder, nil, 0o644) }},
		{"a link to a folder outside the home", func(folder string) error { return os.Symlink(outside, folder) }},
		{"a link to a folder inside the home", func(folder string) error { return os.Symlink("..", folder) }},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			home := t.TempDir()
			mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain})
			if err := test.prepare(filepath.Join(home, "domains/example.org/public_html/anna")); err != nil {
				t.Fatal(err)
			}
			before := treeOf(t, home)

			if _, err := work[any](t, home, AccountTask{Operation: rootapi.SetFTPAccount, Path: "domains/example.org/public_html/anna"}); err == nil {
				t.Error("got no error, want one")
			}
			if after := treeOf(t, home); !slices.Equal(after, before) {
				t.Errorf("the refused work left the home as %q, want it as it was: %q", after, before)
			}
			if entries, _ := os.ReadDir(outside); len(entries) != 0 {
				t.Errorf("something was made outside the home: %v", entries)
			}
		})
	}
}

// Folders without write permission are what some programs leave (Go's module cache, some
// installers); a delete that could not remove them would fail at every repeat.
func TestAccountWorkRemovesATreeWithFoldersThatCannotBeWritten(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "kept.txt"), "not the account's to remove\n")
	mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain})
	mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: "second.example"})
	site := filepath.Join(home, "domains/example.org")
	writeFile(t, filepath.Join(site, "public_html/vendor/cache/module/file.txt"), "x")
	writeFile(t, filepath.Join(site, "public_html/blog/locked/deeper/file.txt"), "x")
	writeFile(t, filepath.Join(home, "tmp/example.org/sess_1"), "x")
	if err := os.Symlink(outside, filepath.Join(site, "public_html/link-to-outside")); err != nil {
		t.Fatal(err)
	}
	for folder, mode := range map[string]fs.FileMode{
		"public_html/vendor/cache/module": 0o500,
		"public_html/vendor/cache":        0o555,
		"public_html/blog/locked/deeper":  0o000,
		"public_html/blog/locked":         0o500,
	} {
		if err := os.Chmod(filepath.Join(site, folder), mode); err != nil {
			t.Fatal(err)
		}
	}
	// So that the temporary folder can be cleared away when the test fails.
	t.Cleanup(func() {
		filepath.WalkDir(home, func(path string, entry fs.DirEntry, err error) error {
			if entry != nil && entry.IsDir() {
				os.Chmod(path, 0o700)
			}
			return nil
		})
	})
	if err := os.RemoveAll(filepath.Join(site, "public_html/vendor")); err == nil {
		t.Fatal("the tree could be removed as it is, so this test shows nothing")
	}

	mustWork(t, home, AccountTask{Operation: rootapi.RemoveSubdomainFolder, Domain: aliceDomain, Label: "blog"})
	if _, err := os.Lstat(filepath.Join(site, "public_html/blog")); err == nil {
		t.Error("the subdomain's folder is still there")
	}
	if _, err := os.Lstat(filepath.Join(site, "public_html/vendor")); err != nil {
		t.Error("removing the subdomain's folder took more than that folder")
	}

	mustWork(t, home, AccountTask{Operation: rootapi.RemoveSiteFolders, Domain: aliceDomain})
	for _, gone := range []string{"domains/example.org", "tmp/example.org"} {
		if _, err := os.Lstat(filepath.Join(home, gone)); err == nil {
			t.Errorf("%s is still there", gone)
		}
	}
	for _, kept := range []string{"domains/second.example/public_html/index.html", "tmp/second.example"} {
		if _, err := os.Lstat(filepath.Join(home, kept)); err != nil {
			t.Errorf("%s of the account's other domain is gone", kept)
		}
	}
	if _, err := os.Lstat(filepath.Join(outside, "kept.txt")); err != nil {
		t.Error("the removal followed a link out of the home folder")
	}

	// Removing what is not there is fine: a delete that stopped half-way is asked again.
	mustWork(t, home, AccountTask{Operation: rootapi.RemoveSiteFolders, Domain: aliceDomain})
	mustWork(t, home, AccountTask{Operation: rootapi.RemoveSubdomainFolder, Domain: aliceDomain, Label: "blog"})
}

func TestAccountWorkRemovesALinkAndNotWhatItPointsAt(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "kept.txt"), "x")
	mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain})
	blog := filepath.Join(home, "domains/example.org/public_html/blog")
	if err := os.Symlink(outside, blog); err != nil {
		t.Fatal(err)
	}

	mustWork(t, home, AccountTask{Operation: rootapi.RemoveSubdomainFolder, Domain: aliceDomain, Label: "blog"})

	if _, err := os.Lstat(blog); err == nil {
		t.Error("the link is still there")
	}
	if _, err := os.Lstat(filepath.Join(outside, "kept.txt")); err != nil {
		t.Error("what the link pointed at was removed")
	}
}

func TestAccountWorkWritesReadsAndRemovesAnErrorPage(t *testing.T) {
	previousUmask := syscall.Umask(0o077)
	defer syscall.Umask(previousUmask)
	home := t.TempDir()
	mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain})
	page := AccountTask{Domain: aliceDomain, Code: 404}
	file := filepath.Join(home, "domains/example.org/public_html/404.shtml")
	text := "<h1>Not here</h1>\n\t\"quoted\" & <!--#echo var=\"REQUEST_URI\" -->\n"

	page.Operation = rootapi.ReadErrorPage
	if read, err := work[rootapi.ErrorPage](t, home, page); err != nil || read != (rootapi.ErrorPage{}) {
		t.Errorf("read before any page was written: %+v, %v; want none", read, err)
	}

	page.Operation, page.Text = rootapi.WriteErrorPage, "a first text"
	mustWork(t, home, page)
	page.Text = text
	mustWork(t, home, page)
	if written := readFile(t, file); written != text {
		t.Errorf("the file holds %q, want %q", written, text)
	}
	if mode := modeOf(t, file); mode != 0o644 {
		t.Errorf("the file has mode %v, want 0644", mode)
	}
	if entries, _ := os.ReadDir(filepath.Dir(file)); len(entries) != 3 {
		t.Errorf("public_html holds %v, want cgi-bin, the index page and the error page", entries)
	}

	page.Operation, page.Text = rootapi.ReadErrorPage, ""
	want := rootapi.ErrorPage{Exists: true, IsEditable: true, Text: text}
	if read, err := work[rootapi.ErrorPage](t, home, page); err != nil || read != want {
		t.Errorf("read %+v, %v; want %+v", read, err, want)
	}
	pages, err := work[rootapi.ErrorPages](t, home, AccountTask{Operation: rootapi.ReadErrorPages, Domain: aliceDomain})
	if err != nil || !slices.Equal(pages.Codes, []int{404}) {
		t.Errorf("the pages of the account's own: %v, %v; want 404 alone", pages.Codes, err)
	}

	page.Operation = rootapi.RemoveErrorPage
	mustWork(t, home, page)
	mustWork(t, home, page)
	if _, err := os.Lstat(file); err == nil {
		t.Error("the page is still there after it was removed")
	}
}

// A file that was not made on the page is told apart, never followed and never shown.
func TestAccountWorkWithAnErrorPageThatWasNotMadeOnThePage(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	tests := []struct {
		about   string
		prepare func(file string) error
		// isOwnPage: whether the site shows it, which a regular file does whatever it holds.
		isOwnPage bool
	}{
		{"a link to a file outside the home", func(file string) error { return os.Symlink(secret, file) }, false},
		{"a link to a file inside the home", func(file string) error { return os.Symlink("index.html", file) }, false},
		{"a folder", func(file string) error { return os.Mkdir(file, 0o755) }, false},
		{"a named pipe, which a read would wait on for ever", func(file string) error { return syscall.Mkfifo(file, 0o644) }, false},
		{"a file one byte too large", func(file string) error {
			return os.WriteFile(file, bytes.Repeat([]byte("x"), 16385), 0o644)
		}, true},
		{"a file that is not UTF-8", func(file string) error { return os.WriteFile(file, []byte("caf\xe9\n"), 0o644) }, true},
		{"a file with carriage returns", func(file string) error { return os.WriteFile(file, []byte("a\r\nb\r\n"), 0o644) }, true},
		{"an empty file", func(file string) error { return os.WriteFile(file, nil, 0o644) }, true},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			writeFile(t, secret, "another account's secret\n")
			home := t.TempDir()
			mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain})
			file := filepath.Join(home, "domains/example.org/public_html/500.shtml")
			if err := test.prepare(file); err != nil {
				t.Fatal(err)
			}
			page := AccountTask{Operation: rootapi.ReadErrorPage, Domain: aliceDomain, Code: 500}

			read, err := work[rootapi.ErrorPage](t, home, page)
			if want := (rootapi.ErrorPage{Exists: true}); err != nil || read != want {
				t.Errorf("read %+v, %v; want a page that is there and cannot be edited, without its text", read, err)
			}
			pages, err := work[rootapi.ErrorPages](t, home, AccountTask{Operation: rootapi.ReadErrorPages, Domain: aliceDomain})
			if err != nil || slices.Contains(pages.Codes, 500) != test.isOwnPage {
				t.Errorf("the pages of the account's own: %v, %v; want 500 among them: %v", pages.Codes, err, test.isOwnPage)
			}

			// Saving replaces what is there. A folder cannot be replaced by a file, and says so.
			page.Operation, page.Text = rootapi.WriteErrorPage, "our own page\n"
			_, err = work[any](t, home, page)
			if test.about == "a folder" {
				if err == nil {
					t.Error("a page was written over a folder")
				}
				return
			}
			if err != nil {
				t.Fatalf("write: got error %v, want none", err)
			}
			if mode := modeOf(t, file); !mode.IsRegular() {
				t.Errorf("after the save the page has mode %v, want a regular file", mode)
			}
			if written := readFile(t, file); written != "our own page\n" {
				t.Errorf("the file holds %q", written)
			}
			if kept := readFile(t, secret); kept != "another account's secret\n" {
				t.Errorf("the file the link pointed at now holds %q", kept)
			}
		})
	}
}

// The name the new page is written under before it takes the old one's place is the account's
// to put a link at.
func TestAccountWorkWritesAnErrorPageOverALinkAtItsNewName(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	writeFile(t, secret, "another account's secret\n")
	home := t.TempDir()
	mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain})
	public := filepath.Join(home, "domains/example.org/public_html")
	if err := os.Symlink(secret, filepath.Join(public, "404.shtml.new")); err != nil {
		t.Fatal(err)
	}

	mustWork(t, home, AccountTask{Operation: rootapi.WriteErrorPage, Domain: aliceDomain, Code: 404, Text: "our own page\n"})

	if written := readFile(t, filepath.Join(public, "404.shtml")); written != "our own page\n" {
		t.Errorf("the page holds %q", written)
	}
	if kept := readFile(t, secret); kept != "another account's secret\n" {
		t.Errorf("the file the link pointed at now holds %q", kept)
	}
}

func TestAccountWorkListsTheFoldersOfAFolder(t *testing.T) {
	home := t.TempDir()
	mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain})
	public := filepath.Join(home, "domains/example.org/public_html")
	for name, mode := range map[string]fs.FileMode{"members/area": 0o755, "members/_private": 0o700, "members/Zebra": 0o711} {
		if err := os.MkdirAll(filepath.Join(public, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(public, name), mode); err != nil {
			t.Fatal(err)
		}
	}
	// Names the panel cannot protect, and things that are no folders.
	for _, name := range []string{"with space", "caf\xe9", "<script>alert(1)<|script>", "a\nb", "-rf\"", strings.Repeat("n", 65)} {
		if err := os.Mkdir(filepath.Join(public, "members", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(public, "members/a-file"), "")
	if err := os.Symlink("area", filepath.Join(public, "members/a-link")); err != nil {
		t.Fatal(err)
	}

	list, err := work[rootapi.FolderList](t, home, AccountTask{Operation: rootapi.ListFolders, Domain: aliceDomain, Path: "members"})
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, folder := range list.Folders {
		listed = append(listed, fmt.Sprintf("%s %o", folder.Name, folder.Mode))
		if folder.ModifiedUnix == 0 {
			t.Errorf("%s has no date", folder.Name)
		}
	}
	if want := []string{"Zebra 711", "_private 700", "area 755"}; !slices.Equal(listed, want) {
		t.Errorf("listed %q, want %q", listed, want)
	}
	if !list.Exists || list.Unprotectable != 6 || list.IsCut {
		t.Errorf("exists %v, unprotectable %d, cut %v; want true, 6, false", list.Exists, list.Unprotectable, list.IsCut)
	}

	top, err := work[rootapi.FolderList](t, home, AccountTask{Operation: rootapi.ListFolders, Domain: aliceDomain})
	if err != nil || len(top.Folders) != 2 || top.Folders[0].Name != "cgi-bin" || top.Folders[1].Name != "members" {
		t.Errorf("the empty path lists %+v, %v; want the folders of public_html", top.Folders, err)
	}
}

func TestAccountWorkListsAFolderThatIsNotThereAsSuch(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(outside, "inside-the-other-home"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWork(t, home, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: aliceDomain})
	public := filepath.Join(home, "domains/example.org/public_html")
	writeFile(t, filepath.Join(public, "a-file"), "")
	if err := os.Symlink(outside, filepath.Join(public, "a-link")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"missing", "a-file", "a-link", "a-link/inside-the-other-home", "missing/deeper"} {
		list, err := work[rootapi.FolderList](t, home, AccountTask{Operation: rootapi.ListFolders, Domain: aliceDomain, Path: path})
		if path == "a-link/inside-the-other-home" {
			// The way there leaves the home folder, which the copy cannot.
			if err == nil {
				t.Errorf("%s: got %+v, want an error", path, list)
			}
			continue
		}
		if err != nil || list.Exists || len(list.Folders) != 0 {
			t.Errorf("%s: got %+v, %v; want a folder that does not exist", path, list, err)
		}
	}
}

func TestAccountWorkReadsNoMoreThanAThousandEntries(t *testing.T) {
	makeFolders := func(t *testing.T, folder string, count int) {
		t.Helper()
		for number := range count {
			if err := os.MkdirAll(filepath.Join(folder, fmt.Sprintf("folder-%04d", number)), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	tests := []struct {
		entries    int
		wantListed int
		wantCut    bool
	}{
		{200, 200, false},
		{201, 200, true},
		{1000, 200, true},
		{1001, 200, true},
	}
	for _, test := range tests {
		t.Run(fmt.Sprintf("%d folders", test.entries), func(t *testing.T) {
			home := t.TempDir()
			makeFolders(t, filepath.Join(home, "domains/example.org/public_html/many"), test.entries)

			list, err := work[rootapi.FolderList](t, home, AccountTask{Operation: rootapi.ListFolders, Domain: aliceDomain, Path: "many"})
			if err != nil || len(list.Folders) != test.wantListed || list.IsCut != test.wantCut {
				t.Errorf("listed %d folders, cut %v, %v; want %d, cut %v", len(list.Folders), list.IsCut, err, test.wantListed, test.wantCut)
			}
			if !slices.IsSortedFunc(list.Folders, func(one, other rootapi.Folder) int { return strings.Compare(one.Name, other.Name) }) {
				t.Error("the folders are not listed by name")
			}
		})
	}

	// 1000 files and one folder more: the folder may lie beyond what is read, and the list says so.
	home := t.TempDir()
	many := filepath.Join(home, "domains/example.org/public_html/many")
	makeFolders(t, many, 1)
	for number := range 1000 {
		writeFile(t, filepath.Join(many, fmt.Sprintf("file-%04d", number)), "")
	}
	list, err := work[rootapi.FolderList](t, home, AccountTask{Operation: rootapi.ListFolders, Domain: aliceDomain, Path: "many"})
	if err != nil || !list.IsCut || len(list.Folders) > 1 {
		t.Errorf("1001 entries: listed %d folders, cut %v, %v; want at most the one folder and cut", len(list.Folders), list.IsCut, err)
	}
}

// taskLine is a task as the root service hands it to the copy.
func taskLine(t *testing.T, task AccountTask) *bytes.Buffer {
	t.Helper()
	line, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewBuffer(append(line, '\n'))
}

func TestTheCopyDoesNothingAsAnyoneButTheAccountOfItsTask(t *testing.T) {
	tests := []struct {
		about   string
		ownUid  int
		taskUid uint32
	}{
		{"another uid than the copy runs as", 1001, 1002},
		{"root, for a task that names an account", 0, 1001},
		{"root, for a task that names root", 0, 0},
	}
	for _, test := range tests {
		for _, operation := range []rootapi.Operation{rootapi.MakeSiteFolders, rootapi.DeleteUser, rootapi.EndAccountProcesses} {
			t.Run(test.about+", "+string(operation), func(t *testing.T) {
				home := t.TempDir()
				hasEndedProcesses := false
				task := AccountTask{Uid: test.taskUid, Home: home, Operation: operation, Domain: aliceDomain}
				var answer bytes.Buffer

				err := runAccountWork(taskLine(t, task), &answer, test.ownUid, func() error {
					hasEndedProcesses = true
					return nil
				})
				if err != nil || !strings.HasPrefix(answer.String(), `{"error":"account work `) {
					t.Errorf("answered %q, %v; want the refusal", answer.String(), err)
				}
				if hasEndedProcesses {
					t.Error("the copy sent the signal")
				}
				if entries, _ := os.ReadDir(home); len(entries) != 0 {
					t.Errorf("the copy made %v in the home", entries)
				}
			})
		}
	}
}

func TestTheCopyAnswersOneLine(t *testing.T) {
	home := t.TempDir()
	ownUid := 1001
	var hasEndedProcesses bool
	endProcesses := func() error {
		hasEndedProcesses = true
		return nil
	}
	tests := []struct {
		about      string
		input      *bytes.Buffer
		wantAnswer string
	}{
		{"work that changes", taskLine(t, AccountTask{Uid: 1001, Home: home, Operation: rootapi.MakeSiteFolders, Domain: aliceDomain}), `{}`},
		{"work that reads", taskLine(t, AccountTask{Uid: 1001, Home: home, Operation: rootapi.ReadErrorPages, Domain: aliceDomain}), `{"result":{"codes":[]}}`},
		{"work that fails", taskLine(t, AccountTask{Uid: 1001, Home: home, Operation: rootapi.MakeSubdomainFolder, Domain: "missing.example", Label: "blog"}), `{"error":"mkdirat domains/missing.example/public_html/blog: no such file or directory"}`},
		{"work it does not know", taskLine(t, AccountTask{Uid: 1001, Home: home, Operation: rootapi.WriteSite}), `{"error":"unknown account work"}`},
		{"the processes of the account", taskLine(t, AccountTask{Uid: 1001, Home: "/nonexistent", Operation: rootapi.DeleteUser}), `{}`},
		{"the processes of a kept-out account", taskLine(t, AccountTask{Uid: 1001, Home: "/nonexistent", Operation: rootapi.EndAccountProcesses}), `{}`},
		{"no task", bytes.NewBufferString(""), `{"error":"no task: EOF"}`},
		{"a task with a member it does not know", bytes.NewBufferString(`{"uid":1001,"shell":"x"}` + "\n"), ""},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			var answer bytes.Buffer
			if err := runAccountWork(test.input, &answer, ownUid, endProcesses); err != nil {
				t.Fatal(err)
			}
			if strings.Count(answer.String(), "\n") != 1 || !strings.HasSuffix(answer.String(), "\n") {
				t.Errorf("answered %q, want one line", answer.String())
			}
			if test.wantAnswer != "" && answer.String() != test.wantAnswer+"\n" {
				t.Errorf("answered %q, want %q", answer.String(), test.wantAnswer)
			}
			if test.wantAnswer == "" && !strings.Contains(answer.String(), "task is not valid") {
				t.Errorf("answered %q, want the refusal of the task", answer.String())
			}
		})
	}
	if !hasEndedProcesses {
		t.Error("the task of delete_user did not send the signal")
	}
	if _, err := os.Lstat(filepath.Join(home, "domains/example.org/public_html/cgi-bin")); err != nil {
		t.Errorf("the folders were not made: %v", err)
	}
}
