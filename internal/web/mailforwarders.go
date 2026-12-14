package web

import (
	"context"
	"net/http"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mail"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds Forwarders of User level (118) for a finished domain of the account, with
// Create new forwarder and Modify forwarder (119).

const modifyForwarderTitle = "Modify forwarder"

var forwardersPage = mailRowsPage[mail.Forwarder]{
	domainPage:  domainPage{name: "Forwarders", segment: "mail/forwarders"},
	createTitle: "Create new forwarder",
	question:    ConfirmDialog{Title: "Delete the ticked forwarders?", Text: "Mail to their addresses is no longer sent on."},
	rows: func(ctx context.Context, site *site, domain sites.Domain) ([]mail.Forwarder, error) {
		return site.mail.Forwarders(ctx, domain)
	},
	columns: []listColumn[mail.Forwarder]{
		{Key: "forwarder", Title: "Forwarder", Cell: func(forwarder mail.Forwarder) Cell { return Cell{Text: forwarder.Address} }},
		{Key: "destination", Title: "Sends to", Cell: func(forwarder mail.Forwarder) Cell { return Cell{Text: destinationText(forwarder.Destination)} }},
	},
	nameOf:    func(forwarder mail.Forwarder) string { return forwarder.Name },
	addressOf: func(forwarder mail.Forwarder) string { return forwarder.Address },
	remove: func(ctx context.Context, site *site, domain sites.Domain, ticked []string, watcher steps.Watcher) error {
		return site.mail.DeleteForwarders(ctx, domain, ticked, watcher)
	},
	whatDeletes:   func(domain string) string { return "Delete forwarders of " + domain },
	noticeDeleted: noticeForwardersDeleted,
}

// addForwarderRoutes registers the pages. No mail name is "create" or "delete".
//
//	GET       /user/domains/{domain}/mail/forwarders                the forwarders of the domain
//	GET POST  /user/domains/{domain}/mail/forwarders/create         create one
//	GET POST  /user/domains/{domain}/mail/forwarders/{forwarder}    change one
//	POST      /user/domains/{domain}/mail/forwarders/delete         delete the ticked ones
func (site *site) addForwarderRoutes(mux *http.ServeMux) {
	addMailRowsRoutes(site, mux, forwardersPage)
	pages := domainPagesPath + forwardersPage.segment
	mux.Handle("GET "+pages+"/create", site.atFinishedDomain(site.createForwarderForm))
	mux.Handle("POST "+pages+"/create", site.atFinishedDomain(site.createForwarder))
	mux.Handle("GET "+pages+"/{forwarder}", site.atFinishedDomain(site.modifyForwarderForm))
	mux.Handle("POST "+pages+"/{forwarder}", site.atFinishedDomain(site.modifyForwarder))
}

func whatCreatesForwarder(address string) string  { return "Create forwarder " + address }
func whatModifiesForwarder(address string) string { return "Modify forwarder " + address }

// destinationText is a forwarder's destination as a page shows it: the addresses with a comma
// and a space between them.
func destinationText(destination string) string {
	return strings.ReplaceAll(destination, ",", ", ")
}

// forwarderPage is the page of 119 with this title, under Forwarders.
func forwarderPage(domain, title string, form Form) Page {
	return Page{
		Title: title, Description: "Modify changes where a forwarder sends to, not its name.",
		Breadcrumb: forwardersPage.formBreadcrumb(domain), Content: form,
	}
}

func destinationField(value string) Field {
	return Field{
		Kind: Text, Name: mail.FieldDestination, Label: "Destination e-mail", Value: value, Required: true, Autocomplete: "off",
		Help: "Several addresses with commas between them and no spaces. :fail: returns the message to the sender, :blackhole: throws it away.",
	}
}

// newForwarderForm is the form of 119 that creates: empty, or after a refused request what was
// typed.
func newForwarderForm(domain string, typed mail.TypedForwarder) Form {
	return Form{
		Action: forwardersPage.createPath(domain), Submit: "Create", CancelPath: forwardersPage.path(domain),
		Fields: []Field{
			{
				Kind: Text, Name: mail.FieldName, Label: "Forwarder name", Value: typed.Name, After: "@" + domain, Required: true, Autocomplete: "off",
				Help: "A name that a mail account or forwarder already has cannot be used.",
			},
			destinationField(typed.Destination),
		},
	}
}

// modifyForwarderForm is the form of 119 that changes a forwarder: its address fixed, and the
// destination in its box.
func modifyForwarderForm(domain string, forwarder mail.Forwarder, destination string) Form {
	return Form{
		Action: forwardersPage.itemPath(domain, forwarder.Name), Submit: "Update", CancelPath: forwardersPage.path(domain),
		Fields: []Field{
			{Kind: Text, Name: mail.FieldName, Label: "Forwarder name", Value: forwarder.Address, Disabled: true},
			destinationField(destination),
		},
	}
}

func (site *site) createForwarderForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	page := forwarderPage(domain.Name, forwardersPage.createTitle, newForwarderForm(domain.Name, mail.TypedForwarder{}))
	site.showMailForm(w, r, actor, domain, http.StatusOK, page)
}

func (site *site) createForwarder(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	typed := mail.TypedForwarder{Name: r.PostFormValue(mail.FieldName), Destination: r.PostFormValue(mail.FieldDestination)}
	_, err := site.mail.CreateForwarder(r.Context(), actor, domain, typed, site.watchJobs(r, actor.Username, whatCreatesForwarder))
	if err == nil {
		sendOnWithNotice(w, r, forwardersPage.path(domain.Name), noticeForwarderSaved)
		return
	}
	site.answerMailRefusal(w, r, actor, domain, forwarderPage(domain.Name, forwardersPage.createTitle, Form{}), newForwarderForm(domain.Name, typed), err)
}

func (site *site) modifyForwarderForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	forwarder, err := site.mail.Forwarder(r.Context(), domain, r.PathValue("forwarder"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	page := forwarderPage(domain.Name, modifyForwarderTitle, modifyForwarderForm(domain.Name, forwarder, forwarder.Destination))
	site.showMailForm(w, r, actor, domain, http.StatusOK, page)
}

func (site *site) modifyForwarder(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	forwarder, err := site.mail.Forwarder(r.Context(), domain, r.PathValue("forwarder"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	typed := mail.TypedForwarder{Destination: r.PostFormValue(mail.FieldDestination)}
	err = site.mail.ChangeForwarder(r.Context(), domain, forwarder.Name, typed, site.watchJobs(r, actor.Username, whatModifiesForwarder))
	if err == nil {
		sendOnWithNotice(w, r, forwardersPage.path(domain.Name), noticeForwarderSaved)
		return
	}
	page := forwarderPage(domain.Name, modifyForwarderTitle, Form{})
	site.answerMailRefusal(w, r, actor, domain, page, modifyForwarderForm(domain.Name, forwarder, typed.Destination), err)
}
