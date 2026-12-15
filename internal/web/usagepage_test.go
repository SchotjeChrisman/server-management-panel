package web

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

// fakeUsageRoot stands in for the root service's usage operations. The pages read only the file
// systems; the counts are tested in the usage package.
type fakeUsageRoot struct {
	lock        sync.Mutex
	fileSystems []rootapi.FileSystem
	err         error
}

func (fake *fakeUsageRoot) ReadBandwidth(context.Context, rootapi.BandwidthFields) (rootapi.Bandwidth, error) {
	return rootapi.Bandwidth{}, nil
}

func (fake *fakeUsageRoot) CountDiskUsage(context.Context, rootapi.UserFields) (rootapi.DiskUsage, error) {
	return rootapi.DiskUsage{}, nil
}

func (fake *fakeUsageRoot) ReadFileSystems(context.Context) (rootapi.FileSystems, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return rootapi.FileSystems{Rows: fake.fileSystems}, fake.err
}

func (fake *fakeUsageRoot) set(change func(fake *fakeUsageRoot)) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	change(fake)
}

// testInterface is the network interface of every test panel.
const testInterface = "eth0"

// detailOf is a figure of a description list, its term and its value.
func detailOf(term, value string) string {
	return `<span class="pf-v6-c-description-list__text">` + term + `</span>
    </dt>
    <dd class="pf-v6-c-description-list__description">
      <div class="pf-v6-c-description-list__text">` + value + `</div>`
}

const (
	megabyte = 1 << 20
	gigabyte = 1 << 30
)

// putBandwidth stores bytes an account used on a day of the clock's month, as the count does.
func (panel *testPanel) putBandwidth(username, domain, day string, bytes int64) {
	panel.t.Helper()
	const statement = "INSERT INTO bandwidth_days (username, domain, source, day, bytes) VALUES (?, ?, 'web', ?, ?)"
	if _, err := panel.database.Exec(statement, username, domain, day, bytes); err != nil {
		panel.t.Fatal(err)
	}
}

// putDisk stores the disk space of an account and of one of its domains, as the count does.
func (panel *testPanel) putDisk(username string, homeBytes, databaseBytes int64, isAtLeast bool, domain string, domainBytes int64) {
	panel.t.Helper()
	const statement = "INSERT INTO disk_usage (username, counted, at_least, home_bytes, mail_bytes, database_bytes) VALUES (?, 1, ?, ?, 0, ?)"
	if _, err := panel.database.Exec(statement, username, isAtLeast, homeBytes, databaseBytes); err != nil {
		panel.t.Fatal(err)
	}
	if domain == "" {
		return
	}
	if _, err := panel.database.Exec("INSERT INTO disk_usage_domains (username, domain, bytes) VALUES (?, ?, ?)", username, domain, domainBytes); err != nil {
		panel.t.Fatal(err)
	}
}

// usagePanel is the populated panel with alice's domain alice.example.org and the usage of this
// month: alice 3 GB of bandwidth on her domain and 1 GB on her own, hostco 1 GB, bobby 5 GB, and
// alice 100 GB of the month before, which counts no more; alice's home at least 1.5 GB, 1 GB of it
// her domain's, with 512 MB of databases, hostco's 2 GB.
func usagePanel(t *testing.T) (*testPanel, *visitor) {
	t.Helper()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	alice := panel.aliceWithDomains("alice.example.org")
	thisMonth := clock.Now()
	firstOfMonth := time.Date(thisMonth.Year(), thisMonth.Month(), 1, 0, 0, 0, 0, thisMonth.Location())
	today, lastMonth := thisMonth.Format(time.DateOnly), firstOfMonth.AddDate(0, 0, -1).Format(time.DateOnly)
	panel.putBandwidth("alice", "alice.example.org", today, 3*gigabyte)
	panel.putBandwidth("alice", "", firstOfMonth.Format(time.DateOnly), gigabyte)
	panel.putBandwidth("hostco", "", today, gigabyte)
	panel.putBandwidth("bobby", "", today, 5*gigabyte)
	panel.putBandwidth("alice", "alice.example.org", lastMonth, 100*gigabyte)
	panel.putDisk("alice", 1536*megabyte, 512*megabyte, true, "alice.example.org", gigabyte)
	panel.putDisk("hostco", 2*gigabyte, 0, false, "", 0)
	const network = "INSERT INTO network_months VALUES (?, 'eth0', ?, ?, 0, 0)"
	if _, err := panel.database.Exec(network, thisMonth.Format("2006-01"), 31*int64(gigabyte), 381*int64(gigabyte)); err != nil {
		t.Fatal(err)
	}
	panel.usageRoot.set(func(fake *fakeUsageRoot) {
		fake.fileSystems = []rootapi.FileSystem{
			{Source: "/dev/sda1", Type: "ext4", SizeBytes: gigabyte, UsedBytes: 210 * megabyte, AvailableBytes: 790 * megabyte, MountPoint: "/boot"},
			{Source: "/dev/sda2", Type: "ext4", SizeBytes: 40 * gigabyte, UsedBytes: 11 * gigabyte, AvailableBytes: 27 * gigabyte, MountPoint: "/"},
		}
	})
	return panel, alice
}

