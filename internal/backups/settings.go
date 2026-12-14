package backups

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"math/big"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/rootapi"
)

// "Restore settings": every row of a ticked part goes through the function the page of its
// feature calls, for the session's account, so every rule, limit, cap and name check of that page
// holds for a restore too and every change leaves the trace its page leaves. A row that is there
// gets the backup's values, one that is missing is created, one that is refused is counted with
// its reason, and nothing is deleted.

// Settings restores the rows of a manifest for the session's account. Each method creates a row
// that is missing and gives one that is there the backup's values; created says which. A refusal
// is an *accounts.FieldError with the page's sentence; any other error is a failure of the panel.
// A password is what a row the method creates gets until the sealed part puts its hash in place.
type Settings interface {
	Subdomain(ctx context.Context, domain, label string) (created bool, err error)
	Mailbox(ctx context.Context, domain string, mailbox backupfile.Mailbox, password string) (created bool, err error)
	Forwarder(ctx context.Context, domain string, forwarder backupfile.Forwarder) (created bool, err error)
	Autoresponder(ctx context.Context, domain string, autoresponder backupfile.Autoresponder) (created bool, err error)
	Vacation(ctx context.Context, domain string, vacation backupfile.Vacation) (created bool, err error)
	EmailSettings(ctx context.Context, domain string, settings backupfile.EmailSettings) error
	FTPAccount(ctx context.Context, domain string, account backupfile.FTPAccount, password string) (created bool, err error)
	FTPSettings(ctx context.Context, domain string, settings backupfile.FTPSettings) error
	// Database makes a missing database with its first user; one that is there is left as it is.
	Database(ctx context.Context, database, firstUser, password string) (created bool, err error)
	DatabaseUser(ctx context.Context, database, user, password string) (created bool, err error)
	// Certificate has a domain follow what the root service stored for it from the backup.
	Certificate(ctx context.Context, restored rootapi.RestoredCertificate) error
}

// PartOutcome counts what the restore of settings did with the rows of one part, and keeps the
// first rows it left out with their reasons.
type PartOutcome struct {
	Part    string       `json:"part"`
	Set     int          `json:"set"`
	Created int          `json:"created"`
	LeftOut int          `json:"left_out"`
	Reasons []RowProblem `json:"reasons"`
}

// RowProblem is a row the restore left out and why.
type RowProblem struct {
	Row    string `json:"row"`
	Reason string `json:"reason"`
}

// panelFailedReason is the reason of a row whose change failed in the panel, which the server's
// log says more of.
const panelFailedReason = "The panel could not do this; the log on the server says why."

func (outcome *PartOutcome) count(row string, created bool, err error) {
	var refused *accounts.FieldError
	switch {
	case err == nil && created:
		outcome.Created++
		return
	case err == nil:
		outcome.Set++
		return
	case errors.As(err, &refused):
		outcome.leaveOut(row, refused.Message)
	default:
		log.Printf("the restore of %s: %v", row, err)
		outcome.leaveOut(row, panelFailedReason)
	}
}

func (outcome *PartOutcome) leaveOut(row, reason string) {
	outcome.LeftOut++
	if len(outcome.Reasons) < backupfile.MaxTalliedNames {
		outcome.Reasons = append(outcome.Reasons, RowProblem{Row: row, Reason: reason})
	}
}

// partRestorer restores the rows one part holds in a manifest for the domains of the restore.
type partRestorer func(ctx context.Context, settings Settings, manifest backupfile.Manifest, domains []string, outcome *PartOutcome)

// partRestorers are the parts made of rows, in the order the plan restores them.
var partRestorers = []struct {
	part    string
	restore partRestorer
}{
	{backupfile.PartSubdomainLists, restoreSubdomains},
	{backupfile.PartPOPAccounts, restoreMailboxes},
	{backupfile.PartForwarders, restoreForwarders},
	{backupfile.PartAutoresponders, restoreAutoresponders},
	{backupfile.PartVacationMessages, restoreVacations},
	{backupfile.PartEmailSettings, restoreEmailSettings},
	{backupfile.PartFTPAccounts, restoreFTPAccounts},
	{backupfile.PartFTPSettings, restoreFTPSettings},
	{backupfile.PartDatabases, restoreDatabases},
}

// restoreSettings restores the parts made of rows that the restore works on, one after the
// other. An admin's stop is looked at between parts.
func (service *Service) restoreSettings(ctx context.Context, restoring *restoring, manifest backupfile.Manifest) error {
	for _, restorer := range partRestorers {
		if !restoring.has(restorer.part) {
			continue
		}
		if restoring.watcher.IsStopAsked(ctx) {
			return errStopped
		}
		outcome := PartOutcome{Part: restorer.part, Reasons: []RowProblem{}}
		restorer.restore(ctx, restoring.settings, manifest, restoring.domains, &outcome)
		restoring.summary.Settings = append(restoring.summary.Settings, outcome)
	}
	return nil
}

