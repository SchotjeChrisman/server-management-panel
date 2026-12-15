package web

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/osupdates"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// This file holds Operating system updates (029) at Admin level: whether a restart is needed with
// Restart now, what waits with Install all and Check now, and the switches of Automatic updates.
// Check now and Install all run in the background; the page loads again until they have ended.
// Restart now, and Reboot on the admin home, ask for the typed word first: the server sends 029
// back with the question open, and its button posts once more with the word.

var updatesPage = Link{Name: "Operating system updates", Path: "/admin/updates"}

const (
	checkUpdatesPath     = "/admin/updates/check"
	installUpdatesPath   = "/admin/updates/install"
	automaticUpdatesPath = "/admin/updates/automatic"
	restartPath          = "/admin/restart"
)

// The switches of Automatic updates.
const (
	fieldAutomaticInstall = "install"
	fieldAutomaticRestart = "restart"
)

// restartWord is what is typed to restart the server.
const restartWord = "restart"

// secondsBetweenUpdateReloads is how often 029 loads itself again while a job runs.
const secondsBetweenUpdateReloads = "5"

// The kinds of a waiting update, as its label and as the filter narrows the list to them.
const (
	SecurityUpdate Status = "Security"
	RegularUpdate  Status = "Regular"
	paramKind             = "kind"
	kindSecurity          = "security"
	kindRegular           = "regular"
)

// automaticNotAccepted is shown when apt did not take the panel's file; the program's words are
// in Activity and the server's log.
const automaticNotAccepted = "apt did not take the change. Nothing was changed."

// UpdatesPage is the data of the page "updates".
type UpdatesPage struct {
	// IsInstalled is false when the server lacks the panel's apt units: the page says so and
	// shows no list and no form.
	IsInstalled bool
	// RestartNeeded is the warning that a restart is needed; no Title: none.
	RestartNeeded Alert
	RestartPath   string
	// Running says what runs in the background, with the way to its entry; no Text: nothing.
	Running RunningJob
	Filter  Filter
	// InstallLabel is "Install all 5"; empty: nothing waits.
	InstallLabel    string
	InstallQuestion ConfirmDialog
	CheckPath       string
	Paging          Paging
	Updates         Table
	Automatic       Form
	// RestartQuestion is the typed question of a restart, sent open; no Title: none.
	RestartQuestion TypedConfirm
}

// RunningJob is a job that runs in the background, as its page says it.
type RunningJob struct {
	Text  string
	Entry Link
}

// updatesView is what 029 shows beside what waits: the outcome of a change and an open question.
type updatesView struct {
	status          int
	message         Alert
	restartQuestion TypedConfirm
}

// addUpdatesRoutes registers Operating system updates and what it does.
//
//	GET  /admin/updates             029
//	POST /admin/updates/check       Check now
//	POST /admin/updates/install     Install all
//	POST /admin/updates/automatic   save Automatic updates
//	POST /admin/restart             restart the server, after the typed word
func (site *site) addUpdatesRoutes(mux *http.ServeMux) {
	at := func(handler levelHandler) http.Handler { return site.at(accounts.LevelAdmin, handler) }
	mux.Handle("GET "+updatesPage.Path, at(func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.showUpdatesWith(w, r, actor, updatesView{})
	}))
	mux.Handle("POST "+checkUpdatesPath, at(site.checkUpdates))
	mux.Handle("POST "+installUpdatesPath, at(site.installUpdates))
	mux.Handle("POST "+automaticUpdatesPath, at(site.saveAutomaticUpdates))
	mux.Handle("POST "+restartPath, at(site.restartServer))
}

func (site *site) showUpdatesWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, view updatesView) {
	need, err := site.osUpdates.RestartNeed()
	if err != nil {
		fail(w, err)
		return
	}
	content := UpdatesPage{
		IsInstalled:     true,
		RestartNeeded:   restartWarning(need),
		RestartPath:     restartPath,
		Running:         runningJob(site.osUpdates.Running()),
		RestartQuestion: view.restartQuestion,
	}
	updates, err := site.osUpdates.Updates(r.Context())
	switch {
	case osupdates.IsNotInstalled(err):
		content.IsInstalled = false
	case err != nil:
		fail(w, err)
		return
	default:
		site.fillUpdates(&content, r, updates)
	}
	if content.Running.Text != "" {
		w.Header().Set("Refresh", secondsBetweenUpdateReloads)
	}
	if view.status == 0 {
		view.status = http.StatusOK
	}
	showInFrame(w, r, view.status, actor, accounts.LevelAdmin, "updates", Page{
		Title:      updatesPage.Name,
		Breadcrumb: []Link{AdminLevel},
		Message:    view.message,
		Content:    content,
	})
}

