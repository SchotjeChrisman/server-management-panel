package perlmodules

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// writeFiles makes the files of a tree under root, by their path inside it.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func listed(t *testing.T, list *List) []string {
	t.Helper()
	modules, err := list.Modules()
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, module := range modules {
		lines = append(lines, module.Name+" "+module.Version)
	}
	return lines
}

func wantListed(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("the modules are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Rule: the version of a module is what the first line of the form "$VERSION = <number or
// quoted text>" holds within the first 65536 bytes of its file, and nothing where no line does.
func TestVersionsInTheFormsPerlFilesUse(t *testing.T) {
	versions := []struct {
		module  string
		content string
		want    string
	}{
		{"SingleQuoted", "package SingleQuoted;\nuse strict;\nour $VERSION = '0.000162';\n1;\n", "0.000162"},
		{"DoubleQuoted", "our $VERSION = \"3.15\";\n", "3.15"},
		{"Number", "our $VERSION = 2.57;\n", "2.57"},
		{"WithoutOur", "use vars qw($VERSION);\n$VERSION = '2.212';\n", "2.212"},
		{"WithPackage", "$WithPackage::VERSION = '2.59';\n", "2.59"},
		{"Deep::Package", "$Deep::Package::VERSION = 1.5;\n", "1.5"},
		{"Underscore", "our $VERSION = '5.01_02';\n", "5.01_02"},
		{"Dotted", "our $VERSION = 'v1.2.3';\n", "v1.2.3"},
		{"BareDotted", "our $VERSION = v1.2.3;\n", "v1.2.3"},
		{"Aligned", "our   $VERSION\t=   '1.14' ; # VERSION\n", "1.14"},
		{"OnOneLine", "package OnOneLine; our $VERSION = '1.31'; use strict;\n", "1.31"},
		{"FirstOfTwo", "our $VERSION = '1.0';\nour $VERSION = '2.0';\n", "1.0"},
		{"EvalAfterwards", "our $VERSION = '1.302199';\n$VERSION = eval $VERSION;\n", "1.302199"},
		{"WorkedOutFirst", "our $VERSION = sprintf('%d', 7);\n$VERSION = '7.70';\n", "7.70"},
		{"CommentFirst", "# our $VERSION = '0.1';\n  # $VERSION = '0.2';\nour $VERSION = '0.3'; # $VERSION = '0.4'\n", "0.3"},
		{"OtherVariable", "our $XS_VERSION = '9.9';\nmy $version = '8.8';\n", ""},
		{"FromAnotherModule", "our $VERSION = $Other::VERSION;\n", ""},
		{"Compared", "die if $VERSION == 1.2;\ndie unless $VERSION =~ /1/;\n", ""},
		{"Declared", "our $VERSION = version->declare('v1.2.3');\n", ""},
		{"InThePackageLine", "package InThePackageLine 1.23;\n", ""},
		{"Markup", "our $VERSION = '<b>1</b>';\n", ""},
		{"Interpolated", "our $VERSION = \"1.$minor\";\n", ""},
		{"TooLong", "our $VERSION = '" + strings.Repeat("1", 33) + "';\n", ""},
		{"Empty", "", ""},
		{"WithinTheBeginning", strings.Repeat("#", 65536-len("\nour $VERSION = '6.78'")) + "\nour $VERSION = '6.78';\n", "6.78"},
		{"BehindTheBeginning", strings.Repeat("#", 65536-len("\nour $VERSION = '6.78")) + "\nour $VERSION = '6.78';\n", ""},
	}
	folder := t.TempDir()
	var want []string
	for _, version := range versions {
		writeFiles(t, folder, map[string]string{strings.ReplaceAll(version.module, "::", "/") + ".pm": version.content})
		want = append(want, version.module+" "+version.want)
	}
	slices.Sort(want)
	wantListed(t, listed(t, New([]string{folder}, time.Now)), want...)
}

// Rule: the list holds every .pm file under the folders the patterns match, named by its path
// inside the folder with "::" for "/" and without ".pm". Links to folders are followed and each
// folder is read once. A name with the same version in two folders is listed once.
func TestModulesOfTheFoldersThePatternsMatch(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"share/perl5/CGI.pm":                       "our $VERSION = '4.67';",
		"share/perl5/DBD/mysql.pm":                 "our $VERSION = '5.011';",
		"share/perl5/DBD/mysql/GetInfo.pm":         "1;",
		"share/perl5/DBD/notes.txt":                "our $VERSION = '1';",
		"share/perl5/CGI.pm.orig":                  "our $VERSION = '1';",
		"share/perl/5.40.1/Digest/MD5.pm":          "our $VERSION = '2.59';",
		"share/perl/5.40.1/strict.pm":              "our $VERSION = '1.13';",
		"share/perl/README":                        "no folder",
		"lib/x86_64-linux-gnu/perl-base/Carp.pm":   "our $VERSION = '1.54';",
		"lib/x86_64-linux-gnu/perl-base/CGI.pm":    "our $VERSION = '4.54';",
		"lib/x86_64-linux-gnu/perl-base/strict.pm": "our $VERSION = '1.13';",
		"lib/aarch64-linux-gnu/perl-base/Arm.pm":   "our $VERSION = '0.1';",
		"elsewhere/perl/Hidden.pm":                 "our $VERSION = '9';",
		"lib/x86_64-linux-gnu/other/NotPerl.pm":    "our $VERSION = '9';",
	})
	// Ubuntu has /usr/share/perl/5.40 as a link to 5.40.1: both match the pattern.
	if err := os.Symlink("5.40.1", filepath.Join(root, "share/perl/5.40")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("gone", filepath.Join(root, "share/perl/5.38")); err != nil {
		t.Fatal(err)
	}
	// A link to a module file is no module file of this folder.
	if err := os.Symlink(filepath.Join(root, "elsewhere/perl/Hidden.pm"), filepath.Join(root, "share/perl5/Linked.pm")); err != nil {
		t.Fatal(err)
	}
	patterns := []string{
		filepath.Join(root, "share/perl5"),
		filepath.Join(root, "share/perl/*"),
		filepath.Join(root, "lib/*/perl-base"),
		filepath.Join(root, "local/lib/site_perl"), // matches nothing
	}
	wantListed(t, listed(t, New(patterns, time.Now)),
		"Arm 0.1", "CGI 4.54", "CGI 4.67", "Carp 1.54", "DBD::mysql 5.011", "DBD::mysql::GetInfo ", "Digest::MD5 2.59", "strict 1.13")
}

// Rule: the list is kept for 10 minutes; after that the folders are read again.
func TestListIsKeptForTenMinutes(t *testing.T) {
	folder := t.TempDir()
	writeFiles(t, folder, map[string]string{"First.pm": "our $VERSION = '1';"})
	now := time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC)
	list := New([]string{folder}, func() time.Time { return now })
	wantListed(t, listed(t, list), "First 1")

	writeFiles(t, folder, map[string]string{"Second.pm": "our $VERSION = '2';"})
	now = now.Add(10*time.Minute - time.Second)
	wantListed(t, listed(t, list), "First 1")
	now = now.Add(time.Second)
	wantListed(t, listed(t, list), "First 1", "Second 2")
}

// The patterns are Perl's own list on Ubuntu 26.04, so on a machine that has Perl they find
// the modules every Perl brings.
func TestLibraryFoldersOfThisMachine(t *testing.T) {
	if _, err := os.Stat("/usr/share/perl5"); err != nil {
		t.Skip("this machine has no /usr/share/perl5")
	}
	modules, err := New(LibraryFolders, time.Now).Modules()
	if err != nil {
		t.Fatal(err)
	}
	position := slices.IndexFunc(modules, func(module Module) bool { return module.Name == "strict" })
	if position < 0 || modules[position].Version == "" {
		t.Errorf("the %d modules of this machine do not hold strict with its version", len(modules))
	}
}
