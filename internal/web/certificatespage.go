package web

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/certificates"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/steps"
)

// This file holds Certificates of Admin level (057): every certificate the server serves, the
// first to end on top, and "Renew selected", which renews the ticked ones in the background as
// their owners' own "Renew now" would.

var certificatesPage = Link{Name: "Certificates", Path: "/admin/monitoring/certificates"}

const (
	renewCertificatesPath = "/admin/monitoring/certificates/renew"
	// paramCertificateState is the filter of 057.
	paramCertificateState = "state"
	thisPanel             = "This panel"
)

// certificateStates are the filter of 057; the first is every certificate.
var certificateStates = []offered[string]{
	{param: "", label: "Every state"},
	{param: "expired", label: certificates.StatusExpired, meaning: certificates.StatusExpired},
	{param: "renewal-failed", label: certificates.StatusRenewalFailed, meaning: certificates.StatusRenewalFailed},
	{param: "wrong-name", label: certificates.StatusWrongName, meaning: certificates.StatusWrongName},
	{param: "self-signed", label: certificates.StatusSelfSigned, meaning: certificates.StatusSelfSigned},
	{param: "valid", label: certificates.StatusValid, meaning: certificates.StatusValid},
}

// addCertificatesRoutes registers Certificates.
//
//	GET  /admin/monitoring/certificates         057, ?q=, state=, page=
//	POST /admin/monitoring/certificates/renew   renew the ticked certificates in the background
func (site *site) addCertificatesRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+certificatesPage.Path, site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.showCertificates(w, r, actor, http.StatusOK, nil, Alert{})
	}))
	mux.Handle("POST "+renewCertificatesPath, site.at(accounts.LevelAdmin, site.renewCertificates))
}

// stateFields are what every address of the list carries for the state chosen.
func stateFields(state offered[string]) []HiddenField {
	if state.param == "" {
		return nil
	}
	return []HiddenField{{Name: paramCertificateState, Value: state.param}}
}

// showCertificates shows the page. After a request that was refused, ticked holds the rows that
// were ticked and message says why.
func (site *site) showCertificates(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, ticked []string, message Alert) {
	state, isState := choiceAsked(r, paramCertificateState, certificateStates)
	if !isState {
		http.NotFound(w, r)
		return
	}
	listed, err := site.certificates.List(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	listed = slices.DeleteFunc(listed, func(each certificates.Listed) bool { return state.meaning != "" && each.Status != state.meaning })
	list := certificatesList(state, site.now())
	query := listQueryOf(r, nil)
	shown := list.show(query, listed)
	table := Table{Label: certificatesPage.Name, Form: tickedRowsForm}
	for _, column := range list.Columns {
		table.Columns = append(table.Columns, Column{Title: column.Title})
	}
	for _, each := range shown.Items {
		cells := list.cells(each)
		if cells[0].Path, err = site.certificateOwnerPath(r.Context(), actor, each); err != nil {
			fail(w, err)
			return
		}
		table.Rows = append(table.Rows, Row{Key: each.Name, Ticked: slices.Contains(ticked, each.Name), Cells: cells})
	}
	query.Page = 1
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "ticked-list", Page{
		Title:       certificatesPage.Name,
		Description: "Every certificate on the server, the first to expire on top. A Let's Encrypt certificate is renewed 30 days before it expires.",
		Breadcrumb:  []Link{AdminLevel, monitoringPage},
		Message:     message,
		Content: TickedList{
			Toolbar: Toolbar{
				Form:   tickedRowsForm,
				Search: shown.Search,
				Filters: []Filter{choiceFilter("filter-state", "State", certificateStates, state.param, func(param string) string {
					chosen, _ := offeredNamed(certificateStates, param)
					return query.address(certificatesPage.Path, stateFields(chosen)...)
				})},
				Buttons: []ToolbarButton{{Label: "Renew selected", PostsTo: renewCertificatesPath}},
				Paging:  shown.Paging,
			},
			Table: table,
		},
	})
}

// certificatesList describes 057 to the list view, searched in the name. The columns have no
// order of their own: the list comes the first to end on top.
func certificatesList(state offered[string], now time.Time) list[certificates.Listed] {
	return list[certificates.Listed]{
		Path: certificatesPage.Path, Always: stateFields(state), SearchLabel: "Find a domain",
		SearchIn: func(each certificates.Listed) string { return each.Name },
		Columns: []listColumn[certificates.Listed]{
			{Key: "domain", Title: "Domain", Cell: func(each certificates.Listed) Cell { return Cell{Text: each.Name} }},
			{Key: "owner", Title: "Owner", Cell: func(each certificates.Listed) Cell { return Cell{Text: ownerText(each)} }},
			{Key: "issued", Title: "Issued by", Cell: func(each certificates.Listed) Cell { return Cell{Text: issuedByText(each)} }},
			{Key: "expires", Title: "Expires", Cell: func(each certificates.Listed) Cell { return Cell{Text: dayWithDistance(each.Ends(), now)} }},
			{Key: "renews", Title: "Renews by itself", Cell: func(each certificates.Listed) Cell { return Cell{Text: yesOrNo(each.RenewsByItself())} }},
			{Key: "state", Title: "State", Cell: func(each certificates.Listed) Cell { return Cell{Status: Status(each.Status)} }},
		},
	}
}

