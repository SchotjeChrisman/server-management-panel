package web

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/figures"
	"serverpanel/internal/usage"
)

// This file holds Usage by account of Admin level (044) and Usage by user of Reseller level (078):
// what each account used of the server, read from the rows the monitoring's look stored and from
// milestone 10's usage. Neither asks the root service.

var (
	usageByAccountPage = Link{Name: "Usage by account", Path: "/admin/monitoring/accounts"}
	usageByUserPage    = Link{Name: "Usage by user", Path: "/reseller/usage"}
)

// The names the choices of the two pages travel under, beside paramSort and the list's page.
const (
	paramUsagePeriod = "period"
	paramReseller    = "reseller"
	paramMonth       = "month"
)

// addUsageByAccountRoutes registers Usage by account.
//
//	GET /admin/monitoring/accounts   044, ?period=, reseller=, sort=, page=
func (site *site) addUsageByAccountRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+usageByAccountPage.Path, site.at(accounts.LevelAdmin, site.showUsageByAccount))
}

// addUsageByUserRoutes registers Usage by user.
//
//	GET /reseller/usage   078, ?month=, sort=, page=
func (site *site) addUsageByUserRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+usageByUserPage.Path, site.at(accounts.LevelReseller, site.showUsageByUser))
}

// dayRange is a time of 044 as days counted back from today: from the first to the last, both
// included.
type dayRange struct {
	firstDaysBack, lastDaysBack int
}

// usagePeriods are the times of 044; the first is the one the page opens with.
var usagePeriods = []offered[dayRange]{
	{param: "today", label: "Today", meaning: dayRange{}},
	{param: "yesterday", label: "Yesterday", meaning: dayRange{firstDaysBack: 1, lastDaysBack: 1}},
	{param: "week", label: "Last 7 days", meaning: dayRange{firstDaysBack: 6}},
	{param: "month", label: "Last 30 days", meaning: dayRange{firstDaysBack: 29}},
}

// accountUsage is one row of 044.
type accountUsage struct {
	account accounts.Account
	days    figures.AccountDays
	now     figures.AccountNow
	usage   usage.Usage
}

var usageByAccountOrders = []offered[func(one, other accountUsage) int]{
	{param: "processor", label: "Most processor time first", meaning: func(one, other accountUsage) int {
		return cmp.Compare(other.days.ProcessorMilliseconds, one.days.ProcessorMilliseconds)
	}},
	{param: "memory", label: "Most memory first", meaning: func(one, other accountUsage) int {
		return cmp.Compare(other.now.MemoryBytes, one.now.MemoryBytes)
	}},
	{param: "writes", label: "Most disk writes first", meaning: func(one, other accountUsage) int {
		return cmp.Compare(other.days.BytesWritten, one.days.BytesWritten)
	}},
	{param: "bandwidth", label: "Most bandwidth first", meaning: func(one, other accountUsage) int {
		return cmp.Compare(other.usage.Bandwidth.Bytes, one.usage.Bandwidth.Bytes)
	}},
	{param: "name", label: "By name", meaning: func(one, other accountUsage) int {
		return cmp.Compare(one.account.Username, other.account.Username)
	}},
}

// usageByAccountAsked is what the address of 044 chooses.
type usageByAccountAsked struct {
	period   offered[dayRange]
	reseller string // empty: every reseller
	order    offered[func(one, other accountUsage) int]
}

func (asked usageByAccountAsked) fields() []HiddenField {
	fields := []HiddenField{{Name: paramUsagePeriod, Value: asked.period.param}}
	if asked.reseller != "" {
		fields = append(fields, HiddenField{Name: paramReseller, Value: asked.reseller})
	}
	return append(fields, HiddenField{Name: paramSort, Value: asked.order.param})
}

