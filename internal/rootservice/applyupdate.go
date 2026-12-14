package rootservice

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/releaserules"
	"serverpanel/internal/releasesource"
	"serverpanel/internal/rootapi"
)

// This file holds "panel-root apply-update", the program of server-panel-update.service, a mode of
// panel-root as it is installed when the unit starts. It replaces the two programs with the
// staged ones, watches the new pair for two minutes, and when they do not keep running puts the
// previous programs and the database as it was back and watches those. The root service can
// neither write /usr/local/bin nor restart itself and wait for the answer; this unit can.

// ApplyUpdateArgument is the argument that makes panel-root the update unit's program.
const ApplyUpdateArgument = "apply-update"

const (
	watchLength     = 120 * time.Second
	watchLookPause  = time.Second
	journalLines    = 20
	rootVersionWait = 10 * time.Second
	programMode     = 0o755
)

// The reasons apply-update writes into a failed result.
const (
	reasonNotPutInPlace = "the programs could not be put in place"
)

// UpdateUnit is what apply-update works with; the tests give stand-ins.
type UpdateUnit struct {
	// FileRoot stands in front of every path, as a job's does.
	FileRoot string
	System   System
	// ReadRootVersion asks the root service for its version over its socket.
	ReadRootVersion func() (string, error)
	FreeBytes       func(path string) (uint64, error)
	// Own is the build of this program, the one the update replaces.
	Own         releaserules.Build
	WatchLength time.Duration
	LookPause   time.Duration
	Logger      *log.Logger
}

// RunApplyUpdate applies the staged update on this machine.
func RunApplyUpdate(socketPath string) error {
	if os.Getuid() != rootUid {
		return fmt.Errorf("%s runs as root only, from %s", ApplyUpdateArgument, updateUnit)
	}
	unit := UpdateUnit{
		System: Host{},
		ReadRootVersion: func() (string, error) {
			ctx, cancel := context.WithTimeout(context.Background(), rootVersionWait)
			defer cancel()
			answer, err := rootapi.Client{SocketPath: socketPath}.ReadRootVersion(ctx)
			return answer.Version, err
		},
		FreeBytes:   statfsFreeBytes,
		Own:         releasesource.OwnBuild(),
		WatchLength: watchLength,
		LookPause:   watchLookPause,
		Logger:      log.Default(),
	}
	return unit.Apply()
}

func (unit *UpdateUnit) path(name string) string {
	return unit.FileRoot + name
}

// Apply runs the steps of an update, or takes back one that was cut off after its programs were
// swapped. Its outcome is the result file; an error is only for the unit's own journal.
func (unit *UpdateUnit) Apply() error {
	last, err := readResult(unit.path(resultFile))
	if err != nil {
		return err
	}
	isSwapped, err := exists(unit.path(swappedFile))
	if err != nil {
		return err
	}
	if isSwapped && last != nil && last.State == rootapi.UpdateRunning {
		return unit.takeBack(*last)
	}
	// A mark an ended update left must not make a later one that is cut off before its swap
	// count as swapped.
	if err := removeIfThere(unit.path(swappedFile)); err != nil {
		return err
	}
	staged, found, err := readUpdateFile[stagedUpdate](unit.path(stagedUpdateFile))
	if err != nil || !found {
		return errors.Join(errors.New("nothing is staged"), err)
	}
	result := rootapi.UpdateResult{State: rootapi.UpdateRunning, Entry: staged.Entry, From: unit.Own.Version, To: staged.Version, Started: time.Now().Unix()}
	if err := unit.writeResult(result); err != nil {
		return err
	}
	job := &job{system: unit.System, fileRoot: unit.FileRoot}
	tarball, err := os.Lstat(unit.path(incomingPart + "/" + releaserules.TarballName(staged.Version)))
	if err != nil {
		return unit.fail(result, reasonNotPutInPlace, err)
	}
	reason, err := job.roomReason(unit.FreeBytes, tarball.Size())
	if err != nil {
		return unit.fail(result, reasonNotPutInPlace, err)
	}
	if reason != nil {
		return unit.fail(result, reason.Error(), nil)
	}
	progress := &updateProgress{}
	if err := unit.putInPlace(staged.Version, progress); err != nil {
		unit.Logger.Printf("putting the programs in place failed: %v", err)
		return unit.goBack(result, reasonNotPutInPlace, time.Now(), progress)
	}
	started := time.Now()
	if err := unit.startPair(); err != nil {
		unit.Logger.Printf("starting the new programs failed: %v", err)
		return unit.goBack(result, rootapi.UpdateReasonNotKeptAlive, started, progress)
	}
	if !unit.watch(staged.Version, started) {
		return unit.goBack(result, rootapi.UpdateReasonNotKeptAlive, started, progress)
	}
	result.State, result.Ended = rootapi.UpdateDone, time.Now().Unix()
	if err := unit.writeResult(result); err != nil {
		return err
	}
	if err := os.RemoveAll(unit.path(currentPart)); err != nil {
		return err
	}
	if err := os.Rename(unit.path(stagedPart), unit.path(currentPart)); err != nil {
		return err
	}
	return errors.Join(emptyFolder(unit.path(stagedPart)), emptyFolder(unit.path(incomingPart)), removeIfThere(unit.path(swappedFile)))
}