// fillUpdates puts what waits on the page: narrowed to the kind the address asks for, a page of
// it, and the switches as apt has them in effect.
func (site *site) fillUpdates(content *UpdatesPage, r *http.Request, updates rootapi.Updates) {
	kind := r.URL.Query().Get(paramKind)
	if kind != kindSecurity && kind != kindRegular {
		kind = ""
	}
	var narrowed []rootapi.WaitingUpdate
	for _, update := range updates.Waiting {
		if kind == "" || kindParam(update) == kind {
			narrowed = append(narrowed, update)
		}
	}
	list := updatesList(kind)
	shown := list.show(list.query(r), narrowed)
	content.Updates = Table{Label: "Waiting updates", Columns: shown.Columns}
	for _, update := range shown.Items {
		content.Updates.Rows = append(content.Updates.Rows, Row{Cells: list.cells(update)})
	}
	content.Filter = kindFilter(kind)
	content.Paging = shown.Paging
	content.CheckPath = checkUpdatesPath
	if len(updates.Waiting) > 0 {
		content.InstallLabel = "Install all " + strconv.Itoa(len(updates.Waiting))
	}
	content.InstallQuestion = ConfirmDialog{
		ID: "confirm-install", Form: "install-updates", PostsTo: installUpdatesPath, Confirm: "Install",
		Title: "Install all waiting updates?",
		Text:  "apt installs them and the packages they need, keeps every configuration file as it is, and can restart the services it updates.",
	}
	content.Automatic = automaticForm(updates.AutomaticInstall, updates.AutomaticRestart)
}

func kindOf(update rootapi.WaitingUpdate) Status {
	if update.IsSecurity {
		return SecurityUpdate
	}
	return RegularUpdate
}

func kindParam(update rootapi.WaitingUpdate) string {
	return strings.ToLower(string(kindOf(update)))
}

// updatesList describes what waits to the list view; with a kind, every address of it keeps it.
func updatesList(kind string) list[rootapi.WaitingUpdate] {
	var always []HiddenField
	if kind != "" {
		always = []HiddenField{{Name: paramKind, Value: kind}}
	}
	return list[rootapi.WaitingUpdate]{
		Path:     updatesPage.Path,
		Always:   always,
		SearchIn: func(update rootapi.WaitingUpdate) string { return update.Package },
		Columns: []listColumn[rootapi.WaitingUpdate]{
			{Key: "package", Title: "Package", Cell: func(update rootapi.WaitingUpdate) Cell { return Cell{Text: update.Package} }},
			{Key: "installed", Title: "Installed", Cell: func(update rootapi.WaitingUpdate) Cell { return Cell{Text: textOrNone(update.Installed)} }},
			{Key: "available", Title: "Available", Cell: func(update rootapi.WaitingUpdate) Cell { return Cell{Text: update.Available} }},
			{Key: "kind", Title: "Kind", Cell: func(update rootapi.WaitingUpdate) Cell { return Cell{Status: kindOf(update)} }},
		},
	}
}

// kindFilter is the choice of All kinds, Security or Regular.
func kindFilter(kind string) Filter {
	filter := Filter{ID: "filter-kind", Name: "Kind", Label: "All kinds"}
	for _, choice := range []struct{ label, kind string }{{"All kinds", ""}, {string(SecurityUpdate), kindSecurity}, {string(RegularUpdate), kindRegular}} {
		path := updatesPage.Path
		if choice.kind != "" {
			path += "?" + paramKind + "=" + choice.kind
		}
		isCurrent := choice.kind == kind
		if isCurrent {
			filter.Label = choice.label
		}
		filter.Choices = append(filter.Choices, Choice{Label: choice.label, Path: path, IsCurrent: isCurrent})
	}
	return filter
}

// restartWarning names the packages that ask for the restart, when the file names any.
func restartWarning(need osupdates.RestartNeed) Alert {
	if !need.IsNeeded {
		return Alert{}
	}
	text := "An update takes effect after a restart."
	switch len(need.Packages) {
	case 0:
	case 1:
		text = "The update of " + need.Packages[0] + " takes effect after a restart."
	default:
		last := len(need.Packages) - 1
		text = "The updates of " + strings.Join(need.Packages[:last], ", ") + " and " + need.Packages[last] + " take effect after a restart."
	}
	return Alert{Kind: Warning, Title: "A restart is needed", Text: text}
}

func runningJob(running osupdates.Running) RunningJob {
	var job RunningJob
	switch running.Job {
	case osupdates.Checking:
		job.Text = "Updates are being checked for."
	case osupdates.Installing:
		job.Text = "Updates are being installed."
	default:
		return RunningJob{}
	}
	if running.Entry != 0 {
		job.Entry = Link{Name: "Show details", Path: activityEntryPath(addressNumber(running.Entry))}
	}
	return job
}

