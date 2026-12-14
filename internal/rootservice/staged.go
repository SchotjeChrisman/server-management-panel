package rootservice

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Staged files: the site files, the default-sites file, the pool files, the zone files and the
// list of zones are never loaded untested. Before such a file F is changed or removed, what it
// was is kept beside it: the old content as F.previous, or an empty F.absent when there was none.
// Neither name ends in .conf, so Apache and PHP-FPM skip them, and the name server reads only the
// files its list names. The reload operations test the configuration and then either drop what
// was kept or put it all back.
const (
	keptPreviousSuffix = ".previous"
	keptAbsentSuffix   = ".absent"
)

// stage writes the content of a staged file. A file that already holds it is left alone and
// nothing is kept.
func (job *job) stage(file string, content []byte) error {
	path := job.path(file)
	old, err := os.ReadFile(path)
	fileExists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if fileExists && bytes.Equal(old, content) {
		job.say("left %s as it is", file)
		return nil
	}
	if err := keepForPuttingBack(path, fileExists); err != nil {
		return err
	}
	if err := replaceFile(path, content, configurationFileMode); err != nil {
		return err
	}
	job.say("wrote %s", file)
	return nil
}

// stageRemoval removes a staged file; one that is not there is fine.
func (job *job) stageRemoval(file string) error {
	path := job.path(file)
	isThere, err := exists(path)
	if err != nil || !isThere {
		return err
	}
	if err := keepForPuttingBack(path, true); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	job.say("removed %s", file)
	return nil
}

// keepForPuttingBack keeps what a file was before its first change since the last reload. What
// is kept already is that state; a second change must not replace it with an untested one.
func keepForPuttingBack(path string, fileExists bool) error {
	for _, suffix := range []string{keptPreviousSuffix, keptAbsentSuffix} {
		isKept, err := exists(path + suffix)
		if err != nil || isKept {
			return err
		}
	}
	if !fileExists {
		return os.WriteFile(path+keptAbsentSuffix, nil, configurationFileMode)
	}
	// A second name for the old content: the new content arrives under a new file that is
	// renamed over the first name, and a removal takes only that name away.
	return os.Link(path, path+keptPreviousSuffix)
}

// replaceFile writes the content as a new file and renames it over the old one, so no reader
// ever sees half a file.
func replaceFile(path string, content []byte, mode fs.FileMode) error {
	newPath := path + newFileSuffix
	if err := writeFileWithMode(newPath, content, mode); err != nil {
		return err
	}
	return os.Rename(newPath, path)
}

func writeFileWithMode(path string, content []byte, mode fs.FileMode) error {
	if err := os.WriteFile(path, content, mode); err != nil {
		return err
	}
	// WriteFile takes the umask off the mode, and leaves the mode of a file that was there.
	return os.Chmod(path, mode)
}

// dropKept forgets what was kept: the staged files passed their test.
func (job *job) dropKept(kept []string) error {
	for _, keptFile := range kept {
		if err := os.Remove(job.path(keptFile)); err != nil {
			return err
		}
	}
	return nil
}

// putBackKept makes every staged file that has something kept what it was at the last reload.
func (job *job) putBackKept(kept []string) error {
	for _, keptFile := range kept {
		if previous, wasThere := strings.CutSuffix(keptFile, keptPreviousSuffix); wasThere {
			if err := os.Rename(job.path(keptFile), job.path(previous)); err != nil {
				return err
			}
			job.say("put back %s", previous)
			continue
		}
		absent := strings.TrimSuffix(keptFile, keptAbsentSuffix)
		if err := os.Remove(job.path(absent)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := os.Remove(job.path(keptFile)); err != nil {
			return err
		}
		job.say("removed %s again", absent)
	}
	return nil
}

// keptFiles lists what is kept beside the staged files of a folder, the files isStaged takes. A
// folder can hold files of others too (Ubuntu's own site and pool), which are never touched.
func (job *job) keptFiles(folder string, isStaged func(fileName string) bool) ([]string, error) {
	entries, err := os.ReadDir(job.path(folder))
	if err != nil {
		return nil, err
	}
	var kept []string
	for _, entry := range entries {
		for _, suffix := range []string{keptPreviousSuffix, keptAbsentSuffix} {
			if staged, isKept := strings.CutSuffix(entry.Name(), suffix); isKept && isStaged(staged) {
				kept = append(kept, filepath.Join(folder, entry.Name()))
			}
		}
	}
	return kept, nil
}
