package osupdates

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"

	"serverpanel/internal/logparse"
	"serverpanel/internal/steps"
)

// A package whose update takes effect only after a restart writes /run/reboot-required, and its
// name into /run/reboot-required.pkgs, as unattended-upgrade and the packages' own scripts do.
const (
	restartNeededFile   = "reboot-required"
	restartPackagesFile = "reboot-required.pkgs"
	// MaxRestartPackages is how many of the names the page shows at most.
	MaxRestartPackages = 20
)

// WhatRestart is what Activity calls the restart, as its entry and its one step.
const WhatRestart = "Restart the server"

// RestartNeed says whether an update waits for a restart, and of which packages; a name that
// breaks the package-name rule is left out.
type RestartNeed struct {
	IsNeeded bool
	Packages []string
}

// RestartNeed reads the two files under /run.
func (service *Service) RestartNeed() (RestartNeed, error) {
	_, err := fs.Stat(service.runFiles, restartNeededFile)
	if errors.Is(err, fs.ErrNotExist) {
		return RestartNeed{}, nil
	}
	if err != nil {
		return RestartNeed{}, err
	}
	listed, err := fs.ReadFile(service.runFiles, restartPackagesFile)
	if errors.Is(err, fs.ErrNotExist) {
		return RestartNeed{IsNeeded: true}, nil
	}
	if err != nil {
		return RestartNeed{}, err
	}
	return RestartNeed{IsNeeded: true, Packages: packagesOf(string(listed))}, nil
}

// packagesOf returns the names of the file, one per line, each once and in order, at most
// MaxRestartPackages of them.
func packagesOf(listed string) []string {
	var names []string
	for _, name := range strings.Fields(listed) {
		if len(names) == MaxRestartPackages {
			break
		}
		if logparse.IsPackage(name) && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// Restart restarts the server as one job of one step, done when the root service has answered.
// It is refused with ErrBusy while updates are being checked or installed, since a restart would
// cut apt off in the middle.
func (service *Service) Restart(ctx context.Context, watcher steps.Watcher) error {
	service.jobLock.Lock()
	defer service.jobLock.Unlock()
	if service.running.Job != NoJob {
		return ErrBusy
	}
	restart := steps.Step{Phrase: WhatRestart, Run: service.rootService.RestartServer}
	return steps.Run(ctx, watcher, "", []steps.Step{restart}, nil)
}
