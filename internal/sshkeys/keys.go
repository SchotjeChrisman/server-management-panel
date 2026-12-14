package sshkeys

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// The fields of Add key, as accounts.FieldError.Field carries them. The current password is
// accounts.FieldCurrentPassword.
const (
	FieldName  = "name"
	FieldKey   = "key"
	FieldLogin = "login"
)

var errNoSuchLogin = &accounts.FieldError{Field: FieldLogin, Message: "Choose root or an account with shell access."}

// Key is a stored key: the login it logs in as, its name and the key itself.
type Key struct {
	Number int64
	Login  string
	Name   string
	carerules.PublicKey
	Added time.Time
}

// TypedKey is what Add key posts: the name, the pasted key line, and the login.
type TypedKey struct {
	Name  string
	Line  string
	Login string
}

// AddKeyPhrase and DeleteKeyPhrase are what Activity calls a change of the keys, after its
// subject, the key's name and its login: "Add the SSH key Chris, laptop for root".
func AddKeyPhrase(subject string) string {
	return "Add the SSH key " + subject
}

func DeleteKeyPhrase(subject string) string {
	return "Delete the SSH key " + subject
}

func subjectOf(name, login string) string {
	return name + " for " + login
}

// AddKey gives a login one more key, as one job that writes the login's key file whole. It is
// refused when a field breaks its rule, when the login is neither root nor an account with shell
// access, when the login holds as many keys as it may, and when it has the key already.
func (service *Service) AddKey(ctx context.Context, typed TypedKey, watcher steps.Watcher) error {
	if err := carerules.CheckKeyName(typed.Name); err != nil {
		return &accounts.FieldError{Field: FieldName, Message: err.Error()}
	}
	key, err := carerules.ParseKeyLine(typed.Line)
	if err != nil {
		return &accounts.FieldError{Field: FieldKey, Message: err.Error()}
	}
	return service.alone(ctx, func(ctx context.Context) error {
		hasShellAccess, err := service.mayLogIn(ctx, typed.Login)
		if err != nil {
			return err
		}
		if !hasShellAccess {
			return errNoSuchLogin
		}
		stored, err := service.keysOf(ctx, typed.Login)
		if err != nil {
			return err
		}
		keys := append(publicKeysOf(stored), key)
		if err := carerules.CheckKeys(keys); err != nil {
			return &accounts.FieldError{Field: FieldKey, Message: err.Error()}
		}
		step := service.writeKeysStep(typed.Login, true, keys)
		return steps.Run(ctx, watcher, subjectOf(typed.Name, typed.Login), []steps.Step{step}, func(ctx context.Context) error {
			return service.insertKey(ctx, typed, key)
		})
	})
}

// mayLogIn says whether keys can be given to this login: root, or a finished account that has
// shell access.
func (service *Service) mayLogIn(ctx context.Context, login string) (bool, error) {
	if login == RootLogin {
		return true, nil
	}
	account, found, err := service.accounts.Account(ctx, login)
	if err != nil || !found {
		return false, err
	}
	return service.hasShellAccess(ctx, account)
}

// DeleteKey deletes the key the ticked row names by its number, as one job that writes its
// login's key file whole. The page has no tick boxes, so a request names exactly one key; one
// that names none, several, or a number of no key is refused with accounts.ErrNotAllowed.
func (service *Service) DeleteKey(ctx context.Context, ticked []string, watcher steps.Watcher) error {
	if len(ticked) != 1 {
		return accounts.ErrNotAllowed
	}
	return service.alone(ctx, func(ctx context.Context) error {
		key, found, err := service.keyNumbered(ctx, ticked[0])
		if err != nil {
			return err
		}
		if !found {
			return accounts.ErrNotAllowed
		}
		stored, err := service.keysOf(ctx, key.Login)
		if err != nil {
			return err
		}
		rest := slices.DeleteFunc(stored, func(other Key) bool { return other.Number == key.Number })
		hasShellAccess, err := service.mayLogIn(ctx, key.Login)
		if err != nil {
			return err
		}
		step := service.writeKeysStep(key.Login, hasShellAccess, publicKeysOf(rest))
		return steps.Run(ctx, watcher, subjectOf(key.Name, key.Login), []steps.Step{step}, func(ctx context.Context) error {
			return service.removeKey(ctx, key.Number)
		})
	})
}