func restoreSubdomains(ctx context.Context, settings Settings, manifest backupfile.Manifest, domains []string, outcome *PartOutcome) {
	for _, domain := range domains {
		for _, label := range manifest.Subdomains[domain] {
			created, err := settings.Subdomain(ctx, domain, label)
			outcome.count(label+"."+domain, created, err)
		}
	}
}

func restoreMailboxes(ctx context.Context, settings Settings, manifest backupfile.Manifest, domains []string, outcome *PartOutcome) {
	for _, domain := range domains {
		for _, mailbox := range manifest.Mailboxes[domain] {
			created, err := settings.Mailbox(ctx, domain, mailbox, newPassword())
			outcome.count(mailbox.Name+"@"+domain, created, err)
		}
	}
}

func restoreForwarders(ctx context.Context, settings Settings, manifest backupfile.Manifest, domains []string, outcome *PartOutcome) {
	for _, domain := range domains {
		for _, forwarder := range manifest.Forwarders[domain] {
			created, err := settings.Forwarder(ctx, domain, forwarder)
			outcome.count(forwarder.Name+"@"+domain, created, err)
		}
	}
}

func restoreAutoresponders(ctx context.Context, settings Settings, manifest backupfile.Manifest, domains []string, outcome *PartOutcome) {
	for _, domain := range domains {
		for _, autoresponder := range manifest.Autoresponders[domain] {
			created, err := settings.Autoresponder(ctx, domain, autoresponder)
			outcome.count(autoresponder.Name+"@"+domain, created, err)
		}
	}
}

func restoreVacations(ctx context.Context, settings Settings, manifest backupfile.Manifest, domains []string, outcome *PartOutcome) {
	for _, domain := range domains {
		for _, vacation := range manifest.Vacations[domain] {
			created, err := settings.Vacation(ctx, domain, vacation)
			outcome.count(vacation.Mailbox+"@"+domain, created, err)
		}
	}
}

func restoreEmailSettings(ctx context.Context, settings Settings, manifest backupfile.Manifest, domains []string, outcome *PartOutcome) {
	for _, domain := range domains {
		if emailSettings, isInBackup := manifest.EmailSettings[domain]; isInBackup {
			outcome.count(domain, false, settings.EmailSettings(ctx, domain, emailSettings))
		}
	}
}

func restoreFTPAccounts(ctx context.Context, settings Settings, manifest backupfile.Manifest, domains []string, outcome *PartOutcome) {
	for _, domain := range domains {
		for _, account := range manifest.FTPAccounts[domain] {
			created, err := settings.FTPAccount(ctx, domain, account, newPassword())
			outcome.count(account.Local+"@"+domain, created, err)
		}
	}
}

func restoreFTPSettings(ctx context.Context, settings Settings, manifest backupfile.Manifest, domains []string, outcome *PartOutcome) {
	for _, domain := range domains {
		if ftpSettings, isInBackup := manifest.FTPSettings[domain]; isInBackup {
			outcome.count(domain, false, settings.FTPSettings(ctx, domain, ftpSettings))
		}
	}
}

// restoreDatabases makes each database with its first user when it is missing, then each of its
// other users; a database belongs to the account, not to a domain.
func restoreDatabases(ctx context.Context, settings Settings, manifest backupfile.Manifest, _ []string, outcome *PartOutcome) {
	for _, database := range manifest.Databases {
		firstUser := ""
		if len(database.Users) > 0 {
			firstUser = database.Users[0]
		}
		created, err := settings.Database(ctx, database.Name, firstUser, newPassword())
		outcome.count(database.Name, created, err)
		if err != nil {
			continue
		}
		for _, user := range database.Users {
			if created && user == firstUser {
				continue
			}
			userCreated, err := settings.DatabaseUser(ctx, database.Name, user, newPassword())
			outcome.count(user, userCreated, err)
		}
	}
}

// The password a mailbox, FTP account or database user that a restore creates gets by its rule,
// which nobody sees: the sealed part's hash takes its place.
const (
	passwordCharacters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	passwordLength     = 24
)

func newPassword() string {
	password := make([]byte, passwordLength)
	choices := big.NewInt(int64(len(passwordCharacters)))
	for index := range password {
		choice, err := rand.Int(rand.Reader, choices)
		if err != nil {
			panic(err)
		}
		password[index] = passwordCharacters[choice.Int64()]
	}
	return string(password)
}
