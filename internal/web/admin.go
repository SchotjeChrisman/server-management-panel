package web

import (
	"net/http"
	"strconv"

	"serverpanel/internal/accounts"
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
	figures := []Detail{loadFigure(machine), memoryFigure(machine)}
	if disk, isKnown := site.diskFigure(r); isKnown {
		figures = append(figures, disk)
	}
	figures = append(figures,
		figure("Bandwidth this month", used.Total().Bandwidth.Text()),
		figure("Resellers", countText(resellers)),
		figure("Users", countText(users)),
		figure("Domains", strconv.Itoa(total(domainCounts))),
	)
	if updates, isKnown := site.updatesFigure(r); isKnown {
		figures = append(figures, updates)
	}
	bell, err := site.alerts.Bell(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	figures = append(figures, figure("Open alerts", strconv.Itoa(bell.OpenCount)))
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "level-home", Page{
		Title:       AdminLevel.Name,
		Description: signedInAs(actor),
		Posts:       []Link{{Name: "Reboot", Path: restartPath}},
		Content: Home{
			Groups:     site.adminGroups(),
			PanelTitle: "This server",
			Figures:    figures,
		},
	})
}
