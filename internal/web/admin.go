package web

import (
	"net/http"

	"serverpanel/internal/accounts"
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

// addAdminRoutes registers every page of Admin level.
func (site *site) addAdminRoutes(mux *http.ServeMux) {
	mux.Handle("GET /admin", site.at(accounts.LevelAdmin, site.adminHome))

	accountPages{
		site: site, level: accounts.LevelAdmin, role: accounts.RoleAdmin, noun: "Admin",
		list:              adminsPage,
		listDescription:   "All admins have the same authority. An admin that still has accounts under it cannot be deleted.",
		columns:           []string{columnEmail},
		create:            createAdminPage,
		createIsUnderList: true,
	}.addRoutes(mux)

	accountPages{
		site: site, level: accounts.LevelAdmin, role: accounts.RoleReseller, noun: "Reseller",
		list:              resellersPage,
		listDescription:   "Suspending a reseller keeps its users out as well. Deleting a reseller deletes its users.",
		columns:           []string{columnPackage},
		create:            createResellerPage,
		createDescription: "A reseller package must exist before the first reseller.",
		hasAccountPages:   true,
	}.addRoutes(mux)

	accountPages{
		site: site, level: accounts.LevelAdmin, role: accounts.RoleUser, noun: "User",
		list:            allUsersPage,
		listDescription: "Every user on the server, with the account that created it.",
		columns:         []string{columnCreator},
	}.addRoutes(mux)

	packagePages{site: site, level: accounts.LevelAdmin, kind: accounts.KindReseller, list: resellerPackagesPage}.addRoutes(mux)

	passwordPage{
		site: site, level: accounts.LevelAdmin, page: editPasswordsPage,
		description: "For a user, a reseller or another admin. Changes the password of the panel sign-in.",
	}.addRoutes(mux)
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
	showInFrame(w, http.StatusOK, actor, accounts.LevelAdmin, "level-home", Page{
		Title:       AdminLevel.Name,
		Description: signedInAs(actor),
		Content: Home{
			Groups: []LinkGroup{{
				Title: "Accounts",
				Links: []Link{adminsPage, createResellerPage, resellersPage, resellerPackagesPage, allUsersPage, editPasswordsPage},
			}},
			PanelTitle: "This server",
			Figures: []Detail{
				figure("Resellers", countText(resellers)),
				figure("Users", countText(users)),
			},
		},
	})
}
