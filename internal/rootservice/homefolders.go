package rootservice

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
)

// The folders of a domain, as paths inside the account's home folder.
const (
	domainsFolder  = "domains"
	publicFolder   = "public_html"
	cgiFolder      = "cgi-bin"
	tmpFolder      = "tmp"
	firstIndexFile = "index.html"
	// firstIndexLine is what a new site answers with until the account puts its own pages there.
	firstIndexLine = "This site is ready. Its pages go in the folder public_html.\n"

	siteFolderMode    fs.FileMode = 0o755
	privateFolderMode fs.FileMode = 0o700
	siteFileMode      fs.FileMode = 0o644
)

func domainFolder(domain string) string {
	return domainsFolder + "/" + domain
}

func publicFolderOf(domain string) string {
	return domainFolder(domain) + "/" + publicFolder
}

func subdomainFolder(domain, label string) string {
	return publicFolderOf(domain) + "/" + label
}

// sessionsFolder is where the PHP of one domain keeps its sessions. Each domain has its own:
// PHP clears a session folder by the lifetime of the pool that runs the clearing.
func sessionsFolder(domain string) string {
	return tmpFolder + "/" + domain
}

// makeSiteFolders makes the folders of a domain. When it fails it removes what it made, so the
// home is as it was.
func makeSiteFolders(home *os.Root, domain string) (err error) {
	var made []string
	defer func() {
		if err != nil {
			err = errors.Join(err, removeMade(home, made))
		}
	}()
	public := publicFolderOf(domain)
	folders := []struct {
		name string
		mode fs.FileMode
	}{
		{domainsFolder, siteFolderMode}, {domainFolder(domain), siteFolderMode}, {public, siteFolderMode},
		{public + "/" + cgiFolder, siteFolderMode}, {tmpFolder, privateFolderMode}, {sessionsFolder(domain), privateFolderMode},
	}
	for _, folder := range folders {
		isNew, err := makeFolder(home, folder.name, folder.mode)
		if err != nil {
			return err
		}
		if isNew {
			made = append(made, folder.name)
		}
	}
	// Only a folder that was made just now is known to be empty; an index page put into one
	// that was there could replace the account's own.
	if !slices.Contains(made, public) {
		return nil
	}
	return createFile(home, public+"/"+firstIndexFile, firstIndexLine, siteFileMode)
}

// removeMade removes the folders a failed makeSiteFolders made, the last made first.
func removeMade(home *os.Root, made []string) error {
	for _, folder := range slices.Backward(made) {
		if err := home.RemoveAll(folder); err != nil {
			return err
		}
	}
	return nil
}

// createFile makes a new file with exactly this mode. A name that is taken, by a link too, is
// an error: nothing is followed or overwritten.
func createFile(home *os.Root, name, content string, mode fs.FileMode) error {
	file, err := home.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = file.WriteString(content)
	// OpenFile takes the umask off the mode.
	return errors.Join(err, file.Chmod(mode), file.Close())
}

func makeSubdomainFolder(home *os.Root, domain, label string) error {
	_, err := makeFolder(home, subdomainFolder(domain, label), siteFolderMode)
	return err
}

// makeFolder makes one folder and says whether it did; when it fails, nothing new is left. A
// folder that is there already is left as it is; anything else of that name, a link included,
// is in the way.
func makeFolder(home *os.Root, name string, mode fs.FileMode) (isNew bool, err error) {
	err = home.Mkdir(name, mode)
	if err == nil {
		// Mkdir takes the umask off the mode.
		if err := home.Chmod(name, mode); err != nil {
			return false, errors.Join(err, home.Remove(name))
		}
		return true, nil
	}
	if !errors.Is(err, fs.ErrExist) {
		return false, err
	}
	info, err := home.Lstat(name)
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, fmt.Errorf("%s is there already and is not a folder", name)
	}
	return false, nil
}

// makeFTPFolder makes the folder of an FTP account with any folder above it that is missing, as
// the account may have renamed or removed public_html. A folder there already is used; anything
// else of that name, a link included, refuses the FTP account.
func makeFTPFolder(home *os.Root, name string) error {
	if err := home.MkdirAll(path.Dir(name), siteFolderMode); err != nil {
		return err
	}
	_, err := makeFolder(home, name, siteFolderMode)
	return err
}

func removeSiteFolders(home *os.Root, domain string) error {
	if err := removeTree(home, domainFolder(domain)); err != nil {
		return err
	}
	return removeTree(home, sessionsFolder(domain))
}

// removeTree removes a folder with everything in it; one that is not there is fine.
func removeTree(home *os.Root, name string) error {
	info, err := home.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		if err := makeFoldersWritable(home, name); err != nil {
			return err
		}
	}
	return home.RemoveAll(name)
}

// makeFoldersWritable gives every folder of a tree mode 0700. Nothing can be removed from a
// folder its owner may not write, and some programs leave such folders (mode 0500 or 0555), so
// without this the tree could never be removed as the account. fs.WalkDir hands a folder over
// before it reads it and follows no link inside the tree.
func makeFoldersWritable(home *os.Root, name string) error {
	return fs.WalkDir(home.FS(), name, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		return home.Chmod(path, privateFolderMode)
	})
}
