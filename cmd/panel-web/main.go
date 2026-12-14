// Command panel-web is the panel itself: the web pages, the accounts and the sessions.
// It runs without rights of its own and asks panel-root for what changes the system.
//
//	panel-web [flags]                           serves the panel over HTTPS
//	panel-web [flags] set-password <username>   sets a password read from standard input
//	panel-web [flags] set-hostname <name>       sets the name the panel answers under
//	panel-web [flags] two-step-off <username>   turns off an account's two-step sign-in
//	panel-web version                           prints its version, build moment and deploy number
package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/alerts"
	"serverpanel/internal/api"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/backups"
	"serverpanel/internal/certificates"
	"serverpanel/internal/checks"
	"serverpanel/internal/cronjobs"
	"serverpanel/internal/databases"
	"serverpanel/internal/deployments"
	"serverpanel/internal/dns"
	"serverpanel/internal/figures"
	"serverpanel/internal/files"
	"serverpanel/internal/firewall"
	"serverpanel/internal/ftp"
	"serverpanel/internal/gitservers"
	"serverpanel/internal/ips"
	"serverpanel/internal/lostpassword"
	"serverpanel/internal/mail"
	"serverpanel/internal/mailqueue"
	"serverpanel/internal/messages"
	"serverpanel/internal/notify"
	"serverpanel/internal/osupdates"
	"serverpanel/internal/panelupdate"
	"serverpanel/internal/perlmodules"
	"serverpanel/internal/processes"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/serverbackups"
	"serverpanel/internal/serverlogs"
	"serverpanel/internal/services"
	"serverpanel/internal/settings"
	"serverpanel/internal/signin"
	"serverpanel/internal/sitelogs"
	"serverpanel/internal/sites"
	"serverpanel/internal/sshkeys"
	"serverpanel/internal/steps"
	"serverpanel/internal/tlscert"
	"serverpanel/internal/usage"
	"serverpanel/internal/version"
	"serverpanel/internal/web"
	"serverpanel/internal/welcome"
)

const (
	defaultListenAddress = "127.0.0.1:2222"
	defaultDatabasePath  = "/var/lib/server-panel/panel.db"
	setPasswordCommand   = "set-password"
	setHostnameCommand   = "set-hostname"
	twoStepOffCommand    = "two-step-off"
	versionArgument      = "version"
	// updateFolderName is the folder beside the database where the panel puts a release it fetched.
	updateFolderName = "update"

	// readTimeout bounds how long a visitor may take to send one request, so that a connection
	// that sends nothing does not stay open for ever.
	readTimeout = 30 * time.Second

	// timeBetweenLooks is how often the running panel looks at what it also looks at when it starts.
	timeBetweenLooks = 24 * time.Hour
	// timeBetweenCertificateLooks is how often it looks at the certificates from Let's Encrypt.
	timeBetweenCertificateLooks = time.Hour
	// timeBetweenScheduleLooks is how often it looks whether a scheduled backup of the server is due.
	timeBetweenScheduleLooks = time.Minute
	// timeBetweenServerLooks is how often it looks at the server: whether a service went down.
	timeBetweenServerLooks = time.Minute
	// timeBetweenCountLooks is how often it looks whether a count of usage is due.
	timeBetweenCountLooks = time.Minute
	// timeBetweenPartitionLooks is how often it looks whether the partitions are due a check.
	timeBetweenPartitionLooks = time.Hour
	// firstPanelUpdateLook is how long after the start the panel first looks whether it updates
	// itself automatically, and timeBetweenPanelUpdateLooks how often after that.
	firstPanelUpdateLook        = time.Minute
	timeBetweenPanelUpdateLooks = time.Hour
)

// What every package that keeps tables hands the steps that bring a database file up to date:
// the tables that came with milestone 2, and those of milestones 3 to 10.
var (
	tableStatements = []string{
		accounts.Schema, signin.Schema, settings.Schema, messages.Schema, welcome.Schema,
		activity.Schema, apitokens.Schema, notify.Schema,
	}
	milestoneThreeStatements  = []string{ips.Schema, sites.Schema, activity.StepsSchema}
	milestoneFourStatements   = []string{dns.Schema}
	milestoneFiveStatements   = []string{ftp.Schema}
	milestoneSixStatements    = []string{databases.Schema}
	milestoneSevenStatements  = []string{mail.Schema, lostpassword.Schema}
	milestoneEightStatements  = []string{sites.CertificateSchema, certificates.Schema}
	milestoneNineStatements   = []string{cronjobs.Schema, gitservers.Schema, deployments.Schema, apitokens.DeploySchema, backups.Schema, backups.DatabaseBackupsSchema, serverbackups.Schema}
	milestoneTenStatements    = []string{services.Schema, firewall.Schema, sshkeys.Schema, usage.Schema, panelupdate.Schema, settings.LogBackupsAtLeastOneStep}
	milestoneElevenStatements = []string{
		figures.Schema, services.UptimeSchema, settings.MonitoringSinceStep, firewall.MonitoringSchema, mail.SignInSchema, checks.Schema,
		alerts.Schema, alerts.SeedStatement(runtime.NumCPU()),
	}
)

