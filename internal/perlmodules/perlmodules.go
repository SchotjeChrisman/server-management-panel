// Package perlmodules lists the Perl modules that are installed on the server, for the scripts
// an account runs through CGI. It reads the files of Perl's library folders itself and runs no
// program, and it uses nothing else of the panel.
package perlmodules

import (
	"cmp"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// LibraryFolders are the patterns that match the folders Perl looks for modules in: Perl 5.40's
// own list on Ubuntu 26.04, without /etc/perl.
var LibraryFolders = []string{
	"/usr/share/perl5",
	"/usr/share/perl/*",
	"/usr/lib/*/perl5/*",
	"/usr/lib/*/perl/*",
	"/usr/lib/*/perl-base",
	"/usr/local/share/perl/*",
	"/usr/local/lib/*/perl/*",
	"/usr/local/lib/site_perl",
}

// KeptFor is how long a list that was read is handed out again before the folders are read anew.
const KeptFor = 10 * time.Minute

// Module is one module file.
type Module struct {
	// Name is the file's path inside its library folder as Perl names it: "Digest::MD5" for
	// Digest/MD5.pm.
	Name string
	// Version is what the file says its version is; empty: it does not say so in a way this
	// package reads.
	Version string
}

// List is the list of installed modules, read from the folders when it is asked for and kept
// for a while: the folders hold thousands of files and change only when software is installed.
type List struct {
	patterns []string
	now      func() time.Time

	lock    sync.Mutex
	modules []Module
	// readAt is when modules was read; the zero time: never.
	readAt time.Time
}

// New returns the list of the modules in the folders that the patterns match. now is the clock
// that says how old a list is.
func New(patterns []string, now func() time.Time) *List {
	return &List{patterns: patterns, now: now}
}

// Modules returns every module file in the folders, by name, each name and version once. The
// caller must not change the list.
func (list *List) Modules() ([]Module, error) {
	list.lock.Lock()
	defer list.lock.Unlock()
	if !list.readAt.IsZero() && list.now().Sub(list.readAt) < KeptFor {
		return list.modules, nil
	}
	modules, err := readFolders(list.patterns)
	if err != nil {
		return nil, err
	}
	list.modules, list.readAt = modules, list.now()
	return modules, nil
}

// readFolders reads the modules of every folder a pattern matches. A link to a folder is
// followed, and a folder that is reached twice, as /usr/share/perl/5.40 and the 5.40.1 it
// leads to, is read once.
func readFolders(patterns []string) ([]Module, error) {
	var modules []Module
	isRead := map[string]bool{}
	for _, pattern := range patterns {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return nil, err
		}
		for _, match := range matches {
			// A pattern also matches what is no folder, such as a link that leads nowhere.
			if info, err := os.Stat(match); err != nil || !info.IsDir() {
				continue
			}
			folder, err := filepath.EvalSymlinks(match)
			if err != nil {
				return nil, err
			}
			if isRead[folder] {
				continue
			}
			isRead[folder] = true
			inFolder, err := modulesIn(folder)
			if err != nil {
				return nil, err
			}
			modules = append(modules, inFolder...)
		}
	}
	// A module that two folders hold with the same version is listed once.
	slices.SortFunc(modules, func(a, b Module) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Version, b.Version)) })
	return slices.Compact(modules), nil
}

const moduleSuffix = ".pm"

// modulesIn returns the module of every regular .pm file under a library folder.
func modulesIn(folder string) ([]Module, error) {
	var modules []Module
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), moduleSuffix) {
			return nil
		}
		inFolder, err := filepath.Rel(folder, path)
		if err != nil {
			return err
		}
		version, err := versionIn(path)
		if err != nil {
			return err
		}
		name := strings.ReplaceAll(strings.TrimSuffix(inFolder, moduleSuffix), string(filepath.Separator), "::")
		modules = append(modules, Module{Name: name, Version: version})
		return nil
	})
	return modules, err
}

// versionBytes is how much of the beginning of a file is looked at for its version.
const versionBytes = 65536

// versionLine is a line that sets the version of a module to a number or to a quoted text, as
// "our $VERSION = '1.23';", "$VERSION = 1.23;" and "$Digest::MD5::VERSION = "2.59";" do. A
// comment is none, and neither is a line that works the version out, such as
// "$VERSION = eval $VERSION;". A quoted text is taken only when it looks like a version, so
// that nothing else a file holds is ever shown as one.
var versionLine = regexp.MustCompile(`(?m)^[^#\n]*\$(?:\w+::)*VERSION[ \t]*=[ \t]*(?:'([\w.+-]{1,32})'|"([\w.+-]{1,32})"|(v?[0-9][0-9._]{0,31}))`)

// versionIn returns the version the first such line of a module file holds, or nothing.
func versionIn(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	beginning, err := io.ReadAll(io.LimitReader(file, versionBytes))
	if err != nil {
		return "", err
	}
	found := versionLine.FindSubmatch(beginning)
	if found == nil {
		return "", nil
	}
	// Exactly one of the three forms matched; the others are empty.
	return string(found[1]) + string(found[2]) + string(found[3]), nil
}
