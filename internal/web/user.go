package web

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/api"
	"serverpanel/internal/sites"
	"serverpanel/internal/usage"
)

// userMessages is the Message system of User level. A user's tickets go to the account that
// created it, on the form Create a ticket.
func (site *site) userMessages() messagePages {
	return messagePages{
		site: site, level: accounts.LevelUser,
		createTicket:          Link{Name: "Create a ticket", Path: "/user/messages/create"},
		ticketsGoTo:           "Support",
		ticketFormIsUnderList: true,
	}
}

// addUserRoutes registers every page of User level.
func (site *site) addUserRoutes(mux *http.ServeMux) {
	mux.Handle("GET /user", site.at(accounts.LevelUser, site.userHome))
	site.addDomainRoutes(mux)
	for _, page := range domainRowsPages {
		site.addRowsPageRoutes(mux, page)
	}
	site.addProtectedDirectoryRoutes(mux)
	site.addFileRoutes(mux)
	site.addFTPRoutes(mux)
	site.addDatabaseRoutes(mux)
	site.addDatabaseUserRoutes(mux)
	site.addDatabaseJobRoutes(mux)
	site.addMailRoutes(mux)
	site.addErrorPageRoutes(mux)
	site.addSSLRoutes(mux)
	site.addPHPSettingsRoutes(mux)
	site.addDeploymentRoutes(mux)
	site.addBackupRoutes(mux)
	site.addStatisticsRoutes(mux)
	site.addResourceUsageRoutes(mux)
	site.addSiteMonitoringRoutes(mux)
	site.addSiteLogRoutes(mux)
	mux.Handle("GET "+perlModulesPage.Path, site.at(accounts.LevelUser, site.showPerlModules))
	site.addServicesRoutes(mux, accounts.LevelUser)
	site.addOwnSignInRoutes(mux)
	site.userMessages().addRoutes(mux)
}

// domainRowsPages are the pages that list rows of the chosen domain.
var domainRowsPages = []rowsPage{subdomainsPage, pointersPage, redirectsPage, mimeTypesPage, handlersPage, cronJobsPage, dnsRecordsPage, mxRecordsPage}

// userGroups are the pages of User level, in the groups of the sidebar and the home page. The
// pages that work on a domain are there for an account that has one, each for the chosen domain;
// the zone pages only where the account has DNS control over it. The Message system of a reseller
// or an admin is at its own level. Password and sign-in and API tokens are the account owner's
// own: a session signed in as the account goes without them. A group left without pages is left
// out.
func (site *site) userGroups(actor accounts.Account, chosen sites.Domain, isActing bool) []LinkGroup {
	domain := chosen.Name
	hasDomain := domain != ""
	isZoneOpen := hasDomain && hasDNSControl(actor, chosen)
	isFinished := hasDomain && !chosen.NotFinished

	sitePages := []Link{domainSetupPage}
	if hasDomain {
		sitePages = append(sitePages, subdomainsPage.link(domain))
	}
	if isZoneOpen {
		sitePages = append(sitePages, dnsRecordsPage.link(domain))
	}
	if hasDomain && actor.Limits.SSL {
		sitePages = append(sitePages, Link{Name: sslTitle, Path: sslPath(domain)})
	}
	if hasDomain {
		sitePages = append(sitePages, redirectsPage.link(domain), pointersPage.link(domain),
			Link{Name: errorPagesTitle, Path: errorPagesPath(domain)},
			Link{Name: protectedDirectoriesTitle, Path: protectedDirectoriesPath(domain)})
	}
	if isFinished {
		sitePages = append(sitePages, siteMonitoringPage.link(domain))
	}

	var email []Link
	if isFinished {
		email = append(email, mailAccountsPage.link(domain), catchAllPage.link(domain), forwardersPage.link(domain),
			autorespondersPage.link(domain), vacationsPage.link(domain), spamFiltersPage.link(domain))
	}
	if isZoneOpen {
		email = append(email, mxRecordsPage.link(domain))
	}

	files := []Link{{Name: fileManagerTitle, Path: folderPath(siteFolder(domain))}, ftpAccountsLink(chosen), databasesPage, backupsLink}

	var developer []Link
	if hasDomain {
		developer = append(developer, Link{Name: deploymentsTitle, Path: deploymentsPath(domain)}, cronJobsPage.link(domain),
			Link{Name: phpSettingsTitle, Path: phpSettingsPath(domain)}, mimeTypesPage.link(domain), handlersPage.link(domain))
	}
	developer = append(developer, perlModulesPage, userServicesPage)

	var account []Link
	if hasDomain {
		account = append(account, statisticsPage.link(domain))
	}
	account = append(account, resourceUsagePage)
	if highestLevel(actor) == accounts.LevelUser {
		account = append(account, site.userMessages().list())
	}
	// The account's own way in, which the API keeps to the account's own sessions. An admin has
	// its tokens in Settings at Admin level.
	if !isActing {
		account = append(account, Link{Name: "Password and sign-in", Path: passwordPath})
		if highestLevel(actor) != accounts.LevelAdmin {
			account = append(account, userTokensPage)
		}
	}

	groups := []LinkGroup{
		{Title: "Sites", Icon: "globe", Links: sitePages},
		{Title: "E-mail", Icon: "envelope", Links: email},
		{Title: "Files and data", Icon: "folder", Links: files},
		{Title: "Developer", Icon: "code", Links: developer},
		{Title: "Account", Icon: "user", Links: account},
	}
	return slices.DeleteFunc(groups, func(group LinkGroup) bool { return len(group.Links) == 0 })
}

