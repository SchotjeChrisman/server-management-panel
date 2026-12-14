package sites

import (
	"context"
	"fmt"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
	"serverpanel/internal/steps"
)

// This file holds the protected folders of a domain: folders of its site that the web server
// opens only for a user with a password. The panel keeps the folder, its prompt and the names
// of its users. The passwords are with the root service alone, hashed, in one file per folder
// that is named by the folder's number.

// ProtectedFolder is a folder of a domain's site that asks for a password.
type ProtectedFolder struct {
	// Number names the folder's password file. It is never given to a second folder.
	Number int
	// Path is the folder under the domain's public_html; empty: public_html itself.
	Path string
	// Prompt is what the browser shows above the password box.
	Prompt string
	// Users are the names that have a password for the folder, by name. Without one the folder
	// lets nobody in.
	Users []string
}

// Protection is what Protect a directory asks for a folder.
type Protection struct {
	Path   string
	Prompt string
	// User is the user that is added or gets a new password, with that Password; empty: none.
	User     string
	Password string
}

// ShownFolder is a folder of a domain's site as the pages name it, from the account's home:
// "/domains/example.org/public_html/members".
func ShownFolder(domain, path string) string {
	shown := "/domains/" + domain + "/public_html"
	if path != "" {
		shown += "/" + path
	}
	return shown
}

// ProtectedFolders lists the protected folders of a domain by path, each with its users.
func (service *Service) ProtectedFolders(ctx context.Context, domain string) ([]ProtectedFolder, error) {
	// One row for each user of a folder, and one without a user for a folder that has none.
	const query = `SELECT protected_directories.number, path, prompt, name FROM protected_directories
		LEFT JOIN directory_users ON directory_users.number = protected_directories.number
		WHERE domain = ? ORDER BY path, name`
	rows, err := read(ctx, service.database, scanFolderWithUser, query, domain)
	if err != nil {
		return nil, err
	}
	var folders []ProtectedFolder
	for _, row := range rows {
		if len(folders) == 0 || folders[len(folders)-1].Number != row.folder.Number {
			folders = append(folders, row.folder)
		}
		if row.user.Valid {
			last := &folders[len(folders)-1]
			last.Users = append(last.Users, row.user.String)
		}
	}
	return folders, nil
}

// ProtectedFolder returns the protection of one folder of a domain, when it has one.
func (service *Service) ProtectedFolder(ctx context.Context, domain, path string) (folder ProtectedFolder, isProtected bool, err error) {
	folders, err := service.ProtectedFolders(ctx, domain)
	if err != nil {
		return ProtectedFolder{}, false, err
	}
	position := slices.IndexFunc(folders, func(folder ProtectedFolder) bool { return folder.Path == path })
	if position < 0 {
		return ProtectedFolder{}, false, nil
	}
	return folders[position], true, nil
}

// protectedToWrite returns the protected folders as the site of their domain is written with
// them: the users are in the password files, not in the site.
func protectedToWrite(folders []ProtectedFolder) []rootapi.ProtectedFolder {
	written := make([]rootapi.ProtectedFolder, len(folders))
	for position, folder := range folders {
		written[position] = rootapi.ProtectedFolder{Number: folder.Number, Path: folder.Path, Prompt: folder.Prompt}
	}
	return written
}

// Protect handles Save of Protect a directory with its tick set, for a folder of a finished
// domain of an account. The folder must be there as a folder. It gets the prompt, and the site
// is written again and loaded. With a user given, that user is then added to the folder or
// gets the new password; when that fails the protection stays and the user is as it was.
func (service *Service) Protect(ctx context.Context, owner accounts.Account, domain string, protection Protection, watcher steps.Watcher) error {
	return service.changeSite(ctx, owner, domain, watcher, func(ctx context.Context, domain Domain) (siteChange, error) {
		if err := checkProtection(protection); err != nil {
			return siteChange{}, err
		}
		change, err := service.promptChange(ctx, domain, protection)
		if err != nil {
			return siteChange{}, err
		}
		if err := service.checkFolderExists(ctx, domain, protection.Path); err != nil {
			return siteChange{}, err
		}
		if protection.User != "" {
			change.after = []step{service.setDirectoryUser(domain, protection)}
			change.afterFailed = " The folder is protected, but the user was not stored."
		}
		return change, nil
	})
}

// checkProtection says whether each value of a protection follows its rule. A user needs a
// password, and a password a user to be for.
func checkProtection(protection Protection) error {
	if err := siterules.CheckFolderPath(protection.Path); err != nil {
		return refusedAt(FieldPath, err.Error())
	}
	if err := siterules.CheckPrompt(protection.Prompt); err != nil {
		return refusedAt(FieldPrompt, err.Error())
	}
	if protection.User == "" {
		if protection.Password != "" {
			return refusedAt(FieldDirectoryUser, "Give the user this password is for.")
		}
		return nil
	}
	if err := siterules.CheckDirectoryUser(protection.User); err != nil {
		return refusedAt(FieldDirectoryUser, err.Error())
	}
	if err := siterules.CheckDirectoryPassword(protection.Password); err != nil {
		return refusedAt(FieldDirectoryPassword, err.Error())
	}
	return nil
}

