// Package panelupdate holds Panel updates (024): Check now, which asks GitHub Releases for the
// release the chosen channel takes and says whether it is offered; Update panel, which fetches
// that release, checks it and hands it to the root service, whose update unit installs it; the
// following of an update to its end, by whichever panel-web runs then; and the automatic look.
//
// Where what is:
//
//	panelupdate.go  the service, what it reaches, the table
//	client.go       the HTTP client every request to GitHub goes through
//	releases.go     the requests: the list of releases and the files of one
//	check.go        Check now and its outcome
//	update.go       Update panel: the Activity entry and its steps
//	closing.go      following an update to its end, from the start of panel-web too, and the messages
//	look.go         the automatic look
//
// The rules of a release are in releaserules, the key and the address in releasesource. It
// reaches the root service, the Activity log and the admins through interfaces cmd hands in.
package panelupdate

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sync"
	"time"

	"serverpanel/internal/releaserules"
	"serverpanel/internal/releasesource"
	"serverpanel/internal/rootapi"
)

// Schema is the table of this package: one row with the moment of the last automatic check and
// the last version the admins were told needs its install steps run by hand.
const Schema = `
CREATE TABLE panel_update_looks (
	only_row       INTEGER PRIMARY KEY CHECK (only_row = 1),
	last_automatic INTEGER NOT NULL,
	last_told      TEXT NOT NULL
) STRICT;
`

// The sentences of a panel that cannot check: Check now and Update panel are refused with them,
// and nothing is fetched.
var (
	ErrNoKey        = errors.New("Updates cannot be checked because the panel holds no release key.")
	ErrNoRepository = errors.New("Updates cannot be checked because this panel was built without the name of its repository.")
)

// RootService is what this package asks of the root service. Its errors are those of
// rootapi.Client.
type RootService interface {
	ReadRootVersion(ctx context.Context) (rootapi.RootVersion, error)
	StagePanelUpdate(ctx context.Context, fields rootapi.StagePanelUpdateFields) ([]string, error)
	ReadPanelUpdate(ctx context.Context, fields rootapi.ReadPanelUpdateFields) (rootapi.PanelUpdate, error)
}

// Entries is what this package asks of the Activity log: how many entries run, and the closing of
// an update's entry that an earlier panel-web may have begun.
type Entries interface {
	RunningCount(ctx context.Context) (int, error)
	Close(ctx context.Context, number int64, position int, output []string, hasFailed bool) (wasRunning bool, err error)
}

// Reach is what the service works with beside the database, the root service and the log.
type Reach struct {
	Source releasesource.Source
	// Client sends every request to GitHub; NewClient makes it.
	Client *http.Client
	// Own is the build of this panel-web.
	Own releaserules.Build
	// Folder is where panel-web puts what it fetched, /var/lib/server-panel/update.
	Folder string
	// Channel is the release channel of Administrator settings.
	Channel func() string
	// IsAutomatic says whether "Update the panel automatically" is ticked.
	IsAutomatic func() bool
	// TellAdmins sends every admin a message from the server.
	TellAdmins func(ctx context.Context, subject, text string) error
}

// Service checks for releases and updates the panel.
type Service struct {
	database *sql.DB
	root     RootService
	entries  Entries
	reach    Reach
	now      func() time.Time
	// pollPause is how long the following of an update waits between two reads; only tests give
	// another.
	pollPause time.Duration

	// checkLock lets one check run at a time, so a second press finds the first one's outcome.
	checkLock sync.Mutex
	// startLock lets one Update panel or automatic update be started at a time.
	startLock sync.Mutex

	lock sync.Mutex
	// last is the outcome of the last check; its Kind is NotChecked before the first.
	last Outcome
	// running is the update that runs; no Entry: none.
	running Running
	// pending is the version an automatic look offered while other entries ran; it is updated to
	// at the next look without a new check.
	pending string
	jobs    sync.WaitGroup
}

// Running is an update that runs: the version it installs and its Activity entry.
type Running struct {
	Version string
	Entry   int64
}

const updatePollPause = 5 * time.Second

// New builds the service. now is the clock.
func New(database *sql.DB, root RootService, entries Entries, reach Reach, now func() time.Time) *Service {
	return &Service{database: database, root: root, entries: entries, reach: reach, now: now, pollPause: updatePollPause}
}

// CheckReach says why the panel cannot check, or nil when it can: it holds a release key and the
// name of its repository.
func (service *Service) CheckReach() error {
	switch {
	case service.reach.Source.Key == nil:
		return ErrNoKey
	case service.reach.Source.Repository == "":
		return ErrNoRepository
	}
	return nil
}

// HoldsKey says whether the panel holds a release key.
func (service *Service) HoldsKey() bool {
	return service.reach.Source.Key != nil
}

// Own is the build of this panel-web.
func (service *Service) Own() releaserules.Build {
	return service.reach.Own
}

// ReleaseAddress is the page of a release on GitHub, made by the panel from its repository and the
// tag, and never read from an answer.
func (service *Service) ReleaseAddress(version releaserules.Version) string {
	return "https://github.com/" + service.reach.Source.Repository + "/releases/tag/" + version.Tag()
}

// Running returns the update that runs; no Entry: none.
func (service *Service) Running() Running {
	service.lock.Lock()
	defer service.lock.Unlock()
	return service.running
}

func (service *Service) setRunning(running Running) {
	service.lock.Lock()
	defer service.lock.Unlock()
	service.running = running
}

// RootVersion is the version the root service reports of itself.
func (service *Service) RootVersion(ctx context.Context) (string, error) {
	answer, err := service.root.ReadRootVersion(ctx)
	return answer.Version, err
}

// LastUpdate is how the last update stands, as the root service reads it.
func (service *Service) LastUpdate(ctx context.Context) (rootapi.PanelUpdate, error) {
	return service.root.ReadPanelUpdate(ctx, rootapi.ReadPanelUpdateFields{Version: service.reach.Own.Version})
}

// IsNotInstalled says whether the root service answered that this server cannot install updates.
func IsNotInstalled(err error) bool {
	var refused *rootapi.RefusedError
	return errors.As(err, &refused) && refused.Reason == rootapi.CodeUnreachable
}

// Wait returns when every update this panel-web started or followed has been followed to its end
// or given up.
func (service *Service) Wait() {
	service.jobs.Wait()
}
