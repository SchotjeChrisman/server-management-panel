package web

import (
	"context"
	"net/http"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mail"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds Vacation messages of User level (122) for a finished domain of the account, with
// Set new vacation message and Modify vacation message (123). A vacation message is named by its
// mailbox.

const modifyVacationTitle = "Modify vacation message"

var vacationsPage = mailRowsPage[mail.Vacation]{
	domainPage:  domainPage{name: "Vacation messages", segment: "mail/vacations"},
	createTitle: "Set new vacation message",
	question:    ConfirmDialog{Title: "Delete the ticked vacation messages?", Text: "Mail to these accounts is no longer answered; it is delivered as ever."},
	rows: func(ctx context.Context, site *site, domain sites.Domain) ([]mail.Vacation, error) {
		return site.mail.Vacations(ctx, domain)
	},
	columns: []listColumn[mail.Vacation]{
		{Key: "account", Title: "Account", Cell: func(vacation mail.Vacation) Cell { return Cell{Text: vacation.Address} }},
		{
			Key: "from", Title: "From",
			Cell:    func(vacation mail.Vacation) Cell { return Cell{Text: vacationMomentText(vacation.Start)} },
			Compare: func(a, b mail.Vacation) int { return a.Start.Compare(b.Start) },
		},
		{
			Key: "until", Title: "Until",
			Cell:    func(vacation mail.Vacation) Cell { return Cell{Text: vacationMomentText(vacation.End)} },
			Compare: func(a, b mail.Vacation) int { return a.End.Compare(b.End) },
		},
	},
	nameOf:    func(vacation mail.Vacation) string { return vacation.Name },
	addressOf: func(vacation mail.Vacation) string { return vacation.Address },
	remove: func(ctx context.Context, site *site, domain sites.Domain, ticked []string, watcher steps.Watcher) error {
		return site.mail.DeleteVacations(ctx, domain, ticked, watcher)
	},
	whatDeletes:   func(domain string) string { return "Delete vacation messages of " + domain },
	noticeDeleted: noticeVacationsDeleted,
}

// addVacationRoutes registers the pages. No mail name is "create" or "delete".
//
//	GET       /user/domains/{domain}/mail/vacations              the vacation messages of the domain
//	GET POST  /user/domains/{domain}/mail/vacations/create       set one
//	GET POST  /user/domains/{domain}/mail/vacations/{mailbox}    change the one of a mailbox
//	POST      /user/domains/{domain}/mail/vacations/delete       delete the ticked ones
func (site *site) addVacationRoutes(mux *http.ServeMux) {
	addMailRowsRoutes(site, mux, vacationsPage)
	pages := domainPagesPath + vacationsPage.segment
	mux.Handle("GET "+pages+"/create", site.atFinishedDomain(site.createVacationForm))
	mux.Handle("POST "+pages+"/create", site.atFinishedDomain(site.createVacation))
	mux.Handle("GET "+pages+"/{mailbox}", site.atFinishedDomain(site.modifyVacationForm))
	mux.Handle("POST "+pages+"/{mailbox}", site.atFinishedDomain(site.modifyVacation))
}

func whatCreatesVacation(address string) string  { return "Create vacation message for " + address }
func whatModifiesVacation(address string) string { return "Modify vacation message for " + address }

// vacationMomentText is a start or end as the list writes it, in the server's time zone:
// "24 December 2026, morning".
func vacationMomentText(moment time.Time) string {
	local := moment.In(time.Local)
	return local.Format(dateLayout) + ", " + strings.ToLower(string(mailrules.PartOfDayAt(local)))
}

// serverTimeText is the line under the form: "Current server time: afternoon of 10 December
// 2026.", in the server's time zone.
func serverTimeText(now time.Time) string {
	local := now.In(time.Local)
	return "Current server time: " + strings.ToLower(string(mailrules.PartOfDayAt(local))) + " of " + local.Format(dateLayout) + "."
}

// vacationPage is the page of 123 with this title, under Vacation messages.
func vacationPage(domain, title string, form Form) Page {
	return Page{Title: title, Breadcrumb: vacationsPage.formBreadcrumb(domain), Content: form}
}

// vacationForm is the form of 123: mailbox is its first field, the choice of a mailbox for a new
// vacation message or the fixed address of one that is changed.
func vacationForm(domain string, mailbox Field, typed mail.TypedVacation, now time.Time) Form {
	var parts []Option
	for _, part := range mailrules.VacationPartsOfDay {
		parts = append(parts, Option{Value: string(part), Label: string(part)})
	}
	return Form{
		Columns: 2,
		Fields: []Field{
			mailbox,
			{Kind: Textarea, Name: mail.FieldText, Label: "Vacation message", Value: typed.Text, Required: true, Rows: 6, Wide: true},
			{Kind: Select, Name: mail.FieldStartPart, Label: "Vacation start", Value: typed.StartPart, Options: parts},
			{Kind: Date, Name: mail.FieldStartDate, Label: "Start date", Value: typed.StartDate, Required: true},
			{Kind: Select, Name: mail.FieldEndPart, Label: "Vacation end", Value: typed.EndPart, Options: parts},
			{Kind: Date, Name: mail.FieldEndDate, Label: "End date", Value: typed.EndDate, Required: true, Help: serverTimeText(now)},
		},
		CancelPath: vacationsPage.path(domain),
	}
}

func newVacationForm(domain string, offered []mail.Mailbox, typed mail.TypedVacation, now time.Time) Form {
	var choices []Option
	for _, mailbox := range offered {
		choices = append(choices, Option{Value: mailbox.Name, Label: mailbox.Address})
	}
	mailbox := Field{Kind: Select, Name: mail.FieldMailbox, Label: "Vacation account", Value: typed.Mailbox, Options: choices, Wide: true}
	form := vacationForm(domain, mailbox, typed, now)
	form.Action, form.Submit = vacationsPage.createPath(domain), "Create"
	return form
}

func modifyVacationForm(domain string, vacation mail.Vacation, typed mail.TypedVacation, now time.Time) Form {
	mailbox := Field{Kind: Text, Name: mail.FieldMailbox, Label: "Vacation account", Value: vacation.Address, Disabled: true, Wide: true}
	form := vacationForm(domain, mailbox, typed, now)
	form.Action, form.Submit = vacationsPage.itemPath(domain, vacation.Name), "Update"
	return form
}

// typedVacation is what the form of 123 posted.
func typedVacation(r *http.Request) mail.TypedVacation {
	return mail.TypedVacation{
		Mailbox: r.PostFormValue(mail.FieldMailbox), Text: r.PostFormValue(mail.FieldText),
		StartPart: r.PostFormValue(mail.FieldStartPart), StartDate: r.PostFormValue(mail.FieldStartDate),
		EndPart: r.PostFormValue(mail.FieldEndPart), EndDate: r.PostFormValue(mail.FieldEndDate),
	}
}

// storedVacation is a vacation message as its form shows it to be changed.
func storedVacation(vacation mail.Vacation) mail.TypedVacation {
	start, end := vacation.Start.In(time.Local), vacation.End.In(time.Local)
	return mail.TypedVacation{
		Text:      vacation.Text,
		StartPart: string(mailrules.PartOfDayAt(start)), StartDate: start.Format(mailrules.VacationDateLayout),
		EndPart: string(mailrules.PartOfDayAt(end)), EndDate: end.Format(mailrules.VacationDateLayout),
	}
}

func (site *site) createVacationForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	site.showNewVacationForm(w, r, actor, domain, mail.TypedVacation{StartPart: string(mailrules.Morning), EndPart: string(mailrules.Evening)}, nil)
}

