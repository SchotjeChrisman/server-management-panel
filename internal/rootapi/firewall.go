package rootapi

import "context"

// The firewall operations write the whole firewall of the server from its description and read
// the failed FTP sign-ins that blocks are made after. Every rule of their fields is package
// carerules'. One of them that is not done answers with a code alone in Error and the reason in
// Output, as the cron operations do: CodeInvalid, CodeUnreachable when the firewall is not
// installed, and CodeFailed when the firewall unit did not load the file, with the unit's last
// journal lines in Output; the rules loaded before then stay.

// FirewallFields are the fields of write_firewall: the whole firewall. While Enabled is false the
// file takes the panel's table away and nothing else, whatever the rules and blocks say.
type FirewallFields struct {
	Enabled bool `json:"enabled"`
	// PanelPort is the port panel-web listens on, always open while the firewall is on.
	PanelPort int              `json:"panel_port"`
	Rules     []FirewallRule   `json:"rules"`
	Blocked   []BlockedAddress `json:"blocked"`
}

// FirewallRule is a rule that allows: its ports, protocol and source in the forms carerules'
// parsers return, the source empty for anywhere.
type FirewallRule struct {
	Ports    string `json:"ports"`
	Protocol string `json:"protocol"`
	Source   string `json:"source"`
}

// BlockedAddress is a block as carerules stores it, with the seconds it has left.
type BlockedAddress struct {
	Address string `json:"address"`
	Seconds int    `json:"seconds"`
}

// WriteFirewall writes the firewall file and has the firewall unit load it. When the load fails
// the file that was there is put back.
func (client Client) WriteFirewall(ctx context.Context, fields FirewallFields) ([]string, error) {
	return client.change(ctx, WriteFirewall, fields)
}

// FTPSignInFailuresFields are the fields of read_ftp_sign_in_failures: the failures after this
// moment, in seconds since 1970, are read.
type FTPSignInFailuresFields struct {
	Since int64 `json:"since"`
}

// FTPSignInFailures is the result of read_ftp_sign_in_failures: at most MaxFTPSignInFailures,
// oldest first, and whether ProFTPD's log held more after them.
type FTPSignInFailures struct {
	Failures []FTPSignInFailure `json:"failures"`
	HasMore  bool               `json:"has_more"`
}

// MaxFTPSignInFailures is how many failures one read answers at most.
const MaxFTPSignInFailures = 2000

// FTPSignInFailure is a failed FTP sign-in: its moment in seconds since 1970, the address it
// came from, as netip.Addr.String writes it, and the name typed when it passes
// monitorrules.IsKeptSignInName, else empty.
type FTPSignInFailure struct {
	MomentUnix int64  `json:"moment_unix"`
	Address    string `json:"address"`
	Name       string `json:"name"`
}

// ReadFTPSignInFailures reads the failed sign-ins in ProFTPD's log and the one before it.
func (client Client) ReadFTPSignInFailures(ctx context.Context, fields FTPSignInFailuresFields) (FTPSignInFailures, error) {
	return read[FTPSignInFailures](ctx, client, ReadFTPSignInFailures, fields)
}
