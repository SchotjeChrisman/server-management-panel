package web

import (
	"net/http"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/checks"
	"serverpanel/internal/sites"
)

// This file holds Site monitoring of User level (093): the figures of one check of the domain,
// the domain's checks, and whether the account hears by mail when one goes down; with Add check
// and Edit check, the form of 047 without Kind.

var siteMonitoringPage = domainPage{name: "Site monitoring", segment: "monitoring"}

// fieldCheckMail is 093's tick.
const fieldCheckMail = "mail"

// userCheckScope is where a user works on the checks of one of its domains.
func userCheckScope(domain sites.Domain) checkScope {
	page := siteMonitoringPage.path(domain.Name)
	isOfDomain := func(check checks.Check) bool { return check.Owner.Domain == domain.Name }
	return checkScope{
		owner:      checks.Owner{Username: domain.Username, Domain: domain.Name},
		level:      accounts.LevelUser,
		checksPath: page + "/checks",
		listPath:   page,
		breadcrumb: domainBreadcrumb(domain.Name, siteMonitoringPage.link(domain.Name)),
		doneFor:    domain.Username,
		checkPath:  func(number int64) string { return page + "?" + paramCheck + "=" + strconv.FormatInt(number, 10) },
		mayChange:  isOfDomain,
		mayStop:    isOfDomain,
	}
}

// addSiteMonitoringRoutes registers Site monitoring and the routes of its checks.
//
//	GET  /user/domains/{domain}/monitoring                         093, ?check=
//	GET  /user/domains/{domain}/monitoring/checks/add              047 without Kind
//	POST /user/domains/{domain}/monitoring/checks/add              store a new check
//	GET  /user/domains/{domain}/monitoring/checks/{number}/edit    047 as Edit check
//	POST /user/domains/{domain}/monitoring/checks/{number}/edit    save the check
//	POST /user/domains/{domain}/monitoring/checks/test             run the form's check once
//	POST /user/domains/{domain}/monitoring/checks/pause            pause or resume a check, check=
//	POST /user/domains/{domain}/monitoring/checks/delete           delete a check, check=
//	POST /user/domains/{domain}/monitoring/mail                    the mail tick
func (site *site) addSiteMonitoringRoutes(mux *http.ServeMux) {
	page := domainPagesPath + siteMonitoringPage.segment
	checksPath := page + "/checks"
	withScope := func(handler func(w http.ResponseWriter, r *http.Request, actor accounts.Account, scope checkScope)) http.Handler {
		return site.atFinishedDomain(func(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
			handler(w, r, actor, userCheckScope(domain))
		})
	}
	mux.Handle("GET "+page, site.atFinishedDomain(site.showSiteMonitoring))
	mux.Handle("GET "+checksPath+"/add", withScope(func(w http.ResponseWriter, r *http.Request, actor accounts.Account, scope checkScope) {
		kind, isKind := scope.kindAsked(r)
		if !isKind {
			http.NotFound(w, r)
			return
		}
		site.showCheckForm(w, r, actor, http.StatusOK, checkForm{scope: scope, kind: kind}, nil)
	}))
	mux.Handle("POST "+checksPath+"/add", withScope(site.addCheck))
	mux.Handle("GET "+checksPath+"/{number}/edit", withScope(site.showEditCheck))
	mux.Handle("POST "+checksPath+"/{number}/edit", withScope(site.saveCheck))
	mux.Handle("POST "+checksPath+"/test", withScope(site.testCheck))
	mux.Handle("POST "+checksPath+"/pause", withScope(func(w http.ResponseWriter, r *http.Request, _ accounts.Account, scope checkScope) {
		site.pauseCheck(w, r, scope)
	}))
	mux.Handle("POST "+checksPath+"/delete", withScope(func(w http.ResponseWriter, r *http.Request, _ accounts.Account, scope checkScope) {
		site.deleteCheck(w, r, scope)
	}))
	mux.Handle("POST "+page+"/mail", site.atFinishedDomain(site.saveCheckMail))
}