// updateProgress is how far putInPlace came, which says what going back has to put back.
type updateProgress struct {
	isDatabaseCopied   bool
	areProgramsTouched bool
}

// putInPlace keeps the programs and the database in previous, stops the pair and puts the new
// programs in place: steps 2 to 5.
func (unit *UpdateUnit) putInPlace(releaseVersion string, progress *updateProgress) error {
	if err := os.MkdirAll(unit.path(previousPart), updateFolderMode); err != nil {
		return err
	}
	for _, program := range panelPrograms {
		if err := copyProgram(unit.path(programsFolder+"/"+program), unit.path(previousPart+"/"+program)); err != nil {
			return err
		}
	}
	if err := unit.systemctl("stop", panelWebUnit, panelRootUnit); err != nil {
		return err
	}
	if err := unit.keepDatabase(); err != nil {
		return err
	}
	// The mark is on the disk before the first program is renamed, so that a machine that goes
	// down in between still takes the swap back when it comes up.
	if err := replaceFile(unit.path(swappedFile), nil, updateFileMode); err != nil {
		return err
	}
	if err := syncFolder(unit.path(updateFolder)); err != nil {
		return err
	}
	progress.isDatabaseCopied = true
	progress.areProgramsTouched = true
	build := stagedPart + "/" + releaserules.TopFolder(releaseVersion) + "/build/"
	for _, program := range panelPrograms {
		if err := copyProgram(unit.path(build+program), unit.path(programsFolder+"/"+program)); err != nil {
			return err
		}
	}
	return nil
}

