package web

import (
	"math"
	"net/http"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/usage"
)

// This file holds Disk usage of Admin level (043): how full each file system is and how fast it
// fills, what the disks said of themselves at the last hourly look, and the accounts that take the
// most disk space.

var diskUsagePage = Link{Name: "Disk usage", Path: "/admin/monitoring/disks"}

const (
	// largestAccountsShown is the rows of "Largest accounts".
	largestAccountsShown = 20
	// fullInDaysWritten is the number of days below which "Full in" is written in days, and
	// fullInMonthsWritten that below which it is written in months.
	fullInDaysWritten   = 60
	fullInMonthsWritten = 365
	daysPerMonth        = 30
	hoursPerDay         = 24
	hoursPerYear        = 8760
	noLimitText         = "No limit"
)

// addDiskUsageRoutes registers Disk usage.
//
//	GET /admin/monitoring/disks   043
func (site *site) addDiskUsageRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+diskUsagePage.Path, site.at(accounts.LevelAdmin, site.showDiskUsage))
}

func (site *site) showDiskUsage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	fileSystems, err := site.usage.FileSystems(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	growths, err := site.figures.GrowthPerDay(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	disks, err := site.figures.DiskHealth(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	largest, err := site.largestAccountsTable(r, actor)
	if err != nil {
		fail(w, err)
		return
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "monitoring-charts", Page{
		Title:       diskUsagePage.Name,
		Description: "How full the disks are, how fast they fill and who fills them.",
		Breadcrumb:  []Link{AdminLevel, monitoringPage},
		Content: MonitoringCharts{Sections: []ChartsSection{
			{
				Heading: "File systems", Table: fileSystemGrowthTable(fileSystems, growths), Empty: "No file system on a disk was read.",
				Under: "Files counts the file entries (inodes) in use: a disk with room left is still full when they run out.",
			},
			diskHealthSection(disks),
			{Heading: "Largest accounts", Table: largest, Empty: "The disk space of the accounts is not counted yet."},
		}},
	})
}

// fileSystemGrowthTable lists each file system with its use, its inodes in use and what it grows
// a day, and when it is full at that pace.
func fileSystemGrowthTable(fileSystems []rootapi.FileSystem, growths map[string]int64) Table {
	table := Table{Label: "File systems", Columns: []Column{
		{Title: "File system"}, {Title: "Mounted on"}, {Title: "In use"}, {Title: "Files"}, {Title: "Grows a day"}, {Title: "Full in"},
	}}
	for _, fileSystem := range fileSystems {
		growth, hasGrown := growths[fileSystem.MountPoint]
		grows, fullIn := Cell{Text: noFigure}, Cell{Text: noFigure}
		if hasGrown {
			grows = Cell{Text: carerules.SizeText(growth)}
			fullIn = fullInCell(int64(fileSystem.AvailableBytes) / growth)
		}
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: fileSystem.Source, IsCode: true}, {Text: fileSystem.MountPoint, IsCode: true},
			{Text: carerules.SizeText(int64(fileSystem.UsedBytes)) + " of " + carerules.SizeText(int64(fileSystem.SizeBytes)) +
				" (" + strconv.Itoa(usage.UsePercent(fileSystem)) + "%)"},
			{Text: inodesInUseText(fileSystem)}, grows, fullIn,
		}})
	}
	return table
}

// inodesInUseText is the share of a file system's inodes in use, rounded up.
func inodesInUseText(fileSystem rootapi.FileSystem) string {
	if fileSystem.Inodes == 0 {
		return noFigure
	}
	return strconv.FormatUint((fileSystem.InodesUsed*100+fileSystem.Inodes-1)/fileSystem.Inodes, 10) + "%"
}

// fullInCell writes the days until a file system is full: in days, yellow when it is full soon,
// then in months, then as more than a year.
func fullInCell(days int64) Cell {
	switch {
	case days < monitorrules.FullSoonDays:
		return Cell{Text: daysText(int(days)), IsWarning: true}
	case days < fullInDaysWritten:
		return Cell{Text: daysText(int(days))}
	case days < fullInMonthsWritten:
		months := int64(math.Round(float64(days) / daysPerMonth))
		return Cell{Text: "About " + strconv.FormatInt(months, 10) + " months"}
	}
	return Cell{Text: "More than a year"}
}

