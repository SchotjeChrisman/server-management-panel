package rootapi

import (
	"context"
	"time"
)

// The service operations read the state of the units of carerules.Services, start, stop and
// restart one, and tell the version of panel-root. One of them that is not done answers with a
// code alone in Error and the reason in Output: CodeInvalid, and CodeFailed when a unit is not in
// the state asked for, with its last journal lines in Output.

// ControlServiceAnswerWait is how long the web part waits for the answer of control_service: the
// root service gives systemctl 120 seconds.
const ControlServiceAnswerWait = 130 * time.Second

// Services is the result of read_services: a state per unit of carerules.Services, in its order.
type Services struct {
	Units []UnitState `json:"units"`
}

// UnitState is what systemd says of a unit, and the version of its package. LoadState is
// "not-found" for a unit the server does not have. MemoryBytes and ActiveSinceUnix are 0 when
// systemd has no figure; Version is empty when the package is not installed.
type UnitState struct {
	Unit            string `json:"unit"`
	LoadState       string `json:"load_state"`
	ActiveState     string `json:"active_state"`
	SubState        string `json:"sub_state"`
	UnitFileState   string `json:"unit_file_state"`
	MemoryBytes     int64  `json:"memory_bytes"`
	ActiveSinceUnix int64  `json:"active_since_unix"`
	Version         string `json:"version"`
}

// ReadServices asks systemd for the state of the units and dpkg for the versions of their packages.
func (client Client) ReadServices(ctx context.Context) (Services, error) {
	return read[Services](ctx, client, ReadServices, NoFields{})
}

// ServiceFields are the fields of control_service: a unit of carerules.Services and one of its
// actions.
type ServiceFields struct {
	Unit   string `json:"unit"`
	Action string `json:"action"`
}

// ControlService starts, stops or restarts the unit and answers ok only when it is in the state
// asked for then.
func (client Client) ControlService(ctx context.Context, fields ServiceFields) ([]string, error) {
	return client.waiting(ControlServiceAnswerWait).change(ctx, ControlService, fields)
}

// RootVersion is the result of read_root_version.
type RootVersion struct {
	Version string `json:"version"`
}

// ReadRootVersion answers the version built into panel-root.
func (client Client) ReadRootVersion(ctx context.Context) (RootVersion, error) {
	return read[RootVersion](ctx, client, ReadRootVersion, NoFields{})
}
