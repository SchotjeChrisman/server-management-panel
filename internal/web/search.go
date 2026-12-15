package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
)

// This file holds the search of the top bar: the pages of every level the account holds whose
// name holds the typed text, then the accounts its highest level manages, then its own domains.
// The accounts come from the API as the session's caller, so the search lists no account the
// account could not list itself.

const searchPath = "/search"

// liveSearchPath answers the search box while it is typed in: the results of the search page as
// JSON.
const liveSearchPath = searchPath + "/live"

// shownPerSection is how many results a section shows; it counts the rest.
const shownPerSection = 20

// SearchResults is the data of the page "search".
type SearchResults struct {
	Query    string          // empty when nothing but spaces was typed
	Sections []SearchSection // only those with a result
}

// SearchSection is one kind of result: pages, accounts or domains.
type SearchSection struct {
	Title string
	Found []Found
	Left  int // how many results past shownPerSection are not shown
}

// Found is one result: where it leads, and what it is or where it sits, such as "Admin level ·
// Accounts" for a page.
type Found struct {
	Link
	Where string
}

// searchedAccounts is a kind of account the search looks through: the API's list, and the page
// that shows one of them.
type searchedAccounts struct {
	role    accounts.Role
	apiPath string
	list    Link
	// hasPages says an account of the list has a page of its own; else the result leads to the
	// list searched for it.
	hasPages bool
	noun     string
}

// accountsManagedAt are the accounts a level manages, as its list pages show them. Reseller level
// is searched only for a reseller: an admin finds the same users at Admin level.
func accountsManagedAt(level accounts.Level) []searchedAccounts {
	switch level {
	case accounts.LevelAdmin:
		return []searchedAccounts{
			{role: accounts.RoleAdmin, apiPath: "/api/v1/admin/admins", list: adminsPage, noun: "Admin"},
			{role: accounts.RoleReseller, apiPath: "/api/v1/admin/resellers", list: resellersPage, hasPages: true, noun: "Reseller"},
			{role: accounts.RoleUser, apiPath: "/api/v1/admin/users", list: allUsersPage, noun: "User"},
		}
	case accounts.LevelReseller:
		return []searchedAccounts{{role: accounts.RoleUser, apiPath: "/api/v1/reseller/users", list: usersPage, hasPages: true, noun: "User"}}
	}
	return nil
}

func (site *site) addSearchRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+searchPath, site.through(accounts.LevelUser, site.showSearch))
	mux.Handle("GET "+liveSearchPath, site.through(accounts.LevelUser, site.answerLiveSearch))
}

func (site *site) showSearch(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	query := searchedText(r.URL.Query().Get(paramSearch))
	results, err := site.resultsFor(r, actor, query)
	if err != nil {
		answerSearchError(w, err)
		return
	}
	level := highestLevel(actor)
	showInFrame(w, r, http.StatusOK, actor, level, "search", Page{
		Title:      "Search",
		Breadcrumb: []Link{levelLink(level)},
		Searched:   query,
		Content:    results,
	})
}

