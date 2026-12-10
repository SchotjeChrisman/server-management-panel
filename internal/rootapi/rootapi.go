// Package rootapi is everything the web part can ask the root service to do.
// Both programs import it, so the two sides cannot disagree about an operation or about what a username is.
package rootapi

// SocketPath is where panel-root listens and panel-web connects.
const SocketPath = "/run/server-panel/root.sock"

// MaxRequestBytes bounds the one line of JSON a request is.
const MaxRequestBytes = 4096

// AccountsGroup holds exactly the system users create_user made; delete_user touches no one else.
const AccountsGroup = "panel-accounts"

// WebUser is the only system user the root service takes requests from.
const WebUser = "panel"

type Operation string

const (
	CreateUser Operation = "create_user"
	DeleteUser Operation = "delete_user"
)

// Request is one line of JSON from the web part.
type Request struct {
	Operation Operation `json:"operation"`
	Username  string    `json:"username"`
}

// Answer is the one line of JSON the root service sends back.
// OK is true only when the system is in the state the request asked for.
type Answer struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}
