package web

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

// putFileSystemDay stores the used bytes of a file system on a day, as the hourly look does.
func (panel *testPanel) putFileSystemDay(mountPoint string, day time.Time, used int64) {
	panel.t.Helper()
	const statement = "INSERT INTO file_system_days (mount_point, day, used, size, inodes_used, inodes) VALUES (?, ?, ?, 0, 0, 0)"
	if _, err := panel.database.Exec(statement, mountPoint, day.Format(time.DateOnly), used); err != nil {
		panel.t.Fatal(err)
	}
}

// putDiskHealth stores what a disk said of itself at the hourly look; nil is a figure it did not
// give.
func (panel *testPanel) putDiskHealth(disk, model string, size any, isGood bool, temperature, hours, badSectors any) {
	panel.t.Helper()
	const statement = "INSERT INTO disk_health (disk, model, size, good, temperature, hours, bad_sectors, read) VALUES (?, ?, ?, ?, ?, ?, ?, 1)"
	if _, err := panel.database.Exec(statement, disk, model, size, isGood, temperature, hours, badSectors); err != nil {
		panel.t.Fatal(err)
	}
}

// putDiskWithMail stores the disk space of an account with the mail in its home, as the count does.
func (panel *testPanel) putDiskWithMail(username string, homeBytes, mailBytes, databaseBytes int64, isAtLeast bool) {
	panel.t.Helper()
	const statement = "INSERT INTO disk_usage (username, counted, at_least, home_bytes, mail_bytes, database_bytes) VALUES (?, 1, ?, ?, ?, ?)"
	if _, err := panel.database.Exec(statement, username, isAtLeast, homeBytes, mailBytes, databaseBytes); err != nil {
		panel.t.Fatal(err)
	}
}

// yellowLabel is a value shown as a yellow label.
func yellowLabel(text string) string {
	return `<span class="pf-v6-c-label pf-m-filled pf-m-yellow"><span class="pf-v6-c-label__content"><span class="pf-v6-c-label__text">` + text + `</span>`
}

func greenLabel(text string) string {
	return `<span class="pf-v6-c-label pf-m-filled pf-m-green"><span class="pf-v6-c-label__content"><span class="pf-v6-c-label__text">` + text + `</span>`
}

func codeCellOf(column, text string) string {
	return cellOf(column, `<span class="panel-code-text">`+text+`</span>`)
}

