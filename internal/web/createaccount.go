package web

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
)

// fieldSendEmail is the tick "Send e-mail notification" of the create form.
const fieldSendEmail = "send_email"

func (pages accountPages) createForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pages.showCreateForm(w, r, actor, http.StatusOK, accounts.NewAccount{}, firstDomain{}, true, nil)
}

// showCreateForm shows the create form. After a refused request, typed and typedDomain hold
// what was typed, wantsMail the tick, and fieldError what was wrong with it.
func (pages accountPages) showCreateForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, typed accounts.NewAccount, typedDomain firstDomain, wantsMail bool, fieldError *accounts.FieldError) {
	form := Form{
		Action:  pages.create.Path,
		Columns: 2,
		Submit:  "Submit",
		Fields: []Field{
			// Autocomplete is off so that a browser does not fill in the name of whoever is signed in.
			{Kind: Text, Name: accounts.FieldUsername, Label: "Username", Value: typed.Username, Required: true, Help: usernameHelp, Autocomplete: "off"},
			{Kind: Text, Name: accounts.FieldEmail, Label: "E-mail", Value: typed.Email, Required: true, Autocomplete: "off"},
			{Kind: Password, Name: accounts.FieldPassword, Label: "Password", Required: true, Wide: true, Help: passwordHelp, Autocomplete: "new-password"},
		},
		Links: []Link{pages.welcomePage()},
	}
	// An admin has no package and no domain of the form; a reseller or a user is given one of
	// the creator's own packages, a first domain and an address.
	if pages.hasFirstDomain() {
		packages, err := pages.packagesToGive(r)
		if err != nil {
			fail(w, err)
			return
		}
		address, err := pages.addressField(r, actor, typedDomain.Address)
		if err != nil {
			fail(w, err)
			return
		}
		form.Fields = append(form.Fields, domainField(typedDomain.Domain), packageField("Package", typed.PackageName, packages), address)
	}
	form.Fields = append(form.Fields, Field{
		Kind: Checkbox, Name: fieldSendEmail, Label: "Send e-mail notification", Checked: wantsMail, Help: welcomeMailHelp(pages.role),
	})
	if fieldError != nil {
		form = form.withError(fieldError)
	}
	showInFrame(w, r, status, actor, pages.level, "one-form", Page{
		Title:       pages.create.Name,
		Description: pages.createDescription,
		Breadcrumb:  pages.aboveCreateForm(),
		Content:     form,
	})
}

// welcomeMailHelp is the help under the tick "Send e-mail notification", as drawn for each role.
func welcomeMailHelp(role accounts.Role) string {
	switch role {
	case accounts.RoleAdmin:
		return "Sends the account details to the new admin."
	case accounts.RoleReseller:
		return "Sends the account details to the reseller."
	}
	return "Sends the account details to the customer."
}

// aboveCreateForm is the breadcrumb of the create form.
func (pages accountPages) aboveCreateForm() []Link {
	if pages.createIsUnderList {
		return []Link{pages.home(), pages.list}
	}
	return []Link{pages.home()}
}

// packageField is the choice among the packages the signed-in account may give. chosen is the
// package to show as chosen; the field starts on its first line when there is none of that name.
func packageField(label, chosen string, packages []api.Package) Field {
	options := []Option{{Value: "", Label: "Choose a package"}}
	for _, pkg := range packages {
		options = append(options, Option{Value: pkg.Name, Label: pkg.Name})
	}
	return Field{Kind: Select, Name: accounts.FieldPackage, Label: label, Value: chosen, Options: options, Required: true}
}

func (pages accountPages) createAccount(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := accounts.NewAccount{
		Username:    r.PostFormValue(accounts.FieldUsername),
		Email:       r.PostFormValue(accounts.FieldEmail),
		Password:    r.PostFormValue(accounts.FieldPassword),
		PackageName: r.PostFormValue(accounts.FieldPackage),
	}
	typedDomain := pages.typedFirstDomain(r)
	wantsMail := r.PostForm.Has(fieldSendEmail)
	var created api.CreatedAccount
	err := pages.site.callAPI(r, http.MethodPost, pages.apiPath(), pages.newAccountBody(typed, typedDomain, wantsMail), &created)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showCreateForm(w, r, actor, statusRefusedForm, typed, typedDomain, wantsMail, fieldError)
		}
		return
	}
	if pages.createIsUnderList {
		sendOnWithNotice(w, r, pages.list.Path, createdNotice(created, wantsMail))
		return
	}
	pages.showCreated(w, r, actor, created)
}

// newAccountBody is the body the API creates an account of these pages' role from. The role is the
// one the route was registered with and the creator is the session's account; no form field is
// read for either.
func (pages accountPages) newAccountBody(typed accounts.NewAccount, typedDomain firstDomain, wantsMail bool) any {
	switch pages.role {
	case accounts.RoleAdmin:
		return api.NewAdmin{Username: typed.Username, Email: typed.Email, Password: typed.Password, SendEmail: wantsMail}
	case accounts.RoleReseller:
		return api.NewReseller{
			Username: typed.Username, Email: typed.Email, Password: typed.Password, Package: typed.PackageName,
			Domain: typedDomain.Domain, DomainIP: typedDomain.Address, SendEmail: wantsMail,
		}
	}
	return api.NewUser{
		Username: typed.Username, Email: typed.Email, Password: typed.Password, Package: typed.PackageName,
		Domain: typedDomain.Domain, IP: typedDomain.Address, SendEmail: wantsMail,
	}
}

// createdNotice is the notice of a create form that leads back to its list.
func createdNotice(created api.CreatedAccount, wantedMail bool) string {
	switch {
	case !created.WelcomeStored:
		return noticeAccountCreatedUnwelcomed
	case wantedMail && !created.WelcomeMailed:
		return noticeAccountCreatedUnmailed
	}
	return noticeAccountCreated
}

// Created is the data of the page "account-created": what creating the account did, and the
// form for a first comment on it.
type Created struct {
	Warnings []Alert // what did not work although the account exists
	Steps    []string
	Comments Form
}

// showCreated answers a create form with what the API did. The page has no address of its own.
func (pages accountPages) showCreated(w http.ResponseWriter, r *http.Request, actor accounts.Account, created api.CreatedAccount) {
	var warnings []Alert
	for _, warning := range created.Warnings {
		warnings = append(warnings, Alert{Kind: Warning, Title: warning.Title, Text: warning.Text})
	}
	username := created.Account.Username
	showInFrame(w, r, http.StatusOK, actor, pages.level, "account-created", Page{
		Title:      pages.noun + " " + username + " created",
		Breadcrumb: []Link{pages.home(), pages.create},
		Content:    Created{Warnings: warnings, Steps: created.Steps, Comments: pages.commentsForm(username, "")},
	})
}
