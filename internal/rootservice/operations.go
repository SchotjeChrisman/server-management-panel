package rootservice

import (
	"errors"

	"serverpanel/internal/rootapi"
)

const (
	useraddProgram = "/usr/sbin/useradd"
	userdelProgram = "/usr/sbin/userdel"
	noLoginShell   = "/usr/sbin/nologin"
	homeFolders    = "/home/"
)

// operate runs one request. Every check is done here again, whatever the web part checked,
// because the web part is the program an attacker reaches first.
func operate(system System, request rootapi.Request) error {
	switch request.Operation {
	case rootapi.CreateUser:
		return createUser(system, request.Username)
	case rootapi.DeleteUser:
		return deleteUser(system, request.Username)
	}
	return errors.New("unknown operation")
}

func createUser(system System, name string) error {
	if err := rootapi.ValidUsername(name); err != nil {
		return err
	}
	home := homeFolders + name
	if err := checkNameIsFree(system, name, home); err != nil {
		return err
	}
	return system.Run(useraddProgram,
		"--create-home", "--home-dir", home,
		"--shell", noLoginShell,
		"--user-group", "--groups", rootapi.AccountsGroup,
		"--", name)
}

func checkNameIsFree(system System, name, home string) error {
	userExists, err := system.UserExists(name)
	if err != nil {
		return err
	}
	if userExists {
		return errors.New("the system already has a user of that name")
	}
	groupExists, err := system.GroupExists(name)
	if err != nil {
		return err
	}
	if groupExists {
		return errors.New("the system already has a group of that name")
	}
	homeExists, err := system.PathExists(home)
	if err != nil {
		return err
	}
	if homeExists {
		return errors.New("the home folder of that name already exists")
	}
	return nil
}

func deleteUser(system System, name string) error {
	if err := rootapi.ValidUsername(name); err != nil {
		return err
	}
	userExists, err := system.UserExists(name)
	if err != nil {
		return err
	}
	// Nothing left to do counts as done, so a delete that stopped half-way can be asked for again.
	if !userExists {
		return nil
	}
	// Only create_user puts users into this group, so a user outside it was not made by the panel.
	isPanelAccount, err := system.UserInGroup(name, rootapi.AccountsGroup)
	if err != nil {
		return err
	}
	if !isPanelAccount {
		return errors.New("that system user was not made by the panel")
	}
	return system.Run(userdelProgram, "--remove", "--", name)
}
