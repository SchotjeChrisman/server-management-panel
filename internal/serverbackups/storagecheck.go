package serverbackups

import (
	"context"
	"errors"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// CheckResult is what a check of a storage found. Lines are what sftp said when the storage was
// not reachable: the other server's text.
type CheckResult struct {
	IsReachable bool
	Lines       []string
}

// Check handles "Check": one transfer that signs in, makes the storage's folder and lists it.
// Its status and moment are stored whether the storage was reachable or not.
func (service *Service) Check(ctx context.Context, number int64) (CheckResult, error) {
	var result CheckResult
	err := service.alone(ctx, func(ctx context.Context) error {
		storages, err := service.All(ctx)
		if err != nil {
			return err
		}
		storage, isThere := sftpStorageOf(storages, number)
		if !isThere {
			return accounts.ErrNotAllowed
		}
		if result, err = service.transferCheck(ctx, storage); err != nil {
			return err
		}
		const statement = "UPDATE backup_storages SET reachable = ?, checked = ? WHERE number = ?"
		if _, err := service.database.ExecContext(ctx, statement, result.IsReachable, service.now().UnixNano(), number); err != nil {
			return fmt.Errorf("store the check of backup storage %d: %w", number, err)
		}
		return nil
	})
	return result, err
}

// transferCheck has the root service check the storage. A transfer that failed is the answer
// "Not reachable", not a failure of the check.
func (service *Service) transferCheck(ctx context.Context, storage Storage) (CheckResult, error) {
	var result CheckResult
	step := steps.Step{Phrase: fmt.Sprintf("Check backup storage %d", storage.Number), Run: func(ctx context.Context) ([]string, error) {
		output, err := service.rootService.CheckStorage(ctx, storage.transferFields())
		if isRefusedWith(err, rootapi.CodeFailed) {
			result.Lines = output
			return output, nil
		}
		result.IsReachable = err == nil
		return output, err
	}}
	err := sites.RunSteps(ctx, nil, "", step)
	if isRefusedWith(err, rootapi.CodeBusy) {
		return CheckResult{}, ErrBusy
	}
	return result, err
}

func isRefusedWith(err error, code string) bool {
	var refused *rootapi.RefusedError
	return errors.As(err, &refused) && refused.Reason == code
}
