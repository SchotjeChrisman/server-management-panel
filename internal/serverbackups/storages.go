package serverbackups

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/deployrules"
	"serverpanel/internal/plaintext"
	"serverpanel/internal/rootapi"
)

// Kind is what a storage is.
type Kind string

const (
	// KindThisServer is row 1: the runs stay in the server's own folder.
	KindThisServer Kind = "server"
	KindSFTP       Kind = "sftp"
)

// Reach is what the last check of a storage found.
type Reach int

const (
	NotCheckedYet Reach = iota
	Reachable
	NotReachable
)

// Storage is a backup storage as its row holds it. Of "This server" only Number, Name and Kind
// are set.
type Storage struct {
	Number int64
	Name   string
	Kind   Kind
	deployrules.Place
	User   string
	Folder string
	Keys   []deployrules.HostKey
	// PublicKey is the public half of the storage's key, the base64 of an Ed25519 key.
	PublicKey string
	Reach     Reach
	// Checked is the moment of the last check; zero before the first.
	Checked time.Time
	// Used is the sum of the sizes of the files of the runs that lie there.
	Used int64
}

// The form fields of a storage, as accounts.FieldError.Field carries them.
const (
	FieldName   = "name"
	FieldHost   = "host"
	FieldPort   = "port"
	FieldUser   = "user"
	FieldFolder = "folder"
	FieldKeys   = "keys"
)

// TypedStorage is a storage as it was typed into Add storage or Edit storage.
type TypedStorage struct {
	Name, Host, Port, User, Folder, Keys string
}

// nameRule is milestone 2's rule for a line of text, at most 50 characters.
var nameRule = plaintext.Rule{MinLength: 1, MaxLength: 50}

// All lists the storages by their number, "This server" first.
func (service *Service) All(ctx context.Context) ([]Storage, error) {
	const query = `SELECT number, name, kind, host, port, user, folder, key_lines, public_key, reachable, checked,
		(SELECT COALESCE(SUM(bytes), 0) FROM backup_run_files WHERE backup_run_files.storage = backup_storages.number)
		FROM backup_storages ORDER BY number`
	rows, err := service.database.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("read the backup storages: %w", err)
	}
	defer rows.Close()

	var storages []Storage
	for rows.Next() {
		var storage Storage
		var keyLines string
		var isReachable bool
		var checked int64
		err := rows.Scan(&storage.Number, &storage.Name, &storage.Kind, &storage.Host, &storage.Port, &storage.User,
			&storage.Folder, &keyLines, &storage.PublicKey, &isReachable, &checked, &storage.Used)
		if err != nil {
			return nil, fmt.Errorf("read a backup storage: %w", err)
		}
		if storage.Kind == KindSFTP {
			if storage.Keys, err = deployrules.ParseHostKeys(keyLines); err != nil {
				return nil, fmt.Errorf("read the host keys of backup storage %d: %w", storage.Number, err)
			}
		}
		storage.Reach, storage.Checked = reachOf(isReachable, checked)
		storages = append(storages, storage)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the backup storages: %w", err)
	}
	return storages, nil
}

func reachOf(isReachable bool, checked int64) (Reach, time.Time) {
	switch {
	case checked == 0:
		return NotCheckedYet, time.Time{}
	case isReachable:
		return Reachable, time.Unix(0, checked)
	}
	return NotReachable, time.Unix(0, checked)
}

// SFTPNumbered returns the SFTP storage whose number is written as text; accounts.ErrNotAllowed
// when there is none. "This server" has no page, no edit, no check and no delete.
func (service *Service) SFTPNumbered(ctx context.Context, text string) (Storage, error) {
	storages, err := service.All(ctx)
	if err != nil {
		return Storage{}, err
	}
	// Only the number as the pages write it, so "+2" and "02" name nothing.
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil || strconv.FormatInt(number, 10) != text {
		return Storage{}, accounts.ErrNotAllowed
	}
	storage, isThere := sftpStorageOf(storages, number)
	if !isThere {
		return Storage{}, accounts.ErrNotAllowed
	}
	return storage, nil
}

// checkTyped checks every field of a storage by its rule: an empty port is 22 and an empty
// folder "backups".
func checkTyped(typed TypedStorage) (Storage, error) {
	name, err := nameRule.Check(typed.Name)
	if err != nil {
		return Storage{}, refusedAt(FieldName, err)
	}
	if err := deployrules.CheckHost(typed.Host); err != nil {
		return Storage{}, refusedAt(FieldHost, err)
	}
	storage := Storage{Name: name, Kind: KindSFTP, Place: deployrules.Place{Host: typed.Host, Port: deployrules.DefaultPort}}
	if typed.Port != "" {
		if storage.Port, err = deployrules.ParsePort(typed.Port); err != nil {
			return Storage{}, refusedAt(FieldPort, err)
		}
	}
	if err := backuprules.CheckStorageUser(typed.User); err != nil {
		return Storage{}, refusedAt(FieldUser, err)
	}
	storage.User = typed.User
	storage.Folder = cmp.Or(typed.Folder, backuprules.DefaultStorageFolder)
	if _, err := backuprules.StorageFolderLevels(storage.Folder); err != nil {
		return Storage{}, refusedAt(FieldFolder, err)
	}
	if storage.Keys, err = deployrules.ParseHostKeys(typed.Keys); err != nil {
		return Storage{}, refusedAt(FieldKeys, err)
	}
	return storage, nil
}

// KeyLines are the host key lines of a storage, one per line, as they are pasted and stored.
func (storage Storage) KeyLines() string {
	lines := make([]string, len(storage.Keys))
	for position, key := range storage.Keys {
		lines[position] = key.Line()
	}
	return strings.Join(lines, "\n")
}

// transferFields are what every transfer to the storage needs.
func (storage Storage) transferFields() rootapi.StorageFields {
	return rootapi.StorageFields{
		Storage: storage.Number, Host: storage.Host, Port: storage.Port, User: storage.User, Folder: storage.Folder,
		Keys: strings.Split(storage.KeyLines(), "\n"),
	}
}

func refusedAt(field string, err error) error {
	return &accounts.FieldError{Field: field, Message: err.Error()}
}