// Complete usage statistics as drawn on 022, without the row Mailing lists: the totals of every
// account of the running month, the interface's bytes this month, and the file systems.
func TestCompleteUsageStatistics(t *testing.T) {
	t.Parallel()
	panel, _ := usagePanel(t)
	page := panel.visitorAs("boss").get("/admin/usage")
	wantStatus(t, page, http.StatusOK)
	wantInOrder(t, page.Body.String(),
		`<a href="/admin" class="pf-v6-c-breadcrumb__link">Admin level</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Complete usage statistics</h1>`,
		"Totals of every user on the server. They start again each month, except the file system figures.</p>",
		`<h2 class="pf-v6-c-title pf-m-xl">Server totals</h2>`,
		`scope="col">Setting</th>`, `scope="col">Current usage</th>`,
		cellOf("Setting", "Bandwidth"), cellOf("Current usage", "10 GB"),
		cellOf("Setting", "Disk space"), cellOf("Current usage", "at least 4 GB"),
		cellOf("Setting", "Users"), cellOf("Current usage", "3"),
		cellOf("Setting", "Resellers"), cellOf("Current usage", "2"),
		cellOf("Setting", "Domains"), cellOf("Current usage", "1"),
		cellOf("Setting", "Subdomains"), cellOf("Current usage", "0"),
		cellOf("Setting", "E-mail accounts"), cellOf("Current usage", "1"),
		cellOf("Setting", "E-mail forwarders"), cellOf("Current usage", "0"),
		cellOf("Setting", "Autoresponders"), cellOf("Current usage", "0"),
		cellOf("Setting", "MySQL databases"), cellOf("Current usage", "0"),
		cellOf("Setting", "Domain pointers"), cellOf("Current usage", "0"),
		cellOf("Setting", "FTP accounts"), cellOf("Current usage", "7"),
		`<h2 class="pf-v6-c-title pf-m-xl">Usage stats for eth0</h2>`,
		`scope="col">Direction</th>`, `scope="col">This month</th>`,
		cellOf("Direction", "Received"), cellOf("This month", "31 GB"),
		cellOf("Direction", "Transmitted"), cellOf("This month", "381 GB"),
		`<h2 class="pf-v6-c-title pf-m-xl">File system</h2>`,
		cellOf("File system", "/dev/sda1"), cellOf("Size", "1 GB"), cellOf("Used", "210 MB"), cellOf("Available", "790 MB"), cellOf("Use", "21%"), cellOf("Mounted on", "/boot"),
		cellOf("File system", "/dev/sda2"), cellOf("Size", "40 GB"), cellOf("Used", "11 GB"), cellOf("Available", "27 GB"), cellOf("Use", "29%"), cellOf("Mounted on", "/"),
	)
	wantNone(t, page.Body.String(), "Mailing lists")
	wantStatus(t, panel.visitorAs("hostco").get("/admin/usage"), http.StatusForbidden)
	wantStatus(t, panel.visitorAs("alice").get("/admin/usage"), http.StatusForbidden)

	panel.usageRoot.set(func(fake *fakeUsageRoot) { fake.err = errors.New("the root service is not reached") })
	wantStatus(t, panel.visitorAs("boss").get("/admin/usage"), http.StatusInternalServerError)
}

