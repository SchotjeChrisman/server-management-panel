package backups

import (
	"cmp"
	"slices"
	"time"

	"serverpanel/internal/backuprules"
	"serverpanel/internal/files"
	"serverpanel/internal/rootapi"
)

// Backup is a file 111 lists.
type Backup struct {
	Name    string
	Size    int64
	Created time.Time
}

// Listed are the backups 111 shows of the folder of backups: its regular files whose names
// follow the file name rule and end in .tar.gz, the newest 200 by their moment of change. hasMore
// says the folder holds backups that are not shown.
func Listed(folder files.Folder) (shown []Backup, hasMore bool) {
	for _, entry := range folder.Entries {
		if entry.Kind == rootapi.KindFile && backuprules.IsBackupFileName(entry.Name) {
			shown = append(shown, Backup{Name: entry.Name, Size: entry.Size, Created: time.Unix(entry.ModifiedUnix, 0)})
		}
	}
	slices.SortFunc(shown, func(first, second Backup) int {
		return cmp.Or(second.Created.Compare(first.Created), cmp.Compare(first.Name, second.Name))
	})
	if len(shown) > backuprules.MaxListedBackups {
		return shown[:backuprules.MaxListedBackups], true
	}
	return shown, folder.IsCut
}
