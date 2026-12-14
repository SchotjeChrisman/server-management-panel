package rootservice

import (
	"cmp"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

const (
	// maxEntriesRead bounds how much of one folder a listing looks at, whatever an account put there.
	maxEntriesRead   = 1000
	maxFoldersListed = 200
)

// listFolders lists the folders in one folder of a domain's site: path is a folder under
// public_html, the empty path public_html itself. A link is no folder.
func listFolders(home *os.Root, domain, path string) (rootapi.FolderList, error) {
	list := rootapi.FolderList{Folders: []rootapi.Folder{}}
	name := publicFolderOf(domain)
	if path != "" {
		name += "/" + path
	}
	info, err := home.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
		return list, nil
	}
	if err != nil {
		return list, err
	}
	list.Exists = true
	entries, hasMore, err := readEntries(home, name)
	if err != nil {
		return list, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if !siterules.IsFolderName(entry.Name()) {
			list.Unprotectable++
			continue
		}
		entryInfo, err := entry.Info()
		// Removed since the folder was read.
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return list, err
		}
		list.Folders = append(list.Folders, rootapi.Folder{
			Name:         entry.Name(),
			Mode:         uint32(entryInfo.Mode().Perm()),
			ModifiedUnix: entryInfo.ModTime().Unix(),
		})
	}
	slices.SortFunc(list.Folders, func(one, other rootapi.Folder) int { return cmp.Compare(one.Name, other.Name) })
	list.IsCut = hasMore || len(list.Folders) > maxFoldersListed
	list.Folders = list.Folders[:min(len(list.Folders), maxFoldersListed)]
	return list, nil
}

// readEntries reads at most maxEntriesRead entries of a folder and says whether it holds more.
func readEntries(home *os.Root, name string) (entries []fs.DirEntry, hasMore bool, err error) {
	folder, err := home.Open(name)
	if err != nil {
		return nil, false, err
	}
	defer folder.Close()
	entries, err = folder.ReadDir(maxEntriesRead)
	if err != nil && err != io.EOF {
		return nil, false, err
	}
	if len(entries) < maxEntriesRead {
		return entries, false, nil
	}
	oneMore, err := folder.ReadDir(1)
	if err != nil && err != io.EOF {
		return nil, false, err
	}
	return entries, len(oneMore) > 0, nil
}