// RemoveKeysOf is for the delete of an account, before its system user goes: its rows go. The
// root service removes its key file with the user.
func (service *Service) RemoveKeysOf(ctx context.Context, username string) error {
	return service.alone(ctx, func(ctx context.Context) error {
		if _, err := service.database.ExecContext(ctx, "DELETE FROM ssh_keys WHERE login = ?", username); err != nil {
			return fmt.Errorf("remove the SSH keys of %s: %w", username, err)
		}
		return nil
	})
}

// writeKeysStep is the step that writes a login's key file whole: root's, or an account's with
// its shell, which holds keys only with shell access.
func (service *Service) writeKeysStep(login string, hasShellAccess bool, keys []carerules.PublicKey) steps.Step {
	if login == RootLogin {
		fields := rootapi.RootKeysFields{Keys: sentKeysOf(keys)}
		return steps.Step{Phrase: "Write the SSH keys of root", Run: func(ctx context.Context) ([]string, error) {
			return service.rootService.WriteRootKeys(ctx, fields)
		}}
	}
	fields := rootapi.AccountSSHFields{Username: login, ShellAccess: hasShellAccess}
	if hasShellAccess {
		fields.Keys = sentKeysOf(keys)
	}
	return steps.Step{Phrase: "Write SSH access of " + login, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.WriteAccountSSH(ctx, fields)
	}}
}

func sentKeysOf(keys []carerules.PublicKey) []rootapi.SSHKey {
	sent := make([]rootapi.SSHKey, len(keys))
	for position, key := range keys {
		sent[position] = rootapi.SSHKey{Type: key.Type, Key: key.Base64()}
	}
	return sent
}

func publicKeysOf(stored []Key) []carerules.PublicKey {
	keys := make([]carerules.PublicKey, len(stored))
	for position, key := range stored {
		keys[position] = key.PublicKey
	}
	return keys
}

// keyColumns leaves the fingerprint out: it follows from the key, and the table keeps it for the
// one key per login.
const keyColumns = "number, login, name, type, key, added"

// keysOf reads a login's keys in the order they were added.
func (service *Service) keysOf(ctx context.Context, login string) ([]Key, error) {
	return service.keysWhere(ctx, "login = ?", login)
}

// keyNumbered finds the key whose number is written exactly as text.
func (service *Service) keyNumbered(ctx context.Context, text string) (Key, bool, error) {
	// ParseInt takes a sign and leading zeros, which no number is written with.
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil || strconv.FormatInt(number, 10) != text {
		return Key{}, false, nil
	}
	keys, err := service.keysWhere(ctx, "number = ?", number)
	if err != nil || len(keys) == 0 {
		return Key{}, false, err
	}
	return keys[0], true, nil
}

// keysWhere is the one place that reads key rows. condition is always a constant of this file.
func (service *Service) keysWhere(ctx context.Context, condition string, values ...any) ([]Key, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT "+keyColumns+" FROM ssh_keys WHERE "+condition+" ORDER BY number", values...)
	if err != nil {
		return nil, fmt.Errorf("read the SSH keys: %w", err)
	}
	defer rows.Close()
	var keys []Key
	for rows.Next() {
		var key Key
		var added int64
		if err := rows.Scan(&key.Number, &key.Login, &key.Name, &key.Type, &key.Decoded, &added); err != nil {
			return nil, fmt.Errorf("read the SSH keys: %w", err)
		}
		key.Added = time.Unix(added, 0)
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the SSH keys: %w", err)
	}
	return keys, nil
}

func (service *Service) insertKey(ctx context.Context, typed TypedKey, key carerules.PublicKey) error {
	const statement = "INSERT INTO ssh_keys (login, name, type, key, fingerprint, added) VALUES (?, ?, ?, ?, ?, ?)"
	_, err := service.database.ExecContext(ctx, statement, typed.Login, typed.Name, key.Type, key.Decoded, key.Fingerprint(), service.now().Unix())
	if err != nil {
		return fmt.Errorf("store the SSH key %s: %w", typed.Name, err)
	}
	return nil
}

func (service *Service) removeKey(ctx context.Context, number int64) error {
	if _, err := service.database.ExecContext(ctx, "DELETE FROM ssh_keys WHERE number = ?", number); err != nil {
		return fmt.Errorf("delete the SSH key %d: %w", number, err)
	}
	return nil
}