func ownerText(listed certificates.Listed) string {
	if listed.IsPanels() {
		return thisPanel
	}
	return listed.Username
}

// issuedByText is the certificate's issuer, said by where the pair came from where the issuer
// would mislead: a pasted pair names whoever its owner chose.
func issuedByText(listed certificates.Listed) string {
	switch listed.Source {
	case certificates.SourcePasted:
		return "Pasted by the user"
	case certificates.SourceSelfSigned:
		return "This server"
	}
	return listed.Facts.IssuedBy
}

func yesOrNo(isSo bool) string {
	if isSo {
		return "Yes"
	}
	return "No"
}

// certificateOwnerPath is where a row's name leads: a domain's to its owner's account, the
// panel's to Administrator settings, which holds the hostname.
func (site *site) certificateOwnerPath(ctx context.Context, actor accounts.Account, listed certificates.Listed) (string, error) {
	if listed.IsPanels() {
		return adminSettingsPage.Path, nil
	}
	owner, err := site.accounts.Account(ctx, actor, accounts.LevelAdmin, listed.Username)
	if err != nil {
		return "", err
	}
	return accountPageAtAdmin(owner), nil
}

// renewCertificates checks the ticked rows and starts their renewals; one row that may not be
// renewed refuses all and says why.
func (site *site) renewCertificates(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, certificatesPage.Path, http.StatusSeeOther)
		return
	}
	renewals, err := site.certificates.RenewalsAsked(r.Context(), ticked)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			site.showCertificates(w, r, actor, statusRefusedForm, ticked, refusalMessage(fieldError))
		}
		return
	}
	site.certificates.StartRenewals(r.Context(), renewals, site.watchLaterJobs(r))
	sendOnWithNotice(w, r, certificatesPage.Path, noticeRenewalStarted)
}

// watchLaterJobs makes the watchers of jobs that begin after the request was answered, each for
// the account it names or the server. They stay out of the request's notes, which are read when
// the request ends while these jobs may still run.
func (site *site) watchLaterJobs(r *http.Request) certificates.WatcherFor {
	whoStarted := startedBy(sessionOf(r))
	return func(what, username string) steps.Watcher {
		doneFor := username
		if doneFor == "" {
			doneFor = activity.ForServer
		}
		return site.activity.Watch(func(string) activity.Entry {
			return activity.Entry{What: what, For: doneFor, StartedBy: whoStarted}
		})
	}
}

// certificatesLine is the line of Certificates on Monitoring: "26 of 27 are fine.
// api.shop.example.org has 12 days left and its renewal failed.", naming the first to end. One
// that has run out is trouble; one with little time left or a failed renewal asks for a look.
func certificatesLine(listed []certificates.Listed, now time.Time) (string, concern) {
	if len(listed) == 0 {
		return "No certificate is served yet.", concernNone
	}
	fine, worst := 0, concernNone
	for _, each := range listed {
		found := certificateConcern(each, now)
		worst = max(worst, found)
		if found == concernNone {
			fine++
		}
	}
	return strconv.Itoa(fine) + " of " + strconv.Itoa(len(listed)) + " are fine. " + firstToEndSentence(listed[0], now), worst
}

func certificateConcern(listed certificates.Listed, now time.Time) concern {
	switch {
	case !listed.Ends().After(now):
		return concernTrouble
	case daysLeft(listed, now) < monitorrules.LittleTimeLeftDays || listed.HasRenewalFailed:
		return concernLook
	}
	return concernNone
}

func firstToEndSentence(listed certificates.Listed, now time.Time) string {
	if !listed.Ends().After(now) {
		return listed.Name + " has run out."
	}
	sentence := listed.Name + " has " + daysText(daysLeft(listed, now)) + " left"
	if listed.HasRenewalFailed {
		sentence += " and its renewal failed"
	}
	return sentence + "."
}

func daysLeft(listed certificates.Listed, now time.Time) int {
	return int(listed.Ends().Sub(now) / (24 * time.Hour))
}
