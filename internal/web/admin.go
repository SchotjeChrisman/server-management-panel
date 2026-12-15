package web

import (
	"log"
	"net/http"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/alerts"
	"serverpanel/internal/api"
)

// The pages of Admin level that the home page leads to.
var (
	adminsPage           = Link{Name: "Create / modify admins", Path: "/admin/admins"}
	createAdminPage      = Link{Name: "Create admin", Path: "/admin/admins/create"}
	createResellerPage   = Link{Name: "Create reseller", Path: "/admin/resellers/create"}
	resellersPage        = Link{Name: "List / modify resellers", Path: "/admin/resellers"}
	resellerPackagesPage = Link{Name: "Reseller packages", Path: "/admin/reseller-packages"}
	allUsersPage         = Link{Name: "Show all users", Path: "/admin/users"}
	editPasswordsPage    = Link{Name: "Edit passwords", Path: "/admin/passwords"}
)

// The Message system and Support requests of Admin level. Nobody is above an admin, so its
// Message system has no tickets.
func (site *site) adminMessages() messagePages {
	return messagePages{site: site, level: accounts.LevelAdmin}
}

func (site *site) adminSupport() supportPages {
	return supportPages{site: site, level: accounts.LevelAdmin, sender: "Reseller"}
}

// addAdminRoutes registers every page of Admin level.
func (site *site) addAdminRoutes(mux *http.ServeMux) {
	mux.Handle("GET /admin", site.at(accounts.LevelAdmin, site.adminHome))

	accountPages{
		site: site, level: accounts.LevelAdmin, role: accounts.RoleAdmin, noun: "Admin",
		list:              adminsPage,
		listDescription:   "All admins have the same authority. An admin that still has accounts under it cannot be deleted.",
		searchLabel:       "Find an admin",
		columns:           []listColumn[api.ManagedAccount]{emailColumn},
		create:            createAdminPage,
		createIsUnderList: true,
	}.addRoutes(mux)

	accountPages{
		site: site, level: accounts.LevelAdmin, role: accounts.RoleReseller, noun: "Reseller",
		list:              resellersPage,
		listDescription:   "Suspending a reseller keeps its users out as well. Deleting a reseller deletes its users.",
		searchLabel:       "Find a reseller",
		columns:           []listColumn[api.ManagedAccount]{packageColumn},
		create:            createResellerPage,
		createDescription: "A reseller package must exist before the first reseller.",
		hasAccountPages:   true,
	}.addRoutes(mux)

	accountPages{
		site: site, level: accounts.LevelAdmin, role: accounts.RoleUser, noun: "User",
		list:            allUsersPage,
		listDescription: "Every user on the server, with the account that created it.",
		searchLabel:     "Find a user",
		columns:         []listColumn[api.ManagedAccount]{creatorColumn},
	}.addRoutes(mux)

	packagePages{site: site, level: accounts.LevelAdmin, kind: accounts.KindReseller, list: resellerPackagesPage}.addRoutes(mux)

	passwordPage{
		site: site, level: accounts.LevelAdmin, page: editPasswordsPage,
		description: "For a user, a reseller or another admin. Changes the password of the panel sign-in.",
	}.addRoutes(mux)

	site.adminMessages().addRoutes(mux)
	site.adminSupport().addRoutes(mux)
	site.addIPManagerRoutes(mux)
	site.addDNSAdministrationRoutes(mux)
	site.addSettingsRoutes(mux)
	site.addPHPVersionsRoutes(mux)
	site.addActivityRoutes(mux)
	site.addTokenRoutes(mux)
	site.addNotificationRoutes(mux)
	site.addSourceControlRoutes(mux)
	site.addBackupStorageRoutes(mux)
	site.addServerBackupRoutes(mux)
	site.addServicesRoutes(mux, accounts.LevelAdmin)
	site.addFirewallRoutes(mux)
	site.addSSHKeysRoutes(mux)
	site.addUpdatesRoutes(mux)
	site.addServerLogRoutes(mux)
	site.addPanelUpdatesRoutes(mux)
	site.addUsageRoutes(mux)
	site.addMonitoringRoutes(mux)
	site.addProcessesRoutes(mux)
	site.addUsageByAccountRoutes(mux)
	site.addServerStatusRoutes(mux)
	site.addMailQueueRoutes(mux)
	site.addDiskUsageRoutes(mux)
	site.addServiceUptimeRoutes(mux)
	site.addSignInAttemptsRoutes(mux)
	site.addSiteCheckRoutes(mux)
	site.addAlertRoutes(mux)
	site.addAlertRuleRoutes(mux)
	site.addCertificatesRoutes(mux)
}

