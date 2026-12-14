// Command panel-web is the panel itself: the web pages, the accounts and the sessions.
// It runs without rights of its own and asks panel-root for what changes the system.
//
//	panel-web [flags]                           serves the panel over HTTPS
//	panel-web [flags] set-password <username>   sets a password read from standard input
//	panel-web [flags] set-hostname <name>       sets the name the panel answers under
//	panel-web [flags] two-step-off <username>   turns off an account's two-step sign-in
package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/api"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/messages"
	"serverpanel/internal/notify"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/signin"
	"serverpanel/internal/tlscert"
	"serverpanel/internal/web"
	"serverpanel/internal/welcome"
)

const (
	defaultListenAddress = "127.0.0.1:2222"
	defaultDatabasePath  = "/var/lib/server-panel/panel.db"
	setPasswordCommand   = "set-password"
	setHostnameCommand   = "set-hostname"
	twoStepOffCommand    = "two-step-off"

	// readTimeout bounds how long a visitor may take to send one request, so that a connection
	// that sends nothing does not stay open for ever.
	readTimeout = 30 * time.Second

	// timeBetweenLooks is how often the running panel looks at what it also looks at when it starts.
	timeBetweenLooks = 24 * time.Hour
)

// tableStatements is what every package that keeps tables hands the step that brings a database
// file up to date.
var tableStatements = []string{
	accounts.Schema, signin.Schema, settings.Schema, messages.Schema, welcome.Schema,
	activity.Schema, apitokens.Schema, notify.Schema,
}

// places is where the panel listens and where it keeps its files.
type places struct {
	listenAddress string
	setupCodePath string
	tlsFolder     string
}

func main() {
	var where places
	flag.StringVar(&where.listenAddress, "listen", defaultListenAddress, "address to serve the panel on, over HTTPS")
	flag.StringVar(&where.setupCodePath, "setup-code", signin.SetupCodePath, "path of the file the setup code of first run is written to")
	flag.StringVar(&where.tlsFolder, "tls", tlscert.Folder, "folder of the certificate files")
	databasePath := flag.String("database", defaultDatabasePath, "path of the database file")
	socketPath := flag.String("socket", rootapi.SocketPath, "path of the Unix socket of panel-root")
	flag.Parse()

	ctx := context.Background()
	database, err := accounts.OpenDatabase(*databasePath)
	if err != nil {
		log.Fatal(err)
	}
	store, err := accounts.NewStore(ctx, database)
	if err != nil {
		log.Fatal(err)
	}
	if err := accounts.UpgradeSchema(ctx, database, tableStatements...); err != nil {
		log.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		log.Fatal(err)
	}
	rootService := rootapi.Client{SocketPath: *socketPath}
	service := accounts.NewService(store, rootService, rootapi.ValidUsername, time.Now)

	arguments := flag.Args()
	switch {
	case len(arguments) == 0:
		err = serve(ctx, database, store, service, settingsStore, where)
	case len(arguments) == 2 && arguments[0] == setPasswordCommand:
		err = setPassword(ctx, service, arguments[1], os.Stdin)
	case len(arguments) == 2 && arguments[0] == setHostnameCommand:
		err = setHostname(ctx, settingsStore, arguments[1])
	case len(arguments) == 2 && arguments[0] == twoStepOffCommand:
		err = twoStepOff(ctx, store, signin.NewSessions(database, store, settingsStore, time.Now), arguments[1])
	default:
		err = fmt.Errorf("usage: panel-web [flags] [%s <username> | %s <name> | %s <username>]", setPasswordCommand, setHostnameCommand, twoStepOffCommand)
	}
	if err != nil {
		log.Fatal(err)
	}
}

// serve answers requests over HTTPS until it fails. Beside that it sends the notifications that
// wait, and once a day it looks at what it also looks at when it starts.
func serve(ctx context.Context, database *sql.DB, store *accounts.Store, service *accounts.Service, settingsStore *settings.Store, where places) error {
	panel, err := newServer(ctx, database, store, service, settingsStore, where)
	if err != nil {
		return err
	}
	if err := panel.certificates.OwnerLoadError(); err != nil {
		log.Printf("the certificate of the server's owner is not used: %v", err)
	}
	logOwnerCertificateRanOut(panel.certificates)
	go panel.notifications.Run(ctx)
	go func() {
		for range time.Tick(timeBetweenLooks) {
			panel.lookAgain(ctx, settingsStore.Current().Hostnames())
		}
	}()
	if len(settingsStore.Current().Hostnames()) == 0 {
		log.Printf("no hostname is set: the panel answers on this machine only, as localhost; give it a name with: panel-web %s <name>", setHostnameCommand)
	}
	log.Printf("serving the panel on https://%s", where.listenAddress)
	return panel.server.ListenAndServeTLS("", "")
}