const (
	milestoneThree  = 3
	milestoneFour   = 4
	milestoneFive   = 5
	milestoneSix    = 6
	milestoneSeven  = 7
	milestoneEight  = 8
	milestoneNine   = 9
	milestoneTen    = 10
	milestoneEleven = 11
)

// upgradeSchema brings a database file up to date, one milestone's step after the other.
func upgradeSchema(ctx context.Context, database *sql.DB) error {
	if err := accounts.UpgradeSchema(ctx, database, tableStatements...); err != nil {
		return err
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, milestoneThree, milestoneThreeStatements...); err != nil {
		return err
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, milestoneFour, milestoneFourStatements...); err != nil {
		return err
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, milestoneFive, milestoneFiveStatements...); err != nil {
		return err
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, milestoneSix, milestoneSixStatements...); err != nil {
		return err
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, milestoneSeven, milestoneSevenStatements...); err != nil {
		return err
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, milestoneEight, milestoneEightStatements...); err != nil {
		return err
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, milestoneNine, milestoneNineStatements...); err != nil {
		return err
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, milestoneTen, milestoneTenStatements...); err != nil {
		return err
	}
	return accounts.UpgradeSchemaTo(ctx, database, milestoneEleven, milestoneElevenStatements...)
}

// places is where the panel listens, where it reaches panel-root, where it keeps its files and
// where it reads the logs of the sites and the root service's copy of its own pair.
type places struct {
	listenAddress  string
	socketPath     string
	setupCodePath  string
	tlsFolder      string
	siteLogsFolder string
	panelPairFile  string
	updateFolder   string
}

func main() {
	// The version is printed before anything is opened: build.sh runs it on the machine it builds on.
	if len(os.Args) == 2 && os.Args[1] == versionArgument {
		fmt.Println(version.Line())
		return
	}
	var where places
	flag.StringVar(&where.listenAddress, "listen", defaultListenAddress, "address to serve the panel on, over HTTPS")
	flag.StringVar(&where.setupCodePath, "setup-code", signin.SetupCodePath, "path of the file the setup code of first run is written to")
	flag.StringVar(&where.tlsFolder, "tls", tlscert.Folder, "folder of the certificate files")
	databasePath := flag.String("database", defaultDatabasePath, "path of the database file")
	flag.StringVar(&where.socketPath, "socket", rootapi.SocketPath, "path of the Unix socket of panel-root")
	flag.StringVar(&where.siteLogsFolder, "site-logs", rootapi.SiteLogsFolder, "folder the web server writes the logs of the sites to")
	flag.StringVar(&where.panelPairFile, "panel-pair", rootapi.PanelPairFile, "path of the copy of the panel's own certificate and key that panel-root writes")
	flag.Parse()
	where.updateFolder = filepath.Join(filepath.Dir(*databasePath), updateFolderName)

	ctx := context.Background()
	database, err := accounts.OpenDatabase(*databasePath)
	if err != nil {
		log.Fatal(err)
	}
	if err := accounts.CheckSchemaNotNewer(ctx, database); err != nil {
		log.Fatal(err)
	}
	store, err := accounts.NewStore(ctx, database)
	if err != nil {
		log.Fatal(err)
	}
	if err := upgradeSchema(ctx, database); err != nil {
		log.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		log.Fatal(err)
	}
	rootService := rootapi.Client{SocketPath: where.socketPath}
	service := accounts.NewService(store, rootService, rootapi.ValidUsername, time.Now)

	arguments := flag.Args()
	switch {
	case len(arguments) == 0:
		err = serve(ctx, database, store, service, settingsStore, where)
	case len(arguments) == 2 && arguments[0] == setPasswordCommand:
		err = setPassword(ctx, service, arguments[1], os.Stdin)
	case len(arguments) == 2 && arguments[0] == setHostnameCommand:
		// Only the rows of the sites are read: no address list, root service or DNS is needed.
		siteRows := sites.New(database, store, nil, settingsStore, nil, nil, time.Now)
		err = setHostname(ctx, settingsStore, siteRows.Answers, siteRows.LiesInAccountsDomain, arguments[1])
	case len(arguments) == 2 && arguments[0] == twoStepOffCommand:
		err = twoStepOff(ctx, store, signin.NewSessions(database, store, settingsStore, time.Now), arguments[1])
	default:
		err = fmt.Errorf("usage: panel-web [flags] [%s <username> | %s <name> | %s <username>]", setPasswordCommand, setHostnameCommand, twoStepOffCommand)
	}
	if err != nil {
		log.Fatal(err)
	}
}

