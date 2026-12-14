package processes

import (
	"context"
	"errors"
	"strconv"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// ErrNotRunning says the process is gone, or its pid belongs to another process now.
var ErrNotRunning = errors.New("This process is no longer running.")

// AccountOf is the panel account that runs the process of the newest read with these two
// numbers: empty for a process of the system. isListed is false when the newest read does not
// list such a process.
func (service *Service) AccountOf(process monitorrules.Process) (username string, isListed bool) {
	service.lock.Lock()
	defer service.lock.Unlock()
	if service.kept == nil {
		return "", false
	}
	for _, entry := range service.kept.Entries {
		if processOf(entry) == process {
			return accountOf(entry), true
		}
	}
	return "", false
}

// StopPhrase is what stopping a process is called in Activity: "Stop process 48213 of shopco".
func StopPhrase(id int64, username string) string {
	return "Stop process " + strconv.FormatInt(id, 10) + " of " + username
}

// Stop has the root service stop a process of the account, as one step the watcher follows: the
// process gets SIGTERM and, when it is still there 5 seconds later, SIGKILL, sent as the account.
// The caller checked that the process is the account's in the newest read; the root service
// checks it again. A process that is gone by then answers ErrNotRunning. The next read is asked
// anew, so that the page shown after it lists what runs.
func (service *Service) Stop(ctx context.Context, username string, process monitorrules.Process, watcher steps.Watcher) error {
	stop := steps.Step{Phrase: StopPhrase(process.ID, username), Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.StopProcess(ctx, rootapi.StopProcessFields{Username: username, ID: process.ID, Start: process.Start})
	}}
	err := steps.Run(ctx, watcher, username, []steps.Step{stop}, nil)
	service.lock.Lock()
	service.mustReadAgain = true
	service.lock.Unlock()
	var refused *rootapi.RefusedError
	if errors.As(err, &refused) && refused.Reason == rootapi.CodeMissing {
		return ErrNotRunning
	}
	return err
}