// panel is the server that is ready to listen, with what the running program looks after
// beside it.
type panel struct {
	server        *http.Server
	certificates  *tlscert.Certificates
	activity      *activity.Log
	notifications *notify.Service
	sessions      *signin.Sessions
}

// lookAgain is what the running panel does once a day: the certificate it made itself is made
// anew when it nears its end, an owner's certificate that ran out is named, Activity loses the
// entries that are older than it keeps them, and the sign-ins whose second step took too long go.
func (panel *panel) lookAgain(ctx context.Context, hostnames []string) {
	if err := panel.certificates.KeepSelfSigned(hostnames); err != nil {
		log.Printf("the self-signed certificate was not made again: %v", err)
	}
	logOwnerCertificateRanOut(panel.certificates)
	if err := panel.activity.RemoveOld(ctx); err != nil {
		log.Print(err)
	}
	if err := panel.sessions.RemoveOldPendingSignIns(ctx); err != nil {
		log.Print(err)
	}
}

// newServer brings the panel into a state it can start from and returns the server that is
// ready to listen, with what serve looks after.
func newServer(ctx context.Context, database *sql.DB, store *accounts.Store, service *accounts.Service, settingsStore *settings.Store, where places) (*panel, error) {
	activityLog := activity.New(database, time.Now)
	if err := tidyActivity(ctx, activityLog); err != nil {
		return nil, err
	}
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
	if err != nil {
		return nil, fmt.Errorf("clear away the accounts that were not finished: %w", err)
	}
	sessions := signin.NewSessions(database, store, settingsStore, time.Now)
	firstRun := signin.NewFirstRun(store, service, where.setupCodePath)
	isOpen, err := firstRun.Start(ctx)
	if err != nil {
		return nil, err
	}
	if isOpen {
		log.Printf("no account exists yet: open /first-run and give the setup code that is in the file %s", where.setupCodePath)
	}
	certificates, err := tlscert.Open(where.tlsFolder, settingsStore.Current().Hostnames(), time.Now)
	if err != nil {
		return nil, err
	}
	tokens := apitokens.New(database, store, time.Now)
	notifications := notify.New(database, settingsStore, notify.NewSender(notify.PublicTransport()))
	server := &http.Server{
		Addr: where.listenAddress,
		Handler: web.NewHandler(web.Parts{
			Accounts:        service,
			Sessions:        sessions,
			FirstRun:        firstRun,
			Settings:        settingsStore,
			Messages:        messages.New(database, store, time.Now),
			Welcome:         welcome.NewStore(database),
			Activity:        activityLog,
			Tokens:          tokens,
			Notifications:   notifications,
			API:             api.NewHandler(service, tokens, sessions, activityLog, time.Now),
			KeepCertificate: certificates.KeepSelfSigned,
			Now:             time.Now,
			SetupCodePath:   where.setupCodePath,
		}),
		ReadTimeout: readTimeout,
		// Certificates stays empty, so the choice is made anew for every connection.
		TLSConfig: &tls.Config{GetCertificate: certificates.Choose},
	}
	return &panel{server: server, certificates: certificates, activity: activityLog, notifications: notifications, sessions: sessions}, nil
}

// tidyActivity is what the start of the panel does to the Activity log: whatever was still
// running when the panel last stopped did not finish, and entries older than the log keeps
// them go.
func tidyActivity(ctx context.Context, activityLog *activity.Log) error {
	if err := activityLog.FailRunning(ctx); err != nil {
		return err
	}
	return activityLog.RemoveOld(ctx)
}

func logOwnerCertificateRanOut(certificates *tlscert.Certificates) {
	if end, ranOut := certificates.OwnerRanOut(); ranOut {
		log.Printf("the certificate of the server's owner ran out on %s: the self-signed one answers in its place", end.Format(time.DateOnly))
	}
}