// ftpAccountsLink leads to the chosen domain's FTP accounts or, for an account without a finished
// domain chosen, to the FTP account named after the user.
func ftpAccountsLink(chosen sites.Domain) Link {
	if chosen.Name == "" || chosen.NotFinished {
		return Link{Name: ftpAccountsPage.name, Path: mainFTPAccountPath}
	}
	return ftpAccountsPage.link(chosen.Name)
}

// userHome is the home page of User level. Its address may name the domain the account works
// on; a domain of another account is refused like a page of another account.
func (site *site) userHome(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	own, err := site.sites.Of(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	domain, isOwn := chosenDomain(r, own)
	if !isOwn {
		refuse(w)
		return
	}
	subdomainCounts, err := site.sites.SubdomainCounts(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	ftpCounts, err := site.ftp.CountsOf(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	databaseCount, err := site.databases.Count(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	mailCounts, err := site.mail.CountsOf(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	figures, err := site.usage.Figures(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	domainFigures, err := site.usage.DomainFigures(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	bandwidth, err := site.bandwidthChart(r, "/api/v1/account/bandwidth")
	if err != nil {
		fail(w, err)
		return
	}
	var recent api.RecentActivity
	if err := site.callAPI(r, http.MethodGet, "/api/v1/account/activity", nil, &recent); err != nil {
		fail(w, err)
		return
	}
	used := figures.Of(actor.Username)
	description := signedInAs(actor)
	if domain != "" {
		description += " · the pages work on the chosen domain"
	}
	limits := actor.Limits
	groups := site.userGroups(actor, domainNamed(own, domain), sessionOf(r).IsActing())
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelUser, "level-home", Page{
		Title:       UserLevel.Name,
		Description: description,
		Choice:      domainChoice(own, domain),
		Content: Dashboard{
			Tiles: []Tile{
				tileOf("hdd", usageFigure("Disk space", used.Disk, limits.DiskSpaceMB)),
				tileOf("exchange-alt", usageFigure("Bandwidth", used.Bandwidth, limits.BandwidthMB)),
				tileOf("envelope", countFigure("E-mail accounts", mailCounts.Mailboxes.Whole(), limits.EmailAccounts)),
				tileOf("database", databasesFigure(databaseCount, limits.MySQLDatabases)),
			},
			Rows: [][]DashboardCard{
				{
					{Title: "Bandwidth", More: resourceUsagePage, Columns: 6, Chart: bandwidth},
					{Title: "Quick actions", Columns: 6, Actions: actionsAmong(groups, userActions)},
				},
				{
					{Title: "Domains", More: domainSetupPage, Columns: 6, Items: domainItems(own, subdomainCounts, domainFigures), Empty: "No domain yet.",
						Note: "Domains " + usedOfLimit(len(own), limits.Domains) + " · subdomains " + usedOfLimit(total(subdomainCounts), limits.Subdomains) +
							" · FTP accounts " + usedOfLimit(ftpCounts.Whole(), limits.FTPAccounts)},
					{Title: "Recent activity", Columns: 6, Items: activityItems(recent), Empty: "Nothing was done for your account yet."},
				},
			},
		},
	})
}

// userActions are the pages the user dashboard offers as quick actions.
var userActions = []offeredAction{
	{name: mailAccountsPage.name, icon: "envelope"}, {name: databasesPage.Name, icon: "database"},
	{name: fileManagerTitle, icon: "folder-open"}, {name: sslTitle, icon: "lock"},
	{name: backupsTitle, icon: "archive"}, {name: deploymentsTitle, icon: "code"},
}

// domainItems are the account's domains, each leading to the dashboard working on it, with its
// subdomains and disk space.
func domainItems(own []sites.Domain, subdomainCounts map[string]int, figures map[string]usage.Usage) []Item {
	items := make([]Item, len(own))
	for index, domain := range own {
		item := Item{
			Icon: "globe",
			Link: Link{Name: domain.Name, Path: chosenDomainPath(url.QueryEscape(domain.Name))},
			Text: countWithNoun(subdomainCounts[domain.Name], "subdomain", "subdomains") + " · " + figures[domain.Name].Disk.Text(),
		}
		switch {
		case domain.NotFinished:
			item.Status = NotFinished
		case domain.Suspended:
			item.Status = Suspended
		}
		items[index] = item
	}
	return items
}

// activityItems are the entries of the Activity log done for the account: what, who started it
// and when, and how it ended.
func activityItems(recent api.RecentActivity) []Item {
	items := make([]Item, len(recent.Entries))
	for index, entry := range recent.Entries {
		items[index] = Item{
			Icon: "history", Link: Link{Name: entry.What}, Text: entry.StartedBy + " · " + momentText(entry.Started),
			Status: resultStatus(activity.Result(entry.Result)),
		}
	}
	return items
}

// countFigure is a count of a limit, "3 of 10" with a bar, or "3 of Unlimited".
func countFigure(term string, used int, limit accounts.Limit) Detail {
	if limit.Unlimited {
		return figure(term, usedOfLimit(used, limit))
	}
	return barFigure(term, usedOfLimit(used, limit), float64(used), float64(limit.Value))
}

// databasesFigure is countFigure without the word Unlimited, as the plan of milestone 6 has the
// figure of databases.
func databasesFigure(count int, limit accounts.Limit) Detail {
	if limit.Unlimited {
		return figure("Databases", strconv.Itoa(count))
	}
	return countFigure("Databases", count, limit)
}

// domainChoice is the list beside the title of the home page that chooses the domain its
// pages work on. An account without a domain has none.
func domainChoice(own []sites.Domain, chosen string) ChoiceForm {
	if len(own) == 0 {
		return ChoiceForm{}
	}
	choice := ChoiceForm{
		Path:   UserLevel.Path,
		Select: Field{Kind: Select, Name: paramDomain, Label: "Domain", Value: chosen},
		Submit: "Choose",
	}
	for _, domain := range own {
		choice.Select.Options = append(choice.Select.Options, Option{Value: domain.Name, Label: domain.Name})
	}
	return choice
}
