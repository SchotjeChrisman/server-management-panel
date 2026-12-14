package web

import (
	"net/http"
	"net/url"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/filerules"
	"serverpanel/internal/ftp"
	"serverpanel/internal/sites"
)

// This file holds FTP accounts of User level (103) for a finished domain of the account, with
// Create FTP account (104) and Modify FTP account (105), and the routes of Anonymous FTP
// settings (106). The FTP account named after the user belongs to no domain, so its 105 has an
// address of its own; the domain it was opened from, when there is one, is its way back.

var ftpAccountsPage = domainPage{name: "FTP accounts", segment: "ftp"}

const (
	createFTPAccountTitle = "Create FTP account"
	modifyFTPAccountTitle = "Modify FTP account"
	// mainFTPAccountPath is Modify FTP account for the account named after the user.
	mainFTPAccountPath = "/user/ftp/main"

	// fieldSignInName shows the sign-in name of the account that 105 changes.
	fieldSignInName  = "sign_in_name"
	oldOrNewPassword = "The old one or a new one."
)

func createFTPAccountPath(domain string) string {
	return ftpAccountsPage.path(domain) + "/create"
}

func ftpAccountPath(domain, local string) string {
	return ftpAccountsPage.path(domain) + "/accounts/" + local
}

func deleteFTPAccountsPath(domain string) string {
	return ftpAccountsPage.path(domain) + "/delete"
}

// mainFTPAccountPathFrom is Modify FTP account for the account named after the user, opened
// from a domain's FTP accounts, which is then its way back; "": from no domain.
func mainFTPAccountPathFrom(domain string) string {
	if domain == "" {
		return mainFTPAccountPath
	}
	return mainFTPAccountPath + "?" + url.Values{paramDomain: {domain}}.Encode()
}

// addFTPRoutes registers the pages.
//
//	GET       /user/domains/{domain}/ftp                   the FTP accounts of the domain
//	GET POST  /user/domains/{domain}/ftp/create            create one
//	GET POST  /user/domains/{domain}/ftp/accounts/{local}  modify one
//	POST      /user/domains/{domain}/ftp/delete            delete the ticked ones
//	GET POST  /user/domains/{domain}/ftp/anonymous         the domain's anonymous FTP
//	GET POST  /user/ftp/main                               the password of the one named after the user
func (site *site) addFTPRoutes(mux *http.ServeMux) {
	pages := domainPagesPath + ftpAccountsPage.segment
	mux.Handle("GET "+pages, site.atFinishedDomain(site.showFTPAccounts))
	mux.Handle("GET "+pages+"/create", site.atFinishedDomain(site.createFTPAccountForm))
	mux.Handle("POST "+pages+"/create", site.atFinishedDomain(site.createFTPAccount))
	mux.Handle("GET "+pages+"/accounts/{local}", site.atFinishedDomain(site.modifyFTPAccountForm))
	mux.Handle("POST "+pages+"/accounts/{local}", site.atFinishedDomain(site.modifyFTPAccount))
	mux.Handle("POST "+pages+"/delete", site.atFinishedDomain(site.deleteFTPAccounts))
	mux.Handle("GET "+pages+"/anonymous", site.atFinishedDomain(site.anonymousFTPForm))
	mux.Handle("POST "+pages+"/anonymous", site.atFinishedDomain(site.saveAnonymousFTP))
	mux.Handle("GET "+mainFTPAccountPath, site.at(accounts.LevelUser, site.mainFTPAccountForm))
	mux.Handle("POST "+mainFTPAccountPath, site.at(accounts.LevelUser, site.setMainFTPPassword))
}

// atFinishedDomain guards a route of FTP accounts, the mail or Deployments as atDomain does, and refuses a
// domain that is not finished.
func (site *site) atFinishedDomain(handler domainHandler) http.Handler {
	return site.atDomain(func(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
		if domain.NotFinished {
			refuse(w)
			return
		}
		handler(w, r, actor, domain)
	})
}

// What the Activity entries of the jobs are called, from the sign-in name or the domain.
func whatCreatesFTPAccount(name string) string  { return "Create FTP account " + name }
func whatModifiesFTPAccount(name string) string { return "Modify FTP account " + name }
func whatDeletesFTPAccounts(domain string) string {
	return "Delete FTP accounts of " + domain
}

