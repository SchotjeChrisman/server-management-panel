package sshkeys

import (
	"context"
	"fmt"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/steps"
)

// sshdSaysNo is what sshd -T reports for a setting that is off.
const sshdSaysNo = "no"

// PasswordLoginsPhrase is what Activity calls turning password logins over SSH off or on.
func PasswordLoginsPhrase(turnOff bool) string {
	if turnOff {
		return "Turn password logins over SSH off"
	}
	return "Turn password logins over SSH on"
}

func (service *Service) passwordLogins() string {
	return service.settings.Current().Text(settings.SSHPasswordLogins)
}

func (service *Service) writeServerStep(passwordLogins string) steps.Step {
	fields := rootapi.SSHServerFields{PasswordLogins: passwordLogins}
	return steps.Step{Phrase: "Write the SSH server's configuration", Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.WriteSSHServer(ctx, fields)
	}}
}

// SetPasswordLogins turns password logins over SSH off or on, as one job that writes the panel's
// part of the SSH server's configuration. The setting is stored once the SSH server has taken it.
// It is not refused while root has no key: the panel stays reachable, and other system users may
// hold keys the panel does not see.
func (service *Service) SetPasswordLogins(ctx context.Context, turnOff bool, watcher steps.Watcher) error {
	word := rootapi.PasswordLoginsOn
	if turnOff {
		word = rootapi.PasswordLoginsOff
	}
	return service.alone(ctx, func(ctx context.Context) error {
		return steps.Run(ctx, watcher, "", []steps.Step{service.writeServerStep(word)}, func(ctx context.Context) error {
			return service.settings.SetSSHPasswordLogins(ctx, word)
		})
	})
}

// Overview is what SSH keys (030) shows.
type Overview struct {
	// IsInstalled is false when the server has no SSH server; nothing else is then read.
	IsInstalled bool
	// ArePasswordLoginsOff is what sshd -T reports, whatever the setting says.
	ArePasswordLoginsOff bool
	// Keys are the panel's keys in the order they were added, then the keys of root's own files.
	Keys []ShownKey
}

// ShownKey is a row of 030. A key in root's own files has no number, its comment as its name, no
// moment it was added, and the file it is in.
type ShownKey struct {
	Number      int64
	Name        string
	Login       string
	Type        string
	Fingerprint string
	Added       time.Time
	// LastUsed is the newest login with the key in the last 30 days; zero: none.
	LastUsed time.Time
	File     string
}

// IsRootsOwn says whether the key is in root's own files, which the panel never changes.
func (key ShownKey) IsRootsOwn() bool {
	return key.File != ""
}

// Overview reads what SSH keys shows: from the SSH server its password setting, root's own keys
// and the logins with a key, and the panel's keys.
func (service *Service) Overview(ctx context.Context) (Overview, error) {
	server, err := service.rootService.ReadSSH(ctx)
	if isNoSSHServer(err) {
		return Overview{}, nil
	}
	if err != nil {
		return Overview{}, fmt.Errorf("read the SSH server: %w", err)
	}
	stored, err := service.keysWhere(ctx, "1 = 1")
	if err != nil {
		return Overview{}, err
	}
	lastUsed := newestUses(server.KeyUses)
	overview := Overview{IsInstalled: true, ArePasswordLoginsOff: server.PasswordAuthentication == sshdSaysNo}
	for _, key := range stored {
		fingerprint := key.Fingerprint()
		overview.Keys = append(overview.Keys, ShownKey{
			Number: key.Number, Name: key.Name, Login: key.Login, Type: key.Type, Fingerprint: fingerprint, Added: key.Added,
			LastUsed: lastUsed[keyUse{key.Login, fingerprint}],
		})
	}
	for _, key := range server.RootKeys {
		overview.Keys = append(overview.Keys, ShownKey{
			Name: key.Comment, Login: RootLogin, Type: key.Type, Fingerprint: key.Fingerprint,
			LastUsed: lastUsed[keyUse{RootLogin, key.Fingerprint}], File: key.File,
		})
	}
	return overview, nil
}

// keyUse is a login with a key of a fingerprint.
type keyUse struct {
	login       string
	fingerprint string
}

func newestUses(uses []rootapi.KeyUse) map[keyUse]time.Time {
	newest := make(map[keyUse]time.Time, len(uses))
	for _, use := range uses {
		moment := time.Unix(use.MomentUnix, 0)
		pair := keyUse{use.Login, use.Fingerprint}
		if moment.After(newest[pair]) {
			newest[pair] = moment
		}
	}
	return newest
}

// Logins are the logins Add key offers: root, then every account with shell access by username.
func (service *Service) Logins(ctx context.Context) ([]string, error) {
	all, err := service.accounts.All(ctx)
	if err != nil {
		return nil, err
	}
	byUsername := make(map[string]accounts.Account, len(all))
	for _, account := range all {
		byUsername[account.Username] = account
	}
	logins := []string{RootLogin}
	for _, account := range all {
		if HasShellAccess(account, byUsername[account.Creator]) {
			logins = append(logins, account.Username)
		}
	}
	return logins, nil
}
