package web

import (
	"net/http"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/usage"
)

// This file holds Complete usage statistics of Admin level (022): the totals of the whole
// server, what its network interface carried this month, and its file systems.

var usagePage = Link{Name: "Complete usage statistics", Path: "/admin/usage"}

// UsageTables is the data of the page "usage-tables": tables one below the other, and links
// under the last.
type UsageTables struct {
	Sections []UsageSection
	Links    []Link
}

// UsageSection is one table of UsageTables under its heading; no Heading: none.
type UsageSection struct {
	Heading string
	Table   Table
}

// addUsageRoutes registers Complete usage statistics.
//
//	GET /admin/usage   022
func (site *site) addUsageRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+usagePage.Path, site.at(accounts.LevelAdmin, site.showUsage))
}

func (site *site) showUsage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	totals, err := site.serverTotals(r, actor)
	if err != nil {
		fail(w, err)
		return
	}
	sections := []UsageSection{{Heading: "Server totals", Table: totals}}
	name, counted, err := site.usage.NetworkThisMonth(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if name != "" {
		sections = append(sections, UsageSection{Heading: "Usage stats for " + name, Table: networkTable(counted)})
	}
	fileSystems, err := site.usage.FileSystems(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	sections = append(sections, UsageSection{Heading: "File system", Table: fileSystemsTable(fileSystems)})
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "usage-tables", Page{
		Title:       usagePage.Name,
		Description: "Totals of every user on the server. They start again each month, except the file system figures.",
		Breadcrumb:  []Link{AdminLevel},
		Content:     UsageTables{Sections: sections},
	})
}

// serverTotals is the table of what every account of the server uses and has.
func (site *site) serverTotals(r *http.Request, actor accounts.Account) (Table, error) {
	var all []accounts.Account
	byRole := map[accounts.Role]int{}
	for _, role := range []accounts.Role{accounts.RoleAdmin, accounts.RoleReseller, accounts.RoleUser} {
		listed, err := site.accounts.Accounts(r.Context(), actor, accounts.LevelAdmin, role)
		if err != nil {
			return Table{}, err
		}
		all = append(all, listed...)
		byRole[role] = len(listed)
	}
	counts, err := site.limitCountsOf(r.Context(), usernamesOf(all))
	if err != nil {
		return Table{}, err
	}
	figures, err := site.usage.Figures(r.Context())
	if err != nil {
		return Table{}, err
	}
	used := figures.Total()
	return Table{
		Label:   "Server totals",
		Columns: []Column{{Title: "Setting"}, {Title: "Current usage"}},
		Rows: []Row{
			textRow("Bandwidth", used.Bandwidth.Text()),
			textRow("Disk space", used.Disk.Text()),
			textRow("Users", strconv.Itoa(byRole[accounts.RoleUser])),
			textRow("Resellers", strconv.Itoa(byRole[accounts.RoleReseller])),
			textRow("Domains", strconv.Itoa(counts.Domains)),
			textRow("Subdomains", strconv.Itoa(counts.Subdomains)),
			textRow("E-mail accounts", strconv.Itoa(counts.EmailAccounts)),
			textRow("E-mail forwarders", strconv.Itoa(counts.Forwarders)),
			textRow("Autoresponders", strconv.Itoa(counts.Autoresponders)),
			textRow("MySQL databases", strconv.Itoa(counts.Databases)),
			textRow("Domain pointers", strconv.Itoa(counts.Pointers)),
			textRow("FTP accounts", strconv.Itoa(counts.FTPAccounts)),
		},
	}, nil
}

func networkTable(counted usage.Counters) Table {
	return Table{
		Label:   "Network this month",
		Columns: []Column{{Title: "Direction"}, {Title: "This month"}},
		Rows: []Row{
			textRow("Received", carerules.SizeText(counted.Received)),
			textRow("Transmitted", carerules.SizeText(counted.Sent)),
		},
	}
}

func fileSystemsTable(fileSystems []rootapi.FileSystem) Table {
	table := Table{
		Label:   "File systems",
		Columns: []Column{{Title: "File system"}, {Title: "Size"}, {Title: "Used"}, {Title: "Available"}, {Title: "Use"}, {Title: "Mounted on"}},
	}
	for _, fileSystem := range fileSystems {
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: fileSystem.Source},
			{Text: carerules.SizeText(int64(fileSystem.SizeBytes))},
			{Text: carerules.SizeText(int64(fileSystem.UsedBytes))},
			{Text: carerules.SizeText(int64(fileSystem.AvailableBytes))},
			{Text: strconv.Itoa(usage.UsePercent(fileSystem)) + "%"},
			{Text: fileSystem.MountPoint},
		}})
	}
	return table
}

// textRow is a row of cells that are text.
func textRow(texts ...string) Row {
	row := Row{}
	for _, text := range texts {
		row.Cells = append(row.Cells, Cell{Text: text})
	}
	return row
}
