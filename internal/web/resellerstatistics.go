package web

import (
	"net/http"
	"slices"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/ips"
	"serverpanel/internal/usage"
)

// This file holds Reseller statistics (069): what the reseller and the users it created use and
// have together, against the reseller's limits, its addresses, the name servers its users' zones
// name, and its switches.

var resellerStatisticsPage = Link{Name: "Reseller statistics", Path: "/reseller/statistics"}

// addResellerStatisticsRoutes registers Reseller statistics.
//
//	GET /reseller/statistics   069
func (site *site) addResellerStatisticsRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+resellerStatisticsPage.Path, site.at(accounts.LevelReseller, site.showResellerStatistics))
}

func (site *site) showResellerStatistics(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	users, err := site.accounts.Accounts(r.Context(), actor, accounts.LevelReseller, accounts.RoleUser)
	if err != nil {
		fail(w, err)
		return
	}
	counts, err := site.limitCountsOf(r.Context(), append(usernamesOf(users), actor.Username))
	if err != nil {
		fail(w, err)
		return
	}
	figures, err := site.usage.Figures(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	addresses, err := site.ips.Of(r.Context(), actor)
	if err != nil {
		fail(w, err)
		return
	}
	ownAddresses := slices.DeleteFunc(addresses, func(address ips.Address) bool { return address.Reseller != actor.Username })
	nameServers, isFixed, err := site.dns.NameServersOfUsers(r.Context(), actor)
	if err != nil {
		fail(w, err)
		return
	}
	if !isFixed {
		nameServers = [2]string{notCounted, notCounted}
	}
	limits := actor.Limits
	used := figures.Of(actor.Username)
	table := Table{
		Label:   resellerStatisticsPage.Name,
		Columns: []Column{{Title: "Setting"}, {Title: "Current usage"}, {Title: "Maximum usage"}},
		Rows: []Row{
			sizeRow("Bandwidth", used.Bandwidth, limits.BandwidthMB),
			sizeRow("Disk space", used.Disk, limits.DiskSpaceMB),
			numberRow("Domains", counts.Domains, limits.Domains),
			numberRow("Subdomains", counts.Subdomains, limits.Subdomains),
			numberRow("E-mail accounts", counts.EmailAccounts, limits.EmailAccounts),
			numberRow("E-mail forwarders", counts.Forwarders, limits.Forwarders),
			numberRow("Autoresponders", counts.Autoresponders, limits.Autoresponders),
			numberRow("MySQL databases", counts.Databases, limits.MySQLDatabases),
			numberRow("Domain pointers", counts.Pointers, limits.DomainPointers),
			numberRow("FTP accounts", counts.FTPAccounts, limits.FTPAccounts),
			numberRow("IPs", len(ownAddresses), limits.IPs),
			textRow("Name server 1", nameServers[0], notCounted),
			textRow("Name server 2", nameServers[1], notCounted),
			onOffRow("Shell access (SSH)", limits.SSH),
			onOffRow("Shell access for the reseller's users", limits.SSHForUsers),
			onOffRow("Secure socket layer (SSL)", limits.SSL),
			onOffRow("CGI-bin", limits.CGI),
			onOffRow("Anonymous FTP", limits.AnonymousFTP),
			onOffRow("DNS control", limits.DNSControl),
			onOffRow("Can use the server IP", limits.ShareServerIP),
		},
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelReseller, "usage-tables", Page{
		Title:       resellerStatisticsPage.Name,
		Description: "Your own site plus all your users. Bandwidth is counted every night at midnight.",
		Breadcrumb:  []Link{ResellerLevel},
		Content: UsageTables{
			Sections: []UsageSection{{Table: table}},
			Links:    []Link{{Name: "List of all user accounts", Path: usersPage.Path}},
		},
	})
}

// sizeRow is a row of a figure in bytes and the limit in megabytes it counts against.
func sizeRow(setting string, used usage.Figure, limit accounts.Limit) Row {
	return textRow(setting, used.Text(), sizeLimitText(limit))
}

// numberRow is a row of a count and the limit it counts against.
func numberRow(setting string, used int, limit accounts.Limit) Row {
	return textRow(setting, strconv.Itoa(used), limitText(limit))
}

// onOffRow is a row of something the limits turn on or off; it has no maximum.
func onOffRow(setting string, isOn bool) Row {
	status := Off
	if isOn {
		status = On
	}
	return Row{Cells: []Cell{{Text: setting}, {Status: status}, {Text: notCounted}}}
}
