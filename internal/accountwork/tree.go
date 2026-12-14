package accountwork

import (
	"context"
	"io/fs"
	"os"
	"path"

	"serverpanel/internal/rootapi"
)

// writableFolderMode is what every folder of a tree gets before the tree is removed: nothing can
// be removed from a folder its owner may not write, and some programs leave such folders.
const writableFolderMode fs.FileMode = 0o700

// walkTree calls visit for everything inside a folder, each folder before what it holds, so that
// visit can make a folder readable before it is read. It follows no link. It reads a folder through
// the os.Root itself rather than its fs.FS, which refuses names that are not UTF-8.
func walkTree(ctx context.Context, home *os.Root, folder string, visit func(name string, entry fs.DirEntry) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	opened, err := home.Open(folder)
	if err != nil {
		return err
	}
	entries, err := opened.ReadDir(-1)
	opened.Close()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := path.Join(folder, entry.Name())
		if err := visit(name, entry); err != nil {
			return err
		}
		if !entry.IsDir() {
			continue
		}
		if err := walkTree(ctx, home, name, visit); err != nil {
			return err
		}
	}
	return nil
}

// removeTree removes a folder with everything in it, whatever names and modes it holds.
func removeTree(ctx context.Context, home *os.Root, folder string) error {
	if err := home.Chmod(folder, writableFolderMode); err != nil {
		return err
	}
	err := walkTree(ctx, home, folder, func(name string, entry fs.DirEntry) error {
		if !entry.IsDir() {
			return nil
		}
		return home.Chmod(name, writableFolderMode)
	})
	if err != nil {
		return err
	}
	return home.RemoveAll(folder)
}

// checkIsFolder refuses a destination that is not a folder. A link that stays in the home is
// followed to its folder.
func checkIsFolder(home *os.Root, name string) error {
	info, err := home.Stat(pathOrHome(name))
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return codeError(rootapi.CodeNotFolder)
	}
	return nil
}
