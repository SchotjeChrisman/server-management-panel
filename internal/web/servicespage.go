package web

import (
	"log"
	"net/http"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/carerules"
	"serverpanel/internal/services"
)

// This file holds System / services info, at Admin level (021) with Start, Stop and Restart in
// the row menus, and at Reseller and User level (072, 087) to look at only. Stop asks first:
// the server sends the page back with the question open, and its button posts once more.

const servicesTitle = "System / services info"

var (
	adminServicesPage    = Link{Name: servicesTitle, Path: services.AdminPagePath}
	resellerServicesPage = Link{Name: servicesTitle, Path: "/reseller/services"}
	userServicesPage     = Link{Name: servicesTitle, Path: "/user/services"}
	controlServicePath   = services.AdminPagePath + "/control"
)

// The fields Start, Stop and Restart post.
const (
	fieldServiceUnit   = "unit"
	fieldServiceAction = "action"
	// fieldStopConfirmed is posted by the button of the question Stop asks.
	fieldStopConfirmed = "confirmed"
	stopConfirmedValue = "yes"
)

// noneShown stands where a service has no figure.
const noneShown = "-"

var serviceControlNotices = map[string]string{
	carerules.ActionStart:   noticeServiceStarted,
	carerules.ActionStop:    noticeServiceStopped,
	carerules.ActionRestart: noticeServiceRestarted,
}

// ServicesPage is the data of the page "services".
type ServicesPage struct {
	System   []Detail
	Hint     string
	Services Table
	// StopQuestion is asked before a unit is stopped; no Title: none.
	StopQuestion Question
}

// Question is a question a button asks before it changes something, such as the one Stop asks,
// sent open with the page. Its button posts Fields to PostsTo.
type Question struct {
	Title    string
	Text     string
	PostsTo  string
	Fields   []HiddenField
	PagePath string // where Close and Cancel lead
}

func stopQuestionOf(unit string) Question {
	name := services.NameOf(unit)
	return Question{
		Title: "Stop " + name + "?",
		Text: name + " stays stopped until something starts it again: Start on this page, a restart of the server " +
			"or of the panel, or a change that reloads it.",
		PostsTo: controlServicePath,
		Fields: []HiddenField{
			{Name: fieldServiceUnit, Value: unit}, {Name: fieldServiceAction, Value: carerules.ActionStop},
			{Name: fieldStopConfirmed, Value: stopConfirmedValue},
		},
		PagePath: adminServicesPage.Path,
	}
}

// addServicesRoutes registers the page of a level, and at Admin level what changes a service.
//
//	GET  /admin/services | /reseller/services | /user/services   the page
//	POST /admin/services/control                                  start, stop or restart a unit
func (site *site) addServicesRoutes(mux *http.ServeMux, level accounts.Level) {
	page := servicesPageAt(level)
	mux.Handle("GET "+page.Path, site.at(level, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.showServicesWith(w, r, actor, level, http.StatusOK, Alert{}, Question{})
	}))
	if level == accounts.LevelAdmin {
		mux.Handle("POST "+controlServicePath, site.at(level, site.controlService))
	}
}

func servicesPageAt(level accounts.Level) Link {
	switch level {
	case accounts.LevelAdmin:
		return adminServicesPage
	case accounts.LevelReseller:
		return resellerServicesPage
	}
	return userServicesPage
}