func (site *site) answerLiveSearch(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	results, err := site.resultsFor(r, actor, searchedText(r.URL.Query().Get(paramSearch)))
	if err != nil {
		answerSearchError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(results); err != nil {
		fail(w, err)
	}
}

// resultsFor searches for query, unless it is nothing but spaces.
func (site *site) resultsFor(r *http.Request, actor accounts.Account, query string) (SearchResults, error) {
	if strings.TrimSpace(query) == "" {
		return SearchResults{}, nil
	}
	sections, err := site.searchFor(r, actor, query)
	return SearchResults{Query: query, Sections: sections}, err
}

// searchedText is the typed text cut to the length a search box takes. It is matched as typed,
// spaces too, as the lists' search boxes match it.
func searchedText(typed string) string {
	text := []rune(typed)
	return string(text[:min(len(text), maxSearchLength)])
}

func answerSearchError(w http.ResponseWriter, err error) {
	var fromAPI *apiError
	if errors.As(err, &fromAPI) {
		answerAPIError(w, fromAPI)
		return
	}
	fail(w, err)
}

// searchFor returns the sections that found something.
func (site *site) searchFor(r *http.Request, actor accounts.Account, query string) ([]SearchSection, error) {
	pages, err := pagesMatching(r, actor, query)
	if err != nil {
		return nil, err
	}
	found, err := site.accountsMatching(r, actor, query)
	if err != nil {
		return nil, err
	}
	domains, err := site.domainsMatching(r, actor, query)
	if err != nil {
		return nil, err
	}
	sections := []SearchSection{cutSection("Pages", pages), cutSection("Accounts", found), cutSection("Domains", domains)}
	var shown []SearchSection
	for _, section := range sections {
		if len(section.Found) > 0 {
			shown = append(shown, section)
		}
	}
	return shown, nil
}

// cutSection keeps the first shownPerSection results and counts the rest.
func cutSection(title string, found []Found) SearchSection {
	shown := found[:min(len(found), shownPerSection)]
	return SearchSection{Title: title, Found: shown, Left: len(found) - len(shown)}
}

// pagesMatching returns the pages of every level the account holds whose name holds query, the
// highest level first.
func pagesMatching(r *http.Request, actor accounts.Account, query string) ([]Found, error) {
	var found []Found
	for _, level := range accounts.Levels(actor.Role) {
		home := levelLink(level)
		if containsWithoutCase(dashboardName, query) {
			found = append(found, Found{Link: Link{Name: dashboardName, Path: home.Path}, Where: home.Name})
		}
		groups, err := groupsFor(r, level)
		if err != nil {
			return nil, err
		}
		for _, group := range groups {
			for _, link := range group.Links {
				if containsWithoutCase(link.Name, query) {
					found = append(found, Found{Link: link, Where: home.Name + " · " + group.Title})
				}
			}
		}
	}
	return found, nil
}

// accountsMatching returns the accounts the account's highest level manages whose username holds
// query.
func (site *site) accountsMatching(r *http.Request, actor accounts.Account, query string) ([]Found, error) {
	var found []Found
	for _, kind := range accountsManagedAt(highestLevel(actor)) {
		var list api.ManagedAccountList
		if err := site.callAPI(r, http.MethodGet, kind.apiPath, nil, &list); err != nil {
			return nil, err
		}
		for _, account := range list.Accounts {
			if !containsWithoutCase(account.Username, query) {
				continue
			}
			found = append(found, Found{Link: Link{Name: account.Username, Path: kind.pathOf(account.Username)}, Where: kind.noun})
		}
	}
	return found, nil
}

// pathOf is where an account of the kind is shown: its own page, or its list searched for it.
func (kind searchedAccounts) pathOf(username string) string {
	if kind.hasPages {
		return kind.list.Path + "/" + url.PathEscape(username)
	}
	return searchedListPath(kind.list, username)
}

// searchedListPath is a list page searched for text.
func searchedListPath(list Link, text string) string {
	return list.Path + "?" + url.Values{paramSearch: {text}}.Encode()
}

// domainsMatching returns the domains whose name holds query: the account's own, each leading to
// the home page of User level working on it, then those of the accounts its highest level
// manages, each leading to where its account is shown.
func (site *site) domainsMatching(r *http.Request, actor accounts.Account, query string) ([]Found, error) {
	var own api.DomainList
	if err := site.callAPI(r, http.MethodGet, "/api/v1/account/domains", nil, &own); err != nil {
		return nil, err
	}
	var found []Found
	for _, domain := range own.Domains {
		if containsWithoutCase(domain.Name, query) {
			found = append(found, Found{Link: Link{Name: domain.Name, Path: chosenDomainPath(url.QueryEscape(domain.Name))}, Where: "Your domain"})
		}
	}
	level := highestLevel(actor)
	kinds := accountsManagedAt(level)
	if len(kinds) == 0 {
		return found, nil
	}
	var managed api.DomainList
	if err := site.callAPI(r, http.MethodGet, "/api/v1/"+string(level)+"/domains", nil, &managed); err != nil {
		return nil, err
	}
	for _, domain := range managed.Domains {
		if domain.Account == actor.Username || !containsWithoutCase(domain.Name, query) {
			continue
		}
		for _, kind := range kinds {
			if string(kind.role) == domain.Role {
				found = append(found, Found{Link: Link{Name: domain.Name, Path: kind.pathOf(domain.Account)}, Where: kind.noun + " " + domain.Account})
			}
		}
	}
	return found, nil
}