// serve answers requests over HTTPS until it fails. Beside that it brings the certificates, the
// web server, the name server, the FTP server, the database server, the mail server, the cron jobs, the firewall and then SSH in step once, sends the notifications that wait, and once a day it looks at what it also looks
// at when it starts. After the start-up runs it looks at the certificates from Let's Encrypt once
// an hour, and from the start once a minute whether a scheduled backup of the server is due,
// whether a service went down, which blocks ran out and which FTP sign-ins failed, how many bytes
// the network carried, and whether a count of usage is due, and once an hour whether the
// partitions are due a check and what the disks say. Beside those, at the start of every minute of
// the clock, the monitoring's look writes what it sees of the server, and apart from every look the
// services that went down are started one after the other.
func serve(ctx context.Context, database *sql.DB, store *accounts.Store, service *accounts.Service, settingsStore *settings.Store, where places) error {
	panel, err := newServer(ctx, database, store, service, settingsStore, where)
	if err != nil {
		return err
	}
	if err := panel.certificates.OwnerLoadError(); err != nil {
		log.Printf("the certificate of the server's owner is not used: %v", err)
	}
	logOwnerCertificateRanOut(panel.certificates)
	if err := panel.certificates.ReadPanelPair(); err != nil {
		log.Print(err)
	}
	go panel.notifications.Run(ctx)
	go panel.notifications.RunAlerts(ctx)
	go panel.notifications.RunHeartbeat(ctx)
	go panel.lostPasswords.Run(ctx)
	go func() {
		// First: the mail servers and FTP serve the server's pair, which this run makes when
		// it is missing.
		panel.bringInStep(ctx, whatBringsCertificatesInStep, panel.serverCertificates.BringInStep)
		panel.bringInStep(ctx, whatBringsWebServerInStep, panel.sites.BringInStep)
		panel.bringInStep(ctx, whatBringsNameServerInStep, panel.zones.BringInStep)
		panel.bringInStep(ctx, whatBringsFTPServerInStep, panel.ftp.BringInStep)
		panel.bringInStep(ctx, whatBringsDatabaseServerInStep, panel.databases.BringInStep)
		panel.bringInStep(ctx, whatBringsMailServerInStep, panel.mail.BringInStep)
		panel.bringInStep(ctx, whatBringsCronJobsInStep, panel.cronJobs.BringInStep)
		panel.bringInStep(ctx, whatBringsFirewallInStep, panel.firewall.BringInStep)
		panel.bringInStep(ctx, whatBringsSSHInStep, panel.sshKeys.BringInStep)
		// Then the first look, which asks Let's Encrypt for the hostname as soon as the server
		// has the pairs this run kept.
		panel.lookAtCertificatesEveryHour(ctx)
	}()
	go panel.startScheduledBackupsWhenDue(ctx)
	go panel.lookAtServerEveryMinute(ctx)
	go panel.services.StartWhenAsked(ctx, panel.watchedAsPanelForServer)
	go panel.figures.LookEveryMinute(ctx, panel.lookForAlerts)
	go panel.checks.RunWhenDue(ctx)
	go panel.countUsageWhenDue(ctx)
	go panel.lookAtPartitionsEveryHour(ctx)
	go panel.panelUpdates.FollowFromStart(ctx, panel.updateAtStart)
	go panel.lookForPanelUpdates(ctx)
	go func() {
		for range time.Tick(timeBetweenLooks) {
			panel.lookAgain(ctx, settingsStore.Current().Hostnames())
		}
	}()
	if len(settingsStore.Current().Hostnames()) == 0 {
		log.Printf("no hostname is set: the panel answers on this machine only, as localhost; give it a name with: panel-web %s <name>", setHostnameCommand)
	}
	log.Printf("panel-web %s serving the panel on https://%s", version.Number, where.listenAddress)
	return panel.server.ListenAndServeTLS("", "")
}

// panel is the server that is ready to listen, with what the running program looks after
// beside it.
type panel struct {
	server       *http.Server
	certificates *tlscert.Certificates
	// serverCertificates keeps the server's two pairs, one of which certificates serves.
	serverCertificates *certificates.Service
	activity           *activity.Log
	notifications      *notify.Service
	lostPasswords      *lostpassword.Service
	sessions           *signin.Sessions
	sites              *sites.Service
	zones              *dns.Service
	ftp                *ftp.Service
	databases          *databases.Service
	mail               *mail.Service
	cronJobs           *cronjobs.Service
	serverBackups      *serverbackups.Service
	services           *services.Service
	firewall           *firewall.Service
	sshKeys            *sshkeys.Service
	osUpdates          *osupdates.Service
	usage              *usage.Service
	figures            *figures.Service
	checks             *checks.Service
	alerts             *alerts.Service
	settings           *settings.Store
	panelUpdates       *panelupdate.Service
	// updateAtStart is how the last update of the panel stood when this panel-web started.
	updateAtStart rootapi.PanelUpdate
}

// What the Activity log calls the nine start-up runs.
const (
	whatBringsCertificatesInStep   = "Bring the certificates in step"
	whatBringsWebServerInStep      = "Bring the web server in step"
	whatBringsNameServerInStep     = "Bring the name server in step"
	whatBringsFTPServerInStep      = "Bring the FTP server in step"
	whatBringsDatabaseServerInStep = "Bring the database server in step"
	whatBringsMailServerInStep     = "Bring the mail server in step"
	whatBringsCronJobsInStep       = "Bring the cron jobs in step"
	whatBringsFirewallInStep       = "Bring the firewall in step"
	whatBringsSSHInStep            = "Bring SSH in step"
)