var usageByAccountColumns = []listColumn[accountUsage]{
	{Key: "account", Title: "Account", Cell: func(row accountUsage) Cell {
		return Cell{Text: row.account.Username, Path: accountPageAtAdmin(row.account)}
	}},
	{Key: "reseller", Title: "Reseller", Cell: func(row accountUsage) Cell { return Cell{Text: row.account.Creator} }},
	{Key: "processor", Title: "Processor time", Cell: func(row accountUsage) Cell {
		return Cell{Text: processorTimeText(row.days.ProcessorMilliseconds)}
	}},
	{Key: "memory", Title: "Memory now", Cell: func(row accountUsage) Cell { return Cell{Text: carerules.SizeText(row.now.MemoryBytes)} }},
	{Key: "processes", Title: "Processes", Cell: func(row accountUsage) Cell { return Cell{Text: strconv.FormatInt(row.now.Processes, 10)} }},
	{Key: "writes", Title: "Disk writes", Cell: func(row accountUsage) Cell { return Cell{Text: carerules.SizeText(row.days.BytesWritten)} }},
	{Key: "bandwidth", Title: "Bandwidth", Cell: func(row accountUsage) Cell { return Cell{Text: row.usage.Bandwidth.Text()} }},
}

func (site *site) showUsageByAccount(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	rows, err := site.accountUsages(r, actor)
	if err != nil {
		fail(w, err)
		return
	}
	resellers := occurringNames(rows, func(row accountUsage) string { return row.account.Creator })
	var asked usageByAccountAsked
	var isPeriod, isReseller, isOrder bool
	asked.period, isPeriod = choiceAsked(r, paramUsagePeriod, usagePeriods)
	asked.reseller, isReseller = narrowingAsked(r, paramReseller, resellers)
	asked.order, isOrder = choiceAsked(r, paramSort, usageByAccountOrders)
	if !isPeriod || !isReseller || !isOrder {
		http.NotFound(w, r)
		return
	}
	first, last := daysOf(asked.period.meaning, site.now())
	days, err := site.figures.AccountDays(r.Context(), first, last)
	if err != nil {
		fail(w, err)
		return
	}
	for position := range rows {
		rows[position].days = days[rows[position].account.Username]
	}
	rows = slices.DeleteFunc(rows, func(row accountUsage) bool { return asked.reseller != "" && row.account.Creator != asked.reseller })
	slices.SortStableFunc(rows, asked.order.meaning)
	query := listQueryOf(r, nil)
	list := list[accountUsage]{
		Path: usageByAccountPage.Path, Always: asked.fields(), Columns: usageByAccountColumns,
		SearchIn: func(row accountUsage) string { return row.account.Username },
	}
	shown := list.show(query, rows)
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "plain-list", Page{
		Title:       usageByAccountPage.Name,
		Description: "Which accounts load the server: processor, memory and disk writes next to the bandwidth their package counts.",
		Breadcrumb:  []Link{AdminLevel, monitoringPage},
		Content: PlainList{
			Toolbar: Toolbar{Filters: usageByAccountFilters(query, asked, resellers), Paging: shown.Paging},
			Table:   plainTable(usageByAccountPage.Name, list, shown.Items),
		},
	})
}

// accountUsages are the finished accounts of every role with what the last look saw them run
// and the bandwidth of the running month; the days are added for the time chosen.
func (site *site) accountUsages(r *http.Request, actor accounts.Account) ([]accountUsage, error) {
	now, err := site.figures.AccountsNow(r.Context())
	if err != nil {
		return nil, err
	}
	bandwidth, err := site.usage.Figures(r.Context())
	if err != nil {
		return nil, err
	}
	var rows []accountUsage
	for _, role := range []accounts.Role{accounts.RoleAdmin, accounts.RoleReseller, accounts.RoleUser} {
		listed, err := site.accounts.Accounts(r.Context(), actor, accounts.LevelAdmin, role)
		if err != nil {
			return nil, err
		}
		for _, account := range listed {
			if !account.NotFinished {
				rows = append(rows, accountUsage{account: account, now: now[account.Username], usage: bandwidth.Of(account.Username)})
			}
		}
	}
	return rows, nil
}

// daysOf is the first and the last day of a time of 044 on the day of now.
func daysOf(days dayRange, now time.Time) (first, last time.Time) {
	return now.AddDate(0, 0, -days.firstDaysBack), now.AddDate(0, 0, -days.lastDaysBack)
}