// promptChange is the change of rows that gives a folder its prompt: a new row for a folder
// that was not protected, the new prompt for one that was. The caps leave room for the new
// folder, and for the user when the folder does not have it yet.
func (service *Service) promptChange(ctx context.Context, domain Domain, protection Protection) (siteChange, error) {
	folders, err := service.ProtectedFolders(ctx, domain.Name)
	if err != nil {
		return siteChange{}, err
	}
	position := slices.IndexFunc(folders, func(folder ProtectedFolder) bool { return folder.Path == protection.Path })
	if position < 0 {
		if len(folders) >= siterules.MaxProtectedFolders {
			return siteChange{}, refusedAt(FieldPath, fmt.Sprintf("A domain has at most %d protected folders.", siterules.MaxProtectedFolders))
		}
		return siteChange{
			write: []statement{insertProtectedFolder(domain.Name, protection.Path, protection.Prompt)},
			undo:  []statement{deleteProtectedFolder(domain.Name, protection.Path)},
		}, nil
	}
	existing := folders[position]
	isNewUser := protection.User != "" && !slices.Contains(existing.Users, protection.User)
	if isNewUser && len(existing.Users) >= siterules.MaxDirectoryUsers {
		return siteChange{}, refusedAt(FieldDirectoryUser, fmt.Sprintf("A protected folder has at most %d users.", siterules.MaxDirectoryUsers))
	}
	return siteChange{
		write: []statement{setPrompt(existing.Number, protection.Prompt)},
		undo:  []statement{setPrompt(existing.Number, existing.Prompt)},
	}, nil
}

// checkFolderExists asks the root service whether a folder of a domain's site is there, as a
// folder.
func (service *Service) checkFolderExists(ctx context.Context, domain Domain, path string) error {
	folder, err := service.Folders(ctx, domain, path)
	if err != nil {
		return err
	}
	if !folder.Exists {
		return refusedAt(FieldPath, "This folder does not exist.")
	}
	return nil
}

// setDirectoryUser is the step that gives a user of a protected folder its password. The user
// is listed once the root service has stored the password, so a name that is listed can always
// sign in. The folder's number is read when the step runs: a folder that was not protected
// before has one only then.
func (service *Service) setDirectoryUser(domain Domain, protection Protection) step {
	phrase := "Set the password of " + protection.User + " for " + ShownFolder(domain.Name, protection.Path)
	return operation(phrase, func(ctx context.Context) ([]string, error) {
		folder, isProtected, err := service.ProtectedFolder(ctx, domain.Name, protection.Path)
		if err != nil {
			return nil, err
		}
		if !isProtected {
			return nil, fmt.Errorf("the folder %s is not protected", ShownFolder(domain.Name, protection.Path))
		}
		output, err := service.rootService.SetDirectoryUser(ctx, rootapi.DirectoryUserFields{
			Username: domain.Username, Domain: domain.Name, Number: folder.Number, Name: protection.User, Password: protection.Password,
		})
		if err != nil {
			return output, err
		}
		return output, service.writeAll(ctx, []statement{insertDirectoryUser(folder.Number, protection.User)})
	})
}

// Unprotect handles Save of Protect a directory without its tick: the protection of the folder
// goes, with its users, and the site is written again and loaded. A folder that is not
// protected is not allowed.
func (service *Service) Unprotect(ctx context.Context, owner accounts.Account, domain, path string, watcher steps.Watcher) error {
	return service.changeSite(ctx, owner, domain, watcher, func(ctx context.Context, domain Domain) (siteChange, error) {
		folder, isProtected, err := service.ProtectedFolder(ctx, domain.Name, path)
		if err != nil {
			return siteChange{}, err
		}
		if !isProtected {
			return siteChange{}, accounts.ErrNotAllowed
		}
		undo := []statement{restoreProtectedFolder(domain.Name, folder)}
		for _, user := range folder.Users {
			undo = append(undo, insertDirectoryUser(folder.Number, user))
		}
		return siteChange{write: []statement{deleteProtectedFolder(domain.Name, path)}, undo: undo}, nil
	})
}

// DeleteDirectoryUsers handles "Delete selected" of Protect a directory: names are the ticked
// users of the protected folder at path. Each must be a user of that folder; one that is not
// refuses the whole request. The root service takes them out of the password file, and then
// they leave the list. The site is not written: it names the file, not the users.
func (service *Service) DeleteDirectoryUsers(ctx context.Context, owner accounts.Account, domain, path string, names []string, watcher steps.Watcher) error {
	ctx, onDomain, end, err := service.beginOn(ctx, owner, domain)
	if err != nil {
		return err
	}
	defer end()

	folder, isProtected, err := service.ProtectedFolder(ctx, onDomain.Name, path)
	if err != nil {
		return err
	}
	if !isProtected {
		return accounts.ErrNotAllowed
	}
	names = slices.Compact(slices.Sorted(slices.Values(names)))
	var unlist []statement
	for _, name := range names {
		if !slices.Contains(folder.Users, name) {
			return accounts.ErrNotAllowed
		}
		unlist = append(unlist, deleteDirectoryUser(folder.Number, name))
	}
	remove := operation("Remove users of "+ShownFolder(onDomain.Name, path), func(ctx context.Context) ([]string, error) {
		return service.rootService.RemoveDirectoryUsers(ctx, rootapi.DirectoryUsersFields{Username: onDomain.Username, Domain: onDomain.Name, Number: folder.Number, Names: names})
	})
	finish := func(ctx context.Context) error { return service.writeAll(ctx, unlist) }
	return run(ctx, watcher, onDomain.Name, finish, remove)
}