// bringInStep is what the panel does once when it starts, for the certificates, the web server, the name server,
// the FTP server, the database server, the mail server, the cron jobs, the firewall and then SSH: the root service gets what it is
// to hold, as one Activity entry with its steps. A failure is logged and the panel serves all the
// same: the sites, the zones, FTP, the databases, the mail, the cron jobs, the firewall and SSH answer as they did before.
func (panel *panel) bringInStep(ctx context.Context, what string, run func(ctx context.Context, watcher steps.Watcher) error) {
	entry := activity.Entry{What: what, For: activity.ForServer, StartedBy: activity.StartedByPanel, Started: time.Now(), Result: activity.Failed}
	watcher := panel.activity.Watch(func(string) activity.Entry { return entry })
	err := run(ctx, watcher)
	if err == nil {
		return
	}
	log.Printf("%s failed: %v", what, err)
	if watcher.HasBegun() {
		return
	}
	// The run failed before its first step, so the watcher wrote no entry that says so.
	entry.Took = time.Since(entry.Started)
	if err := panel.activity.Record(ctx, entry); err != nil {
		log.Print(err)
	}
}

// lookAgain is what the running panel does once a day: the certificate it made itself is made
// anew when it nears its end, the root service keeps the server's two pairs, an owner's
// certificate that ran out is named, Activity loses the entries that are older than it keeps
// them, the tries of Let's Encrypt no brake counts go, and the sign-ins whose second step took
// too long go.
func (panel *panel) lookAgain(ctx context.Context, hostnames []string) {
	if err := panel.certificates.KeepSelfSigned(hostnames); err != nil {
		log.Printf("the self-signed certificate was not made again: %v", err)
	}
	if err := panel.serverCertificates.KeepServerCertificate(ctx, nil); err != nil {
		log.Printf("the server's certificates were not kept: %v", err)
	}
	logOwnerCertificateRanOut(panel.certificates)
	if err := panel.activity.RemoveOld(ctx); err != nil {
		log.Print(err)
	}
	if err := panel.serverCertificates.RemoveOldTries(ctx); err != nil {
		log.Printf("the old tries of Let's Encrypt were not removed: %v", err)
	}
	if err := panel.sessions.RemoveOldPendingSignIns(ctx); err != nil {
		log.Print(err)
	}
}

// lookAtCertificatesEveryHour has the certificates from Let's Encrypt looked at now and then once
// an hour, each look as Activity entries started by the panel. A look starts only when the one
// before has ended.
func (panel *panel) lookAtCertificatesEveryHour(ctx context.Context) {
	ticks := time.Tick(timeBetweenCertificateLooks)
	for {
		panel.serverCertificates.Look(ctx, panel.watchedAsPanel)
		<-ticks
	}
}

// startScheduledBackupsWhenDue looks once a minute whether the schedule of the server's backups
// has a run due, and starts it as an Activity entry started by the panel.
func (panel *panel) startScheduledBackupsWhenDue(ctx context.Context) {
	for range time.Tick(timeBetweenScheduleLooks) {
		watcher := panel.activity.Watch(func(string) activity.Entry {
			return activity.Entry{What: serverbackups.WhatNightlyBackup, For: activity.ForServer, StartedBy: activity.StartedByPanel}
		})
		err := panel.serverBackups.StartIfDue(ctx, activity.StartedByPanel, watcher)
		if err != nil && !errors.Is(err, serverbackups.ErrRunRuns) {
			log.Printf("the scheduled backup of the server was not started: %v", err)
		}
	}
}

// lookAtServerEveryMinute is the look every 60 seconds: it keeps the outages of the services,
// asks for a start of one that went down and tells the admins of it, removes the blocks that ran out, blocks the addresses of failed FTP sign-ins, and
// adds what the network carried to the month.
func (panel *panel) lookAtServerEveryMinute(ctx context.Context) {
	for range time.Tick(timeBetweenServerLooks) {
		if err := panel.services.LookForDown(ctx); err != nil {
			log.Printf("the look at the services failed: %v", err)
		}
		if err := panel.firewall.Look(ctx, panel.watchedAsPanelForServer); err != nil {
			log.Printf("the look at the firewall failed: %v", err)
		}
		if err := panel.usage.LookAtNetwork(ctx); err != nil {
			log.Printf("the look at the network counters failed: %v", err)
		}
	}
}

// countUsageWhenDue counts usage when the panel starts and looks once a minute after whether a
// count is due: at 00:10 for the day that ended, and at the start for the days missed while the
// panel was off. A count runs beside the looks, as it can take half an hour. After a count the
// failed sign-ins, the figures, the services' outages and starts, the checks' runs and outages and
// the resolved alerts older than they are kept go, the moment security updates began to wait is
// noted, and the admins who asked for it are told of the security updates that wait.
func (panel *panel) countUsageWhenDue(ctx context.Context) {
	ticks := time.Tick(timeBetweenCountLooks)
	for {
		hasCounted, err := panel.usage.CountWhenDue(ctx, panel.watchedAsPanelForServer)
		if err != nil {
			log.Printf("the count of usage failed: %v", err)
		}
		if hasCounted {
			if err := panel.firewall.RemoveOldFailures(ctx); err != nil {
				log.Print(err)
			}
			if err := panel.figures.RemoveOld(ctx); err != nil {
				log.Print(err)
			}
			if err := panel.services.RemoveOld(ctx); err != nil {
				log.Print(err)
			}
			if err := panel.checks.RemoveOld(ctx); err != nil {
				log.Print(err)
			}
			if err := panel.alerts.RemoveOld(ctx); err != nil {
				log.Print(err)
			}
			panel.tellOfSecurityUpdates(ctx)
		}
		<-ticks
	}
}