func (site *site) showFTPAccounts(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	site.showFTPAccountsWith(w, r, actor, domain, http.StatusOK, nil, Alert{})
}

// showFTPAccountsWith shows the list. After a request that was refused or failed, ticked holds
// the rows that were ticked and message says what happened.
func (site *site) showFTPAccountsWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, status int, ticked []string, message Alert) {
	listed, err := site.ftp.Accounts(r.Context(), domain)
	if err != nil {
		fail(w, err)
		return
	}
	list := ftpAccountsList(domain.Name)
	shown := list.show(list.query(r), listed)
	table := Table{Label: ftpAccountsPage.name, Form: tickedRowsForm, Columns: shown.Columns}
	for _, account := range shown.Items {
		table.Rows = append(table.Rows, Row{
			Key: account.Local, Label: account.SignInName, CannotBeTicked: account.IsNamedAfterTheUser(),
			Ticked: slices.Contains(ticked, account.Local), Cells: list.cells(account),
		})
	}
	toolbar := Toolbar{
		Form: tickedRowsForm,
		Buttons: []ToolbarButton{
			{Label: createFTPAccountTitle, Path: createFTPAccountPath(domain.Name)},
			{Label: "Delete selected", PostsTo: deleteFTPAccountsPath(domain.Name)},
		},
		Links:  []Link{{Name: anonymousFTPTitle, Path: anonymousFTPPath(domain.Name)}},
		Paging: shown.Paging,
	}
	showInFrame(w, r, status, actor, accounts.LevelUser, "ticked-list", Page{
		Title:      ftpAccountsPage.name,
		Breadcrumb: domainBreadcrumb(domain.Name),
		Message:    message,
		Content: TickedList{
			Toolbar: toolbar, Table: table,
			Below: "The account named after the user always exists. Deleting an account leaves its folder unless the folder is empty.",
		},
	})
}

func ftpAccountsList(domain string) list[ftp.Account] {
	return list[ftp.Account]{
		Path:     ftpAccountsPage.path(domain),
		SearchIn: func(account ftp.Account) string { return account.SignInName },
		Columns: []listColumn[ftp.Account]{
			{Key: "account", Title: "Account", Cell: func(account ftp.Account) Cell { return Cell{Text: account.SignInName} }},
			{Key: "access", Title: "Access", Cell: func(account ftp.Account) Cell { return Cell{Status: accessLabel(account.Access)} }},
			{Key: "path", Title: "Server path", Cell: func(account ftp.Account) Cell { return Cell{Text: account.Folder} }},
			{Key: "password", Title: "Password", Cell: func(account ftp.Account) Cell {
				return Cell{Text: "change", Path: modifyPathOf(domain, account)}
			}},
		},
	}
}

// accessLabel is the label of an access: the account named after the user works in the whole
// home, and is drawn as User like an account with a folder of its own.
func accessLabel(access filerules.Access) Status {
	switch access {
	case filerules.AccessDomain:
		return DomainAccess
	case filerules.AccessFTP:
		return FTPAccess
	}
	return UserAccess
}

// modifyPathOf is where "change" of an FTP account of a domain's list leads.
func modifyPathOf(domain string, account ftp.Account) string {
	if account.IsNamedAfterTheUser() {
		return mainFTPAccountPathFrom(domain)
	}
	return ftpAccountPath(domain, account.Local)
}

// ftpFormBreadcrumb is the breadcrumb of 104 and 105: under the domain's FTP accounts, or under
// the level alone for the account named after the user opened from no domain.
func ftpFormBreadcrumb(domain string) []Link {
	if domain == "" {
		return []Link{UserLevel}
	}
	return domainBreadcrumb(domain, ftpAccountsPage.link(domain))
}

func (site *site) showFTPForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, domain, title string, form Form, message Alert) {
	showInFrame(w, r, status, actor, accounts.LevelUser, "one-form", Page{
		Title:      title,
		Breadcrumb: ftpFormBreadcrumb(domain),
		Message:    message,
		Content:    form,
	})
}

