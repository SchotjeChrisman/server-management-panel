package accountwork

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"syscall"

	"serverpanel/internal/rootapi"
)

// The folders of a domain's anonymous FTP, inside the home.
const (
	domainsFolder       = "domains"
	anonymousFTPFolder  = "public_ftp"
	anonymousUploadName = "incoming"
)

// htmlTemplate is what "HTML template" puts into a new file.
const htmlTemplate = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title></title>
</head>
<body>
</body>
</html>
`

func makeFolder(home *os.Root, fields rootapi.EntryFields) error {
	return makeNewFolder(home, path.Join(fields.Folder, fields.Name))
}

// makeNewFolder makes a folder of mode 0755, whatever the umask is; a name that exists, a link
// included, is refused.
func makeNewFolder(home *os.Root, name string) error {
	if err := home.Mkdir(name, newFolderMode); err != nil {
		return err
	}
	return home.Chmod(name, newFolderMode)
}

// makeFile makes a file of mode 0644, whatever the umask is; a name that exists, a link included,
// is refused.
func makeFile(home *os.Root, fields rootapi.MakeFileFields) error {
	file, err := home.OpenFile(path.Join(fields.Folder, fields.Name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, newFileMode)
	if err != nil {
		return err
	}
	content := ""
	if fields.Template {
		content = htmlTemplate
	}
	_, err = file.WriteString(content)
	return errors.Join(err, file.Chmod(newFileMode), file.Close())
}

// renameEntry gives an entry a new name in the same folder. Without Overwrite a new name that
// exists is refused. With it a file replaces a file; a folder never replaces a file nor a file a
// folder, and a folder replaces only an empty folder.
func renameEntry(home *os.Root, fields rootapi.RenameFields) error {
	source := path.Join(fields.Folder, fields.Name)
	target := path.Join(fields.Folder, fields.NewName)
	sourceInfo, err := home.Lstat(source)
	if err != nil {
		return err
	}
	targetInfo, err := home.Lstat(target)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case !fields.Overwrite:
		return codeError(rootapi.CodeExists)
	case sourceInfo.IsDir() && !targetInfo.IsDir():
		return codeError(rootapi.CodeNotFolder)
	case !sourceInfo.IsDir() && targetInfo.IsDir():
		return codeError(rootapi.CodeNotFile)
	case sourceInfo.IsDir() && source == target:
		return nil
	case sourceInfo.IsDir():
		// os.Root renames over no folder at all, where Linux takes an empty one: so it goes first.
		if err := removeEmptyOnly(home, target); err != nil {
			return err
		}
	}
	return home.Rename(source, target)
}

// removeEmptyOnly removes a folder that is empty and refuses one that is not.
func removeEmptyOnly(home *os.Root, folder string) error {
	err := home.Remove(folder)
	// Linux answers a folder that is not empty with either of the two.
	if errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST) {
		return codeError(rootapi.CodeNotEmpty)
	}
	return err
}

// removeEmptyFolder removes a folder that is empty. One that is not empty or not there is fine;
// anything that is no folder is left.
func removeEmptyFolder(home *os.Root, fields rootapi.PathFields) error {
	info, err := home.Lstat(fields.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return codeError(rootapi.CodeNotFolder)
	}
	err = home.Remove(fields.Path)
	if errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST) || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// makeAnonymousFolders makes the domain's public_ftp and, with upload, incoming in it. A folder
// that is there is fine; anything else there refuses.
func makeAnonymousFolders(home *os.Root, fields rootapi.AnonymousFoldersFields) error {
	ftpFolder := path.Join(domainsFolder, fields.Domain, anonymousFTPFolder)
	if err := makeFolderIfMissing(home, ftpFolder); err != nil {
		return err
	}
	if !fields.Upload {
		return nil
	}
	return makeFolderIfMissing(home, path.Join(ftpFolder, anonymousUploadName))
}

func makeFolderIfMissing(home *os.Root, name string) error {
	err := makeNewFolder(home, name)
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := home.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return codeError(rootapi.CodeNotFolder)
	}
	return nil
}
