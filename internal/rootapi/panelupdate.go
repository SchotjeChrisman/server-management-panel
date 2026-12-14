package rootapi

import (
	"context"
	"time"
)

// The operations of Panel updates hand a fetched release to the root service, which checks it
// on its own and has the update unit install it, and read how the last update went. One that is
// not done answers with a code alone in Error and the reason in Output: CodeUnreachable when this
// server cannot install updates, CodeBusy while an update runs or the last one could not put the
// previous version back, CodeTooMany when there is not enough room, and CodeInvalid for a
// release that its checks refuse.

// StagePanelUpdateAnswerWait is how long the web part waits for the answer of
// stage_panel_update: the root service gives it 290 seconds, the time a tarball at its bounds
// takes to be copied, checked and unpacked.
const StagePanelUpdateAnswerWait = 300 * time.Second

// MaxUpdateEntry is the highest number of an Activity entry stage_panel_update takes, the
// highest whole number a JSON number holds exactly.
const MaxUpdateEntry = 9007199254740991

// StagePanelUpdateFields are the fields of stage_panel_update: the version of the release that
// panel-web fetched into its update folder, and the number of the update's Activity entry.
type StagePanelUpdateFields struct {
	Version string `json:"version"`
	Entry   int64  `json:"entry"`
}

// ReadPanelUpdateFields are the fields of read_panel_update: the asker's own version, which the
// root service keeps as panel-web's proof of life.
type ReadPanelUpdateFields struct {
	Version string `json:"version"`
}

// The states of an update's result; the last three are ended.
const (
	UpdateStaged     = "staged"
	UpdateRunning    = "running"
	UpdateDone       = "done"
	UpdateFailed     = "failed"
	UpdateNotPutBack = "not_put_back"
)

// The reasons of a failed result that the web part tells apart: the unit was cut off, and the
// new version did not keep running, so the previous one was put back.
const (
	UpdateReasonCutOff       = "The update was cut off before it ended."
	UpdateReasonNotKeptAlive = "the new version did not keep running within 120 seconds"
)

// UpdateResult is how the last update stands, as the root service and the update unit wrote it.
type UpdateResult struct {
	State string `json:"state"`
	// Entry is the number of the update's Activity entry.
	Entry int64 `json:"entry"`
	// From is the version the update replaces, To the one it installs.
	From string `json:"from"`
	To   string `json:"to"`
	// Started and Ended are Unix seconds; Ended is 0 while the update has not ended.
	Started int64 `json:"started"`
	Ended   int64 `json:"ended"`
	// Reason is why a failed update failed, or which step of putting back failed.
	Reason string `json:"reason"`
}

// HasEnded says whether the update is over: done, failed or not put back.
func (result UpdateResult) HasEnded() bool {
	return result.State == UpdateDone || result.State == UpdateFailed || result.State == UpdateNotPutBack
}

// PanelUpdate is the result of read_panel_update.
type PanelUpdate struct {
	// Result is nil when no update has ever run.
	Result *UpdateResult `json:"result"`
	// UnitRuns says whether the update unit runs now.
	UnitRuns bool `json:"unit_runs"`
	// Output is the last journal lines of the two units after an update that went back.
	Output []string `json:"output"`
	// PreviousVersion is the version of the programs kept from before the last update; empty
	// when none are kept.
	PreviousVersion string `json:"previous_version"`
}

// StagePanelUpdate hands the fetched release to the root service, which checks it, unpacks it and
// starts the update unit once its answer is written.
func (client Client) StagePanelUpdate(ctx context.Context, fields StagePanelUpdateFields) ([]string, error) {
	return client.waiting(StagePanelUpdateAnswerWait).change(ctx, StagePanelUpdate, fields)
}

// ReadPanelUpdate reads how the last update stands and records that panel-web of this version
// runs.
func (client Client) ReadPanelUpdate(ctx context.Context, fields ReadPanelUpdateFields) (PanelUpdate, error) {
	return read[PanelUpdate](ctx, client, ReadPanelUpdate, fields)
}
