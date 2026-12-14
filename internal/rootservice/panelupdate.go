package rootservice

import (
	"crypto/ed25519"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"slices"
	"syscall"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/releaserules"
	"serverpanel/internal/releasesource"
	"serverpanel/internal/rootapi"
)

// This file holds the operations of Panel updates. stage_panel_update trusts nothing panel-web
// did: it copies the three files panel-web fetched into incoming while it reads them, checks the
// copies with its own key and against its own build, unpacks the tarball into staged, and starts
// the update unit only once its answer is written, holding the one-operation lock from its checks
// to the unit's start. read_panel_update says how the last update stands and keeps panel-web's
// proof of life, which the update unit's watch waits for.

const (
	stageLimit      = 290 * time.Second
	unitStartLimit  = 10 * time.Second
	staleStagedTime = 60 * time.Second
	megabyte        = 1048576
)

// The reasons a result is written as failed by the root service itself.
const (
	reasonUnitNotStart = "The update unit did not start."
	reasonNotAnswered  = "The panel did not receive the answer."
	// reasonTakeBackNotStarted is the not_put_back of an update cut off after its swap whose
	// unit did not start again to take it back.
	reasonTakeBackNotStarted = "the update was cut off after its programs were swapped, and the update unit did not start to put the previous version back"
)

// notPutBackSentence refuses a new update after one that could not put the previous version back.
const notPutBackSentence = "The last update could not put the previous version back. Put it back by hand as deploy/README.md says."

// unitActiveStates are the states in which "the unit runs".
var unitActiveStates = []string{"activating", "active"}

// updateReach is what a release is checked against: the root service's own build, its release
// key, and how much room the file systems have. The tests give other values.
type updateReach struct {
	own       releaserules.Build
	key       ed25519.PublicKey
	freeBytes func(path string) (uint64, error)
	bounds    releaserules.TarballBounds
}

// ownUpdateReach is the reach of this program as it was built. A key file that cannot be read is
// no key: its test keeps such a file out of every build.
func ownUpdateReach(logger *log.Logger) updateReach {
	key, err := releasesource.Key()
	if err != nil {
		logger.Printf("the release key is not used: %v", err)
	}
	return updateReach{own: releasesource.OwnBuild(), key: key, freeBytes: statfsFreeBytes, bounds: releaserules.ReleaseBounds}
}

// statfsFreeBytes is how many bytes the file system of a path has free for root.
func statfsFreeBytes(path string) (uint64, error) {
	var facts syscall.Statfs_t
	if err := syscall.Statfs(path, &facts); err != nil {
		return 0, err
	}
	return facts.Bavail * uint64(facts.Bsize), nil
}

// operateStagePanelUpdate runs stage_panel_update under the one-operation lock. When it is done,
// the lock is still held when the answer goes out, and the step after the answer lets it go.
func (server *Server) operateStagePanelUpdate(request rootapi.Request) (rootapi.Answer, afterAnswer) {
	server.operationLock.Lock()
	job := server.newJob()
	staged, err := job.stagePanelUpdate(request, server.updates)
	answer := server.answerOf(job, request, nil, err)
	if err != nil {
		server.operationLock.Unlock()
		return answer, nil
	}
	return answer, func(isWritten bool) {
		defer server.operationLock.Unlock()
		job.startStagedUpdate(staged, isWritten, server.logger)
	}
}

// stagePanelUpdate checks the release and unpacks it into staged, as the top of this file says.
func (job *job) stagePanelUpdate(request rootapi.Request, reach updateReach) (rootapi.UpdateResult, error) {
	deadline := time.Now().Add(stageLimit)
	fields, err := readFields[rootapi.StagePanelUpdateFields](request.Fields)
	if err != nil {
		return rootapi.UpdateResult{}, withCode(rootapi.CodeInvalid, err)
	}
	if !releaserules.IsVersion(fields.Version) || fields.Entry < 1 || fields.Entry > rootapi.MaxUpdateEntry {
		return rootapi.UpdateResult{}, withCode(rootapi.CodeInvalid, errors.New("the version or the entry is not one"))
	}
	if err := job.checkUpdateMayStage(reach); err != nil {
		return rootapi.UpdateResult{}, err
	}
	release := releaserules.TarballName(fields.Version)
	sizes, err := job.fetchedSizes(release)
	if err != nil {
		return rootapi.UpdateResult{}, withCode(rootapi.CodeInvalid, errors.New(releaserules.NotInstalled(fields.Version, err)))
	}
	if err := job.checkRoomForUpdate(reach.freeBytes, fields.Version, sizes[release]); err != nil {
		return rootapi.UpdateResult{}, err
	}
	if err := job.copyAndUnpack(fields.Version, sizes, reach, deadline); err != nil {
		return rootapi.UpdateResult{}, errors.Join(err, emptyFolder(job.path(stagedPart)), emptyFolder(job.path(incomingPart)))
	}
	staged := rootapi.UpdateResult{State: rootapi.UpdateStaged, Entry: fields.Entry, From: reach.own.Version, To: fields.Version, Started: time.Now().Unix()}
	if err := writeUpdateFile(job.path(stagedUpdateFile), stagedUpdate{Version: fields.Version, Entry: fields.Entry}); err != nil {
		return rootapi.UpdateResult{}, withCode(rootapi.CodeFailed, err)
	}
	if err := writeUpdateFile(job.path(resultFile), staged); err != nil {
		return rootapi.UpdateResult{}, withCode(rootapi.CodeFailed, err)
	}
	job.say("staged %s for the update unit", fields.Version)
	return staged, nil
}

