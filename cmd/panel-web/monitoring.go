package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"runtime"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/databases"
	"serverpanel/internal/figures"
	"serverpanel/internal/firewall"
	"serverpanel/internal/ftp"
	"serverpanel/internal/mail"
	"serverpanel/internal/mailqueue"
	"serverpanel/internal/processes"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sitelogs"
	"serverpanel/internal/sites"
	"serverpanel/internal/usage"
)

// newFigures returns the monitoring's look and its history. The look reads the machine from the
// root folder, the network counters through the count of usage, which keeps owning that read
// (each works out its own growth), the processes through the read they keep, the access logs of
// the finished sites, the web server's status listener, the database server through the
// databases' one read at a time, the file systems and the disks' health from the root service, and
// the mail through the mail queue, which also holds the accounts at the daily limit, and the
// sign-ins from the journal, which go where signIns hands them.
func newFigures(database *sql.DB, usageCount *usage.Service, serverProcesses *processes.Service, domains *sites.Service, siteLogs sitelogs.Folder, serverDatabases *databases.Service, rootService rootapi.Client, serverMail *mailqueue.Service, signIns signInsReceiver) *figures.Service {
	return figures.New(database, figures.Reach{
		Machine:            os.DirFS("/"),
		InterfaceCounters:  interfaceCountersOf(usageCount),
		Processors:         runtime.NumCPU(),
		After:              time.After,
		LookAtProcesses:    serverProcesses.LookAt,
		VisitLogs:          visitLogsOf(domains, siteLogs),
		WebWorkers:         newWebWorkersReader(webStatusAddress, webStatusPathFile).read,
		ReadDatabaseStatus: serverDatabases.ReadServerFigures,
		FileSystems:        usageCount.FileSystems,
		ReadDiskHealth:     rootService.ReadDiskHealth,
		LookAtMail:         serverMail.LookAt,
		HoldMail:           serverMail.Hold,
		ReadSignIns:        rootService.ReadSignIns,
		NoteSignInFailures: signIns.noteFailures,
		NoteMailboxSignIns: signIns.noteMailboxSignIns,
	}, time.Now)
}

// signInsReceiver takes what the look read of the sign-ins: the failures go to the firewall,
// which keeps them and blocks after them, the mailboxes' sign-ins to their rows.
type signInsReceiver struct {
	firewall *firewall.Service
	mail     *mail.Service
	watch    firewall.Watch
}

// failureKinds are the firewall's kinds of the services the look reads failed sign-ins of.
var failureKinds = map[string]firewall.Kind{
	rootapi.SignInsOfSSH:       firewall.KindSSH,
	rootapi.SignInsOfMailboxes: firewall.KindMailboxes,
	figures.SignInsOfSMTP:      firewall.KindSMTP,
}

func (receiver signInsReceiver) noteFailures(ctx context.Context, service string, failures []rootapi.SignInFailure) error {
	kind, isKnown := failureKinds[service]
	if !isKnown {
		return fmt.Errorf("failed sign-ins of the unknown service %q", service)
	}
	return receiver.firewall.NoteFailures(ctx, kind, failures, receiver.watch)
}

func (receiver signInsReceiver) noteMailboxSignIns(ctx context.Context, signedIn []rootapi.SignedIn) error {
	signIns := make([]mail.MailboxSignIn, len(signedIn))
	for index, each := range signedIn {
		signIns[index] = mail.MailboxSignIn{Name: each.Name, Moment: time.UnixMicro(each.MomentMicro)}
	}
	return receiver.mail.NoteSignIns(ctx, signIns)
}

// isServerNameOf says whether a name typed at a failed sign-in is a username, or the sign-in name
// of an FTP account or a mailbox of a domain.
func isServerNameOf(store *accounts.Store, ftpAccounts *ftp.Service, mailService *mail.Service) firewall.IsServerName {
	return func(ctx context.Context, name string) (bool, error) {
		_, isUsername, err := store.Account(ctx, name)
		if err != nil || isUsername {
			return isUsername, err
		}
		isFTPAccount, err := ftpAccounts.IsSignInName(ctx, name)
		if err != nil || isFTPAccount {
			return isFTPAccount, err
		}
		return mailService.IsMailboxName(ctx, name)
	}
}

// sendersOf answers the account each key of Exim's log counts for: a username for its account,
// a domain or a pointer for the account that has it.
func sendersOf(store *accounts.Store, domains *sites.Service) func(ctx context.Context) (map[string]string, error) {
	return func(ctx context.Context) (map[string]string, error) {
		all, err := store.All(ctx)
		if err != nil {
			return nil, err
		}
		owners, err := domains.NameOwners(ctx)
		if err != nil {
			return nil, err
		}
		senders := make(map[string]string, len(all)+len(owners))
		for _, account := range all {
			senders[account.Username] = account.Username
		}
		for name, owner := range owners {
			senders[name] = owner.Username
		}
		return senders, nil
	}
}

// visitLogsOf lists the access logs of every finished domain and of its subdomains, each counted
// for the domain.
func visitLogsOf(domains *sites.Service, siteLogs sitelogs.Folder) func(ctx context.Context) ([]figures.VisitLog, error) {
	return func(ctx context.Context) ([]figures.VisitLog, error) {
		all, err := domains.All(ctx)
		if err != nil {
			return nil, err
		}
		var logs []figures.VisitLog
		for _, domain := range all {
			if domain.NotFinished {
				continue
			}
			labels, err := domains.Subdomains(ctx, domain.Name)
			if err != nil {
				return nil, err
			}
			for _, label := range append([]string{""}, labels...) {
				path := siteLogs.PathOf(sitelogs.Log{Domain: domain.Name, Subdomain: label, Kind: sitelogs.Visits})
				logs = append(logs, figures.VisitLog{Domain: domain.Name, Path: path})
			}
		}
		return logs, nil
	}
}

// interfaceCountersOf hands the look the counters of the interface 022 counts.
func interfaceCountersOf(usageCount *usage.Service) func(ctx context.Context) (figures.Counters, bool, error) {
	return func(ctx context.Context) (figures.Counters, bool, error) {
		name, reading, err := usageCount.InterfaceCounters(ctx)
		return figures.Counters{Received: reading.Received, Sent: reading.Sent}, name != "", err
	}
}
