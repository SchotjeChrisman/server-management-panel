package databases

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/dbrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds what Create new database (108) does. The rows are written marked not finished
// before the root service is asked, so a create that stops halfway leaves a database that says
// so and can only be deleted.

var (
	errDatabaseTaken = &accounts.FieldError{Field: FieldName, Message: "This account has a database of that name already."}
	errUserTaken     = &accounts.FieldError{Field: FieldUser, Message: "This account has a database user of that name already."}
	errAtTheCap      = &accounts.FieldError{Message: fmt.Sprintf("This account has %d databases, the most the panel allows.", dbrules.MaxDatabasesPerAccount)}
)

// notFinishedLeft is what the page adds when a create that failed could not be undone.
const notFinishedLeft = " The database is listed as not finished: delete it."

// Typed is a new database with its first user as the form of Create new database carries it:
// each name without the account's prefix, which the panel puts in front.
type Typed struct {
	Name     string
	User     string
	Password string
}

// Create makes a database with its first user for the account and returns the database's whole
// name. When the root service answers that it changed nothing the rows are removed again. When it
// failed or gave no answer the database is removed by name, and only when that works too are the
// rows removed; otherwise they stay not finished.
func (service *Service) Create(ctx context.Context, owner accounts.Account, typed Typed, watcher steps.Watcher) (string, error) {
	database, user, err := checkTyped(owner.Username, typed)
	if err != nil {
		return "", err
	}
	return database.String(), service.runJob(ctx, owner, func(ctx context.Context) error {
		if err := service.checkRoomFor(ctx, owner, database.String(), user.String()); err != nil {
			return err
		}
		if err := service.insertNotFinished(ctx, owner.Username, database.String(), user.String()); err != nil {
			return err
		}
		fields := rootapi.DatabaseUserFields{Username: owner.Username, Database: database.String(), User: user.String(), Password: typed.Password}
		create := steps.Step{Phrase: "Create database " + database.String() + " with user " + user.String(), Run: func(ctx context.Context) ([]string, error) {
			return service.rootService.CreateDatabase(ctx, fields)
		}}
		err := run(ctx, watcher, database.String(), create)
		if err == nil {
			return service.markFinished(ctx, database.String())
		}
		if hasChangedNothing(err) {
			return errors.Join(refusalForPage(err), service.removeDatabase(ctx, database.String()))
		}
		undoStep := service.removeDatabaseStep(owner.Username, database.String(), []string{user.String()})
		return undo(ctx, watcher, database.String(), undoStep, err, notFinishedLeft)
	})
}

// checkTyped puts the account's prefix in front of each typed name and checks both names and the
// password by their rules.
func checkTyped(username string, typed Typed) (dbrules.DatabaseName, dbrules.UserName, error) {
	prefix, err := dbrules.Prefix(username)
	if err != nil {
		return dbrules.DatabaseName{}, dbrules.UserName{}, err
	}
	database, err := dbrules.CheckDatabaseName(username, prefix+typed.Name)
	if err != nil {
		return dbrules.DatabaseName{}, dbrules.UserName{}, refusedAt(FieldName, err)
	}
	user, err := checkTypedUser(username, TypedUser{User: typed.User, Password: typed.Password})
	if err != nil {
		return dbrules.DatabaseName{}, dbrules.UserName{}, err
	}
	return database, user, nil
}

// checkTypedUser puts the account's prefix in front of the typed user name and checks the name
// and the password by their rules.
func checkTypedUser(username string, typed TypedUser) (dbrules.UserName, error) {
	prefix, err := dbrules.Prefix(username)
	if err != nil {
		return dbrules.UserName{}, err
	}
	user, err := dbrules.CheckUserName(username, prefix+typed.User)
	if err != nil {
		return dbrules.UserName{}, refusedAt(FieldUser, err)
	}
	if err := dbrules.CheckPassword(typed.Password); err != nil {
		return dbrules.UserName{}, refusedAt(FieldPassword, err)
	}
	return user, nil
}

// checkRoomFor refuses a database or user name the account has already, and a database beyond
// the package limits or the cap.
func (service *Service) checkRoomFor(ctx context.Context, owner accounts.Account, database, user string) error {
	isTaken, err := service.hasRow(ctx, databasesTable, database)
	if err != nil {
		return err
	}
	if isTaken {
		return errDatabaseTaken
	}
	isTaken, err = service.hasRow(ctx, usersTable, user)
	if err != nil {
		return err
	}
	if isTaken {
		return errUserTaken
	}
	if err := service.checkWithinLimits(ctx, owner); err != nil {
		return err
	}
	own, err := service.Count(ctx, owner.Username)
	if err != nil {
		return err
	}
	if own >= dbrules.MaxDatabasesPerAccount {
		return errAtTheCap
	}
	return nil
}

// hasChangedNothing says whether a step ended with an answer that nothing was changed: an admin
// stopped the job before it, or the root service refused it with one of the codes that say so.
// A code the panel does not know may have changed something, as rootapi.CodeFailed may.
func hasChangedNothing(err error) bool {
	return errors.Is(err, steps.ErrStopped) || slices.Contains(codesOfNothingChanged, refusalCode(err))
}

var codesOfNothingChanged = []string{
	rootapi.CodeInvalid, rootapi.CodeExists, rootapi.CodeMissing, rootapi.CodeTooMany, rootapi.CodeNotPanelMade, rootapi.CodeUnreachable,
}

// refusalForPage is how a job whose step changed nothing ends: as a refusal to show above the
// form when the person can do something about it, else as the failed job it is.
func refusalForPage(err error) error {
	switch refusalCode(err) {
	case rootapi.CodeExists, rootapi.CodeTooMany:
		return &accounts.FieldError{Message: sentenceFor(refusalCode(err))}
	}
	return err
}

// undo takes back a create that failed or got no answer, by name, as a job of its own under
// subject. created is how the create ended, which the page is told; when the undo fails too it is
// also told left, which says what is left not finished.
func undo(ctx context.Context, watcher steps.Watcher, subject string, undoStep steps.Step, created error, left string) error {
	undoErr := run(ctx, watcher, subject, undoStep)
	if undoErr == nil {
		return created
	}
	var failed *sites.FailedError
	if errors.As(created, &failed) {
		failed.Reason += left
	}
	return errors.Join(created, undoErr)
}

func refusedAt(field string, err error) error {
	return &accounts.FieldError{Field: field, Message: err.Error()}
}
