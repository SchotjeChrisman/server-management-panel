package databases

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/dbrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// This file holds the users of a database of an account and what Create new database user (110)
// does. As for a database, the row is written not finished before the root service is asked.

var (
	errDatabaseNotFinished = &accounts.FieldError{Message: "This database is not finished, so it takes no users. Delete it and create it again."}
	errUsersAtTheCap       = &accounts.FieldError{Message: fmt.Sprintf("This database has %d users, the most the panel allows.", dbrules.MaxUsersPerDatabase)}
)

// userNotFinishedLeft is what the page adds when a user whose create failed could not be removed.
const userNotFinishedLeft = " The user is listed as not finished: delete it."

// TypedUser is a new database user as the form of Create new database user carries it: the name
// without the account's prefix, which the panel puts in front.
type TypedUser struct {
	User     string
	Password string
}

// UsersOf returns the user rows of a database of the account, by name. A name that is not one of
// the account's databases is not allowed, the same as a name nobody has.
func (service *Service) UsersOf(ctx context.Context, owner accounts.Account, database string) ([]User, error) {
	if _, err := service.ownDatabase(ctx, owner, database); err != nil {
		return nil, err
	}
	return service.usersOf(ctx, database)
}

// FinishedUser returns the user of that name of a database of the account. Any other name is not
// allowed, and so is a user that is not finished: such a user can only be deleted.
func (service *Service) FinishedUser(ctx context.Context, owner accounts.Account, database, name string) (User, error) {
	users, err := service.UsersOf(ctx, owner, database)
	if err != nil {
		return User{}, err
	}
	position := slices.IndexFunc(users, func(user User) bool { return user.Name == name && !user.NotFinished })
	if position < 0 {
		return User{}, accounts.ErrNotAllowed
	}
	return users[position], nil
}

// ownDatabase returns the database of the account of that name; any other name is not allowed.
func (service *Service) ownDatabase(ctx context.Context, owner accounts.Account, name string) (Database, error) {
	named, err := service.Named(ctx, owner, []string{name})
	if err != nil {
		return Database{}, err
	}
	return named[0], nil
}

// CreateUser makes a user with every right on a database of the account and returns the user's
// whole name. When the root service answers that it changed nothing the row is removed again.
// When it failed or gave no answer the user is removed by name, and only when that works too is
// the row removed; otherwise it stays not finished.
func (service *Service) CreateUser(ctx context.Context, owner accounts.Account, database string, typed TypedUser, watcher steps.Watcher) (string, error) {
	user, err := checkTypedUser(owner.Username, typed)
	if err != nil {
		return "", err
	}
	return user.String(), service.runJob(ctx, owner, func(ctx context.Context) error {
		if err := service.checkRoomForUser(ctx, owner, database, user.String()); err != nil {
			return err
		}
		if err := service.insertUserNotFinished(ctx, database, user.String()); err != nil {
			return err
		}
		fields := rootapi.DatabaseUserFields{Username: owner.Username, Database: database, User: user.String(), Password: typed.Password}
		create := steps.Step{Phrase: "Create database user " + user.String() + " on " + database, Run: func(ctx context.Context) ([]string, error) {
			return service.rootService.CreateDatabaseUser(ctx, fields)
		}}
		err := run(ctx, watcher, user.String(), create)
		if err == nil {
			return service.markUserFinished(ctx, user.String())
		}
		if hasChangedNothing(err) {
			return errors.Join(refusalForPage(err), service.removeUsers(ctx, []string{user.String()}))
		}
		undoStep := service.removeUsersStep(owner.Username, []string{user.String()})
		return undo(ctx, watcher, user.String(), undoStep, err, userNotFinishedLeft)
	})
}

// checkRoomForUser refuses a user name the account has already in any of its databases, a
// database that is not finished, and a user beyond the cap of the database.
func (service *Service) checkRoomForUser(ctx context.Context, owner accounts.Account, databaseName, user string) error {
	database, err := service.ownDatabase(ctx, owner, databaseName)
	if err != nil {
		return err
	}
	isTaken, err := service.hasRow(ctx, usersTable, user)
	if err != nil {
		return err
	}
	if isTaken {
		return errUserTaken
	}
	if database.NotFinished {
		return errDatabaseNotFinished
	}
	if database.Users >= dbrules.MaxUsersPerDatabase {
		return errUsersAtTheCap
	}
	return nil
}

// removeUsersStep has the root service remove users of the account and end their connections,
// and then removes their rows.
func (service *Service) removeUsersStep(username string, users []string) steps.Step {
	phrase := "Remove database user " + users[0]
	if len(users) > 1 {
		phrase = "Remove database users " + strings.Join(users, ", ")
	}
	fields := rootapi.DatabaseUsersFields{Username: username, Users: users}
	return steps.Step{Phrase: phrase, Run: func(ctx context.Context) ([]string, error) {
		output, err := service.rootService.RemoveDatabaseUsers(ctx, fields)
		if err != nil {
			return output, err
		}
		return output, service.removeUsers(ctx, users)
	}}
}
