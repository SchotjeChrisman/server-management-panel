package backuprules

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// Rule: a storage's user is 1 to 32 of a-z, 0-9, '_', '.' and '-', beginning with a letter, a
// digit or '_'.
func TestStorageUser(t *testing.T) {
	for _, user := range []string{"u123456", "_backup", "9lives", "a.b-c_d", strings.Repeat("a", 32)} {
		if err := CheckStorageUser(user); err != nil {
			t.Errorf("%q is refused: %v", user, err)
		}
	}
	for _, user := range []string{"", strings.Repeat("a", 33), "-u", ".u", "a..b/", "../x", "a b", "Alice", "a'b", "a\nb", "a\tb", "ü"} {
		if CheckStorageUser(user) != ErrNoStorageUser {
			t.Errorf("%q is taken", user)
		}
	}
}

// Rule: a storage's folder is 1 to 8 names of A-Z, a-z, 0-9, '.', '_' and '-' joined by '/', with
// or without a '/' in front, no name '.' or '..' or beginning with '-', at most 200 bytes; and
// each of its levels is made in turn.
func TestStorageFolder(t *testing.T) {
	cases := map[string][]string{
		"backups":                      {"backups"},
		"/srv/backups":                 {"/srv", "/srv/backups"},
		"a/B/c.d/e_f/g-h/i/j/k":        {"a", "a/B", "a/B/c.d", "a/B/c.d/e_f", "a/B/c.d/e_f/g-h", "a/B/c.d/e_f/g-h/i", "a/B/c.d/e_f/g-h/i/j", "a/B/c.d/e_f/g-h/i/j/k"},
		".hidden/x":                    {".hidden", ".hidden/x"},
		strings.Repeat("a", 200):       {strings.Repeat("a", 200)},
		"/" + strings.Repeat("a", 199): {"/" + strings.Repeat("a", 199)},
	}
	for folder, want := range cases {
		levels, err := StorageFolderLevels(folder)
		if err != nil || !slices.Equal(levels, want) {
			t.Errorf("%q gives %q, %v; want %q", folder, levels, err, want)
		}
	}
	refused := []string{
		"", "/", "a/", "a//b", "..", "a/../b", "./a", "a/.", "-a", "a/-b", "a b", "a'b", `a"b`, "a\nb", "a\x00b", "a*b", "a~b",
		"a/b/c/d/e/f/g/h/i", strings.Repeat("a", 201), "/" + strings.Repeat("a", 200),
	}
	for _, folder := range refused {
		if _, err := StorageFolderLevels(folder); err != ErrNoStorageFolder {
			t.Errorf("%q is taken", folder)
		}
	}
}

// Rule: a run is named by its start in UTC as YYYYMMDD-HHMMSS, and only a name of that form is a
// run.
func TestRunName(t *testing.T) {
	started := time.Date(2026, time.December, 12, 4, 5, 6, 0, time.FixedZone("server", 2*60*60))
	if got := RunName(started); got != "20261212-020506" {
		t.Errorf("the run is named %q", got)
	}
	if !IsRun("20261212-020506") {
		t.Error("a run's name is not taken")
	}
	for _, run := range []string{"", "20261212020506", "2026-12-12-020506", "20261312-020506", "20261212-250506", "20261212-02050", "20261212-0205060", "../20261212", " 20261212-020506"} {
		if IsRun(run) {
			t.Errorf("%q is taken as a run", run)
		}
	}
	if got := StoredName("20261212-020506", "alice"); got != "20261212-020506-alice.tar.gz" {
		t.Errorf("the file at a storage is named %q", got)
	}
}
