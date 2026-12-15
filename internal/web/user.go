package web

import (
	"net/http"
	"slices"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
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
	used := figures.Of(actor.Username)
	description := signedInAs(actor)
	if domain != "" {
		description += " · the pages below work on the chosen domain"
	}
	limits := actor.Limits
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelUser, "level-home", Page{
		Title:       UserLevel.Name,
		Description: description,
		Choice:      domainChoice(own, domain),
		Content: Home{
			Groups:     site.userGroups(actor, domainNamed(own, domain), sessionOf(r).IsActing()),
			PanelTitle: "Your account",
			Figures: []Detail{
				usageFigure("Disk space", used.Disk, limits.DiskSpaceMB),
				usageFigure("Bandwidth", used.Bandwidth, limits.BandwidthMB),
				figure("E-mail accounts", usedOfLimit(mailCounts.Mailboxes.Whole(), limits.EmailAccounts)),
				figure("FTP accounts", usedOfLimit(ftpCounts.Whole(), limits.FTPAccounts)),
				figure("Databases", countAgainstLimit(databaseCount, limits.MySQLDatabases)),
				figure("Subdomains", usedOfLimit(total(subdomainCounts), limits.Subdomains)),
				figure("Domains", usedOfLimit(len(own), limits.Domains)),
			},
		},
	})
}

// countAgainstLimit is how much of a limit is used, "2 of 5", and the count alone where there is
// no number to stay under, as the plan of milestone 6 has the figure of databases.
func countAgainstLimit(used int, limit accounts.Limit) string {
	if limit.Unlimited {
		return strconv.Itoa(used)
	}
	return usedOfLimit(used, limit)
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
