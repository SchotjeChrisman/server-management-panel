// Command panel-web is the panel itself: the web pages, the accounts and the sessions.
// It runs without rights of its own and asks panel-root for what changes the system.
//
//	panel-web [flags]                           serves the panel
//	panel-web [flags] set-password <username>   sets a password read from standard input
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/signin"
	"serverpanel/internal/web"
)

const (
	defaultListenAddress = "127.0.0.1:2222"
	defaultDatabasePath  = "/var/lib/server-panel/panel.db"
	setPasswordCommand   = "set-password"

	// readTimeout bounds how long a visitor may take to send one request, so that a connection
	// that sends nothing does not stay open for ever.
	readTimeout = 30 * time.Second
)

func main() {
	listenAddress := flag.String("listen", defaultListenAddress, "address to serve the panel on, as plain HTTP")
	databasePath := flag.String("database", defaultDatabasePath, "path of the database file")
	setupCodePath := flag.String("setup-code", signin.SetupCodePath, "path of the file the setup code of first run is written to")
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
	rootService := rootapi.Client{SocketPath: *socketPath}
	service := accounts.NewService(store, rootService, rootapi.ValidUsername, time.Now)

	arguments := flag.Args()
	switch {
	case len(arguments) == 0:
		err = serve(ctx, database, store, service, *listenAddress, *setupCodePath)
	case len(arguments) == 2 && arguments[0] == setPasswordCommand:
		err = setPassword(ctx, service, arguments[1], os.Stdin)
	default:
		err = fmt.Errorf("usage: panel-web [flags] [%s <username>]", setPasswordCommand)
	}
	if err != nil {
		log.Fatal(err)
	}
}

// serve brings the panel into a state it can start from and then answers requests until it fails.
func serve(ctx context.Context, database *sql.DB, store *accounts.Store, service *accounts.Service, listenAddress, setupCodePath string) error {
	// Before first run is looked at: an admin that was not finished must not keep first run closed.
	cleared, err := service.ClearNotFinished(ctx)
	for _, username := range cleared {
		log.Printf("removed the account %s: it was not finished when the panel last stopped", username)
	}
	if err != nil {
		return fmt.Errorf("clear away the accounts that were not finished: %w", err)
	}
	sessions, err := signin.NewSessions(ctx, database, store, time.Now)
	if err != nil {
		return err
	}
	firstRun := signin.NewFirstRun(store, service, setupCodePath)
	isOpen, err := firstRun.Start(ctx)
	if err != nil {
		return err
	}
	if isOpen {
		log.Printf("no account exists yet: open /first-run and give the setup code that is in the file %s", setupCodePath)
	}
	if !isOnThisMachineOnly(listenAddress) {
		log.Printf("WARNING: serving plain HTTP on %s: passwords and session cookies cross the network unencrypted", listenAddress)
	}
	server := &http.Server{
		Addr:        listenAddress,
		Handler:     web.NewHandler(service, sessions, firstRun, setupCodePath),
		ReadTimeout: readTimeout,
	}
	log.Printf("serving the panel on http://%s", listenAddress)
	return server.ListenAndServe()
}