// keepDatabase copies the database, and its journal when there is one, into previous with their
// owner and mode, so that going back also takes back a schema step the new panel-web made.
func (unit *UpdateUnit) keepDatabase() error {
	for _, file := range []string{panelDatabase, panelJournal} {
		kept := unit.path(previousPart + "/" + filepath.Base(file))
		uid, gid, mode, err := ownerAndMode(unit.path(file))
		if isMissing(err) {
			if err := os.Remove(kept); err != nil && !isMissing(err) {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if err := copyFileAs(unit.path(file), kept, mode, uid, gid); err != nil {
			return err
		}
	}
	return nil
}

// takeBack goes back from an update cut off after its programs were swapped, as step 8 does
// after a watch that did not hold: the root service found the result still running and started
// the unit again, which runs the new panel-root, so the watch waits for the result's From.
func (unit *UpdateUnit) takeBack(result rootapi.UpdateResult) error {
	unit.Logger.Printf("the update to %s was cut off after its programs were swapped: %s is put back", result.To, result.From)
	return unit.goBack(result, rootapi.UpdateReasonCutOff, time.Now(), &updateProgress{isDatabaseCopied: true, areProgramsTouched: true})
}

// goBack is step 8: it stops the pair, puts back what putInPlace changed, starts the old pair and
// watches it. When that watch holds, the result is failed with the reason, and only then does the
// old version count as running again; otherwise it is not_put_back.
func (unit *UpdateUnit) goBack(result rootapi.UpdateResult, reason string, since time.Time, progress *updateProgress) error {
	putBackErr := unit.putBack(progress)
	unit.writeJournal(since)
	if err := emptyFolder(unit.path(stagedPart)); err != nil {
		unit.Logger.Printf("staged was not emptied: %v", err)
	}
	result.Ended = time.Now().Unix()
	switch {
	case putBackErr != nil:
		result.State, result.Reason = rootapi.UpdateNotPutBack, "putting the previous version back failed: "+outputLine(putBackErr.Error())
	case !unit.watch(result.From, since):
		result.State, result.Reason = rootapi.UpdateNotPutBack, "the previous version did not keep running within 120 seconds"
	default:
		result.State, result.Reason = rootapi.UpdateFailed, reason
	}
	if err := unit.writeResult(result); err != nil {
		return errors.Join(err, putBackErr)
	}
	return errors.Join(putBackErr, removeIfThere(unit.path(swappedFile)))
}

// putBack stops the pair, puts back the programs and the database as they were kept, and starts
// the pair again.
func (unit *UpdateUnit) putBack(progress *updateProgress) error {
	if err := unit.retried(func() error { return unit.systemctl("stop", panelWebUnit, panelRootUnit) }); err != nil {
		return err
	}
	if progress.areProgramsTouched {
		for _, program := range panelPrograms {
			if err := copyProgram(unit.path(previousPart+"/"+program), unit.path(programsFolder+"/"+program)); err != nil {
				return err
			}
		}
	}
	if progress.isDatabaseCopied {
		if err := unit.putBackDatabase(); err != nil {
			return err
		}
	}
	return unit.retried(unit.startPair)
}

// retried runs a step until it succeeds or a watch's length has passed. A systemctl call can fail
// on the way back because something else, an admin's restart for one, acts on the same units at
// that moment; whether the old version runs is decided by the watch after it, not by one call.
func (unit *UpdateUnit) retried(step func() error) error {
	end := time.Now().Add(unit.WatchLength)
	for {
		err := step()
		if err == nil || !time.Now().Before(end) {
			return err
		}
		unit.Logger.Printf("a step of going back failed and is tried again: %v", err)
		time.Sleep(unit.LookPause)
	}
}

// putBackDatabase writes the kept copy as a temporary file beside the database and renames it
// over it, and removes a journal the copy did not have.
func (unit *UpdateUnit) putBackDatabase() error {
	for _, file := range []string{panelDatabase, panelJournal} {
		kept := unit.path(previousPart + "/" + filepath.Base(file))
		uid, gid, mode, err := ownerAndMode(kept)
		if isMissing(err) {
			if err := os.Remove(unit.path(file)); err != nil && !isMissing(err) {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if err := copyFileAs(kept, unit.path(file), mode, uid, gid); err != nil {
			return err
		}
	}
	return nil
}

// startPair clears systemd's start limit of a unit that crashed in a loop, then starts the root
// service before panel-web.
func (unit *UpdateUnit) startPair() error {
	if err := unit.systemctl("reset-failed", panelWebUnit, panelRootUnit); err != nil {
		return err
	}
	return unit.systemctl("start", panelRootUnit, panelWebUnit)
}

// watch looks at the pair once a second for the whole watch: it holds when NRestarts of neither
// unit grew at any look, both are active at its end, the root service answers with the version
// expected, and panel-web of that version has given its proof of life since the start.
func (unit *UpdateUnit) watch(expected string, since time.Time) bool {
	first, isRead := unit.readPair()
	end := time.Now().Add(unit.WatchLength)
	for time.Now().Before(end) {
		time.Sleep(unit.LookPause)
		looked, isLooked := unit.readPair()
		if !isRead && isLooked {
			first, isRead = looked, true
		}
		if isRead && isLooked && (looked[panelWebUnit].restarts > first[panelWebUnit].restarts || looked[panelRootUnit].restarts > first[panelRootUnit].restarts) {
			unit.Logger.Printf("a unit restarted during the watch of %s", expected)
			return false
		}
	}
	last, isLooked := unit.readPair()
	if !isLooked || last[panelWebUnit].state != "active" || last[panelRootUnit].state != "active" {
		unit.Logger.Printf("the pair of %s is not active at the end of the watch", expected)
		return false
	}
	if answered, err := unit.ReadRootVersion(); err != nil || answered != expected {
		unit.Logger.Printf("the root service answered the version %q (%v), not %s", answered, err, expected)
		return false
	}
	alive, found, err := readUpdateFile[proofOfLife](unit.path(aliveFile))
	if err != nil || !found || alive.Version != expected || alive.Moment < since.Unix() {
		unit.Logger.Printf("panel-web %s gave no proof of life since the start", expected)
		return false
	}
	return true
}

// unitLook is what systemctl show says of one unit.
type unitLook struct {
	state    string
	restarts int
}

// readPair reads ActiveState and NRestarts of both units.
func (unit *UpdateUnit) readPair() (map[string]unitLook, bool) {
	output, err := unit.System.Run(Command{Program: systemctlProgram, Arguments: []string{"show", panelWebUnit, panelRootUnit, "--property=ActiveState,NRestarts"}})
	if err != nil {
		return nil, false
	}
	blocks := logparse.ParseShowBlocks(string(output))
	if len(blocks) != 2 {
		return nil, false
	}
	looks := map[string]unitLook{}
	for position, name := range []string{panelWebUnit, panelRootUnit} {
		restarts, err := strconv.Atoi(blocks[position]["NRestarts"])
		if err != nil {
			return nil, false
		}
		looks[name] = unitLook{state: blocks[position]["ActiveState"], restarts: restarts}
	}
	return looks, true
}

// writeJournal keeps the last lines both units wrote since the moment in output.
func (unit *UpdateUnit) writeJournal(since time.Time) {
	arguments := []string{"--unit=" + panelWebUnit, "--unit=" + panelRootUnit, "--since=@" + strconv.FormatInt(since.Unix(), 10),
		"--lines=" + strconv.Itoa(journalLines), "--no-pager", "--quiet"}
	output, err := unit.System.Run(Command{Program: journalctlProgram, Arguments: arguments})
	if err != nil {
		unit.Logger.Printf("the journal was not read: %v", err)
	}
	if err := replaceFile(unit.path(outputFile), []byte(lastBytes(output, maxUpdateFileSize)), updateFileMode); err != nil {
		unit.Logger.Printf("the output was not written: %v", err)
	}
}

func (unit *UpdateUnit) systemctl(action string, units ...string) error {
	_, err := unit.System.Run(Command{Program: systemctlProgram, Arguments: append([]string{action}, units...)})
	return err
}

func (unit *UpdateUnit) writeResult(result rootapi.UpdateResult) error {
	return writeUpdateFile(unit.path(resultFile), result)
}

// fail writes the result as failed with the reason before anything was changed.
func (unit *UpdateUnit) fail(result rootapi.UpdateResult, reason string, cause error) error {
	result.State, result.Ended, result.Reason = rootapi.UpdateFailed, time.Now().Unix(), reason
	return errors.Join(cause, unit.writeResult(result))
}

// copyProgram copies a program as root's, 0755, by a temporary file renamed over the target.
func copyProgram(source, target string) error {
	return copyFileAs(source, target, programMode, os.Geteuid(), os.Getegid())
}