// usageByAccountFilters are the time, "Every reseller" and the order above 044. A choice keeps
// the others and begins on the first page.
func usageByAccountFilters(query listQuery, asked usageByAccountAsked, resellers []string) []Filter {
	query.Page = 1
	addressOf := func(chosen usageByAccountAsked) string {
		return query.address(usageByAccountPage.Path, chosen.fields()...)
	}
	return []Filter{
		choiceFilter("filter-period", "Time", usagePeriods, asked.period.param, func(param string) string {
			chosen := asked
			chosen.period, _ = offeredNamed(usagePeriods, param)
			return addressOf(chosen)
		}),
		nameFilter("filter-reseller", "Reseller", "Every reseller", resellers, asked.reseller, func(reseller string) string {
			chosen := asked
			chosen.reseller = reseller
			return addressOf(chosen)
		}),
		choiceFilter("filter-sort", "Order", usageByAccountOrders, asked.order.param, func(param string) string {
			chosen := asked
			chosen.order, _ = offeredNamed(usageByAccountOrders, param)
			return addressOf(chosen)
		}),
	}
}

// plainTable is a table of the listed items without order links in the titles: the order is a
// choice of the page.
func plainTable[Item any](label string, list list[Item], listed []Item) Table {
	table := Table{Label: label}
	for _, column := range list.Columns {
		table.Columns = append(table.Columns, Column{Title: column.Title})
	}
	for _, item := range listed {
		table.Rows = append(table.Rows, Row{Cells: list.cells(item)})
	}
	return table
}

// accountPageAtAdmin leads to an account at Admin level: a reseller's own page, or the list of
// its role searched for its name, since admins and users have no page of their own there.
func accountPageAtAdmin(account accounts.Account) string {
	switch account.Role {
	case accounts.RoleReseller:
		return resellersPage.Path + "/" + account.Username
	case accounts.RoleAdmin:
		return listQuery{Search: account.Username, Page: 1, PerPage: defaultPerPage}.address(adminsPage.Path)
	}
	return listQuery{Search: account.Username, Page: 1, PerPage: defaultPerPage}.address(allUsersPage.Path)
}

// userUsage is one row of 078. limitShare is the higher share of its bandwidth this month and
// its disk space of their limits; hasLimit is false when both are unlimited.
type userUsage struct {
	user       accounts.Account
	isKeptOut  bool
	shown      usage.Usage
	limitShare float64
	hasLimit   bool
	today      figures.AccountDays
}

// usageMonths are the months of 078's bandwidth; the first is the one the page opens with.
var usageMonths = []offered[bool]{
	{param: "this", label: "This month", meaning: false},
	{param: "last", label: "Last month", meaning: true},
}

var usageByUserOrders = []offered[func(one, other userUsage) int]{
	{param: "limits", label: "Closest to its limits first", meaning: func(one, other userUsage) int {
		if one.hasLimit != other.hasLimit {
			if one.hasLimit {
				return -1
			}
			return 1
		}
		return cmp.Compare(other.limitShare, one.limitShare)
	}},
	{param: "processor", label: "Most processor time first", meaning: func(one, other userUsage) int {
		return cmp.Compare(other.today.ProcessorMilliseconds, one.today.ProcessorMilliseconds)
	}},
	{param: "mail", label: "Most mail first", meaning: func(one, other userUsage) int {
		return cmp.Compare(other.today.MailSent, one.today.MailSent)
	}},
	{param: "name", label: "By name", meaning: func(one, other userUsage) int {
		return cmp.Compare(one.user.Username, other.user.Username)
	}},
}

// nearMark is milestone 10's first warning mark, from which a user is near its limits.
var nearMark = float64(carerules.WarningMarks[0])

func usageByUserColumns() []listColumn[userUsage] {
	return []listColumn[userUsage]{
		{Key: "user", Title: "User", Cell: func(row userUsage) Cell {
			return Cell{Text: row.user.Username, Path: usersPage.Path + "/" + row.user.Username}
		}},
		{Key: "bandwidth", Title: "Bandwidth", Cell: func(row userUsage) Cell {
			return Cell{Text: row.shown.Bandwidth.OfLimitText(row.user.Limits.BandwidthMB)}
		}},
		{Key: "disk", Title: "Disk space", Cell: func(row userUsage) Cell {
			return Cell{Text: row.shown.Disk.OfLimitText(row.user.Limits.DiskSpaceMB)}
		}},
		{Key: "processor", Title: "Processor time today", Cell: func(row userUsage) Cell {
			return Cell{Text: processorTimeText(row.today.ProcessorMilliseconds)}
		}},
		{Key: "mail", Title: "Mail sent today", Cell: func(row userUsage) Cell { return Cell{Text: strconv.FormatInt(row.today.MailSent, 10)} }},
		{Key: "state", Title: "State", Cell: func(row userUsage) Cell { return Cell{Status: userUsageState(row)} }},
	}
}

