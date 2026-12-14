package web

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mail"
	"serverpanel/internal/sites"
)

// This file holds Catch-all e-mail of User level (117) for a finished domain of the account.

var catchAllPage = domainPage{name: "Catch-all e-mail", segment: "mail/catch-all"}

// addCatchAllRoutes registers the page:
//
//	GET POST  /user/domains/{domain}/mail/catch-all
func (site *site) addCatchAllRoutes(mux *http.ServeMux) {
	page := domainPagesPath + catchAllPage.segment
	mux.Handle("GET "+page, site.atFinishedDomain(site.showCatchAll))
	mux.Handle("POST "+page, site.atFinishedDomain(site.setCatchAll))
}

func whatSetsCatchAll(domain string) string { return "Set catch-all of " + domain }

func (site *site) showCatchAll(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	stored, err := site.mail.CatchAll(r.Context(), domain)
	if err != nil {
		fail(w, err)
		return
	}
	site.showMailForm(w, r, actor, domain, http.StatusOK, catchAllPageOf(domain.Name, catchAllForm(domain.Name, stored)))
}

func catchAllPageOf(domain string, form Form) Page {
	return Page{Title: catchAllPage.name, Breadcrumb: domainBreadcrumb(domain), Content: form}
}

// catchAllForm is the form of 117 with this catch-all chosen.
func catchAllForm(domain string, chosen mail.CatchAll) Form {
	return Form{
		Action: catchAllPage.path(domain), Submit: "Update",
		Fields: []Field{
			{
				Kind: Radios, Name: mail.FieldCatchAll, Label: "Mail to an address that does not exist", Value: chosen.Kind,
				Options: []Option{
					{Value: mail.CatchAllFail, Label: "Fail: tell the sender the address does not exist"},
					{Value: mail.CatchAllIgnore, Label: "Ignore: accept it and throw it away"},
					{Value: mail.CatchAllAddress, Label: "Send it to this address"},
				},
			},
			{
				Kind: Text, Name: mail.FieldAddress, Label: "Address", HidesLabel: true, Placeholder: "name@example.com",
				Value: chosen.Address, Autocomplete: "off",
			},
		},
	}
}

func (site *site) setCatchAll(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	typed := mail.CatchAll{Kind: r.PostFormValue(mail.FieldCatchAll), Address: r.PostFormValue(mail.FieldAddress)}
	err := site.mail.SetCatchAll(r.Context(), domain, typed, site.watchJobs(r, actor.Username, whatSetsCatchAll))
	if err == nil {
		sendOnWithNotice(w, r, catchAllPage.path(domain.Name), noticeCatchAllSaved)
		return
	}
	site.answerMailRefusal(w, r, actor, domain, catchAllPageOf(domain.Name, Form{}), catchAllForm(domain.Name, typed), err)
}