// Rule: 043 as drawn. File systems: the use as 022 counts it, the inodes in use rounded up (a dash
// without inodes), the growth a day from today's row and the row 7 days back or the oldest, and
// "Full in" from the bytes free at that pace: days below 60 (yellow below 14), about months below
// 365, otherwise more than a year; dashes without growth.
func TestTheFileSystemsOfDiskUsage(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	today := clock.Now()
	daysBack := func(days int) time.Time { return today.AddDate(0, 0, -days) }
	const growsSlowly, growsTenths = 20 * megabyte, 3 * gigabyte / 10
	panel.putFileSystemDay("/", daysBack(7), 11*gigabyte-7*growsSlowly)
	panel.putFileSystemDay("/", today, 11*gigabyte)
	panel.putFileSystemDay("/home", daysBack(7), 48*gigabyte-7*growsTenths)
	panel.putFileSystemDay("/home", today, 48*gigabyte)
	panel.putFileSystemDay("/var", daysBack(3), 5*gigabyte-3*1250*megabyte)
	panel.putFileSystemDay("/var", today, 5*gigabyte)
	panel.putFileSystemDay("/srv", daysBack(1), 9*gigabyte)
	panel.putFileSystemDay("/srv", today, 10*gigabyte)
	panel.usageRoot.set(func(fake *fakeUsageRoot) {
		fake.fileSystems = []rootapi.FileSystem{
			{Source: "/dev/sda1", SizeBytes: gigabyte, UsedBytes: 210 * megabyte, AvailableBytes: 790 * megabyte, Inodes: 65536, InodesUsed: 300, MountPoint: "/boot"},
			{Source: "/dev/sda2", SizeBytes: 40 * gigabyte, UsedBytes: 11 * gigabyte, AvailableBytes: 27 * gigabyte, Inodes: 1000, InodesUsed: 81, MountPoint: "/"},
			{Source: "/dev/sda3", SizeBytes: 100 * gigabyte, UsedBytes: 48 * gigabyte, AvailableBytes: 52 * gigabyte, Inodes: 1000, InodesUsed: 120, MountPoint: "/home"},
			{Source: "/dev/sda4", SizeBytes: 19 * gigabyte, UsedBytes: 5 * gigabyte, AvailableBytes: 14 * gigabyte, Inodes: 1000, InodesUsed: 40, MountPoint: "/var"},
			{Source: "/dev/sdb1", SizeBytes: 50 * gigabyte, UsedBytes: 10 * gigabyte, AvailableBytes: 40 * gigabyte, MountPoint: "/srv"},
		}
	})
	page := panel.visitorAs("boss").get("/admin/monitoring/disks")
	wantStatus(t, page, http.StatusOK)
	wantInOrder(t, page.Body.String(),
		`<a href="/admin/monitoring" class="pf-v6-c-breadcrumb__link">Monitoring</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Disk usage</h1>`,
		"How full the disks are, how fast they fill and who fills them.</p>",
		`<h2 class="pf-v6-c-title pf-m-xl">File systems</h2>`,
		`scope="col">File system</th>`, `scope="col">Mounted on</th>`, `scope="col">In use</th>`, `scope="col">Files</th>`,
		`scope="col">Grows a day</th>`, `scope="col">Full in</th>`,
		codeCellOf("File system", "/dev/sda1"), codeCellOf("Mounted on", "/boot"), cellOf("In use", "210 MB of 1 GB (21%)"),
		cellOf("Files", "1%"), cellOf("Grows a day", "-"), cellOf("Full in", "-"),
		codeCellOf("File system", "/dev/sda2"), cellOf("In use", "11 GB of 40 GB (29%)"), cellOf("Files", "9%"),
		cellOf("Grows a day", "20 MB"), cellOf("Full in", "More than a year"),
		codeCellOf("File system", "/dev/sda3"), cellOf("Files", "12%"), cellOf("Grows a day", "307 MB"), cellOf("Full in", "About 6 months"),
		codeCellOf("File system", "/dev/sda4"), cellOf("Files", "4%"), cellOf("Grows a day", "1.2 GB"), yellowLabel("11 days"),
		codeCellOf("File system", "/dev/sdb1"), cellOf("Files", "-"), cellOf("Grows a day", "1 GB"), cellOf("Full in", "40 days"),
		"Files counts the file entries (inodes) in use: a disk with room left is still full when they run out.",
	)
	wantStatus(t, panel.visitorAs("hostco").get("/admin/monitoring/disks"), http.StatusForbidden)
	wantStatus(t, panel.visitorAs("alice").get("/admin/monitoring/disks"), http.StatusForbidden)
}

// Rule: Disk health lists the disks of the last hourly read by name: model with size, "Good" in
// green or "Failing" in red, the temperature, the hours powered on as years with one decimal from
// 8760 hours and as days below, the bad sectors, a dash for a figure the disk did not give.
// Without a disk the heading, the table and the line under it give way to a sentence.
func TestTheDiskHealthOfDiskUsage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.putDiskHealth("sdb", "Old disk", nil, false, nil, 100, 12)
	panel.putDiskHealth("sda", "Samsung PM9A3", 160*gigabyte, true, 34, 18400, 0)
	panel.putDiskHealth("sdc", "", nil, true, nil, 8760, nil)
	html := panel.visitorAs("boss").get("/admin/monitoring/disks").Body.String()
	wantInOrder(t, html,
		`<h2 class="pf-v6-c-title pf-m-xl">Disk health</h2>`,
		`scope="col">Disk</th>`, `scope="col">Model</th>`, `scope="col">Health</th>`, `scope="col">Temperature</th>`,
		`scope="col">Powered on</th>`, `scope="col">Bad sectors</th>`,
		codeCellOf("Disk", "/dev/sda"), cellOf("Model", "Samsung PM9A3, 160 GB"), greenLabel("Good"), cellOf("Temperature", "34 °C"),
		cellOf("Powered on", "2.1 years"), cellOf("Bad sectors", "0"),
		codeCellOf("Disk", "/dev/sdb"), cellOf("Model", "Old disk"), redLabel("Failing"), cellOf("Temperature", "-"),
		cellOf("Powered on", "4 days"), cellOf("Bad sectors", "12"),
		codeCellOf("Disk", "/dev/sdc"), cellOf("Model", "-"), greenLabel("Good"), cellOf("Powered on", "1 year"), cellOf("Bad sectors", "-"),
		"Read from the disk&#39;s own SMART figures. A virtual server has none; this part is then left out.",
		`<h2 class="pf-v6-c-title pf-m-xl">Largest accounts</h2>`,
	)
	wantNone(t, html, "This server&#39;s disks report no SMART figures.")

	without := newPopulatedPanel(t).visitorAs("boss").get("/admin/monitoring/disks").Body.String()
	wantInOrder(t, without, `<h2 class="pf-v6-c-title pf-m-xl">File systems</h2>`, "This server&#39;s disks report no SMART figures.",
		`<h2 class="pf-v6-c-title pf-m-xl">Largest accounts</h2>`)
	wantNone(t, without, "Disk health", "Read from the disk&#39;s own SMART figures.")
}

