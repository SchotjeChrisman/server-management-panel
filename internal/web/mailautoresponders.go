package web

import (
	"context"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mail"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds Autoresponders of User level (120) for a finished domain of the account, with
// Create new autoresponder and Modify autoresponder (121).

const modifyAutoresponderTitle = "Modify autoresponder"

var autorespondersPage = mailRowsPage[mail.Autoresponder]{
	domainPage:  domainPage{name: "Autoresponders", segment: "mail/autoresponders"},
	createTitle: "Create new autoresponder",
	below:       "An autoresponder answers every message with the same text. The text cannot contain HTML.",
	question:    ConfirmDialog{Title: "Delete the ticked autoresponders?", Text: "Mail to their addresses is no longer answered."},
	rows: func(ctx context.Context, site *site, domain sites.Domain) ([]mail.Autoresponder, error) {
		return site.mail.Autoresponders(ctx, domain)
	},
	columns: []listColumn[mail.Autoresponder]{
		{Key: "address", Title: "Address", Cell: func(autoresponder mail.Autoresponder) Cell { return Cell{Text: autoresponder.Address} }},
		{Key: "cc", Title: "Also sends a copy to", Cell: func(autoresponder mail.Autoresponder) Cell { return Cell{Text: autoresponder.CC} }},
	},
	nameOf:    func(autoresponder mail.Autoresponder) string { return autoresponder.Name },
	addressOf: func(autoresponder mail.Autoresponder) string { return autoresponder.Address },
	remove: func(ctx context.Context, site *site, domain sites.Domain, ticked []string, watcher steps.Watcher) error {
		return site.mail.DeleteAutoresponders(ctx, domain, ticked, watcher)
	},
	whatDeletes:   func(domain string) string { return "Delete autoresponders of " + domain },
	noticeDeleted: noticeAutorespondersDeleted,
}

// addAutoresponderRoutes registers the pages. No mail name is "create" or "delete".
//
//	GET       /user/domains/{domain}/mail/autoresponders                    the autoresponders of the domain
//	GET POST  /user/domains/{domain}/mail/autoresponders/create             create one
//	GET POST  /user/domains/{domain}/mail/autoresponders/{autoresponder}    change one
//	POST      /user/domains/{domain}/mail/autoresponders/delete             delete the ticked ones
func (site *site) addAutoresponderRoutes(mux *http.ServeMux) {
	addMailRowsRoutes(site, mux, autorespondersPage)
	pages := domainPagesPath + autorespondersPage.segment
	mux.Handle("GET "+pages+"/create", site.atFinishedDomain(site.createAutoresponderForm))
	mux.Handle("POST "+pages+"/create", site.atFinishedDomain(site.createAutoresponder))
	mux.Handle("GET "+pages+"/{autoresponder}", site.atFinishedDomain(site.modifyAutoresponderForm))
	mux.Handle("POST "+pages+"/{autoresponder}", site.atFinishedDomain(site.modifyAutoresponder))
}

func whatCreatesAutoresponder(address string) string  { return "Create autoresponder " + address }
func whatModifiesAutoresponder(address string) string { return "Modify autoresponder " + address }

// autoresponderPage is the page of 121 with this title, under Autoresponders.
func autoresponderPage(domain, title string, form Form) Page {
	return Page{
		Title: title,
		Description: "Give it a mail account with the same name to keep the incoming mail, or a forwarder to :blackhole: to throw it away. " +
			`Without either, the catch-all decides: while it is "Fail", mail from other servers is refused and gets no reply.`,
		Breadcrumb: autorespondersPage.formBreadcrumb(domain), Content: form,
	}
}

// autoresponderForm is the form of 121: name is its first field, a box for a new autoresponder
// or the fixed address of one that is changed.
func autoresponderForm(domain string, name Field, typed mail.TypedAutoresponder) Form {
	return Form{
		Fields: []Field{
			name,
			{
				Kind: Textarea, Name: mail.FieldText, Label: "Responder message", Value: typed.Text, Required: true, Rows: 6,
				Help: "Plain text, no HTML.",
			},
			{Kind: Checkbox, Name: mail.FieldHasCC, Label: "Send a CC to", Checked: typed.HasCC},
			{Kind: Text, Name: mail.FieldCC, Label: "CC address", HidesLabel: true, Placeholder: "name@example.com", Value: typed.CC, Autocomplete: "off"},
		},
		CancelPath: autorespondersPage.path(domain),
	}
}

func newAutoresponderForm(domain string, typed mail.TypedAutoresponder) Form {
	name := Field{Kind: Text, Name: mail.FieldName, Label: "Responder address", Value: typed.Name, After: "@" + domain, Required: true, Autocomplete: "off"}
	form := autoresponderForm(domain, name, typed)
	form.Action, form.Submit = autorespondersPage.createPath(domain), "Create"
	return form
}

func modifyAutoresponderForm(domain string, autoresponder mail.Autoresponder, typed mail.TypedAutoresponder) Form {
	name := Field{Kind: Text, Name: mail.FieldName, Label: "Responder address", Value: autoresponder.Address, Disabled: true}
	form := autoresponderForm(domain, name, typed)
	form.Action, form.Submit = autorespondersPage.itemPath(domain, autoresponder.Name), "Update"
	return form
}

// typedAutoresponder is what the form of 121 posted.
func typedAutoresponder(r *http.Request) mail.TypedAutoresponder {
	return mail.TypedAutoresponder{
		Name: r.PostFormValue(mail.FieldName), Text: r.PostFormValue(mail.FieldText),
		HasCC: r.PostForm.Has(mail.FieldHasCC), CC: r.PostFormValue(mail.FieldCC),
	}
}

func (site *site) createAutoresponderForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	page := autoresponderPage(domain.Name, autorespondersPage.createTitle, newAutoresponderForm(domain.Name, mail.TypedAutoresponder{}))
	site.showMailForm(w, r, actor, domain, http.StatusOK, page)
}