// answerFTPRefusal answers a change of an FTP account that was not made: a refusal and a
// failure show the form again, as it was sent, with the reason.
func (site *site) answerFTPRefusal(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, title string, form Form, err error) {
	why, isForPage := whyNotDone(w, actor, domain, err)
	if !isForPage {
		return
	}
	if why.fieldError != nil {
		form = form.withError(why.fieldError)
	}
	site.showFTPForm(w, r, actor, why.status, domain.Name, title, form, why.message)
}

func ftpPasswordField(help string) Field {
	return Field{Kind: Password, Name: ftp.FieldPassword, Label: "Password", Required: true, Autocomplete: "new-password", Help: help}
}

func signInNameField(name string) Field {
	return Field{Kind: Text, Name: fieldSignInName, Label: "FTP username", Value: name, Disabled: true}
}

// accessField is the choice of the folder a domain's FTP account works in. local names the
// folder of User when the account has one already.
func accessField(chosen, local string) Field {
	ownFolder := "Only a folder of its own in public_html, named as the FTP username."
	if local != "" {
		ownFolder = "Only a folder of its own, public_html/" + local + "."
	}
	return Field{Kind: Radios, Name: ftp.FieldAccess, Label: "Access", Value: chosen, Options: []Option{
		{Value: string(filerules.AccessDomain), Label: "Domain", Help: "The public_html, private_html, mail and backup folders of this domain."},
		{Value: string(filerules.AccessFTP), Label: "FTP", Help: "Only the public_ftp folder."},
		{Value: string(filerules.AccessUser), Label: "User", Help: ownFolder + " A subdomain with that name is the same folder."},
	}}
}

func (site *site) createFTPAccountForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	site.showFTPForm(w, r, actor, http.StatusOK, domain.Name, createFTPAccountTitle, newFTPAccountForm(domain.Name, nil), Alert{})
}

// newFTPAccountForm is the form of 104: empty with the first access chosen, or after a refused
// request what was typed, without the password.
func newFTPAccountForm(domain string, typed url.Values) Form {
	access := string(filerules.ChoosableAccesses[0])
	if typed != nil {
		access = typed.Get(ftp.FieldAccess)
	}
	return Form{
		Action: createFTPAccountPath(domain), Submit: "Create", CancelPath: ftpAccountsPage.path(domain),
		Fields: []Field{
			{Kind: Text, Name: ftp.FieldLocal, Label: "FTP username", Value: typed.Get(ftp.FieldLocal), After: "@" + domain, Required: true, Autocomplete: "off"},
			ftpPasswordField(""),
			accessField(access, ""),
		},
	}
}

func (site *site) createFTPAccount(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	typed := ftp.Typed{
		Local: r.PostFormValue(ftp.FieldLocal), Password: r.PostFormValue(ftp.FieldPassword), Access: r.PostFormValue(ftp.FieldAccess),
	}
	err := site.ftp.Create(r.Context(), actor, domain, typed, site.watchJobs(r, actor.Username, whatCreatesFTPAccount))
	if err == nil {
		sendOnWithNotice(w, r, ftpAccountsPage.path(domain.Name), noticeFTPAccountCreated)
		return
	}
	site.answerFTPRefusal(w, r, actor, domain, createFTPAccountTitle, newFTPAccountForm(domain.Name, r.PostForm), err)
}