// Rule: Largest accounts lists the 20 accounts with the most disk space, the most first: files
// (home less mail), mail, databases and total, "at least" for a home not walked whole, and the
// account's figure of its limit as the account pages write it, yellow from 75 %, or "No limit".
func TestTheLargestAccountsOfDiskUsage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.putDiskWithMail("boss", 14600*megabyte, 2200*megabyte, 400*megabyte, false)
	panel.putDiskWithMail("alice", 3*gigabyte, 512*megabyte, gigabyte, false)
	panel.putDiskWithMail("hostco", 2*gigabyte, 0, 0, false)
	panel.putDiskWithMail("bobby", gigabyte, 0, 0, true)
	for number := 1; number <= largestAccountsShown; number++ {
		username := fmt.Sprintf("filler%02d", number)
		const account = "INSERT INTO accounts VALUES (?, 'user', 'boss', '', '', '{}', '', '', 0, 0, 0)"
		if _, err := panel.database.Exec(account, username); err != nil {
			t.Fatal(err)
		}
		panel.putDiskWithMail(username, megabyte, 0, 0, false)
	}
	html := panel.visitorAs("boss").get("/admin/monitoring/disks").Body.String()
	wantInOrder(t, html,
		`<h2 class="pf-v6-c-title pf-m-xl">Largest accounts</h2>`,
		`scope="col">Account</th>`, `scope="col">Files</th>`, `scope="col">Mail</th>`, `scope="col">Databases</th>`,
		`scope="col">Total</th>`, `scope="col">Of its limit</th>`,
		cellOf("Account", `<a href="/admin/admins?q=boss">boss</a>`), cellOf("Files", "12.1 GB"), cellOf("Mail", "2.1 GB"),
		cellOf("Databases", "400 MB"), cellOf("Total", "14.6 GB"), cellOf("Of its limit", "No limit"),
		cellOf("Account", `<a href="/admin/users?q=alice">alice</a>`), cellOf("Files", "2.5 GB"), cellOf("Mail", "512 MB"),
		cellOf("Databases", "1 GB"), cellOf("Total", "4 GB"), yellowLabel("4 GB of 4.8 GB"),
		cellOf("Account", `<a href="/admin/resellers/hostco">hostco</a>`), cellOf("Total", "2 GB"), cellOf("Of its limit", "6 GB of 97.6 GB"),
		cellOf("Account", `<a href="/admin/users?q=bobby">bobby</a>`), cellOf("Files", "at least 1 GB"), cellOf("Total", "at least 1 GB"),
		"filler01", "filler16",
	)
	wantNone(t, html, "filler17")
}

// Rule: "Full in" is yellow below the 14 days of the rule "Disk full soon" and plain from them.
func TestFullInTurnsYellowBelowFourteenDays(t *testing.T) {
	t.Parallel()
	for days, isWarning := range map[int64]bool{monitorrules.FullSoonDays - 1: true, monitorrules.FullSoonDays: false} {
		if cell := fullInCell(days); cell.IsWarning != isWarning || cell.Text != daysText(int(days)) {
			t.Errorf("%d days: %+v, want a warning %v", days, cell, isWarning)
		}
	}
}
