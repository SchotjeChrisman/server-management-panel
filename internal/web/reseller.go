package web

import (
	"net/http"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/ips"
)

// The pages of Reseller level that the home page leads to.
var (
	createUserPage    = Link{Name: "Create account", Path: "/reseller/users/create"}
	usersPage         = Link{Name: "List / modify accounts", Path: "/reseller/users"}
	userPackagesPage  = Link{Name: "User packages", Path: "/reseller/user-packages"}
	userPasswordsPage = Link{Name: "Change user passwords", Path: "/reseller/passwords"}
	contactAdminPage  = Link{Name: "Contact server admin", Path: "/reseller/contact-admin"}
)

// The Message system and Support requests of Reseller level. A reseller's tickets go to the
// admins, on the form Contact server admin.
func (site *site) resellerMessages() messagePages {
	return messagePages{site: site, level: accounts.LevelReseller, createTicket: contactAdminPage, ticketsGoTo: "Admin support"}
}

func (site *site) resellerSupport() supportPages {
	return supportPages{site: site, level: accounts.LevelReseller, sender: "User"}
}

// addResellerRoutes registers every page of Reseller level.
func (site *site) addResellerRoutes(mux *http.ServeMux) {
	mux.Handle("GET /reseller", site.at(accounts.LevelReseller, site.resellerHome))

	accountPages{
		site: site, level: accounts.LevelReseller, role: accounts.RoleUser, noun: "User",
		list:              usersPage,
		listDescription:   "The users you created. A suspended user cannot sign in, and nothing of it is deleted.",
		searchLabel:       "Find a user",
		columns:           []listColumn[api.ManagedAccount]{packageColumn},
		listLinks:         []Link{{Name: "Change a user's password", Path: userPasswordsPage.Path}},
		create:            createUserPage,
		createDescription: "A user package must exist before the first account.",
		hasAccountPages:   true,
	}.addRoutes(mux)

	packagePages{site: site, level: accounts.LevelReseller, kind: accounts.KindUser, list: userPackagesPage}.addRoutes(mux)

	passwordPage{
		site: site, level: accounts.LevelReseller, page: userPasswordsPage,
		description: "For one of your users. Changes the password of the panel sign-in.",
	}.addRoutes(mux)

	site.addIPAssignmentRoutes(mux)
	site.addNameServerRoutes(mux)
	mux.Handle("GET "+messageAllUsersPage.Path, site.through(accounts.LevelReseller, site.messageAllUsersForm))
	mux.Handle("POST "+messageAllUsersPage.Path, site.through(accounts.LevelReseller, site.messageAllUsers))
	site.resellerMessages().addRoutes(mux)
	site.resellerSupport().addRoutes(mux)
	site.addServicesRoutes(mux, accounts.LevelReseller)
	site.addResellerStatisticsRoutes(mux)
	site.addUsageByUserRoutes(mux)
}

// resellerMessageLinks is the group Messages of the home page. Contact server admin and the
// Message system are for a reseller only: an admin has nobody above it, and its Message system
// is at Admin level.
func (site *site) resellerMessageLinks(actor accounts.Account) []Link {
	if highestLevel(actor) != accounts.LevelReseller {
		return []Link{messageAllUsersPage, site.resellerSupport().list()}
	}
	return []Link{messageAllUsersPage, contactAdminPage, site.resellerMessages().list(), site.resellerSupport().list()}
}

// resellerGroups are the pages of Reseller level, in the groups of the sidebar and the home page.
func (site *site) resellerGroups(actor accounts.Account) []LinkGroup {
	return []LinkGroup{
		{Title: "Accounts", Icon: "users", Links: []Link{createUserPage, usersPage, userPackagesPage, userPasswordsPage}},
		{Title: "Your reseller account", Icon: "id-card", Links: []Link{resellerStatisticsPage, usageByUserPage, ipAssignmentPage, nameServersPage, resellerServicesPage}},
		{Title: "Messages", Icon: "envelope", Links: site.resellerMessageLinks(actor)},
	}
}

func (site *site) resellerHome(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	users, err := site.accounts.Accounts(r.Context(), actor, accounts.LevelReseller, accounts.RoleUser)
	if err != nil {
		fail(w, err)
		return
	}
	addresses, err := site.ips.Of(r.Context(), actor)
	if err != nil {
		fail(w, err)
		return
	}
	domainCount, err := site.sites.CountedAgainst(r.Context(), actor)
	if err != nil {
		fail(w, err)
		return
	}
	ownAddresses := slices.DeleteFunc(addresses, func(address ips.Address) bool { return address.Reseller != actor.Username })
	figures, err := site.usage.Figures(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	used := figures.Of(actor.Username)
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelReseller, "level-home", Page{
		Title:       ResellerLevel.Name,
		Description: signedInAs(actor),
		Content: Home{
			Groups:     site.resellerGroups(actor),
			PanelTitle: "Your reseller account",
			Figures: []Detail{
				usageFigure("Bandwidth", used.Bandwidth, actor.Limits.BandwidthMB),
				usageFigure("Disk space", used.Disk, actor.Limits.DiskSpaceMB),
				figure("Users", countText(users)),
				figure("Domains", usedOfLimit(domainCount, actor.Limits.Domains)),
				figure("IP addresses", usedOfLimit(len(ownAddresses), actor.Limits.IPs)),
			},
		},
	})
}