func (site *site) showSiteMonitoring(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	scope := userCheckScope(domain)
	ofDomain, err := site.checks.OfDomain(r.Context(), domain.Name)
	if err != nil {
		fail(w, err)
		return
	}
	shown, isShown := checkShown(r, ofDomain)
	if !isShown {
		http.NotFound(w, r)
		return
	}
	isMailOn, err := site.checks.IsMailOn(r.Context(), domain.Username)
	if err != nil {
		fail(w, err)
		return
	}
	var content CheckFigures
	if shown.Number != 0 {
		if content, err = site.checkFigures(r.Context(), shown, true); err != nil {
			fail(w, err)
			return
		}
	}
	content.Heading, content.HeadingAction = "Checks", Link{Name: "Add check", Path: scope.addPath()}
	var dialogs []ConfirmDialog
	content.Table, dialogs = domainChecksTable(ofDomain, scope)
	content.Empty = "No check yet. Add one to hear when the site stops answering."
	content.MailForm = checkMailForm(siteMonitoringPage.path(domain.Name), actor.Email, isMailOn)
	content.Under = "The check runs on the server your site is on. When the whole server is down, your hosting company hears it, not this page."
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelUser, "check-figures", Page{
		Title:       siteMonitoringPage.name,
		Description: "Whether your site answers, asked every minute.",
		Breadcrumb:  domainBreadcrumb(domain.Name),
		Notes:       heldMailNotes(ofDomain),
		Dialogs:     dialogs,
		Content:     content,
	})
}

// checkShown is the check whose figures 093 shows: the one ?check= names among the domain's, or
// its first. No Number: the domain has none. A number that is not one of them is no page.
func checkShown(r *http.Request, ofDomain []checks.Check) (checks.Check, bool) {
	asked, isAsked := r.URL.Query()[paramCheck]
	if !isAsked {
		if len(ofDomain) == 0 {
			return checks.Check{}, true
		}
		return ofDomain[0], true
	}
	number, isNumber := parseNumber(asked[0])
	if len(asked) != 1 || !isNumber {
		return checks.Check{}, false
	}
	for _, check := range ofDomain {
		if check.Number == number {
			return check, true
		}
	}
	return checks.Check{}, false
}

// domainChecksTable lists a domain's checks, each with its row menu, and the dialog its Delete opens.
func domainChecksTable(ofDomain []checks.Check, scope checkScope) (Table, []ConfirmDialog) {
	table := Table{Label: "Checks", Columns: []Column{{Title: "Check"}, {Title: "Watches"}, {Title: "Status"}, {Title: "Answer time"}}}
	var dialogs []ConfirmDialog
	for _, check := range ofDomain {
		number := strconv.FormatInt(check.Number, 10)
		dialog := scope.deleteDialog(check)
		dialogs = append(dialogs, dialog)
		pause := "Pause"
		if check.IsPaused {
			pause = "Resume"
		}
		table.Rows = append(table.Rows, Row{
			Cells: []Cell{
				{Text: check.Name, Path: scope.checkPath(check.Number)}, {Text: check.Watches()}, {Status: checkStatus(check)}, {Text: answerTimeText(check)},
			},
			Menu: RowMenu{ID: "check-" + number, Label: "Actions for " + check.Name, Items: []MenuItem{
				{Label: "Edit", Path: scope.editPath(check.Number)},
				{Label: pause, PostsTo: scope.pausePath(), Field: paramCheck, Value: number},
				{Label: "Delete", Opens: dialog.ID, IsDanger: true},
			}},
		})
	}
	return table, dialogs
}

// checkMailForm is 093's tick with the account's address beside it as text.
func checkMailForm(pagePath, address string, isMailOn bool) Form {
	help := "The mail goes to " + address + "."
	if address == "" {
		help = "Your account has no mail address yet, so no mail is sent."
	}
	return Form{
		Action: pagePath + "/mail", Submit: "Save",
		Fields: []Field{{Kind: Checkbox, Name: fieldCheckMail, Label: "Mail me when a check fails", Checked: isMailOn, Help: help}},
	}
}

// heldMailNotes say which mails about the domain's checks the hourly brake held back.
func heldMailNotes(ofDomain []checks.Check) []Alert {
	var notes []Alert
	for _, check := range ofDomain {
		held := check.State.MailHeldAt
		if held.IsZero() {
			continue
		}
		event := "answered again"
		if check.State.IsHeldMailAboutDown {
			event = "went down"
		}
		notes = append(notes, Alert{Kind: Warning, Title: "The mail that " + check.Name + " " + event + " at " + held.In(time.Local).Format("15:04") +
			" was not sent: this server sent as many check mails as it may in an hour."})
	}
	return notes
}

func (site *site) saveCheckMail(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	isOn := r.PostFormValue(fieldCheckMail) == checks.TickedValue
	if err := site.checks.SetMail(r.Context(), domain.Username, isOn); err != nil {
		fail(w, err)
		return
	}
	what := "Turn the mail of the checks off"
	if isOn {
		what = "Turn the mail of the checks on"
	}
	noteActivity(r, what, domain.Username)
	sendOnWithNotice(w, r, siteMonitoringPage.path(domain.Name), noticeCheckMailSaved)
}