// tellOfSecurityUpdates notes since when security updates wait, for the alert rule "Updates", and
// tells the admins with the tick of those that wait, when any do.
func (panel *panel) tellOfSecurityUpdates(ctx context.Context) {
	updates, err := panel.osUpdates.Updates(ctx)
	security, isRead := securityUpdatesRead(updates, err)
	if !isRead {
		return
	}
	if err := panel.settings.NoteSecurityUpdates(ctx, security > 0, time.Now()); err != nil {
		log.Print(err)
	}
	if security > 0 {
		panel.notifications.TellOfSecurityUpdates(ctx, security)
	}
}

// securityUpdatesRead counts the security updates of a read of the waiting updates; isRead is
// false when the read failed, or the server has none of the panel's units for updates, which
// leaves what was noted as it was.
func securityUpdatesRead(updates rootapi.Updates, err error) (security int, isRead bool) {
	if osupdates.IsNotInstalled(err) {
		return 0, false
	}
	if err != nil {
		log.Printf("the waiting security updates were not read: %v", err)
		return 0, false
	}
	return securityUpdatesIn(updates), true
}

// lookForAlerts runs the alert rules after the minute look at the moment.
func (panel *panel) lookForAlerts(ctx context.Context, moment time.Time) {
	if err := panel.alerts.Look(ctx, moment); err != nil {
		log.Printf("the alert rules at %s: %v", moment.Format(time.TimeOnly), err)
	}
}

// securityUpdatesIn counts the waiting updates that come from a security pocket.
func securityUpdatesIn(updates rootapi.Updates) int {
	count := 0
	for _, update := range updates.Waiting {
		if update.IsSecurity {
			count++
		}
	}
	return count
}

// lookAtPartitionsEveryHour is the look every hour: it checks the partitions when the period of
// Server settings has passed since the last check, the first look included, and then has the
// monitoring write the file systems' day rows and the disks' health.
func (panel *panel) lookAtPartitionsEveryHour(ctx context.Context) {
	ticks := time.Tick(timeBetweenPartitionLooks)
	for {
		if err := panel.usage.CheckPartitionsWhenDue(ctx); err != nil {
			log.Printf("the look at the partitions failed: %v", err)
		}
		if err := panel.figures.LookAtDisks(ctx); err != nil {
			log.Printf("the look at the disks failed: %v", err)
		}
		<-ticks
	}
}

// lookForPanelUpdates is the automatic look for panel updates: a minute after the start and then
// once an hour.
func (panel *panel) lookForPanelUpdates(ctx context.Context) {
	time.Sleep(firstPanelUpdateLook)
	ticks := time.Tick(timeBetweenPanelUpdateLooks)
	for {
		panel.panelUpdates.Look(ctx, func(what string) panelupdate.Watcher {
			return panel.activity.Watch(func(string) activity.Entry {
				return activity.Entry{What: what, For: activity.ForServer, StartedBy: activity.StartedByPanel}
			})
		})
		<-ticks
	}
}

// watchedAsPanelForServer is the watcher of a job about the whole server the panel starts by itself.
func (panel *panel) watchedAsPanelForServer(what string) steps.Watcher {
	return panel.watchedAsPanel(what, "")
}

// watchedAsPanel is the watcher of a job the panel starts by itself, for an account or, without
// one, for the server.
func (panel *panel) watchedAsPanel(what, username string) steps.Watcher {
	return watchedAsPanelIn(panel.activity, what, username)
}

// watchedAsPanelIn is watchedAsPanel with the Activity log given, for what is put together before
// the panel is.
func watchedAsPanelIn(activityLog *activity.Log, what, username string) steps.Watcher {
	if username == "" {
		username = activity.ForServer
	}
	return activityLog.Watch(func(string) activity.Entry {
		return activity.Entry{What: what, For: username, StartedBy: activity.StartedByPanel}
	})
}