// adminGroups are the pages of Admin level, in the groups of the sidebar and the home page.
func (site *site) adminGroups() []LinkGroup {
	return []LinkGroup{
		{
			Title: "Accounts", Icon: "users",
			Links: []Link{adminsPage, createResellerPage, resellersPage, resellerPackagesPage, allUsersPage, editPasswordsPage},
		},
		{
			Title: "Server", Icon: "server",
			Links: []Link{ipManagerPage, dnsAdministrationPage, adminServicesPage, usagePage, adminSettingsPage, panelUpdatesPage},
		},
		{
			Title: "Server care", Icon: "shield-alt",
			Links: []Link{firewallPage, updatesPage, sshKeysPage, phpVersionsPage, backupsPage, serverLogsPage},
		},
		{
			Title: "Monitoring", Icon: "chart-line",
			Links: []Link{
				monitoringPage, alertsPage, alertRulesPage, siteChecksPage, serviceUptimePage, resourceHistoryPage, processesPage,
				diskUsagePage, usageByAccountPage, webServerPage, databaseServerPage, mailQueuePage, signInAttemptsPage,
				certificatesPage,
			},
		},
		{
			Title: "Activity and automation", Icon: "history",
			Links: []Link{activityPage, site.adminMessages().list(), site.adminSupport().list(), notificationsPage, tokensPage, backupStoragePage, sourceControlPage},
		},
	}
}

func (site *site) adminHome(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	resellers, err := site.accounts.Accounts(r.Context(), actor, accounts.LevelAdmin, accounts.RoleReseller)
	if err != nil {
		fail(w, err)
		return
	}
	users, err := site.accounts.Accounts(r.Context(), actor, accounts.LevelAdmin, accounts.RoleUser)
	if err != nil {
		fail(w, err)
		return
	}
	domainCounts, err := site.sites.Counts(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	machine, err := site.services.SystemInfo()
	if err != nil {
		fail(w, err)
		return
	}
	used, err := site.usage.Figures(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	bandwidth, err := site.bandwidthChart(r, "/api/v1/admin/bandwidth")
	if err != nil {
		fail(w, err)
		return
	}
	bandwidth.Now += " · " + used.Total().Bandwidth.Text() + " this month"
	bell, err := site.alerts.Bell(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	resources := []Detail{loadFigure(machine), memoryFigure(machine)}
	if disk, isKnown := site.diskFigure(r); isKnown {
		resources = append(resources, disk)
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "level-home", Page{
		Title:       AdminLevel.Name,
		Description: signedInAs(actor),
		Posts:       []Link{{Name: "Reboot", Path: restartPath}},
		Content: Dashboard{
			Tiles: []Tile{
				tileOf("users", figure("Resellers", countText(resellers))),
				tileOf("user", figure("Users", countText(users))),
				tileOf("globe", figure("Domains", strconv.Itoa(total(domainCounts)))),
				tileOf("bell", figure("Open alerts", strconv.Itoa(bell.OpenCount))),
			},
			Rows: [][]DashboardCard{
				{
					{Title: "Resources", More: resourceHistoryPage, Columns: 6, Gauges: resources},
					{Title: "Bandwidth", More: usageByAccountPage, Columns: 6, Chart: bandwidth},
				},
				{
					{Title: "Services", More: adminServicesPage, Columns: 6, Items: site.serviceItems(r), Empty: "The services cannot be read now."},
					{Title: "Needs attention", More: alertsPage, Columns: 6, Items: site.attentionItems(r, bell), Empty: "Nothing needs attention."},
				},
			},
		},
	})
}

// serviceItems are the services of the server with their state; none when they cannot be read,
// which the services page then explains.
func (site *site) serviceItems(r *http.Request) []Item {
	units, err := site.services.Units(r.Context())
	if err != nil {
		log.Printf("the admin dashboard shows no services: %v", err)
		return nil
	}
	items := make([]Item, len(units))
	for index, unit := range units {
		items[index] = Item{Link: Link{Name: unit.Name}, Text: unit.Purpose, Status: Status(unit.Status)}
	}
	return items
}

// attentionItems are the newest open alerts and the updates waiting.
func (site *site) attentionItems(r *http.Request, bell alerts.Bell) []Item {
	var items []Item
	for _, alert := range alertsBellOf(bell, site.now()).Items {
		items = append(items, Item{Icon: "exclamation-triangle", Link: Link{Name: alert.Title, Path: alert.Path}, Text: alert.Line, Status: Open})
	}
	if updates, isKnown := site.updatesFigure(r); isKnown && updates.Value.Text != noUpdatesText {
		items = append(items, Item{Icon: "download", Link: Link{Name: updates.Value.Text, Path: updatesPage.Path}, Text: updatesPage.Name})
	}
	return items
}
