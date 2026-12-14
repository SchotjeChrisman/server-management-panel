package web

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/ftp"
	"serverpanel/internal/sites"
)

// This file holds Anonymous FTP settings of User level (106) for a finished domain of the
// account. When the domain cannot have anonymous FTP the ticks are greyed out and the line under
// the first says why; the welcome message can still be saved.

const (
	anonymousFTPTitle = "Anonymous FTP settings"

	fieldAnonymousAccess = "anonymous_access"
	fieldAnonymousUpload = "anonymous_upload"
)

func anonymousFTPPath(domain string) string {
	return ftpAccountsPage.path(domain) + "/anonymous"
}

func whatSavesAnonymousFTP(domain string) string {
	return "Save anonymous FTP settings of " + domain
}

func (site *site) anonymousFTPForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	shown, err := site.ftp.AnonymousOf(r.Context(), domain)
	if err != nil {
		fail(w, err)
		return
	}
	site.showFTPForm(w, r, actor, http.StatusOK, domain.Name, anonymousFTPTitle, anonymousFTPForm(domain.Name, shown), Alert{})
}

// anonymousFTPForm is the form of 106 holding these settings. Reset puts back what the page was
// loaded with, in the browser.
func anonymousFTPForm(domain string, shown ftp.Anonymous) Form {
	cannotBeOn := shown.CannotBeOn != ""
	return Form{
		Action: anonymousFTPPath(domain), Submit: "Save", Reset: "Reset",
		Fields: []Field{
			{Kind: Checkbox, Name: fieldAnonymousAccess, Label: "Allow anonymous access", Checked: shown.IsOn, Disabled: cannotBeOn, Help: shown.CannotBeOn},
			{
				Kind: Checkbox, Name: fieldAnonymousUpload, Label: "Allow anonymous upload", Checked: shown.Upload, Disabled: cannotBeOn,
				Help: "Dangerous: anyone can then put files on the server.",
			},
			{Kind: Textarea, Name: ftp.FieldWelcome, Label: "Welcome message", Value: shown.Welcome, Help: shown.WelcomeNote},
		},
	}
}

func (site *site) saveAnonymousFTP(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	typed := ftp.TypedAnonymous{
		IsOn:    r.PostForm.Has(fieldAnonymousAccess),
		Upload:  r.PostForm.Has(fieldAnonymousUpload),
		Welcome: r.PostFormValue(ftp.FieldWelcome),
	}
	err := site.ftp.SaveAnonymous(r.Context(), domain, typed, site.watchJobs(r, actor.Username, whatSavesAnonymousFTP))
	if err == nil {
		sendOnWithNotice(w, r, anonymousFTPPath(domain.Name), noticeAnonymousFTPSaved)
		return
	}
	shown, readErr := site.ftp.AnonymousOf(r.Context(), domain)
	if readErr != nil {
		fail(w, readErr)
		return
	}
	shown.Welcome = typed.Welcome
	if shown.CannotBeOn == "" {
		shown.IsOn, shown.Upload = typed.IsOn, typed.Upload
	}
	site.answerFTPRefusal(w, r, actor, domain, anonymousFTPTitle, anonymousFTPForm(domain.Name, shown), err)
}
