package rootapi

import "context"

// The SSH operations read what the SSH server does, write the panel's part of its configuration,
// the key file of root and those of the accounts with shell access, and expire the system user of
// an account that is kept out. Every rule of a key is package carerules'. One of them that is not
// done answers with a code alone in Error and the reason in Output: CodeInvalid, CodeUnreachable
// when there is no SSH server (write_account_ssh and lock_system_user need none), and CodeFailed,
// with what the SSH server's test or ssh-keygen said.

// SSHServer is the result of read_ssh.
type SSHServer struct {
	// Ports are the ports the server listens on and those its socket unit listens on, rising.
	Ports []int `json:"ports"`
	// PasswordAuthentication is what sshd -T reports: "yes" or "no".
	PasswordAuthentication string `json:"password_authentication"`
	// RootKeys are the keys in root's own two files, which the panel never changes.
	RootKeys []RootKey `json:"root_keys"`
	// KeyUses are the newest login with each key in the last 30 days.
	KeyUses []KeyUse `json:"key_uses"`
}

// RootKey is a key in root's own files: the key, its fingerprint, its comment made safe, and the
// file it is in.
type RootKey struct {
	SSHKey
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment"`
	File        string `json:"file"`
}

// KeyUse is the newest login of a login (root or a username) with a key of a fingerprint.
type KeyUse struct {
	Login       string `json:"login"`
	Fingerprint string `json:"fingerprint"`
	MomentUnix  int64  `json:"moment_unix"`
}

// ReadSSH asks the SSH server for its ports and its password setting, reads root's own key files
// and the logins with a key of the last 30 days.
func (client Client) ReadSSH(ctx context.Context) (SSHServer, error) {
	return read[SSHServer](ctx, client, ReadSSH, NoFields{})
}

// The words of ssh_password_logins: empty leaves the SSH server's own setting.
const (
	PasswordLoginsUnset = ""
	PasswordLoginsOn    = "on"
	PasswordLoginsOff   = "off"
)

// SSHServerFields are the fields of write_ssh_server.
type SSHServerFields struct {
	PasswordLogins string `json:"password_logins"`
}

// WriteSSHServer writes the panel's part of the SSH server's configuration, tests it and reloads
// the server. When the test fails the file that was there is put back.
func (client Client) WriteSSHServer(ctx context.Context, fields SSHServerFields) ([]string, error) {
	return client.change(ctx, WriteSSHServer, fields)
}

// SSHKey is a public key: its type and its base64, without comment or option.
type SSHKey struct {
	Type string `json:"type"`
	Key  string `json:"key"`
}

// RootKeysFields are the fields of write_root_keys: every key the panel gives root.
type RootKeysFields struct {
	Keys []SSHKey `json:"keys"`
}

// WriteRootKeys writes the panel's key file of root whole; without keys it removes it.
func (client Client) WriteRootKeys(ctx context.Context, fields RootKeysFields) ([]string, error) {
	return client.change(ctx, WriteRootKeys, fields)
}

// AccountSSHFields are the fields of write_account_ssh: whether the account has shell access, and
// every key it logs in with. Keys are only given with shell access.
type AccountSSHFields struct {
	Username    string   `json:"username"`
	ShellAccess bool     `json:"shell_access"`
	Keys        []SSHKey `json:"keys"`
}

// WriteAccountSSH sets the account's shell and writes its key file whole; without keys or without
// shell access it removes the file.
func (client Client) WriteAccountSSH(ctx context.Context, fields AccountSSHFields) ([]string, error) {
	return client.change(ctx, WriteAccountSSH, fields)
}

// LockSystemUserFields are the fields of lock_system_user.
type LockSystemUserFields struct {
	Username string `json:"username"`
	Locked   bool   `json:"locked"`
}

// LockSystemUser expires the account's system user, or clears its expiry date.
func (client Client) LockSystemUser(ctx context.Context, fields LockSystemUserFields) ([]string, error) {
	return client.change(ctx, LockSystemUser, fields)
}