// showNewVacationForm shows the form that sets a new vacation message with what was typed and,
// after a request that was not done, why.
func (site *site) showNewVacationForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, typed mail.TypedVacation, err error) {
	offered, offeredErr := site.mail.MailboxesWithoutVacation(r.Context(), domain)
	if offeredErr != nil {
		fail(w, offeredErr)
		return
	}
	form := newVacationForm(domain.Name, offered, typed, site.now())
	page := vacationPage(domain.Name, vacationsPage.createTitle, form)
	if err == nil {
		site.showMailForm(w, r, actor, domain, http.StatusOK, page)
		return
	}
	site.answerMailRefusal(w, r, actor, domain, page, form, err)
}

func (site *site) createVacation(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	typed := typedVacation(r)
	_, err := site.mail.CreateVacation(r.Context(), domain, typed, site.watchJobs(r, actor.Username, whatCreatesVacation))
	if err == nil {
		sendOnWithNotice(w, r, vacationsPage.path(domain.Name), noticeVacationSaved)
		return
	}
	site.showNewVacationForm(w, r, actor, domain, typed, err)
}

func (site *site) modifyVacationForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	vacation, err := site.mail.Vacation(r.Context(), domain, r.PathValue("mailbox"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	page := vacationPage(domain.Name, modifyVacationTitle, modifyVacationForm(domain.Name, vacation, storedVacation(vacation), site.now()))
	site.showMailForm(w, r, actor, domain, http.StatusOK, page)
}

func (site *site) modifyVacation(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	vacation, err := site.mail.Vacation(r.Context(), domain, r.PathValue("mailbox"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	typed := typedVacation(r)
	err = site.mail.ChangeVacation(r.Context(), domain, vacation.Name, typed, site.watchJobs(r, actor.Username, whatModifiesVacation))
	if err == nil {
		sendOnWithNotice(w, r, vacationsPage.path(domain.Name), noticeVacationSaved)
		return
	}
	page := vacationPage(domain.Name, modifyVacationTitle, Form{})
	site.answerMailRefusal(w, r, actor, domain, page, modifyVacationForm(domain.Name, vacation, typed, site.now()), err)
}