func (site *site) createAutoresponder(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	typed := typedAutoresponder(r)
	_, err := site.mail.CreateAutoresponder(r.Context(), actor, domain, typed, site.watchJobs(r, actor.Username, whatCreatesAutoresponder))
	if err == nil {
		sendOnWithNotice(w, r, autorespondersPage.path(domain.Name), noticeAutoresponderSaved)
		return
	}
	page := autoresponderPage(domain.Name, autorespondersPage.createTitle, Form{})
	site.answerMailRefusal(w, r, actor, domain, page, newAutoresponderForm(domain.Name, typed), err)
}

func (site *site) modifyAutoresponderForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	autoresponder, err := site.mail.Autoresponder(r.Context(), domain, r.PathValue("autoresponder"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	stored := mail.TypedAutoresponder{Text: autoresponder.Text, HasCC: autoresponder.CC != "", CC: autoresponder.CC}
	page := autoresponderPage(domain.Name, modifyAutoresponderTitle, modifyAutoresponderForm(domain.Name, autoresponder, stored))
	site.showMailForm(w, r, actor, domain, http.StatusOK, page)
}

func (site *site) modifyAutoresponder(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	autoresponder, err := site.mail.Autoresponder(r.Context(), domain, r.PathValue("autoresponder"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	typed := typedAutoresponder(r)
	err = site.mail.ChangeAutoresponder(r.Context(), domain, autoresponder.Name, typed, site.watchJobs(r, actor.Username, whatModifiesAutoresponder))
	if err == nil {
		sendOnWithNotice(w, r, autorespondersPage.path(domain.Name), noticeAutoresponderSaved)
		return
	}
	page := autoresponderPage(domain.Name, modifyAutoresponderTitle, Form{})
	site.answerMailRefusal(w, r, actor, domain, page, modifyAutoresponderForm(domain.Name, autoresponder, typed), err)
}
