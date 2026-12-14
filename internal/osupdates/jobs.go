package osupdates

import (
	"context"
	"errors"
	"log"
	"strconv"

	"serverpanel/internal/steps"
)

// Check now and Install all run in the background, each as an Activity entry, since apt may take
// an hour: the form is answered at once and the page loads again until the job has ended. One of
// them runs at a time; the other is refused while it does, and so is a restart.

// Job is what runs in the background.
type Job string

const (
	NoJob      Job = ""
	Checking   Job = "check"
	Installing Job = "install"
)

// What Activity calls the two jobs.
const (
	WhatCheck   = "Check for operating system updates"
	WhatInstall = "Install operating system updates"
)

// The steps of the two jobs.
const (
	fetchLists  = "Fetch the package lists"
	installAll  = "Install the updates"
	readWaiting = "Read what waits now"
)

// ErrBusy refuses a job or a restart while updates are being checked or installed.
var ErrBusy = errors.New("operating system updates are being checked or installed")

// Running is the job that runs and its Activity entry; Job is NoJob when none runs.
type Running struct {
	Job   Job
	Entry int64
}

// Watcher is a steps.Watcher that names the entry it wrote, for the page to lead to.
type Watcher interface {
	steps.Watcher
	Entry() int64
}

// Running returns the job that runs now.
func (service *Service) Running() Running {
	service.jobLock.Lock()
	defer service.jobLock.Unlock()
	return service.running
}

// StartCheck has apt fetch the package lists, in the background.
func (service *Service) StartCheck(ctx context.Context, watcher Watcher) error {
	fetch := steps.Step{Phrase: fetchLists, Run: service.rootService.RefreshUpdates}
	return service.start(ctx, Checking, watcher, []steps.Step{fetch})
}

// StartInstall has apt install what waits, in the background, and then reads what waits still.
func (service *Service) StartInstall(ctx context.Context, watcher Watcher) error {
	install := steps.Step{Phrase: installAll, Run: service.rootService.InstallUpdates}
	read := steps.Step{Phrase: readWaiting, Run: service.readAfterInstall}
	return service.start(ctx, Installing, watcher, []steps.Step{install, read})
}

// start begins the job's entry before it answers, so that the page the browser goes on to finds
// it, and runs the steps on a context of their own: the request ends long before they do.
func (service *Service) start(ctx context.Context, job Job, watcher Watcher, list []steps.Step) error {
	service.jobLock.Lock()
	defer service.jobLock.Unlock()
	if service.running.Job != NoJob {
		return ErrBusy
	}
	phrases := make([]string, len(list))
	for position, step := range list {
		phrases[position] = step.Phrase
	}
	watcher.Begin(ctx, "", phrases)
	service.running = Running{Job: job, Entry: watcher.Entry()}
	service.jobs.Add(1)
	go service.carryOut(context.WithoutCancel(ctx), job, watcher, list)
	return nil
}

func (service *Service) carryOut(ctx context.Context, job Job, watcher Watcher, list []steps.Step) {
	defer service.jobs.Done()
	defer service.endJob()
	if err := steps.Run(ctx, begun{watcher}, "", list, nil); err != nil {
		log.Printf("the operating system updates job %q failed: %v", job, err)
	}
}

func (service *Service) endJob() {
	service.forgetUpdates()
	service.jobLock.Lock()
	defer service.jobLock.Unlock()
	service.running = Running{}
}

// begun is the watcher of a job whose entry start wrote already.
type begun struct {
	Watcher
}

func (begun) Begin(context.Context, string, []string) {}

// readAfterInstall reads what waits after the upgrade and keeps it for the page.
func (service *Service) readAfterInstall(ctx context.Context) ([]string, error) {
	service.readLock.Lock()
	defer service.readLock.Unlock()
	updates, err := service.readAnew(ctx)
	if err != nil {
		return nil, err
	}
	switch len(updates.Waiting) {
	case 0:
		return []string{"Nothing waits now."}, nil
	case 1:
		return []string{"1 update waits now."}, nil
	}
	return []string{strconv.Itoa(len(updates.Waiting)) + " updates wait now."}, nil
}

// Wait returns when every job started has ended.
func (service *Service) Wait() {
	service.jobs.Wait()
}