// checkUpdateMayStage refuses on a server that cannot install updates, while an update runs, and
// after an update that could not put the previous version back.
func (job *job) checkUpdateMayStage(reach updateReach) error {
	switch {
	case reach.own.Version == releaserules.DevVersion:
		return withCode(rootapi.CodeUnreachable, errors.New("this root service was built by hand and installs no release"))
	case reach.key == nil:
		return withCode(rootapi.CodeUnreachable, errors.New("the root service holds no release key"))
	}
	if err := job.checkUpdatesInstalled(); err != nil {
		return err
	}
	current, err := job.freshUpdate()
	if err != nil {
		return err
	}
	if current.UnitRuns || (current.Result != nil && !current.Result.HasEnded()) {
		return withCode(rootapi.CodeBusy, errors.New("an update runs"))
	}
	if current.Result != nil && current.Result.State == rootapi.UpdateNotPutBack {
		return withCode(rootapi.CodeBusy, errors.New(notPutBackSentence))
	}
	return nil
}

// fetchedSizes returns the sizes of the three files in panel-web's update folder, each looked at
// without following a link, and refuses one past its bound.
func (job *job) fetchedSizes(release string) (map[string]int64, error) {
	folder, err := os.OpenRoot(job.path(fetchedFolder))
	if err != nil {
		return nil, errors.New("its files are missing")
	}
	defer folder.Close()
	sizes := map[string]int64{}
	for name, bound := range fetchedBounds(release) {
		info, err := folder.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("its file %s is missing or not a plain file", name)
		}
		if info.Size() > bound {
			return nil, releaserules.ErrTooLarge
		}
		sizes[name] = info.Size()
	}
	return sizes, nil
}

func fetchedBounds(release string) map[string]int64 {
	return map[string]int64{
		releaserules.SumsName:      releaserules.MaxSumsBytes,
		releaserules.SignatureName: releaserules.SignatureBytes,
		release:                    releaserules.MaxTarballBytes,
	}
}

// checkRoomForUpdate wants free on the file system of /var/lib the database's size and four
// times the tarball's, and on that of /usr/local/bin twice the tarball's.
func (job *job) checkRoomForUpdate(freeBytes func(path string) (uint64, error), releaseVersion string, tarballBytes int64) error {
	reason, err := job.roomReason(freeBytes, tarballBytes)
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if reason != nil {
		return withCode(rootapi.CodeTooMany, errors.New(releaserules.NotInstalled(releaseVersion, reason)))
	}
	return nil
}

// roomReason is the reason of too little room, or nil when there is enough.
func (job *job) roomReason(freeBytes func(path string) (uint64, error), tarballBytes int64) (error, error) {
	database, err := os.Lstat(job.path(panelDatabase))
	databaseBytes := int64(0)
	if err == nil {
		databaseBytes = database.Size()
	} else if !isMissing(err) {
		return nil, err
	}
	missing := int64(0)
	for _, need := range []struct {
		folder string
		bytes  int64
	}{{"/var/lib", databaseBytes + 4*tarballBytes}, {programsFolder, 2 * tarballBytes}} {
		free, err := freeBytes(job.path(need.folder))
		if err != nil {
			return nil, err
		}
		missing = max(missing, need.bytes-int64(min(free, uint64(need.bytes))))
	}
	if missing == 0 {
		return nil, nil
	}
	return fmt.Errorf("there is not enough room for it: %d MB more are needed", (missing+megabyte-1)/megabyte), nil
}

