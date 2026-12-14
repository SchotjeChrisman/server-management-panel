package main

import (
	"context"
	"database/sql"
	"log"
	"net/netip"
	"time"

	"serverpanel/internal/activity"
	"serverpanel/internal/messages"
	"serverpanel/internal/panelupdate"
	"serverpanel/internal/publicaddress"
	"serverpanel/internal/releasesource"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/version"
)

// readUpdateAtStart sends read_panel_update with this panel-web's version, its proof of life for
// the update unit's watch, before anything else of the start, and returns how the last update
// stands. A server that cannot install updates, or a root service that does not answer, has no
// update to follow.
func readUpdateAtStart(ctx context.Context, rootService rootapi.Client) rootapi.PanelUpdate {
	update, err := rootService.ReadPanelUpdate(ctx, rootapi.ReadPanelUpdateFields{Version: version.Number})
	if err != nil && !panelupdate.IsNotInstalled(err) {
		log.Printf("the last update of the panel was not read at start: %v", err)
	}
	return update
}

// newPanelUpdates builds Panel updates with the release key and the repository built into this
// program, and a client that dials public addresses only, or in a try-out build the stand-in.
func newPanelUpdates(database *sql.DB, rootService rootapi.Client, activityLog *activity.Log, settingsStore *settings.Store, messageSystem *messages.Service, updateFolder string) *panelupdate.Service {
	source, err := releasesource.Releases()
	if err != nil {
		log.Printf("the release key is not used: %v", err)
	}
	mayDial := func(address netip.AddrPort) bool {
		return releasesource.MayDial(address, publicaddress.IsPublicAddress)
	}
	return panelupdate.New(database, rootService, activityLog, panelupdate.Reach{
		Source:      source,
		Client:      panelupdate.NewClient(mayDial),
		Own:         releasesource.OwnBuild(),
		Folder:      updateFolder,
		Channel:     func() string { return settingsStore.Current().Text(settings.ReleaseChannel) },
		IsAutomatic: func() bool { return settingsStore.Current().IsOn(settings.UpdatePanelAutomatically) },
		TellAdmins:  messageSystem.SendFromServerToAdmins,
	}, time.Now)
}
