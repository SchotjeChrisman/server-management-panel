package panelupdate

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"serverpanel/internal/releaserules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// Update panel installs the release the last check offered. It is the Activity entry "Update the
// panel to <version>" for Server, a long job: the form is answered at once. Its first three steps
// fetch the release into the update folder, check it with the same functions the root service
// uses, and hand it to the root service; the fourth follows the update unit's result until it has
// ended, and closes the entry from it (closing.go). When a step fails, the entry fails at it,
// nothing more is done, and the update folder is emptied.

// The steps of an update.
const (
	stepFetch   = "Fetch the release"
	stepCheck   = "Check the signature and the sum"
	stepStage   = "Hand the release to the root service"
	stepRestart = "Restart on the new version"
)

// restartStep is the position of stepRestart, the step a later panel-web closes.
const restartStep = 3

// The refusals of Update panel; the first two are refused with 422 and their sentence.
var (
	ErrNotOffered   = errors.New("Check again: this is not the version the last check found.")
	ErrNotInstalled = errors.New("Updates cannot be installed on this server: run deploy/install-server-care.sh first.")
	ErrNotPutBack   = errors.New("The last update could not put the previous version back. Put it back by hand as deploy/README.md says.")
	// ErrUpdateRuns refuses Check now and Update panel while an update runs.
	ErrUpdateRuns = errors.New("the panel is being updated")
)

// BusyError refuses an update while other Activity entries run: a restart would cut them off.
type BusyError struct {
	Running int
}

func (busy *BusyError) Error() string {
	return fmt.Sprintf("The panel is busy: %d jobs are running. Update when they have ended.", busy.Running)
}

// Watcher is a steps.Watcher that names the entry it wrote: the root service is handed its number.
type Watcher interface {
	steps.Watcher
	Entry() int64
}

// WhatUpdate is what Activity calls an update.
func WhatUpdate(version string) string {
	return "Update the panel to " + version
}

// Update starts the update to the version the last check offered, in the background. The entry is
// begun before it returns, so the page the browser goes on to finds it.
func (service *Service) Update(ctx context.Context, version string, watcher Watcher) error {
	if err := service.CheckReach(); err != nil {
		return err
	}
	service.startLock.Lock()
	defer service.startLock.Unlock()
	offered, err := service.checkMayUpdate(ctx, version)
	if err != nil {
		return err
	}
	phrases := []string{stepFetch, stepCheck, stepStage, stepRestart}
	watcher.Begin(ctx, "", phrases)
	if watcher.Entry() == 0 {
		watcher.End(ctx, true)
		return errors.New("the update's Activity entry was not written")
	}
	service.setRunning(Running{Version: version, Entry: watcher.Entry()})
	service.jobs.Add(1)
	go service.carryOut(context.WithoutCancel(ctx), offered.Release, watcher)
	return nil
}

// checkMayUpdate refuses a version the last check did not offer, an update while one runs or other
// entries run, on a server that cannot install updates, and after an update that could not put the
// previous version back.
func (service *Service) checkMayUpdate(ctx context.Context, version string) (Outcome, error) {
	if service.Running().Entry != 0 {
		return Outcome{}, ErrUpdateRuns
	}
	offered := service.LastCheck()
	if !offered.IsOffered() || offered.Release.Version.Text != version {
		return Outcome{}, ErrNotOffered
	}
	running, err := service.entries.RunningCount(ctx)
	if err != nil {
		return Outcome{}, err
	}
	if running > 0 {
		return Outcome{}, &BusyError{Running: running}
	}
	current, err := service.LastUpdate(ctx)
	switch {
	case IsNotInstalled(err):
		return Outcome{}, ErrNotInstalled
	case err != nil:
		return Outcome{}, err
	case current.UnitRuns || (current.Result != nil && !current.Result.HasEnded()):
		return Outcome{}, ErrUpdateRuns
	case current.Result != nil && current.Result.State == rootapi.UpdateNotPutBack:
		return Outcome{}, ErrNotPutBack
	}
	return offered, nil
}

