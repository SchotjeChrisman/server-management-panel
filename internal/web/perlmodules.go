package web

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/perlmodules"
)

// This file holds Installed Perl modules of User level (140): the modules the server's Perl
// has, for the scripts an account runs. It is about the server, so it needs no domain.

var perlModulesPage = Link{Name: "Installed Perl modules", Path: "/user/perl-modules"}

// noVersion stands where a module does not say its version.
const noVersion = "-"

// perlModuleList describes the modules to the list view. They come by name; the search looks
// at the name.
var perlModuleList = list[perlmodules.Module]{
	Path:        perlModulesPage.Path,
	SearchLabel: "Find a module",
	SearchIn:    func(module perlmodules.Module) string { return module.Name },
	Columns: []listColumn[perlmodules.Module]{
		{Key: "module", Title: "Module", Cell: func(module perlmodules.Module) Cell { return Cell{Text: module.Name} }},
		{Key: "version", Title: "Version", Cell: func(module perlmodules.Module) Cell {
			if module.Version == "" {
				return Cell{Text: noVersion}
			}
			return Cell{Text: module.Version}
		}},
	},
}

func (site *site) showPerlModules(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	modules, err := site.perlModules.Modules()
	if err != nil {
		fail(w, err)
		return
	}
	shown := perlModuleList.show(perlModuleList.query(r), modules)
	table := Table{Label: perlModulesPage.Name, Columns: shown.Columns}
	for _, module := range shown.Items {
		table.Rows = append(table.Rows, Row{Cells: perlModuleList.cells(module)})
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelUser, "plain-list", Page{
		Title:      perlModulesPage.Name,
		Breadcrumb: []Link{UserLevel},
		Content:    PlainList{Toolbar: Toolbar{Search: shown.Search, Paging: shown.Paging}, Table: table},
	})
}
