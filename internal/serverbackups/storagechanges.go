package serverbackups

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// errNameTaken refuses a second storage of one name.
var errNameTaken = errors.New("A storage of this name is in the list already.")

// Add handles Add storage: it checks the fields, has the root service make the storage's key and
// stores the storage under the number the key was made for. It returns that number.
func (service *Service) Add(ctx context.Context, typed TypedStorage) (int64, error) {
	storage, err := checkTyped(typed)
	if err != nil {
		return 0, err
	}
	err = service.alone(ctx, func(ctx context.Context) error {
		storages, err := service.All(ctx)
		if err != nil {
			return err
		}
		if len(storages) >= backuprules.MaxStorages {
			return refusedAt("", backuprules.ErrTooManyStorages)
		}
		if isNameTaken(storages, storage) {
			return refusedAt(FieldName, errNameTaken)
		}
		storage.Number = storages[len(storages)-1].Number + 1
		// A number that a deleted storage had gets a key of its own.
		if storage.PublicKey, err = service.makeKey(ctx, storage); err != nil {
			return err
		}
		return service.insert(ctx, storage)
	})
	return storage.Number, err
}

// Edit handles Edit storage: the fields of Add storage again, by the same rules. The number and
// the key stay, so what names the storage is not touched, and the status goes back to "Not
// checked yet". Files that were sent before stay where they were sent.
func (service *Service) Edit(ctx context.Context, number int64, typed TypedStorage) error {
	storage, err := checkTyped(typed)
	if err != nil {
		return err
	}
	storage.Number = number
	return service.alone(ctx, func(ctx context.Context) error {
		storages, err := service.All(ctx)
		if err != nil {
			return err
		}
		if _, isThere := sftpStorageOf(storages, number); !isThere {
			return accounts.ErrNotAllowed
		}
		if isNameTaken(storages, storage) {
			return refusedAt(FieldName, errNameTaken)
		}
		const statement = `UPDATE backup_storages SET name = ?, host = ?, port = ?, user = ?, folder = ?, key_lines = ?,
			reachable = 0, checked = 0 WHERE number = ?`
		_, err = service.database.ExecContext(ctx, statement, storage.Name, storage.Host, storage.Port, storage.User, storage.Folder, storage.KeyLines(), number)
		if err != nil {
			return fmt.Errorf("store backup storage %d: %w", number, err)
		}
		return nil
	})
}

// Delete handles the delete of a storage: the root service removes its key, then the row goes.
// A storage the schedule or a run names stays.
func (service *Service) Delete(ctx context.Context, number int64) error {
	return service.alone(ctx, func(ctx context.Context) error {
		storages, err := service.All(ctx)
		if err != nil {
			return err
		}
		if _, isThere := sftpStorageOf(storages, number); !isThere {
			return accounts.ErrNotAllowed
		}
		if err := service.checkNamedByNothing(ctx, number); err != nil {
			return err
		}
		if err := service.removeKey(ctx, number); err != nil {
			return err
		}
		if _, err := service.database.ExecContext(ctx, "DELETE FROM backup_storages WHERE number = ?", number); err != nil {
			return fmt.Errorf("delete backup storage %d: %w", number, err)
		}
		return nil
	})
}

// errNamedBySchedule refuses the delete of the storage the schedule sends its runs to.
var errNamedBySchedule = errors.New("The schedule sends its runs to this storage. Choose another one in Edit schedule first.")

// checkNamedByNothing refuses the delete of a storage the schedule or the row of a run names.
func (service *Service) checkNamedByNothing(ctx context.Context, number int64) error {
	if service.ScheduleNow().Storage == number {
		return refusedAt("", errNamedBySchedule)
	}
	count, err := service.runsNaming(ctx, number)
	if err != nil {
		return err
	}
	switch count {
	case 0:
		return nil
	case 1:
		return refusedAt("", errors.New("1 run of the server's backups names this storage. Delete it on Backups first."))
	}
	return refusedAt("", fmt.Errorf("%d runs of the server's backups name this storage. Delete them on Backups first.", count))
}

func sftpStorageOf(storages []Storage, number int64) (Storage, bool) {
	position := slices.IndexFunc(storages, func(storage Storage) bool { return storage.Number == number && storage.Kind == KindSFTP })
	if position < 0 {
		return Storage{}, false
	}
	return storages[position], true
}

// isNameTaken says whether another storage than this one has its name.
func isNameTaken(storages []Storage, storage Storage) bool {
	return slices.ContainsFunc(storages, func(other Storage) bool { return other.Name == storage.Name && other.Number != storage.Number })
}

func (service *Service) insert(ctx context.Context, storage Storage) error {
	const statement = `INSERT INTO backup_storages (number, name, kind, host, port, user, folder, key_lines, public_key, reachable, checked)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0)`
	_, err := service.database.ExecContext(ctx, statement, storage.Number, storage.Name, storage.Kind, storage.Host, storage.Port,
		storage.User, storage.Folder, storage.KeyLines(), storage.PublicKey)
	if err != nil {
		return fmt.Errorf("store backup storage %d: %w", storage.Number, err)
	}
	return nil
}

// makeKey has the root service make a new key for the storage and returns its public half.
func (service *Service) makeKey(ctx context.Context, storage Storage) (string, error) {
	var key rootapi.DeployKey
	step := steps.Step{Phrase: fmt.Sprintf("Make the key of backup storage %d", storage.Number), Run: func(ctx context.Context) ([]string, error) {
		made, output, err := service.rootService.MakeStorageKey(ctx, rootapi.StorageKeyFields{Storage: storage.Number, Replace: true})
		key = made
		return output, err
	}}
	if err := service.runStep(ctx, step, "The root service did not make the storage's key; nothing was added."); err != nil {
		return "", err
	}
	return key.PublicKey, nil
}

func (service *Service) removeKey(ctx context.Context, number int64) error {
	step := steps.Step{Phrase: fmt.Sprintf("Remove the key of backup storage %d", number), Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.RemoveStorageKey(ctx, rootapi.StorageNumberFields{Storage: number})
	}}
	return service.runStep(ctx, step, "The root service did not remove the storage's key; the storage stays.")
}

// runStep runs one operation of the root service; when it fails, the page says reason.
func (service *Service) runStep(ctx context.Context, step steps.Step, reason string) error {
	err := sites.RunSteps(ctx, nil, "", step)
	var failed *sites.FailedError
	if errors.As(err, &failed) {
		failed.Reason = reason
	}
	return err
}
