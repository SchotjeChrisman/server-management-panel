package api

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
)

// This file holds the lists of domains: the caller's own, and those of the accounts it manages
// at a level, as the lists of those accounts reach them.
//
//	GET  /api/v1/account/domains   the caller's own domains
//	GET  /api/v1/reseller/domains  the domains of the users the caller created
//	GET  /api/v1/admin/domains     every domain on the server

func (api *handler) addDomainRoutes() {
	api.add(route{
		method: http.MethodGet, path: "/api/v1/account/domains", level: accounts.LevelUser,
		summary: "List the caller's own domains, unfinished ones too.",
		status:  http.StatusOK, answer: DomainList{}, serve: plain(api.listOwnDomains),
	})
	for _, managed := range []struct {
		level   accounts.Level
		summary string
	}{
		{accounts.LevelReseller, "List the domains of the users the caller created."},
		{accounts.LevelAdmin, "List every domain on the server."},
	} {
		level := managed.level
		api.add(route{
			method: http.MethodGet, path: "/api/v1/" + string(level) + "/domains", level: level,
			summary: managed.summary, status: http.StatusOK, answer: DomainList{},
			serve: plain(func(w http.ResponseWriter, r *http.Request, from caller) { api.listManagedDomains(w, r, from, level) }),
		})
	}
}

// DomainList is domains by name, each with the account that has it.
type DomainList struct {
	Domains []ListedDomain `json:"domains"`
}

// ListedDomain is a domain and its account, with the account's role.
type ListedDomain struct {
	Name    string `json:"name"`
	Account string `json:"account"`
	Role    string `json:"role"`
}

func (api *handler) listOwnDomains(w http.ResponseWriter, r *http.Request, from caller) {
	own, err := api.sites.Of(r.Context(), from.account.Username)
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, http.StatusOK, domainListOf(own, map[string]accounts.Role{from.account.Username: from.account.Role}))
}

// listManagedDomains lists the domains of the accounts the caller's lists at level hold: at
// Admin level every account, at Reseller level the users it created.
func (api *handler) listManagedDomains(w http.ResponseWriter, r *http.Request, from caller, level accounts.Level) {
	roles := []accounts.Role{accounts.RoleUser}
	if level == accounts.LevelAdmin {
		roles = []accounts.Role{accounts.RoleAdmin, accounts.RoleReseller, accounts.RoleUser}
	}
	roleOf := map[string]accounts.Role{}
	for _, role := range roles {
		listed, err := api.accounts.Accounts(r.Context(), from.account, level, role)
		if err != nil {
			fail(w, err)
			return
		}
		for _, account := range listed {
			roleOf[account.Username] = account.Role
		}
	}
	all, err := api.sites.All(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, http.StatusOK, domainListOf(all, roleOf))
}

// domainListOf lists the domains of the accounts in roleOf, in the order given.
func domainListOf(domains []sites.Domain, roleOf map[string]accounts.Role) DomainList {
	list := DomainList{Domains: []ListedDomain{}}
	for _, domain := range domains {
		role, isListed := roleOf[domain.Username]
		if isListed {
			list.Domains = append(list.Domains, ListedDomain{Name: domain.Name, Account: domain.Username, Role: string(role)})
		}
	}
	return list
}
