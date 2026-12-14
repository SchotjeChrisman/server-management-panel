package rootservice

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"strconv"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// An error page of the account's own is the file <code>.shtml in the domain's public_html.
const (
	errorPageSuffix = ".shtml"
	// newFileSuffix ends the name a file is written under before it takes the place of the old one.
	newFileSuffix = ".new"
)

func errorPageFile(domain string, code int) string {
	return publicFolderOf(domain) + "/" + strconv.Itoa(code) + errorPageSuffix
}

func readErrorPages(home *os.Root, domain string) (rootapi.ErrorPages, error) {
	pages := rootapi.ErrorPages{Codes: []int{}}
	for _, code := range siterules.ErrorPageCodes() {
		info, err := home.Lstat(errorPageFile(domain, code))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return pages, err
		}
		if info.Mode().IsRegular() {
			pages.Codes = append(pages.Codes, code)
		}
	}
	return pages, nil
}

// readErrorPage returns the text of a page that could have been saved on the panel's page, and
// says of anything else that is there that it cannot be edited.
func readErrorPage(home *os.Root, domain string, code int) (rootapi.ErrorPage, error) {
	name := errorPageFile(domain, code)
	info, err := home.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return rootapi.ErrorPage{}, nil
	}
	if err != nil {
		return rootapi.ErrorPage{}, err
	}
	notEditable := rootapi.ErrorPage{Exists: true}
	// Anything else is not read: a pipe would never end, a link could lead anywhere.
	if !info.Mode().IsRegular() {
		return notEditable, nil
	}
	file, err := home.Open(name)
	if err != nil {
		return rootapi.ErrorPage{}, err
	}
	defer file.Close()
	// No more is read than a page can have and one byte, which fails the rule below.
	text, err := io.ReadAll(io.LimitReader(file, siterules.MaxErrorPageBytes+1))
	if err != nil {
		return rootapi.ErrorPage{}, err
	}
	if siterules.CheckErrorPageText(string(text)) != nil {
		return notEditable, nil
	}
	return rootapi.ErrorPage{Exists: true, IsEditable: true, Text: string(text)}, nil
}

// writeErrorPage writes the text as a new file and renames it over the old one, so the site never
// shows half a page, and a link that stands where the page goes is replaced and not followed.
func writeErrorPage(home *os.Root, domain string, code int, text string) error {
	name := errorPageFile(domain, code)
	newName := name + newFileSuffix
	// What an earlier write left, or what the account put there: O_EXCL below follows no link.
	if err := home.Remove(newName); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := createFile(home, newName, text, siteFileMode); err != nil {
		return errors.Join(err, home.Remove(newName))
	}
	return home.Rename(newName, name)
}

func removeErrorPage(home *os.Root, domain string, code int) error {
	err := home.Remove(errorPageFile(domain, code))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