// carryOut runs the first three steps and, once the root service has the release, follows the
// update to its end.
func (service *Service) carryOut(ctx context.Context, release releaserules.Taken, watcher Watcher) {
	defer service.jobs.Done()
	version, entry := release.Version.Text, watcher.Entry()
	list := []steps.Step{
		{Phrase: stepFetch, Run: func(ctx context.Context) ([]string, error) { return nil, service.fetchRelease(ctx, release) }},
		{Phrase: stepCheck, Run: func(ctx context.Context) ([]string, error) { return nil, service.checkFetched(version) }},
		{Phrase: stepStage, Run: func(ctx context.Context) ([]string, error) {
			return service.root.StagePanelUpdate(ctx, rootapi.StagePanelUpdateFields{Version: version, Entry: entry})
		}},
	}
	err := steps.Run(ctx, handedOver{watcher}, "", list, nil)
	if emptyErr := service.emptyFolder(); emptyErr != nil {
		log.Printf("the update folder was not emptied: %v", emptyErr)
	}
	if err != nil {
		log.Printf("the update of the panel to %s failed: %v", version, err)
		service.setRunning(Running{})
		return
	}
	if !watcher.StepStarts(ctx, restartStep) {
		service.setRunning(Running{})
		return
	}
	service.followToEnd(ctx, entry)
}

// handedOver is the watcher of the first three steps: their entry was begun by Update, and it
// stays running when they are done, for the fourth step. A failed or stopped job ends it.
type handedOver struct {
	Watcher
}

func (handedOver) Begin(context.Context, string, []string) {}

func (watcher handedOver) End(ctx context.Context, hasFailed bool) {
	if hasFailed {
		watcher.Watcher.End(ctx, true)
	}
}

// fetchRelease empties the update folder and fetches the three files into it, each to a .part
// file renamed once it is whole and of the size the list gave.
func (service *Service) fetchRelease(ctx context.Context, release releaserules.Taken) error {
	if err := service.emptyFolder(); err != nil {
		return err
	}
	files := []struct {
		asset releaserules.Asset
		bound int64
		wait  time.Duration
	}{
		{release.Sums, releaserules.MaxSumsBytes, smallFileWait},
		{release.Signature, releaserules.SignatureBytes, smallFileWait},
		{release.Tarball, releaserules.MaxTarballBytes, tarballWait},
	}
	for _, file := range files {
		if err := service.fetchToFile(ctx, file.asset, file.bound, file.wait); err != nil {
			return err
		}
	}
	return nil
}

func (service *Service) fetchToFile(ctx context.Context, asset releaserules.Asset, bound int64, wait time.Duration) error {
	whole := filepath.Join(service.reach.Folder, asset.Name)
	part := whole + ".part"
	file, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	err = service.fetchAsset(ctx, asset, bound, wait, file)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(part, whole)
}

// checkFetched checks the fetched files as the root service will check its copies: the signature
// over the sums file with the release key, its three lines naming this version's tarball, a build
// that is still offered, and the tarball's SHA-256.
func (service *Service) checkFetched(version string) error {
	refused := func(reason error) error { return errors.New(releaserules.NotInstalled(version, reason)) }
	sums, err := os.ReadFile(filepath.Join(service.reach.Folder, releaserules.SumsName))
	if err != nil {
		return err
	}
	signature, err := os.ReadFile(filepath.Join(service.reach.Folder, releaserules.SignatureName))
	if err != nil {
		return err
	}
	checked, err := releaserules.CheckSums(service.reach.Source.Key, sums, signature, version)
	if err != nil {
		return refused(err)
	}
	if err := releaserules.MayInstall(service.reach.Own, checked.Build); err != nil {
		return refused(err)
	}
	tarball, err := os.Open(filepath.Join(service.reach.Folder, releaserules.TarballName(version)))
	if err != nil {
		return err
	}
	defer tarball.Close()
	if err := releaserules.CheckTarballSum(checked, tarball); err != nil {
		return refused(err)
	}
	return nil
}

// emptyFolder removes what the update folder holds and makes it anew, for panel-web alone.
func (service *Service) emptyFolder() error {
	if err := os.RemoveAll(service.reach.Folder); err != nil {
		return err
	}
	return os.Mkdir(service.reach.Folder, 0o700)
}
