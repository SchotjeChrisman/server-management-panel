package web

import (
	"net/http"

	"serverpanel/internal/accounts"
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
	site.addOwnSignInRoutes(mux)
	site.userMessages().addRoutes(mux)
}

// userHomeLinks is what the home page of User level leads to. The Message system of a reseller
// or an admin is at its own level.
func (site *site) userHomeLinks(actor accounts.Account) []Link {
	links := []Link{{Name: "Password and sign-in", Path: passwordPath}}
	if highestLevel(actor) == accounts.LevelUser {
		links = append(links, site.userMessages().list())
	}
	return links
}

func (site *site) userHome(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	limits := actor.Limits
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelUser, "level-home", Page{
		Title:       UserLevel.Name,
		Description: signedInAs(actor),
		Content: Home{
			Groups:     []LinkGroup{{Title: "Your account", Links: site.userHomeLinks(actor)}},
			PanelTitle: "Your account",
			// Usage does not exist yet, so the limits stand alone where the drawing has "3 of 25".
			Figures: []Detail{
				figure("Disk space", megabytesText(limits.DiskSpaceMB)),
				figure("Bandwidth", megabytesText(limits.BandwidthMB)),
				figure("E-mail accounts", limitText(limits.EmailAccounts)),
				figure("FTP accounts", limitText(limits.FTPAccounts)),
				figure("Databases", limitText(limits.MySQLDatabases)),
				figure("Subdomains", limitText(limits.Subdomains)),
				figure("Domains", limitText(limits.Domains)),
			},
		},
	})
}