// Reseller statistics as drawn on 069, without the row Mailing lists: the reseller's own and its
// users' figures together against its limits, and nothing of another reseller's users.
func TestResellerStatisticsHoldItsOwnUsersOnly(t *testing.T) {
	t.Parallel()
	panel, alice := usagePanel(t)
	const (
		on  = `<span class="pf-v6-c-label pf-m-filled pf-m-green"><span class="pf-v6-c-label__content"><span class="pf-v6-c-label__text">On</span></span></span>`
		off = `<span class="pf-v6-c-label pf-m-filled "><span class="pf-v6-c-label__content"><span class="pf-v6-c-label__text">Off</span></span></span>`
	)
	page := panel.visitorAs("hostco").get("/reseller/statistics")
	wantStatus(t, page, http.StatusOK)
	wantInOrder(t, page.Body.String(),
		`<a href="/reseller" class="pf-v6-c-breadcrumb__link">Reseller level</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Reseller statistics</h1>`,
		"Your own site plus all your users. Bandwidth is counted every night at midnight.</p>",
		`scope="col">Setting</th>`, `scope="col">Current usage</th>`, `scope="col">Maximum usage</th>`,
		cellOf("Setting", "Bandwidth"), cellOf("Current usage", "5 GB"), cellOf("Maximum usage", "Unlimited"),
		cellOf("Setting", "Disk space"), cellOf("Current usage", "at least 4 GB"), cellOf("Maximum usage", "97.6 GB"),
		cellOf("Setting", "Domains"), cellOf("Current usage", "1"),
		cellOf("Setting", "Subdomains"), cellOf("Current usage", "0"),
		cellOf("Setting", "E-mail accounts"), cellOf("Current usage", "1"),
		cellOf("Setting", "E-mail forwarders"),
		cellOf("Setting", "Autoresponders"),
		cellOf("Setting", "MySQL databases"),
		cellOf("Setting", "Domain pointers"),
		cellOf("Setting", "FTP accounts"), cellOf("Current usage", "2"),
		cellOf("Setting", "IPs"), cellOf("Current usage", "2"),
		cellOf("Setting", "Name server 1"), cellOf("Current usage", "-"), cellOf("Maximum usage", "-"),
		cellOf("Setting", "Name server 2"), cellOf("Current usage", "-"),
		cellOf("Setting", "Shell access (SSH)"), cellOf("Current usage", off), cellOf("Maximum usage", "-"),
		cellOf("Setting", "Shell access for the reseller&#39;s users"), cellOf("Current usage", off),
		cellOf("Setting", "Secure socket layer (SSL)"), cellOf("Current usage", off),
		cellOf("Setting", "CGI-bin"), cellOf("Current usage", off),
		cellOf("Setting", "Anonymous FTP"), cellOf("Current usage", off),
		cellOf("Setting", "DNS control"), cellOf("Current usage", off),
		cellOf("Setting", "Can use the server IP"), cellOf("Current usage", on),
		`<a href="/reseller/users">List of all user accounts</a>`,
	)
	wantNone(t, page.Body.String(), "Mailing lists", "10 GB")
	wantStatus(t, alice.get("/reseller/statistics"), http.StatusForbidden)
}

// The account lists show each account's bandwidth of the month and disk space against its limits,
// a reseller's with its users', and sort by them.
func TestTheListsShowBandwidthAndDisk(t *testing.T) {
	t.Parallel()
	panel, _ := usagePanel(t)
	boss := panel.visitorAs("boss")
	wantInOrder(t, boss.get("/admin/resellers").Body.String(),
		sortableTitle("Bandwidth"), sortableTitle("Disk"), sortableTitle("Status"),
		rowOf("hostco"), cellOf("Bandwidth", "5 GB"), cellOf("Disk", "at least 4 GB of 97.6 GB"),
		rowOf("webhaus"), cellOf("Bandwidth", "5 GB"), cellOf("Disk", "0 MB of 97.6 GB"))
	wantInOrder(t, boss.get("/admin/users").Body.String(),
		rowOf("alice"), cellOf("Bandwidth", "4 GB"), cellOf("Disk", "at least 2 GB of 4.8 GB"),
		rowOf("bobby"), cellOf("Bandwidth", "5 GB"))
	wantInOrder(t, boss.get("/admin/admins").Body.String(), rowOf("boss"), cellOf("Bandwidth", "0 MB"), cellOf("Disk", "0 MB"))
	wantInOrder(t, panel.visitorAs("hostco").get("/reseller/users").Body.String(),
		rowOf("alice"), cellOf("Bandwidth", "4 GB"), cellOf("Disk", "at least 2 GB of 4.8 GB"))
	wantInOrder(t, boss.get("/admin/users?sort=bandwidth").Body.String(), rowOf("carol"), rowOf("alice"), rowOf("bobby"))
	wantInOrder(t, boss.get("/admin/users?sort=disk").Body.String(), rowOf("bobby"), rowOf("alice"))
}