// diskHealthSection lists the disks that answered a health word. Without one the heading and the
// table give way to a sentence.
func diskHealthSection(disks []rootapi.Disk) ChartsSection {
	if len(disks) == 0 {
		return ChartsSection{Empty: "This server's disks report no SMART figures."}
	}
	table := Table{Label: "Disk health", Columns: []Column{
		{Title: "Disk"}, {Title: "Model"}, {Title: "Health"}, {Title: "Temperature"}, {Title: "Powered on"}, {Title: "Bad sectors"},
	}}
	for _, disk := range disks {
		health := Good
		if !disk.IsGood {
			health = Failing
		}
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: "/dev/" + disk.Name, IsCode: true}, {Text: modelText(disk)}, {Status: health},
			{Text: figureText(disk.TemperatureC, func(celsius int64) string { return strconv.FormatInt(celsius, 10) + " °C" })},
			{Text: figureText(disk.PoweredOnHour, poweredOnText)},
			{Text: figureText(disk.BadSectors, func(sectors int64) string { return strconv.FormatInt(sectors, 10) })},
		}})
	}
	return ChartsSection{
		Heading: "Disk health", Table: table,
		Under: "Read from the disk's own SMART figures. A virtual server has none; this part is then left out.",
	}
}

// modelText is a disk's model with its size, either alone when the disk gave only one.
func modelText(disk rootapi.Disk) string {
	var parts []string
	if disk.Model != "" {
		parts = append(parts, disk.Model)
	}
	if disk.SizeBytes != nil {
		parts = append(parts, carerules.SizeText(*disk.SizeBytes))
	}
	if len(parts) == 0 {
		return noFigure
	}
	return strings.Join(parts, ", ")
}

// figureText writes a figure a disk gave, and a dash for one it did not.
func figureText(figure *int64, write func(int64) string) string {
	if figure == nil {
		return noFigure
	}
	return write(*figure)
}

// poweredOnText writes the hours a disk was powered on as years with one decimal from a year on,
// and as days below.
func poweredOnText(hours int64) string {
	if hours < hoursPerYear {
		return daysText(int(hours / hoursPerDay))
	}
	years := oneDecimal(float64(hours) / hoursPerYear)
	if years == "1" {
		return "1 year"
	}
	return years + " years"
}

// largestAccountsTable lists the accounts with the most disk space: their files, mail, databases
// and total, and their figure of their limit as the account pages write it, yellow from the first
// warning mark.
func (site *site) largestAccountsTable(r *http.Request, actor accounts.Account) (Table, error) {
	largest, err := site.usage.LargestDisks(r.Context(), largestAccountsShown)
	if err != nil {
		return Table{}, err
	}
	figures, err := site.usage.Figures(r.Context())
	if err != nil {
		return Table{}, err
	}
	byName := map[string]accounts.Account{}
	for _, role := range []accounts.Role{accounts.RoleAdmin, accounts.RoleReseller, accounts.RoleUser} {
		listed, err := site.accounts.Accounts(r.Context(), actor, accounts.LevelAdmin, role)
		if err != nil {
			return Table{}, err
		}
		for _, account := range listed {
			byName[account.Username] = account
		}
	}
	table := Table{Label: "Largest accounts", Columns: []Column{
		{Title: "Account"}, {Title: "Files"}, {Title: "Mail"}, {Title: "Databases"}, {Title: "Total"}, {Title: "Of its limit"},
	}}
	for _, disk := range largest {
		account := byName[disk.Username]
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: disk.Username, Path: accountPageAtAdmin(account)}, {Text: disk.Files().Text()}, {Text: carerules.SizeText(disk.MailBytes)},
			{Text: carerules.SizeText(disk.Databases)}, {Text: disk.Total().Text()},
			ofDiskLimitCell(figures.Of(disk.Username).Disk, account.Limits.DiskSpaceMB),
		}})
	}
	return table, nil
}

// ofDiskLimitCell is an account's disk space of its limit, yellow from the first warning mark.
func ofDiskLimitCell(used usage.Figure, limit accounts.Limit) Cell {
	if limit.Unlimited {
		return Cell{Text: noLimitText}
	}
	limitBytes := limit.Value * carerules.BytesPerMegabyte
	isNearLimit := used.Bytes*100 >= int64(carerules.WarningMarks[0])*limitBytes
	return Cell{Text: used.OfLimitText(limit), IsWarning: isNearLimit}
}
