package web

import (
	"cmp"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
)

// This file holds the Activity page of Admin level: the log as a list, searched on what was
// done and narrowed by whom it was for, who started it and how it ended. How the pages write
// to the log is in activitylog.go; the page of one entry is in activityentry.go.

var activityPage = Link{Name: "Activity", Path: "/admin/activity"}

func (site *site) addActivityRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+activityPage.Path, site.at(accounts.LevelAdmin, site.showActivity))
	mux.Handle("GET "+activityEntryPath(pathNumber), site.at(accounts.LevelAdmin, site.showActivityEntry))
	mux.Handle("POST "+stopActivityEntryPath(pathNumber), site.at(accounts.LevelAdmin, site.stopActivityEntry))
}

// activityFilter is one column the log can be narrowed by.
type activityFilter struct {
	param string // the name the chosen value travels under in the address
	name  string // the title of the column
	value func(entry activity.Entry) string
}

var activityFilters = []activityFilter{
	{param: "for", name: "For", value: func(entry activity.Entry) string { return entry.For }},
	{param: "by", name: "Started by", value: func(entry activity.Entry) string { return entry.StartedBy }},
	{param: "result", name: "Result", value: func(entry activity.Entry) string { return string(resultStatus(entry.Result)) }},
}

// occurring returns the values the filter's column has in these entries, each once, in order.
func (filter activityFilter) occurring(entries []activity.Entry) []string {
	var values []string
	for _, entry := range entries {
		values = append(values, filter.value(entry))
	}
	slices.Sort(values)
	return slices.Compact(values)
}

func resultStatus(result activity.Result) Status {
	switch result {
	case activity.Running:
		return Running
	case activity.Done:
		return Done
	case activity.Stopped:
		return Stopped
	}
	return Failed
}

// tookText is how long something took, as the page shows it: "42 s" or "6 min". What still
// runs has taken no time yet.
func tookText(entry activity.Entry) string {
	if entry.Result == activity.Running {
		return ""
	}
	if entry.Took < time.Minute {
		return strconv.Itoa(int(entry.Took/time.Second)) + " s"
	}
	return strconv.Itoa(int(entry.Took/time.Minute)) + " min"
}

// activityList describes the log to the list view. The entries come newest first; the search
// looks at what was done. narrowedTo is what every address of the list carries: the values the
// list is narrowed to.
func activityList(narrowedTo []HiddenField) list[activity.Entry] {
	return list[activity.Entry]{
		Path:        activityPage.Path,
		Always:      narrowedTo,
		SearchLabel: "Find by what was done",
		SearchIn:    func(entry activity.Entry) string { return entry.What },
		Columns: []listColumn[activity.Entry]{
			{Key: "what", Title: "What", Cell: func(entry activity.Entry) Cell {
				return Cell{Text: entry.What, Path: activityEntryPath(addressNumber(entry.Number))}
			}},
			{Key: "for", Title: "For", Cell: func(entry activity.Entry) Cell { return Cell{Text: entry.For} }},
			{Key: "by", Title: "Started by", Cell: func(entry activity.Entry) Cell { return Cell{Text: entry.StartedBy} }},
			{
				Key: "started", Title: "Started",
				Cell:    func(entry activity.Entry) Cell { return Cell{Text: momentText(entry.Started)} },
				Compare: func(a, b activity.Entry) int { return a.Started.Compare(b.Started) },
			},
			{
				Key: "took", Title: "Took",
				Cell:    func(entry activity.Entry) Cell { return Cell{Text: tookText(entry)} },
				Compare: func(a, b activity.Entry) int { return cmp.Compare(a.Took, b.Took) },
			},
			{Key: "result", Title: "Result", Cell: func(entry activity.Entry) Cell { return Cell{Status: resultStatus(entry.Result)} }},
		},
	}
}

// narrowing is what a request narrows the log to: for each filter that is used, the value its
// column must have.
type narrowing map[string]string

// narrowingOf reads what a request narrows the log to. A value that occurs in no entry counts
// as not given, like every value outside what a list takes.
func narrowingOf(r *http.Request, entries []activity.Entry) narrowing {
	chosen := narrowing{}
	for _, filter := range activityFilters {
		if value := r.URL.Query().Get(filter.param); slices.Contains(filter.occurring(entries), value) {
			chosen[filter.param] = value
		}
	}
	return chosen
}

// fields is the narrowing as what an address of the list carries.
func (chosen narrowing) fields() []HiddenField {
	var fields []HiddenField
	for _, filter := range activityFilters {
		if value, isUsed := chosen[filter.param]; isUsed {
			fields = append(fields, HiddenField{Name: filter.param, Value: value})
		}
	}
	return fields
}

// with returns the narrowing with one filter set to a value, or no longer used when value is "".
func (chosen narrowing) with(filter activityFilter, value string) narrowing {
	changed := maps.Clone(chosen)
	delete(changed, filter.param)
	if value != "" {
		changed[filter.param] = value
	}
	return changed
}

// keeps says whether an entry has every value the log is narrowed to.
func (chosen narrowing) keeps(entry activity.Entry) bool {
	for _, filter := range activityFilters {
		if value, isUsed := chosen[filter.param]; isUsed && filter.value(entry) != value {
			return false
		}
	}
	return true
}

// filterChoices builds the buttons above the list: each opens the values its column has in the
// whole log. A choice keeps the search, the order and the other filters, and begins on the
// first page.
func filterChoices(query listQuery, chosen narrowing, entries []activity.Entry) []Filter {
	query.Page = 1
	var filters []Filter
	for _, filter := range activityFilters {
		current := chosen[filter.param]
		address := func(value string) string {
			return query.address(activityPage.Path, chosen.with(filter, value).fields()...)
		}
		shown := Filter{ID: "filter-" + filter.param, Name: filter.name, Label: filter.name}
		if current != "" {
			shown.Label = filter.name + ": " + current
		}
		shown.Choices = []Choice{{Label: "All", Path: address(""), IsCurrent: current == ""}}
		for _, value := range filter.occurring(entries) {
			shown.Choices = append(shown.Choices, Choice{Label: value, Path: address(value), IsCurrent: value == current})
		}
		filters = append(filters, shown)
	}
	return filters
}

func (site *site) showActivity(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	entries, err := site.activity.Entries(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	chosen := narrowingOf(r, entries)
	narrowed := slices.DeleteFunc(slices.Clone(entries), func(entry activity.Entry) bool { return !chosen.keeps(entry) })
	list := activityList(chosen.fields())
	query := list.query(r)
	shown := list.show(query, narrowed)
	table := Table{Label: activityPage.Name, Columns: shown.Columns}
	for _, entry := range shown.Items {
		table.Rows = append(table.Rows, Row{Cells: list.cells(entry)})
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "plain-list", Page{
		Title:       activityPage.Name,
		Description: "Everything the panel did on the server, who started it and how it ended.",
		Breadcrumb:  []Link{AdminLevel},
		Content: PlainList{
			Toolbar: Toolbar{Search: shown.Search, Filters: filterChoices(query, chosen, entries), Paging: shown.Paging},
			Table:   table,
		},
	})
}