// copyAndUnpack copies the three files into an emptied incoming while reading them, checks the
// copies, and unpacks the tarball into an emptied staged.
func (job *job) copyAndUnpack(releaseVersion string, sizes map[string]int64, reach updateReach, deadline time.Time) error {
	refused := func(reason error) error {
		return withCode(rootapi.CodeInvalid, errors.New(releaserules.NotInstalled(releaseVersion, reason)))
	}
	if err := emptyFolder(job.path(incomingPart)); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if err := emptyFolder(job.path(stagedPart)); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	release := releaserules.TarballName(releaseVersion)
	for name, bound := range fetchedBounds(release) {
		if err := job.copyFetched(name, bound); err != nil {
			return refused(err)
		}
	}
	sums, err := os.ReadFile(job.path(incomingPart + "/" + releaserules.SumsName))
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	signature, err := os.ReadFile(job.path(incomingPart + "/" + releaserules.SignatureName))
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	checked, err := releaserules.CheckSums(reach.key, sums, signature, releaseVersion)
	if err != nil {
		return refused(err)
	}
	if err := releaserules.MayInstall(reach.own, checked.Build); err != nil {
		return refused(err)
	}
	if err := job.checkCopiedTarball(release, checked); err != nil {
		return refused(err)
	}
	if time.Now().After(deadline) {
		return withCode(rootapi.CodeFailed, errors.New("the release was not checked within the operation's limit"))
	}
	if err := job.unpackStaged(release, releaseVersion, reach.bounds); err != nil {
		return refused(err)
	}
	return nil
}

// copyFetched opens a fetched file without waiting and without following a link, and copies it
// into incoming while it reads it, so what is checked afterwards is the copy, which panel-web
// cannot change.
func (job *job) copyFetched(name string, bound int64) error {
	folder, err := os.OpenRoot(job.path(fetchedFolder))
	if err != nil {
		return err
	}
	defer folder.Close()
	// os.Root opens the last name without following a link.
	source, err := folder.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return fmt.Errorf("its file %s is missing or not a plain file", name)
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("its file %s is missing or not a plain file", name)
	}
	if info.Size() > bound {
		return releaserules.ErrTooLarge
	}
	copied, err := os.OpenFile(job.path(incomingPart+"/"+name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, updateFileMode)
	if err != nil {
		return err
	}
	written, err := io.Copy(copied, io.LimitReader(source, bound+1))
	if err := errors.Join(err, copied.Close()); err != nil {
		return err
	}
	if written > bound {
		return releaserules.ErrTooLarge
	}
	return nil
}

// checkCopiedTarball checks the copied tarball's SHA-256 against the sums file's.
func (job *job) checkCopiedTarball(release string, sums releaserules.Sums) error {
	tarball, err := os.Open(job.path(incomingPart + "/" + release))
	if err != nil {
		return err
	}
	defer tarball.Close()
	return releaserules.CheckTarballSum(sums, tarball)
}

// unpackStaged unpacks the copied tarball into staged through an os.Root, by the rules of a
// release's entries: plain files and folders only, all owned by root.
func (job *job) unpackStaged(release, releaseVersion string, bounds releaserules.TarballBounds) error {
	tarball, err := os.Open(job.path(incomingPart + "/" + release))
	if err != nil {
		return err
	}
	defer tarball.Close()
	staged, err := os.OpenRoot(job.path(stagedPart))
	if err != nil {
		return err
	}
	defer staged.Close()
	return releaserules.ReadTarball(tarball, releaseVersion, bounds, func(entry releaserules.Entry) error {
		return unpackEntry(staged, entry)
	})
}

func unpackEntry(staged *os.Root, entry releaserules.Entry) error {
	if entry.IsFolder {
		if err := staged.MkdirAll(entry.Name, entry.Mode); err != nil {
			return err
		}
		return staged.Chmod(entry.Name, entry.Mode)
	}
	if err := staged.MkdirAll(path.Dir(entry.Name), 0o755); err != nil {
		return err
	}
	file, err := staged.OpenFile(entry.Name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, entry.Mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, entry.Content)
	return errors.Join(err, file.Chmod(entry.Mode), file.Close())
}

// startStagedUpdate is the step after stage_panel_update's answer: with the answer written it
// starts the update unit; without, it takes the release back, so that panel-web, whose call
// failed, and the result agree.
func (job *job) startStagedUpdate(staged rootapi.UpdateResult, isWritten bool, logger *log.Logger) {
	reason := ""
	if !isWritten {
		reason = reasonNotAnswered
		if err := emptyFolder(job.path(stagedPart)); err != nil {
			logger.Printf("staged was not emptied: %v", err)
		}
	} else if err := job.startUpdateUnit(); err != nil {
		logger.Printf("the update unit did not start: %q", err)
		reason = reasonUnitNotStart
	}
	if reason == "" {
		logger.Printf("started the update unit for %q", staged.To)
		return
	}
	staged.State, staged.Ended, staged.Reason = rootapi.UpdateFailed, time.Now().Unix(), reason
	if err := writeUpdateFile(job.path(resultFile), staged); err != nil {
		logger.Printf("the result of the update was not written: %v", err)
	}
}

