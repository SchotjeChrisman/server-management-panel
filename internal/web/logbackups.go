package web

import (
	"errors"
	"mime"
	"net/http"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sitelogs"
	"serverpanel/internal/sites"
)

// This file holds Backed up logs of User level: the logs of the chosen domain's site that
// logrotate has put aside, each to download. Its routes are registered with those of Logs.

var logBackupsPage = domainPage{name: "Backed up Apache logs", segment: "logs/backups"}

func (site *site) showLogBackups(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	backups, err := site.siteLogs.Backups(domain.Name)
	if err != nil {
		fail(w, err)
		return
	}
	table := Table{Label: logBackupsPage.name, Columns: []Column{{Title: "File"}, {Title: "Size"}, {Title: "Date"}}}
	for _, backup := range backups {
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: backup.Name, Path: logBackupsPage.path(domain.Name) + "/" + backup.Name},
			{Text: sizeText(backup.Bytes)},
			{Text: dateText(backup.Rotated)},
		}})
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelUser, "plain-list", Page{
		Title:       logBackupsPage.name,
		Description: "The logs of earlier weeks, as the server has put them aside. A file that ends in .gz is compressed.",
		Breadcrumb:  domainBreadcrumb(domain.Name, statisticsPage.link(domain.Name)),
		Content:     PlainList{Table: table},
	})
}

// downloadLogBackup sends one backed up log as a file to keep. The name in the address must be
// one the list of this domain holds; any other is an address that is no page.
func (site *site) downloadLogBackup(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	file, backup, err := site.siteLogs.OpenBackup(domain.Name, r.PathValue("file"))
	if errors.Is(err, sitelogs.ErrNotListed) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	defer file.Close()
	// A log holds what visitors sent: as a file to keep, no browser shows it as a page.
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": backup.Name}))
	http.ServeContent(w, r, "", backup.Rotated, file)
}

// sizeText is the size of a file as a page shows it: "512 bytes", "1.4 KB", "5.9 GB".
func sizeText(bytes int64) string {
	const step = 1024
	if bytes < step {
		return strconv.FormatInt(bytes, 10) + " bytes"
	}
	size, unit := float64(bytes)/step, "KB"
	for _, larger := range []string{"MB", "GB"} {
		if size < step {
			break
		}
		size, unit = size/step, larger
	}
	return strconv.FormatFloat(size, 'f', 1, 64) + " " + unit
}
