package rootservice

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"serverpanel/internal/releaserules"
	"serverpanel/internal/rootapi"
)

// This file holds the places of Panel updates and the small files the root service and the update
// unit keep in /var/lib/server-panel-update: the result, the update that is staged, panel-web's
// proof of life and the output of a go-back. Each is written by a temporary file renamed over it,
// and read as a regular file within its bound, so no file there can make a reader wait.

const (
	updateFolder      = "/var/lib/server-panel-update"
	fetchedFolder     = "/var/lib/server-panel/update"
	panelStateFolder  = "/var/lib/server-panel"
	panelDatabase     = panelStateFolder + "/panel.db"
	panelJournal      = panelDatabase + "-journal"
	programsFolder    = "/usr/local/bin"
	updateUnit        = "server-panel-update.service"
	updateUnitFile    = "/etc/systemd/system/" + updateUnit
	panelWebUnit      = "panel-web.service"
	panelRootUnit     = "panel-root.service"
	updateFolderMode  = 0o700
	updateFileMode    = 0o600
	maxUpdateFileSize = 4096
)

// The parts of the update folder.
const (
	incomingPart = updateFolder + "/incoming"
	stagedPart   = updateFolder + "/staged"
	currentPart  = updateFolder + "/current"
	previousPart = updateFolder + "/previous"
	resultFile   = updateFolder + "/result"
	outputFile   = updateFolder + "/output"
	aliveFile    = updateFolder + "/alive"
	// stagedUpdateFile names the version and the entry of what staged holds.
	stagedUpdateFile = stagedPart + "/update"
	// swappedFile is there from the moment the update unit starts to swap the programs, with the
	// database kept in previous, until it has written the result: a result still running while
	// it is there is an update cut off after the swap, which is taken back.
	swappedFile = updateFolder + "/swapped"
)

// The programs an update replaces, by their names in /usr/local/bin and in a release's build folder.
var panelPrograms = []string{"panel-web", "panel-root"}

var errUpdatesNotInstalled = errors.New("this server cannot install updates; run deploy/install-server-care.sh")

// stagedUpdate is what the update unit is to install.
type stagedUpdate struct {
	Version string `json:"version"`
	Entry   int64  `json:"entry"`
}

// proofOfLife is the last read_panel_update: which version of panel-web asked, and when.
type proofOfLife struct {
	Version string `json:"version"`
	Moment  int64  `json:"moment"`
}

// checkUpdatesInstalled answers unreachable unless the update unit's file is there and the update
// folder is a folder of the user the root service runs as, root.
func (job *job) checkUpdatesInstalled() error {
	if err := job.checkInstalled(errUpdatesNotInstalled, updateUnitFile); err != nil {
		return err
	}
	info, err := os.Lstat(job.path(updateFolder))
	if isMissing(err) {
		return withCode(rootapi.CodeUnreachable, errUpdatesNotInstalled)
	}
	if err != nil {
		return withCode(rootapi.CodeUnreachable, err)
	}
	owner, hasOwner := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || !hasOwner || owner.Uid != uint32(os.Geteuid()) {
		return withCode(rootapi.CodeUnreachable, errUpdatesNotInstalled)
	}
	return nil
}

// readUpdateFile reads one of the small files into its form. A file that is not there is no
// error: found is false.
func readUpdateFile[Form any](path string) (form Form, found bool, err error) {
	file, _, err := openTextFile(path)
	if isMissing(err) {
		return form, false, nil
	}
	if err != nil {
		return form, false, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxUpdateFileSize+1))
	if err != nil {
		return form, false, err
	}
	if len(content) > maxUpdateFileSize {
		return form, false, fmt.Errorf("%s is larger than %d bytes", path, maxUpdateFileSize)
	}
	if err := json.Unmarshal(content, &form, json.RejectUnknownMembers(true)); err != nil {
		return form, false, fmt.Errorf("%s is not in its form: %w", path, err)
	}
	return form, true, nil
}

// writeUpdateFile writes one of the small files by a temporary file renamed over it.
func writeUpdateFile(path string, form any) error {
	content, err := json.Marshal(form)
	if err != nil {
		return err
	}
	return replaceFile(path, content, updateFileMode)
}

// readResult reads the result and checks it is in its form: a known state, an entry, versions.
func readResult(path string) (*rootapi.UpdateResult, error) {
	result, found, err := readUpdateFile[rootapi.UpdateResult](path)
	if err != nil || !found {
		return nil, err
	}
	isState := result.HasEnded() || result.State == rootapi.UpdateStaged || result.State == rootapi.UpdateRunning
	isEntry := result.Entry >= 1 && result.Entry <= rootapi.MaxUpdateEntry
	if !isState || !isEntry || !releaserules.IsVersion(result.To) || (result.From != releaserules.DevVersion && !releaserules.IsVersion(result.From)) {
		return nil, fmt.Errorf("%s is not in its form", path)
	}
	return &result, nil
}

// emptyFolder removes a folder with what it holds and makes it anew, empty, for root alone.
func emptyFolder(path string) error {
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	return os.Mkdir(path, updateFolderMode)
}

// copyFileAs copies a file to a temporary file beside the target, gives it the mode and owner,
// syncs it and renames it over the target, so the target is at every moment whole, old or new.
func copyFileAs(source, target string, mode os.FileMode, uid, gid int) error {
	from, err := os.Open(source)
	if err != nil {
		return err
	}
	defer from.Close()
	temporary := filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+newFileSuffix)
	to, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from)
	err = errors.Join(err, to.Chmod(mode), to.Chown(uid, gid), to.Sync(), to.Close())
	if err != nil {
		return errors.Join(err, os.Remove(temporary))
	}
	return os.Rename(temporary, target)
}

// syncFolder writes the names a folder holds to the disk, so that a file renamed into it is there
// after a crash of the machine.
func syncFolder(path string) error {
	folder, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(folder.Sync(), folder.Close())
}

// ownerAndMode returns the owner and the mode of a file.
func ownerAndMode(path string) (uid, gid int, mode os.FileMode, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, 0, 0, err
	}
	owner, hasOwner := info.Sys().(*syscall.Stat_t)
	if !hasOwner {
		return 0, 0, 0, fmt.Errorf("the owner of %s is not known", path)
	}
	return int(owner.Uid), int(owner.Gid), info.Mode().Perm(), nil
}

// lastLinesOf returns the lines of a text, its first line dropped when it was cut.
func lastLinesOf(text string) []string {
	var lines []string
	for line := range strings.Lines(text) {
		if line = strings.TrimRight(line, "\r\n"); line != "" {
			lines = append(lines, outputLine(line))
		}
	}
	if len(lines) > maxOutputLines {
		lines = lines[len(lines)-maxOutputLines:]
	}
	return lines
}