func userUsageState(row userUsage) Status {
	switch {
	case row.isKeptOut:
		return Suspended
	case row.hasLimit && row.limitShare >= nearMark:
		return NearItsLimits
	}
	return Fine
}

func (site *site) showUsageByUser(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	month, isMonth := choiceAsked(r, paramMonth, usageMonths)
	order, isOrder := choiceAsked(r, paramSort, usageByUserOrders)
	if !isMonth || !isOrder {
		http.NotFound(w, r)
		return
	}
	rows, err := site.userUsages(r, actor, month.meaning)
	if err != nil {
		fail(w, err)
		return
	}
	slices.SortStableFunc(rows, order.meaning)
	kept := []HiddenField{{Name: paramMonth, Value: month.param}, {Name: paramSort, Value: order.param}}
	query := listQueryOf(r, nil)
	list := list[userUsage]{
		Path: usageByUserPage.Path, Always: kept, Columns: usageByUserColumns(),
		SearchIn: func(row userUsage) string { return row.user.Username },
	}
	shown := list.show(query, rows)
	query.Page = 1
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelReseller, "plain-list", Page{
		Title:       usageByUserPage.Name,
		Description: "Which of your users come close to their package. A user gets a message at 75% of the bandwidth and is suspended at 100% until next month.",
		Breadcrumb:  []Link{ResellerLevel},
		Content: PlainList{
			Toolbar: Toolbar{
				Filters: []Filter{
					choiceFilter("filter-month", "Month", usageMonths, month.param, func(param string) string {
						return query.address(usageByUserPage.Path, HiddenField{Name: paramMonth, Value: param}, HiddenField{Name: paramSort, Value: order.param})
					}),
					choiceFilter("filter-sort", "Order", usageByUserOrders, order.param, func(param string) string {
						return query.address(usageByUserPage.Path, HiddenField{Name: paramMonth, Value: month.param}, HiddenField{Name: paramSort, Value: param})
					}),
				},
				Paging: shown.Paging,
			},
			Table: plainTable(usageByUserPage.Name, list, shown.Items),
		},
	})
}

// userUsages are the users the reseller created: their bandwidth of the month chosen and disk
// space against their limits, today's processor time and mail, and how close this month's
// figures come to the limits.
func (site *site) userUsages(r *http.Request, actor accounts.Account, isLastMonth bool) ([]userUsage, error) {
	users, err := site.accounts.Accounts(r.Context(), actor, accounts.LevelReseller, accounts.RoleUser)
	if err != nil {
		return nil, err
	}
	thisMonth, err := site.usage.Figures(r.Context())
	if err != nil {
		return nil, err
	}
	shownMonth := thisMonth
	if isLastMonth {
		if shownMonth, err = site.usage.FiguresOfLastMonth(r.Context()); err != nil {
			return nil, err
		}
	}
	today := site.now()
	days, err := site.figures.AccountDays(r.Context(), today, today)
	if err != nil {
		return nil, err
	}
	rows := make([]userUsage, len(users))
	for position, user := range users {
		current := thisMonth.Of(user.Username)
		shown := shownMonth.Of(user.Username)
		share, hasLimit := limitShare(current, user.Limits)
		rows[position] = userUsage{
			user: user, isKeptOut: accounts.KeptOut(user, actor), shown: shown, limitShare: share, hasLimit: hasLimit,
			today: days[user.Username],
		}
	}
	return rows, nil
}

// limitShare is the higher per cent of the bandwidth and the disk space of their limits; hasLimit
// is false when neither has one.
func limitShare(used usage.Usage, limits accounts.Limits) (share float64, hasLimit bool) {
	for _, figure := range []struct {
		bytes int64
		limit accounts.Limit
	}{{used.Bandwidth.Bytes, limits.BandwidthMB}, {used.Disk.Bytes, limits.DiskSpaceMB}} {
		if figure.limit.Unlimited || figure.limit.Value <= 0 {
			continue
		}
		share = max(share, float64(figure.bytes)*100/float64(figure.limit.Value*carerules.BytesPerMegabyte))
		hasLimit = true
	}
	return share, hasLimit
}