// startUpdateUnit starts the update unit without waiting for it to end.
func (job *job) startUpdateUnit() error {
	_, err := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{"start", "--no-block", updateUnit}, Timeout: unitStartLimit})
	return err
}

// readPanelUpdate keeps the asker's proof of life and answers how the last update stands.
func (job *job) readPanelUpdate(fields rootapi.ReadPanelUpdateFields) (jsontext.Value, error) {
	if fields.Version != releaserules.DevVersion && !releaserules.IsVersion(fields.Version) {
		return nil, withCode(rootapi.CodeInvalid, errors.New("the version is not one"))
	}
	if err := job.checkUpdatesInstalled(); err != nil {
		return nil, err
	}
	if err := writeUpdateFile(job.path(aliveFile), proofOfLife{Version: fields.Version, Moment: time.Now().Unix()}); err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	current, err := job.freshUpdate()
	if err != nil {
		return nil, err
	}
	return marshalResult(current)
}

// freshUpdate reads the unit's state first and the result second, and closes a stale result as
// closeStale says: one that says running while the unit does not run, or staged for longer than
// a minute while it does not. Only stage_panel_update and closeStale start the unit, under the
// same lock, so between the two reads the unit can end but not start, and a done result is never
// rewritten.
func (job *job) freshUpdate() (rootapi.PanelUpdate, error) {
	unitRuns, err := job.isUpdateUnitRunning()
	if err != nil {
		return rootapi.PanelUpdate{}, withCode(rootapi.CodeFailed, err)
	}
	result, err := readResult(job.path(resultFile))
	if err != nil {
		return rootapi.PanelUpdate{}, withCode(rootapi.CodeFailed, err)
	}
	if result != nil && !unitRuns {
		unitRuns, err = job.closeStale(result)
		if err != nil {
			return rootapi.PanelUpdate{}, withCode(rootapi.CodeFailed, err)
		}
	}
	current := rootapi.PanelUpdate{Result: result, UnitRuns: unitRuns, Output: []string{}}
	if output, err := readTail(job.path(outputFile), maxUpdateFileSize); err == nil {
		current.Output = lastLinesOf(output)
	} else if !isMissing(err) {
		return rootapi.PanelUpdate{}, withCode(rootapi.CodeFailed, err)
	}
	if hasPrevious, err := exists(job.path(previousPart + "/panel-web")); err != nil {
		return rootapi.PanelUpdate{}, withCode(rootapi.CodeFailed, err)
	} else if hasPrevious && result != nil {
		current.PreviousVersion = result.From
	}
	return current, nil
}

// closeStale writes a stale result as failed. An update cut off after its programs were swapped
// is not closed here: the root service cannot stop itself and watch the old pair, so it starts
// the update unit again, which takes the update back under its watch and writes the result then;
// isTakingBack says so. When the unit does not start, the result is not_put_back.
func (job *job) closeStale(result *rootapi.UpdateResult) (isTakingBack bool, err error) {
	state, reason := rootapi.UpdateFailed, staleReason(*result, time.Now())
	if reason == "" {
		return false, nil
	}
	if reason == rootapi.UpdateReasonCutOff {
		isSwapped, err := exists(job.path(swappedFile))
		if err != nil {
			return false, err
		}
		if isSwapped {
			err := job.startUpdateUnit()
			if err == nil {
				job.say("started the update unit to put %s back", result.From)
				return true, nil
			}
			job.say("the update unit did not start to put %s back: %v", result.From, err)
			state, reason = rootapi.UpdateNotPutBack, reasonTakeBackNotStarted
		}
	}
	result.State, result.Ended, result.Reason = state, time.Now().Unix(), reason
	return false, writeUpdateFile(job.path(resultFile), *result)
}

// staleReason says why a result whose unit does not run is stale, or nothing when it is not.
func staleReason(result rootapi.UpdateResult, now time.Time) string {
	switch {
	case result.State == rootapi.UpdateRunning:
		return rootapi.UpdateReasonCutOff
	case result.State == rootapi.UpdateStaged && now.Sub(time.Unix(result.Started, 0)) > staleStagedTime:
		return reasonUnitNotStart
	}
	return ""
}

// isUpdateUnitRunning says whether the update unit is activating or active.
func (job *job) isUpdateUnitRunning() (bool, error) {
	output, err := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{"show", updateUnit, "--property=ActiveState"}})
	if err != nil {
		return false, err
	}
	blocks := logparse.ParseShowBlocks(string(output))
	if len(blocks) != 1 {
		return false, fmt.Errorf("systemctl show answered %d units for %s", len(blocks), updateUnit)
	}
	return slices.Contains(unitActiveStates, blocks[0]["ActiveState"]), nil
}
