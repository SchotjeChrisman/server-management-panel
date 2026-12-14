package sites

import (
	"context"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// FolderList is what one folder of a domain's site holds, as Find a directory shows it: the
// folders in it that can be protected, and how many more there are.
type FolderList = rootapi.FolderList

// Folder is one folder of a FolderList: its name, its permission bits and when it last changed.
type Folder = rootapi.Folder

// Folders lists the folders in one folder of a domain's site. path is a folder under the
// domain's public_html; empty: public_html itself. The root service reads it as the account,
// so a link an account made leads nowhere outside its home. Nothing is changed, so it does not
// wait for the job that runs.
func (service *Service) Folders(ctx context.Context, domain Domain, path string) (FolderList, error) {
	if err := siterules.CheckFolderPath(path); err != nil {
		return FolderList{}, refusedAt(FieldPath, err.Error())
	}
	list, err := service.rootService.ListFolders(ctx, rootapi.FolderFields{Username: domain.Username, Domain: domain.Name, Path: path})
	if err != nil {
		return FolderList{}, failedToAsk("list the folders in "+ShownFolder(domain.Name, path), err)
	}
	return list, nil
}

// CanBeProtected says whether a path is one a folder of a site can be found and protected
// under: a folder that lies deeper than the rule of the path allows cannot.
func CanBeProtected(path string) bool {
	return siterules.CheckFolderPath(path) == nil
}