func (site *site) modifyFTPAccountForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	account, err := site.ftp.Account(r.Context(), domain, r.PathValue("local"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	form := modifyFTPAccountForm(domain.Name, account, string(account.Access))
	site.showFTPForm(w, r, actor, http.StatusOK, domain.Name, modifyFTPAccountTitle, form, Alert{})
}

// modifyFTPAccountForm is the form of 105 for an FTP account of a domain with this access
// chosen. The password is typed every time.
func modifyFTPAccountForm(domain string, account ftp.Account, access string) Form {
	return Form{
		Action: ftpAccountPath(domain, account.Local), Submit: "Modify", CancelPath: ftpAccountsPage.path(domain),
		Fields: []Field{signInNameField(account.SignInName), ftpPasswordField(oldOrNewPassword), accessField(access, account.Local)},
	}
}

func (site *site) modifyFTPAccount(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	account, err := site.ftp.Account(r.Context(), domain, r.PathValue("local"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	typed := ftp.Typed{Password: r.PostFormValue(ftp.FieldPassword), Access: r.PostFormValue(ftp.FieldAccess)}
	err = site.ftp.Modify(r.Context(), actor, domain, account.Local, typed, site.watchJobs(r, actor.Username, whatModifiesFTPAccount))
	if err == nil {
		sendOnWithNotice(w, r, ftpAccountsPage.path(domain.Name), noticeFTPAccountModified)
		return
	}
	site.answerFTPRefusal(w, r, actor, domain, modifyFTPAccountTitle, modifyFTPAccountForm(domain.Name, account, typed.Access), err)
}

func (site *site) deleteFTPAccounts(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, ftpAccountsPage.path(domain.Name), http.StatusSeeOther)
		return
	}
	err := site.ftp.Delete(r.Context(), actor, domain, ticked, site.watchJobs(r, actor.Username, whatDeletesFTPAccounts))
	if err == nil {
		sendOnWithNotice(w, r, ftpAccountsPage.path(domain.Name), noticeFTPAccountsDeleted)
		return
	}
	why, isForPage := whyNotDone(w, actor, domain, err)
	if !isForPage {
		return
	}
	message := why.message
	if why.fieldError != nil {
		message = refusalMessage(why.fieldError)
	}
	site.showFTPAccountsWith(w, r, actor, domain, why.status, ticked, message)
}

// ftpWayBack returns the domain whose FTP accounts the page of the account named after the user
// leads back to: the chosen one, as the home page chooses it from the address or here from the
// form too, or none when that is not finished
// or the account has no domain. isOwn is false when the address names a domain of another
// account or the domains could not be read; the request is answered then.
func (site *site) ftpWayBack(w http.ResponseWriter, r *http.Request, actor accounts.Account) (domain sites.Domain, isOwn bool) {
	own, err := site.sites.Of(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return sites.Domain{}, false
	}
	asked := r.URL.Query()
	if r.Method == http.MethodPost {
		asked = r.PostForm
	}
	name, isOwn := chosenDomainIn(asked, own)
	if !isOwn {
		refuse(w)
		return sites.Domain{}, false
	}
	chosen := domainNamed(own, name)
	if chosen.NotFinished {
		return sites.Domain{Username: actor.Username}, true
	}
	return sites.Domain{Name: chosen.Name, Username: actor.Username}, true
}

func (site *site) mainFTPAccountForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	wayBack, isOwn := site.ftpWayBack(w, r, actor)
	if isOwn {
		site.showFTPForm(w, r, actor, http.StatusOK, wayBack.Name, modifyFTPAccountTitle, mainFTPAccountForm(wayBack.Name, actor.Username), Alert{})
	}
}

// mainFTPAccountForm is the form of 105 for the account named after the user: its password
// alone, since its folder is the whole home.
func mainFTPAccountForm(domain, username string) Form {
	form := Form{
		Action: mainFTPAccountPath, Submit: "Modify", CancelPath: wayBackPath(domain),
		Fields: []Field{signInNameField(username), ftpPasswordField(oldOrNewPassword)},
	}
	if domain != "" {
		form.Hidden = []HiddenField{{Name: paramDomain, Value: domain}}
	}
	return form
}

// wayBackPath is the domain's FTP accounts, or the home page when there is no domain.
func wayBackPath(domain string) string {
	if domain == "" {
		return UserLevel.Path
	}
	return ftpAccountsPage.path(domain)
}

func (site *site) setMainFTPPassword(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	wayBack, isOwn := site.ftpWayBack(w, r, actor)
	if !isOwn {
		return
	}
	err := site.ftp.SetMainPassword(r.Context(), actor, r.PostFormValue(ftp.FieldPassword), site.watchJobs(r, actor.Username, whatModifiesFTPAccount))
	if err == nil {
		sendOnWithNotice(w, r, wayBackPath(wayBack.Name), noticeFTPAccountModified)
		return
	}
	site.answerFTPRefusal(w, r, actor, wayBack, modifyFTPAccountTitle, mainFTPAccountForm(wayBack.Name, actor.Username), err)
}
