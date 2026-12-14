package rootapi

import (
	"context"
	"time"
)

// The update operations read which operating-system updates wait, check for new ones and install
// them in the two apt units, set Ubuntu's automatic updates and restart the server. One of them
// that is not done answers with a code alone in Error and the reason in Output: CodeUnreachable
// when apt's units are not installed, CodeBusy while either apt unit runs, and CodeFailed, with
// the last lines of the unit's output for the two that start one.

// RefreshUpdatesAnswerWait and InstallUpdatesAnswerWait are how long the web part waits for the
// answer of refresh_updates and install_updates: the root service gives their units 330 and 3660
// seconds.
const (
	RefreshUpdatesAnswerWait = 340 * time.Second
	InstallUpdatesAnswerWait = 3670 * time.Second
)

// Updates is the result of read_updates.
type Updates struct {
	// Waiting are at most MaxWaitingUpdates updates in apt's order; HasMore says apt named more.
	Waiting []WaitingUpdate `json:"waiting"`
	HasMore bool            `json:"has_more"`
	// SkippedLines counts the Inst lines that did not fit their form.
	SkippedLines int `json:"skipped_lines"`
	// AutomaticInstall and AutomaticRestart are Automatic updates as apt's configuration has them
	// in effect.
	AutomaticInstall bool `json:"automatic_install"`
	AutomaticRestart bool `json:"automatic_restart"`
}

// MaxWaitingUpdates is how many waiting updates read_updates answers at most.
const MaxWaitingUpdates = 1000

// WaitingUpdate is a package apt would install: Installed is empty for one that would be new.
type WaitingUpdate struct {
	Package    string `json:"package"`
	Installed  string `json:"installed"`
	Available  string `json:"available"`
	IsSecurity bool   `json:"is_security"`
}

// ReadUpdates asks apt what an upgrade would install now, without the network, and reads
// Automatic updates from apt's configuration.
func (client Client) ReadUpdates(ctx context.Context) (Updates, error) {
	return read[Updates](ctx, client, ReadUpdates, NoFields{})
}

// RefreshUpdates runs apt-get update in its unit and waits for it.
func (client Client) RefreshUpdates(ctx context.Context) ([]string, error) {
	return client.waiting(RefreshUpdatesAnswerWait).change(ctx, RefreshUpdates, NoFields{})
}

// InstallUpdates runs the upgrade in its unit and waits for it.
func (client Client) InstallUpdates(ctx context.Context) ([]string, error) {
	return client.waiting(InstallUpdatesAnswerWait).change(ctx, InstallUpdates, NoFields{})
}

// AutomaticUpdatesFields are the fields of write_automatic_updates: whether Ubuntu installs
// updates by itself, and whether it restarts the server when one needs it.
type AutomaticUpdatesFields struct {
	Install bool `json:"install"`
	Restart bool `json:"restart"`
}

// WriteAutomaticUpdates writes the panel's apt file. When apt's configuration does not then have
// the two values, the file that was there is put back.
func (client Client) WriteAutomaticUpdates(ctx context.Context, fields AutomaticUpdatesFields) ([]string, error) {
	return client.change(ctx, WriteAutomaticUpdates, fields)
}

// RestartServer restarts the server.
func (client Client) RestartServer(ctx context.Context) ([]string, error) {
	return client.change(ctx, RestartServer, NoFields{})
}

// waiting is the client for an operation that waits for a unit longer than AnswerWait.
func (client Client) waiting(wait time.Duration) Client {
	if client.answerWait == 0 {
		client.answerWait = wait
	}
	return client
}