func automaticForm(install, restart bool) Form {
	return Form{
		Action: automaticUpdatesPath, Submit: "Save",
		Fields: []Field{
			{
				Kind: Switch, Name: fieldAutomaticInstall, Label: "Install security updates automatically", Checked: install,
				Help: "Ubuntu installs them once a day, between 06:00 and 07:00.",
			},
			{
				Kind: Switch, Name: fieldAutomaticRestart, Label: "Restart the server when an update needs it", Checked: restart,
				Help: "The server restarts at 04:00 when an update needs it. If off, this page says when a restart is needed.",
			},
		},
	}
}

func restartQuestion() TypedConfirm {
	return TypedConfirm{
		Title:    "Restart the server?",
		Text:     "Every site, mailbox and this panel are away until the server is back, usually within a few minutes.",
		Word:     restartWord,
		Confirm:  "Restart",
		PostsTo:  restartPath,
		ListPath: updatesPage.Path,
	}
}

func (site *site) checkUpdates(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	watcher := site.watchJobs(r, activity.ForServer, func(string) string { return osupdates.WhatCheck })
	site.answerUpdatesJob(w, r, site.osUpdates.StartCheck(r.Context(), watcher), noticeUpdatesCheckStarted)
}

func (site *site) installUpdates(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	watcher := site.watchJobs(r, activity.ForServer, func(string) string { return osupdates.WhatInstall })
	site.answerUpdatesJob(w, r, site.osUpdates.StartInstall(r.Context(), watcher), noticeUpdatesInstallStarted)
}

// answerUpdatesJob answers Check now and Install all: on to 029 with the notice, or busy while a
// job runs.
func (site *site) answerUpdatesJob(w http.ResponseWriter, r *http.Request, err error, noticeKey string) {
	switch {
	case err == nil:
		sendOnWithNotice(w, r, updatesPage.Path, noticeKey)
	case errors.Is(err, osupdates.ErrBusy):
		answerBusy(w)
	default:
		fail(w, err)
	}
}

func (site *site) saveAutomaticUpdates(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	install, restart := r.PostForm.Has(fieldAutomaticInstall), r.PostForm.Has(fieldAutomaticRestart)
	watcher := site.watchJobs(r, activity.ForServer, func(string) string { return osupdates.WhatAutomatic })
	err := site.osUpdates.SetAutomatic(r.Context(), install, restart, watcher)
	var failed *steps.FailedError
	switch {
	case err == nil:
		sendOnWithNotice(w, r, updatesPage.Path, noticeAutomaticUpdatesSaved)
	case errors.As(err, &failed):
		log.Printf("saving the automatic updates failed: %v", err)
		site.showUpdatesWith(w, r, actor, updatesView{status: http.StatusInternalServerError, message: Alert{Kind: Failure, Title: automaticNotAccepted}})
	default:
		fail(w, err)
	}
}

// restartServer asks for the typed word, and with it restarts the server. A restart the root
// service did not do shows 029 with the way to its Activity entry.
func (site *site) restartServer(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	isConfirmed, question, status := restartQuestion().answeredBy(r)
	if !isConfirmed {
		site.showUpdatesWith(w, r, actor, updatesView{status: status, restartQuestion: question})
		return
	}
	watcher := site.watchJobs(r, activity.ForServer, func(string) string { return osupdates.WhatRestart })
	err := site.osUpdates.Restart(r.Context(), watcher)
	var failed *steps.FailedError
	switch {
	case err == nil:
		sendOnWithNotice(w, r, updatesPage.Path, noticeRestartStarted)
	case errors.Is(err, osupdates.ErrBusy):
		answerBusy(w)
	case errors.As(err, &failed):
		log.Printf("restarting the server failed: %v", err)
		message := Alert{Kind: Failure, Title: "The server did not restart"}
		if watcher.Entry() != 0 {
			message.Link = Link{Name: "Show details", Path: activityEntryPath(addressNumber(watcher.Entry()))}
		}
		site.showUpdatesWith(w, r, actor, updatesView{status: http.StatusInternalServerError, message: message})
	default:
		fail(w, err)
	}
}

// noUpdatesText is the figure of the updates when none waits.
const noUpdatesText = "None waiting"

// updatesFigure is the admin home's line "5 waiting, 2 for security". The home is shown without
// it when what waits cannot be read, as on a server without the panel's apt units.
func (site *site) updatesFigure(r *http.Request) (detail Detail, isKnown bool) {
	updates, err := site.osUpdates.Updates(r.Context())
	if err != nil {
		if !osupdates.IsNotInstalled(err) {
			log.Printf("the admin home shows no updates: %v", err)
		}
		return Detail{}, false
	}
	if len(updates.Waiting) == 0 {
		return figure("Updates", noUpdatesText), true
	}
	security := 0
	for _, update := range updates.Waiting {
		if update.IsSecurity {
			security++
		}
	}
	return figure("Updates", strconv.Itoa(len(updates.Waiting))+" waiting, "+strconv.Itoa(security)+" for security"), true
}
