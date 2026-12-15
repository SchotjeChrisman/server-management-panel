package web

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/signin"
	"serverpanel/internal/sites"
)

// This file holds the frame's sidebar: under the level switch, the level's dashboard and its
// pages in their groups. The page shown is marked, and its group drawn open.

// Sidebar is the data of the frame's sidebar.
type Sidebar struct {
	Dashboard NavLink
	Groups    []NavGroup
}

// NavGroup is one group of the sidebar, open when it holds the page shown.
type NavGroup struct {
	Title  string
	Icon   string
	Links  []NavLink
	IsOpen bool
}

// NavLink is one page of the sidebar.
type NavLink struct {
	Link
	IsCurrent bool
}

const dashboardName = "Dashboard"

// sidebarOf builds the sidebar of a page of level at path from the level's groups.
func sidebarOf(level Link, groups []LinkGroup, path string) Sidebar {
	current := currentPath(level, groups, path)
	sidebar := Sidebar{Dashboard: NavLink{Link: Link{Name: dashboardName, Path: level.Path}, IsCurrent: current == level.Path}}
	for _, group := range groups {
		shown := NavGroup{Title: group.Title, Icon: group.Icon}
		for _, link := range group.Links {
			isCurrent := current != "" && pathOf(link.Path) == current
			shown.Links = append(shown.Links, NavLink{Link: link, IsCurrent: isCurrent})
			shown.IsOpen = shown.IsOpen || isCurrent
		}
		sidebar.Groups = append(sidebar.Groups, shown)
	}
	return sidebar
}

// currentPath is the path of the sidebar's page that the page at path belongs to: the longest
// that is path itself or a folder above it, so that /admin/resellers/hostco belongs to
// /admin/resellers. The dashboard is only itself; empty: none.
func currentPath(level Link, groups []LinkGroup, path string) string {
	if path == level.Path {
		return level.Path
	}
	best := ""
	for _, group := range groups {
		for _, link := range group.Links {
			candidate := pathOf(link.Path)
			isAbove := path == candidate || strings.HasPrefix(path, candidate+"/")
			if isAbove && len(candidate) > len(best) {
				best = candidate
			}
		}
	}
	return best
}

// initialsOf is the first two letters of a username, as capitals: "CH" for chris.
func initialsOf(username string) string {
	return strings.ToUpper(username[:min(2, len(username))])
}

// pathOf is an address without what follows its "?".
func pathOf(address string) string {
	path, _, _ := strings.Cut(address, "?")
	return path
}

// groupsKey carries the way to the groups of the request's account, which the guard puts in the
// request and the frame reads.
type groupsKey struct{}

// groupsRead returns the groups of a level for the request's account.
type groupsRead func(ctx context.Context, level accounts.Level) ([]LinkGroup, error)

// groupsReader reads the groups of a session's account. At User level the pages of a domain are
// for the domain the address names, if it is the account's own, else for its first.
func (site *site) groupsReader(r *http.Request, session signin.Session) groupsRead {
	actor := session.Account
	asked := []string{r.PathValue(paramDomain), r.URL.Query().Get(paramDomain)}
	isActing := session.IsActing()
	return func(ctx context.Context, level accounts.Level) ([]LinkGroup, error) {
		switch level {
		case accounts.LevelAdmin:
			return site.adminGroups(), nil
		case accounts.LevelReseller:
			return site.resellerGroups(actor), nil
		}
		own, err := site.sites.Of(ctx, actor.Username)
		if err != nil {
			return nil, err
		}
		return site.userGroups(actor, domainForGroups(own, asked), isActing), nil
	}
}

// domainForGroups is the first of the asked names that is one of the account's own domains, else
// its first domain; none when it has none.
func domainForGroups(own []sites.Domain, asked []string) sites.Domain {
	for _, name := range asked {
		if name == "" {
			continue
		}
		if position := slices.IndexFunc(own, func(domain sites.Domain) bool { return domain.Name == name }); position >= 0 {
			return own[position]
		}
	}
	if len(own) == 0 {
		return sites.Domain{}
	}
	return own[0]
}

// groupsFor returns the groups of level for the request's account; none outside the guard.
func groupsFor(r *http.Request, level accounts.Level) ([]LinkGroup, error) {
	read, _ := r.Context().Value(groupsKey{}).(groupsRead)
	if read == nil {
		return nil, nil
	}
	return read(r.Context(), level)
}