// newServer brings the panel into a state it can start from and returns the server that is
// ready to listen, with what serve looks after.
func newServer(ctx context.Context, database *sql.DB, store *accounts.Store, service *accounts.Service, settingsStore *settings.Store, where places) (*panel, error) {
	activityLog := activity.New(database, time.Now)
	rootService := rootapi.Client{SocketPath: where.socketPath}
	updateAtStart := readUpdateAtStart(ctx, rootService)
	if err := tidyActivity(ctx, activityLog, panelupdate.KeptEntry(updateAtStart)); err != nil {
		return nil, err
	}
	hasDomains := func(ctx context.Context) (bool, error) { return sites.AnyExists(ctx, database) }
	nameServers := func(ctx context.Context) (map[string]string, error) { return dns.NamesByAddress(ctx, database) }
	addresses := ips.New(database, store, rootService, net.InterfaceAddrs, hasDomains, nameServers)
	domains := sites.New(database, store, addresses, settingsStore, rootService, lookUpIPv4, time.Now)
	zones := dns.New(database, store, addresses, settingsStore, domains, rootService, time.Now)
	domains.UseZones(zones)
	ftpAccounts := ftp.New(database, store, domains, addresses, settingsStore, rootService)
	domains.UseFTP(ftpAccounts)
	databaseService := databases.New(database, store, domains, rootService, time.Now)
	mailService := mail.New(database, store, domains, addresses, zones, settingsStore, rootService, time.Now)
	domains.UseMail(mailService)
	zones.CallToFollowRecords(mailService.RecordsChanged)
	cronJobs := cronjobs.New(database, store, rootService, time.Now)
	sshKeys := sshkeys.New(database, store, rootService, settingsStore, time.Now)
	gitServers := gitservers.New(database, rootService, time.Now)
	deploymentService := deployments.New(database, store, rootService, gitServers, time.Now)
	// A deployment that read "running" lost the panel that waited for it; a deploy unit that
	// still runs keeps the root service answering busy for its account until it ends.
	if err := deploymentService.FailRunning(ctx); err != nil {
		return nil, err
	}
	// The databases are the step that can stop a delete halfway, so they are looked at before the
	// first step of any account the delete removes.
	service.CallToCheckDelete(databaseService.CheckRemovable)
	// Before the accounts that were not finished are cleared away: one of them may have FTP
	// accounts, sites, addresses and databases. The FTP accounts go first, while the account
	// still has the domains its anonymous FTP is on, and the sites, whose mail leaves with them,
	// before the address they answer on. The databases go last, directly before the system user,
	// whose delete the root service refuses while MariaDB holds anything under the account's
	// prefix, as it does while the mail servers hold a domain of the account. Its SSH keys are
	// only rows; the root service removes its key file with the system user.
	service.CallBeforeDelete(func(ctx context.Context, username string) error {
		if err := cronJobs.RemoveCrontabOf(ctx, username); err != nil {
			return err
		}
		if err := ftpAccounts.RemoveAllOf(ctx, username); err != nil {
			return err
		}
		if err := domains.RemoveSitesOf(ctx, username); err != nil {
			return err
		}
		if err := addresses.Release(ctx, username); err != nil {
			return err
		}
		if err := databaseService.RemoveAllOf(ctx, username); err != nil {
			return err
		}
		return sshKeys.RemoveKeysOf(ctx, username)
	})
	service.CallBeforeKeepingOut(sshKeys.LockBeforeKeptOut)
	// Each part follows also when the one before did not: a kept-out account must lose its FTP,
	// its database users, its mail, its crontab and its shell, have its system user locked, and
	// have what it still runs ended, last, so that a client that is cut off finds every sign-in
	// and SSH closed already and no cron job starts after.
	service.CallAfterChange(func(ctx context.Context, username string) error {
		return errors.Join(
			domains.WriteSitesOf(ctx, username), ftpAccounts.FollowAccount(ctx, username), databaseService.FollowAccount(ctx, username),
			mailService.FollowAccount(ctx, username), cronJobs.FollowAccount(ctx, username), sshKeys.FollowAccount(ctx, username),
			ftpAccounts.EndProcessesOf(ctx, username),
		)
	})
	// Before first run is looked at: an admin that was not finished must not keep first run closed.
	started := time.Now()
	cleared, err := service.ClearNotFinished(ctx)
	for _, username := range cleared {
		log.Printf("removed the account %s: it was not finished when the panel last stopped", username)
		entry := activity.Entry{
			What: "Delete the account " + username + ", which was not finished", For: username, StartedBy: activity.StartedByPanel,
			Started: started, Took: time.Since(started), Result: activity.Done,
		}
		if err := activityLog.Record(ctx, entry); err != nil {
			log.Print(err)
		}
	}
	// An account the database server still holds something of is cleared at a later start; the
	// panel serves meanwhile.
	if errors.Is(err, accounts.ErrStaysNotFinished) {
		log.Print(err)
	} else if err != nil {
		return nil, fmt.Errorf("clear away the accounts that were not finished: %w", err)
	}
	sessions := signin.NewSessions(database, store, settingsStore, time.Now)
	serverFirewall := firewall.New(database, rootService, settingsStore, panelPortOf(where.listenAddress), serverAddressesOf(addresses), sessions.ForgetAddress, isServerNameOf(store, ftpAccounts, mailService), time.Now)
	firstRun := signin.NewFirstRun(store, service, where.setupCodePath)
	isOpen, err := firstRun.Start(ctx)
	if err != nil {
		return nil, err
	}
	if isOpen {
		log.Printf("no account exists yet: open /first-run and give the setup code that is in the file %s", where.setupCodePath)
	}
	tlsCertificates, err := tlscert.Open(where.tlsFolder, where.panelPairFile, settingsStore.Current().Hostnames(), time.Now)
	if err != nil {
		return nil, err
	}
	serverCertificates := certificates.New(database, rootService, settingsStore, domains, time.Now, tlsCertificates.ReadPanelPair)
	reader := backupReader{sites: domains, certificates: serverCertificates, databases: databaseService, mail: mailService, ftp: ftpAccounts}
	backupService := backups.New(database, store, settingsStore, backups.RootServiceOf(rootService), reader, time.Now)
	// A backup that read "running" lost the panel that waited for it; the root service ended its
	// copy when the connection closed.
	if err := backupService.FailRunning(ctx); err != nil {
		return nil, err
	}
	serverBackups := serverbackups.New(database, store, settingsStore, rootService, backupService, time.Now)
	// A run that read "running" lost the panel that ran it; otherwise it would refuse every later run.
	if err := serverBackups.FailRunning(ctx); err != nil {
		return nil, err
	}
	tokens := apitokens.New(database, store, time.Now)
	notifications := notify.New(database, settingsStore, notify.NewSender(notify.PublicTransport()))
	notifications.CallToMail(mailForNotifications(mailService.Send))
	messageSystem := messages.New(database, store, time.Now)
	messageSystem.CallToMailCopies(mailService.Send, panelAddressOf(settingsStore, where.listenAddress))
	lostPasswords := lostpassword.New(database, store, settingsStore, service.ResetPassword, mailService.Send, time.Now)
	isTellingAdminsOfDownServices := func() bool { return settingsStore.Current().IsOn(settings.NotifyAdminsOfDownService) }
	serverServices := services.New(database, rootService, services.Machine{Files: os.DirFS("/"), Processors: runtime.NumCPU()},
		isTellingAdminsOfDownServices, messageSystem.SendFromServerToAdmins, time.Now)
	usageCount := usage.New(database, store, rootService, usage.Reach{
		NameOwners:            nameOwnersOf(domains),
		DatabaseBytes:         databaseService.BytesOf,
		NetworkInterface:      networkInterfaceOf(addresses),
		Machine:               os.DirFS("/"),
		SetSuspended:          suspendedByPanel(service, store, activityLog),
		SendMessage:           messageSystem.SendFromServer,
		TellAdmins:            messageSystem.SendFromServerToAdmins,
		SendMail:              mailWhenServerSends(mailService),
		IsSuspendingResellers: func() bool { return settingsStore.Current().IsOn(settings.SuspendResellerOverBandwidth) },
		IsOverselling:         func() bool { return settingsStore.Current().IsOn(settings.Overselling) },
		PartitionWarning:      partitionWarningOf(settingsStore),
	}, time.Now)
	backupService.CallToReadDiskSpace(usageCount.DiskBytesOf)
	service.CallOnSuspensionByPerson(usageCount.NoteSuspensionByPerson)
	service.CallToCheckHandingOut(usageCount.CheckHandingOut)
	serverProcesses := processes.New(rootService, serverServices.Uptime, time.Now)
	// The pages and the look read the database server through one service, which asks one read at
	// a time.
	pageDatabases := databases.New(database, store, domains, rootService, time.Now)
	siteLogs := sitelogs.Folder{Path: where.siteLogsFolder, Zone: time.Local}
	serverMail := mailqueue.New(rootService, mailqueue.Reach{Senders: sendersOf(store, domains), SendMessage: messageSystem.SendFromServer})
	watchedAsPanelForServer := func(what string) steps.Watcher { return watchedAsPanelIn(activityLog, what, "") }
	signIns := signInsReceiver{firewall: serverFirewall, mail: mailService, watch: watchedAsPanelForServer}
	siteChecks := newChecks(database, store, domains, addresses, settingsStore, mailService)
	serverFigures := newFigures(database, usageCount, serverProcesses, domains, siteLogs, pageDatabases, rootService, serverMail, signIns)
	osUpdates := osupdates.New(rootService, os.DirFS("/run"), time.Now)
	siteAlerts := newAlerts(database, alertSources{
		figures: serverFigures, usage: usageCount, services: serverServices, checks: siteChecks, firewall: serverFirewall,
		certificates: serverCertificates, serverBackups: serverBackups, settings: settingsStore, notifications: notifications,
		panelAddress: panelAddressOf(settingsStore, where.listenAddress),
	})
	panelUpdates := newPanelUpdates(database, rootService, activityLog, settingsStore, messageSystem, where.updateFolder)
	welcomes := welcome.NewStore(database)
	apiHandler := api.NewHandler(api.Parts{
		Accounts: service, Tokens: tokens, Sessions: sessions, FirstRun: firstRun, LostPassword: lostPasswords,
		Settings: settingsStore, Notifications: notifications, Activity: activityLog, Sites: domains, IPs: addresses, DNS: zones, Usage: usageCount,
		Deployments: deploymentService, IsOverDiskLimit: usageCount.IsOverDiskLimit, SetupCodePath: where.setupCodePath,
		Welcome: welcomes, Messages: messageSystem, Mail: mailService, Now: time.Now,
	})
	server := &http.Server{
		Addr: where.listenAddress,
		Handler: web.NewHandler(web.Parts{
			Accounts:        service,
			Sessions:        sessions,
			Settings:        settingsStore,
			Messages:        messageSystem,
			Welcome:         welcomes,
			Activity:        activityLog,
			Notifications:   notifications,
			IPs:             addresses,
			Sites:           domains,
			DNS:             zones,
			Files:           files.New(rootService),
			FTP:             ftpAccounts,
			Databases:       pageDatabases,
			Mail:            mailService,
			CronJobs:        cronJobs,
			GitServers:      gitServers,
			Deployments:     deploymentService,
			Backups:         backupService,
			ServerBackups:   serverBackups,
			SiteLogs:        siteLogs,
			PerlModules:     perlmodules.New(perlmodules.LibraryFolders, time.Now),
			Services:        serverServices,
			Firewall:        serverFirewall,
			SSHKeys:         sshKeys,
			OSUpdates:       osUpdates,
			ServerLogs:      serverlogs.New(rootService),
			PanelUpdates:    panelUpdates,
			Usage:           usageCount,
			Figures:         serverFigures,
			Processes:       serverProcesses,
			MailQueue:       serverMail,
			Checks:          siteChecks,
			Alerts:          siteAlerts,
			API:             apiHandler,
			KeepCertificate: tlsCertificates.KeepSelfSigned,
			Certificates:    serverCertificates,
			Now:             time.Now,
		}),
		ReadTimeout: readTimeout,
		// Certificates stays empty, so the choice is made anew for every connection.
		TLSConfig: &tls.Config{GetCertificate: tlsCertificates.Choose},
	}
	running := &panel{
		server: server, certificates: tlsCertificates, serverCertificates: serverCertificates, activity: activityLog, notifications: notifications, lostPasswords: lostPasswords, sessions: sessions,
		sites: domains, zones: zones, ftp: ftpAccounts, databases: databaseService, mail: mailService, cronJobs: cronJobs,
		serverBackups: serverBackups, services: serverServices, firewall: serverFirewall, sshKeys: sshKeys, osUpdates: osUpdates, usage: usageCount,
		figures: serverFigures, checks: siteChecks, alerts: siteAlerts, settings: settingsStore, panelUpdates: panelUpdates, updateAtStart: updateAtStart,
	}
	// The brake tells of a failure while sign-ins wait for it, so the firewall stores it and
	// blocks beside them.
	sessions.CallOnAddressFailure(func(failure signin.AddressFailure) {
		go func() {
			err := serverFirewall.NotePanelFailure(ctx, failure.Address, failure.TypedName, failure.Moment, failure.BlockedUntil, running.watchedAsPanelForServer)
			if err != nil {
				log.Printf("a failed panel sign-in from %s was not noted by the firewall: %v", failure.Address, err)
			}
		}()
	})
	// "Signed in today" of Sign-in attempts counts the sign-ins the sessions tell of.
	sessions.CallOnSignIn(func(signIn signin.SignInDone) {
		go func() {
			if err := serverFirewall.NotePanelSignIn(ctx, signIn.Username, signIn.Moment, signIn.IsSecondStepAsked); err != nil {
				log.Printf("the sign-in of %s was not noted: %v", signIn.Username, err)
			}
		}()
	})
	return running, nil
}

