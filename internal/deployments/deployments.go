// Package deployments holds the deployments of the domains (142), in SQLite: a domain's
// repository, branch, deploy script and the public half of its deploy key, and the history of
// its last 20 deployments. A deployment runs in the background, as the account, in the root
// service's deploy unit; its row reads "running" until the root service answers.
//
// Where what is:
//
//	deployments.go  the tables, the service, the parts of the root service and of Source control it needs
//	store.go        reading and writing the rows
//	change.go       the repository, the deploy key, the deploy script and Remove
//	deploy.go       starting a deployment, its end, and the start of the panel
//
// Every change runs under the one lock of this package: the counts of what runs, the rows and the
// root service's key stay together.
package deployments

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/deployrules"
	"serverpanel/internal/rootapi"
)

// Schema holds the tables of this package, for accounts.UpgradeSchemaTo. A domain's deployment
// goes with its domain and its account, and its history with it.
const Schema = `
CREATE TABLE deployments (
	domain     TEXT PRIMARY KEY REFERENCES domains (name) ON DELETE CASCADE,
	username   TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	repository TEXT NOT NULL,
	branch     TEXT NOT NULL,
	script     TEXT NOT NULL,
	public_key TEXT NOT NULL,
	changed    INTEGER NOT NULL
) STRICT;
CREATE INDEX deployments_by_username ON deployments (username);
CREATE TABLE deployment_runs (
	number       INTEGER PRIMARY KEY,
	domain       TEXT NOT NULL REFERENCES deployments (domain) ON DELETE CASCADE,
	commit_id    TEXT NOT NULL,
	message      TEXT NOT NULL,
	started      INTEGER NOT NULL,
	milliseconds INTEGER NOT NULL,
	result       TEXT NOT NULL,
	output       TEXT NOT NULL,
	started_by   TEXT NOT NULL
) STRICT;
CREATE INDEX deployment_runs_by_domain ON deployment_runs (domain);
`

// RootService is the part of the root service the deployments need. Its errors are those of
// rootapi.Client.
type RootService interface {
	MakeDeployKey(ctx context.Context, fields rootapi.DeployKeyFields) (rootapi.DeployKey, []string, error)
	Deploy(ctx context.Context, fields rootapi.DeployFields) (rootapi.DeployResult, []string, error)
}

// GitServers says whether the admin added a git server to Source control.
type GitServers interface {
	IsAdded(ctx context.Context, place deployrules.Place) (bool, error)
}

// The form fields of the deployments, as accounts.FieldError.Field carries them.
const (
	FieldRepository = "repository"
	FieldBranch     = "branch"
	FieldScript     = "script"
)

// ErrBusy refuses a deployment while another of the account runs, or two run on the server.
var ErrBusy = errors.New("Another backup, restore or deployment is running. Try again in a moment.")

// The most deployments that run at one moment, as the root service counts them too.
const (
	maxRunningPerAccount = 1
	maxRunning           = 2
)

// Result is how a deployment ended, as its row holds it.
type Result string

const (
	Running   Result = "running"
	EndedWell Result = "ended well"
	Failed    Result = "failed"
)

// Deployment is the repository of a domain with its script and key.
type Deployment struct {
	Domain     string
	Username   string
	Repository string
	Branch     string
	Script     string
	// PublicKey is the base64 of the deploy key's public half.
	PublicKey string
}

// Run is one deployment of a domain's history.
type Run struct {
	Number int64
	Domain string
	// Commit and Message are what was checked out, as far as the deployment came.
	Commit    string
	Message   string
	Started   time.Time
	Took      time.Duration
	Result    Result
	Output    string
	StartedBy string
	// IsLive says this is the newest deployment of its domain that ended well.
	IsLive bool
}

// Service keeps the deployments. It answers with an *accounts.FieldError to show on the page,
// accounts.ErrNotAllowed, ErrBusy, a *sites.FailedError, or anything else, which is a failure of
// the panel.
type Service struct {
	database    *sql.DB
	accounts    *accounts.Store
	rootService RootService
	gitServers  GitServers
	now         func() time.Time

	// changes is held by every change of the rows and while a deployment is started.
	changes sync.Mutex
	// running counts the deployments whose end is not stored yet.
	running sync.WaitGroup
}

// New works on a database that holds the tables of Schema beside those of accounts and sites.
// now is the clock of the rows' moments and of how long a deployment took.
func New(database *sql.DB, accountStore *accounts.Store, rootService RootService, gitServers GitServers, now func() time.Time) *Service {
	return &Service{database: database, accounts: accountStore, rootService: rootService, gitServers: gitServers, now: now}
}

// alone runs a change under the lock. The context it hands on does not end with the browser's
// request: what the root service did is stored.
func (service *Service) alone(ctx context.Context, change func(ctx context.Context) error) error {
	service.changes.Lock()
	defer service.changes.Unlock()
	return change(context.WithoutCancel(ctx))
}