// The page of an account, the homes and Domain setup show the same figures.
func TestTheAccountPagesAndHomesShowTheFigures(t *testing.T) {
	t.Parallel()
	panel, alice := usagePanel(t)
	boss := panel.visitorAs("boss")
	wantAll(t, boss.get("/admin/resellers/hostco").Body.String(),
		detailOf("Bandwidth", "5 GB"), detailOf("Disk usage", "at least 4 GB of 97.6 GB"))
	wantAll(t, panel.visitorAs("hostco").get("/reseller/users/alice").Body.String(),
		detailOf("Bandwidth", "4 GB"), detailOf("Disk usage", "at least 2 GB of 4.8 GB"))

	wantInOrder(t, boss.get("/admin").Body.String(),
		sidebarLink("/admin/usage", "Complete usage statistics"),
		`stroke-dasharray="27 100"`, `<div class="panel-description">Disk 11.2 GB of 41 GB</div>`,
		"· 10 GB this month")
	wantInOrder(t, panel.visitorAs("hostco").get("/reseller").Body.String(), append(append([]string{
		sidebarLink("/reseller/statistics", "Reseller statistics")},
		tileFigure("Bandwidth", "5 GB", "")...),
		append(tileFigure("Disk space", "at least 4 GB", "97.6 GB"), `<progress class="panel-figure-bar" max="100" value="4" aria-label="Disk space">`)...)...)
	userHome := alice.get("/user").Body.String()
	wantInOrder(t, userHome, append(append(tileFigure("Disk space", "at least 2 GB", "4.8 GB"), `<progress class="panel-figure-bar" max="100" value="40" aria-label="Disk space">`),
		tileFigure("Bandwidth", "4 GB", "")...)...)
	if regexp.MustCompile(`<progress[^>]*aria-label="Bandwidth"`).MatchString(userHome) {
		t.Error("the user home draws a bar for an unlimited bandwidth")
	}

	wantInOrder(t, alice.get("/user/domains").Body.String(),
		sortableTitle("Domain"), sortableTitle("Bandwidth"), sortableTitle("Disk"), sortableTitle("Subdomains"),
		cellOf("Bandwidth", "3 GB"), cellOf("Disk", "at least 1 GB"))

	// The admin home is shown without its Disk when the root service does not say.
	panel.usageRoot.set(func(fake *fakeUsageRoot) { fake.err = errors.New("the root service is not reached") })
	home := boss.get("/admin")
	wantStatus(t, home, http.StatusOK)
	wantNone(t, home.Body.String(), `aria-label="Disk:`)
}

// Statistics / logs shows the chosen domain's figure, the account's and the limit.
func TestStatisticsShowTheDomainAndTheAccount(t *testing.T) {
	t.Parallel()
	_, alice := usagePanel(t)
	wantInOrder(t, alice.get("/user/domains/alice.example.org/statistics").Body.String(),
		cellOf("Setting", "Disk space"), cellOf("alice.example.org", "at least 1 GB"), cellOf("Whole account", "at least 2 GB"), cellOf("Maximum usage", "4.8 GB"),
		cellOf("Setting", "Bandwidth"), cellOf("alice.example.org", "3 GB"), cellOf("Whole account", "4 GB"), cellOf("Maximum usage", "Unlimited"),
	)
}

// sortableTitle is the title of a column that sorts the list.
func sortableTitle(title string) string {
	return `<span class="pf-v6-c-table__text">` + title + `</span>`
}