// showServicesWith shows the page of a level, with the outcome of a control that failed or the
// question Stop asks.
func (site *site) showServicesWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, level accounts.Level, status int, message Alert, question Question) {
	info, err := site.services.SystemInfo()
	if err != nil {
		fail(w, err)
		return
	}
	units, err := site.services.Units(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	mayControl := level == accounts.LevelAdmin
	content := ServicesPage{
		System:       systemDetails(info),
		Hint:         "A service that is not running is probably down.",
		Services:     site.servicesTable(units, mayControl),
		StopQuestion: question,
	}
	if mayControl {
		content.Hint = "Start, stop or restart a service from the menu at the end of its row."
	}
	showInFrame(w, r, status, actor, level, "services", Page{
		Title:      servicesTitle,
		Breadcrumb: []Link{levelLink(level)},
		Message:    message,
		Content:    content,
	})
}

func systemDetails(info services.SystemInfo) []Detail {
	return []Detail{
		figure("Uptime", carerules.UptimeText(info.Uptime)),
		figure("Load", loadText(info.Load[0])+", "+loadText(info.Load[1])+", "+loadText(info.Load[2])),
		figure("Memory", memoryText(info)+" in use"),
		figure("Processor", processorsText(info.Processors)),
		figure("System", info.System),
	}
}

func loadText(load float64) string {
	return strconv.FormatFloat(load, 'f', 2, 64)
}

// memoryText is the memory in use of all: "3.1 GB of 8 GB".
func memoryText(info services.SystemInfo) string {
	return carerules.SizeText(info.MemoryUsedBytes) + " of " + carerules.SizeText(info.MemoryTotalBytes)
}

func processorsText(processors int) string {
	if processors == 1 {
		return "1 core"
	}
	return strconv.Itoa(processors) + " cores"
}

func (site *site) servicesTable(units []services.Unit, mayControl bool) Table {
	table := Table{
		Label:   "Services",
		Columns: []Column{{Title: "Service"}, {Title: "Does"}, {Title: "Version"}, {Title: "Status"}, {Title: "Memory"}, {Title: "Running since"}},
	}
	now := site.now()
	for _, unit := range units {
		row := Row{Key: unit.Unit, Cells: []Cell{
			{Text: unit.Name}, {Text: unit.Purpose}, {Text: textOrNone(unit.Version)}, {Status: Status(unit.Status)},
			{Text: noneShown}, {Text: noneShown},
		}}
		if unit.MemoryBytes > 0 {
			row.Cells[4].Text = carerules.SizeText(unit.MemoryBytes)
		}
		if !unit.RunningSince.IsZero() {
			row.Cells[5].Text = carerules.DurationText(now.Sub(unit.RunningSince))
		}
		if mayControl {
			row.Menu = serviceMenu(unit)
		}
		table.Rows = append(table.Rows, row)
	}
	return table
}

func textOrNone(text string) string {
	if text == "" {
		return noneShown
	}
	return text
}

// serviceMenu has Start for a unit that does not run, and Stop and Restart for one that does.
func serviceMenu(unit services.Unit) RowMenu {
	item := func(label, action string) MenuItem {
		return MenuItem{Label: label, PostsTo: controlServicePath, Fields: []HiddenField{
			{Name: fieldServiceUnit, Value: unit.Unit}, {Name: fieldServiceAction, Value: action},
		}}
	}
	items := []MenuItem{item("Start", carerules.ActionStart)}
	if unit.Status == services.Running {
		items = []MenuItem{item("Stop", carerules.ActionStop), item("Restart", carerules.ActionRestart)}
	}
	return RowMenu{ID: "row-menu-" + unit.Name, Label: "Actions for " + unit.Name, Items: items}
}

// controlService handles Start, Stop and Restart. Stop without the question's answer asks it.
// A unit that is not in the state asked for afterwards shows the page with the failure and the
// way to its Activity entry.
func (site *site) controlService(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	unit, action := r.PostFormValue(fieldServiceUnit), r.PostFormValue(fieldServiceAction)
	if _, isListed := carerules.ServiceOf(unit); !isListed || !carerules.IsServiceAction(action) {
		showProblem(w, statusRefusedForm, Problem{
			Title: "No such service", Text: "Start, stop and restart are for the services System / services info lists.",
			Back: adminServicesPage,
		})
		return
	}
	if action == carerules.ActionStop && r.PostFormValue(fieldStopConfirmed) != stopConfirmedValue {
		site.showServicesWith(w, r, actor, accounts.LevelAdmin, http.StatusOK, Alert{}, stopQuestionOf(unit))
		return
	}
	phrase := services.ControlPhrase(action, unit)
	watcher := site.watchJobs(r, activity.ForServer, func(string) string { return phrase })
	if err := site.services.Control(r.Context(), unit, action, watcher); err != nil {
		log.Printf("%s failed: %v", phrase, err)
		message := Alert{Kind: Failure, Title: "Could not " + action + " " + services.NameOf(unit)}
		if watcher.Entry() != 0 {
			message.Link = Link{Name: "Show details", Path: activityEntryPath(addressNumber(watcher.Entry()))}
		}
		site.showServicesWith(w, r, actor, accounts.LevelAdmin, http.StatusInternalServerError, message, Question{})
		return
	}
	sendOnWithNotice(w, r, adminServicesPage.Path, serviceControlNotices[action])
}