// panelPortOf returns the port of the address the panel listens on, which its firewall keeps open.
func panelPortOf(listenAddress string) int {
	// The panel does not serve at all with a listen address that has no port.
	_, portText, _ := net.SplitHostPort(listenAddress)
	port, _ := strconv.Atoi(portText)
	return port
}

// serverAddressesOf returns the addresses the server carries: those of the panel's address list
// and those of the network interfaces.
func serverAddressesOf(addresses *ips.Service) firewall.ServerAddresses {
	return func(ctx context.Context) ([]netip.Addr, error) {
		listed, err := addresses.Addresses(ctx)
		if err != nil {
			return nil, err
		}
		interfaces, err := net.InterfaceAddrs()
		if err != nil {
			return nil, fmt.Errorf("read the addresses of the network interfaces: %w", err)
		}
		var carried []netip.Addr
		for _, text := range listed {
			if address, err := netip.ParseAddr(text); err == nil {
				carried = append(carried, address)
			}
		}
		for _, interfaceAddress := range interfaces {
			if prefix, err := netip.ParsePrefix(interfaceAddress.String()); err == nil {
				carried = append(carried, prefix.Addr())
			}
		}
		return carried, nil
	}
}

// panelAddressOf returns where accounts sign in, for the mail the panel sends: the hostname with
// the port the panel listens on, or nothing while the panel has no hostname.
func panelAddressOf(settingsStore *settings.Store, listenAddress string) messages.PanelAddress {
	// The panel does not serve at all with a listen address that has no port.
	_, port, _ := net.SplitHostPort(listenAddress)
	return func() (string, string) {
		hostname := settingsStore.Current().Text(settings.Hostname)
		if hostname == "" {
			return "", ""
		}
		return hostname, "https://" + net.JoinHostPort(hostname, port)
	}
}

// lookUpIPv4 asks the server's resolver for the IPv4 addresses of a name, for "Points at this
// server" of Domain pointers.
func lookUpIPv4(ctx context.Context, name string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip4", name)
}

// tidyActivity is what the start of the panel does to the Activity log: whatever was still
// running when the panel last stopped did not finish, but for the update of the panel the update
// unit's result names, which is closed from that result; and entries older than the log keeps
// them go.
func tidyActivity(ctx context.Context, activityLog *activity.Log, keptUpdate int64) error {
	if err := activityLog.FailRunningExcept(ctx, keptUpdate); err != nil {
		return err
	}
	return activityLog.RemoveOld(ctx)
}

func logOwnerCertificateRanOut(certificates *tlscert.Certificates) {
	if end, ranOut := certificates.OwnerRanOut(); ranOut {
		log.Printf("the certificate of the server's owner ran out on %s: the self-signed one answers in its place", end.Format(time.DateOnly))
	}
}
