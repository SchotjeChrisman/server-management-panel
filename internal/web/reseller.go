package web

import (
	"net/http"

	"serverpanel/internal/accounts"
)

// The pages of Reseller level that the home page leads to.
var (
	createUserPage    = Link{Name: "Create account", Path: "/reseller/users/create"}
	usersPage         = Link{Name: "List / modify accounts", Path: "/reseller/users"}
	userPackagesPage  = Link{Name: "User packages", Path: "/reseller/user-packages"}
	userPasswordsPage = Link{Name: "Change user passwords", Path: "/reseller/passwords"}
)

// addResellerRoutes registers every page of Reseller level.
func (site *site) addResellerRoutes(mux *http.ServeMux) {
	mux.Handle("GET /reseller", site.at(accounts.LevelReseller, site.resellerHome))

	accountPages{
		site: site, level: accounts.LevelReseller, role: accounts.RoleUser, noun: "User",
		list:              usersPage,
		listDescription:   "The users you created. A suspended user cannot sign in, and nothing of it is deleted.",
		columns:           []string{columnPackage},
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
}

func (site *site) resellerHome(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	users, err := site.accounts.Accounts(r.Context(), actor, accounts.LevelReseller, accounts.RoleUser)
	if err != nil {
		fail(w, err)
		return
	}
	showInFrame(w, http.StatusOK, actor, accounts.LevelReseller, "level-home", Page{
		Title:       ResellerLevel.Name,
		Description: signedInAs(actor),
		Content: Home{
			Groups: []LinkGroup{{
				Title: "Accounts",
				Links: []Link{createUserPage, usersPage, userPackagesPage, userPasswordsPage},
			}},
			PanelTitle: "Your reseller account",
			// Usage does not exist yet, so the limits stand alone where the drawing has "38 GB of 100 GB".
			Figures: []Detail{
				figure("Users", countText(users)),
				figure("Bandwidth", megabytesText(actor.Limits.BandwidthMB)),
				figure("Disk space", megabytesText(actor.Limits.DiskSpaceMB)),
				figure("Domains", limitText(actor.Limits.Domains)),
				figure("IP addresses", limitText(actor.Limits.IPs)),
			},
		},
	})
}
