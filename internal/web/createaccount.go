package web

import (
	"context"
	"net/http"

	"serverpanel/internal/accounts"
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
		packages, err := pages.site.accounts.Packages(r.Context(), actor, accounts.PackageKindFor(pages.role))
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
func packageField(label, chosen string, packages []accounts.Package) Field {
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
	created, made, err := pages.createChecked(r.Context(), actor, typed, typedDomain)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showCreateForm(w, r, actor, statusRefusedForm, typed, typedDomain, wantsMail, fieldError)
		}
		return
	}
	noteActivity(r, "Create "+string(created.Role)+" "+created.Username, created.Username)
	if made.hasAddress {
		made = pages.addFirstDomain(r, created, made)
	}
	welcomed := pages.welcome(r, actor, created, made, wantsMail)
	if pages.createIsUnderList {
		sendOnWithNotice(w, r, pages.list.Path, welcomed.notice())
		return
	}
	pages.showCreated(w, r, actor, created, made, welcomed)
}

// createChecked creates the account after the whole form is checked: where the form also makes
// a domain, the domain and the address are checked before anything is made, so a refused domain
// shows the form again and leaves no account behind, and the new account then gets its address.
// The IP manager holds the address from its check until then: one that an admin took back
// meanwhile would leave the account without an address.
func (pages accountPages) createChecked(ctx context.Context, actor accounts.Account, typed accounts.NewAccount, typedDomain firstDomain) (accounts.Account, madeWithAccount, error) {
	if !pages.hasFirstDomain() {
		created, err := pages.createWithRole(ctx, actor, typed)
		return created, madeWithAccount{}, err
	}
	release := pages.site.ips.HoldForNewAccount()
	defer release()
	if err := pages.checkFirstDomain(ctx, actor, typed, typedDomain); err != nil {
		return accounts.Account{}, madeWithAccount{}, err
	}
	created, err := pages.createWithRole(ctx, actor, typed)
	if err != nil {
		return accounts.Account{}, madeWithAccount{}, err
	}
	return created, pages.giveFirstAddress(ctx, actor, created, typedDomain), nil
}

// createWithRole calls the create method for the role of these pages. The role is the one the
// route was registered with and the creator is the session's account; no form field is read for either.
func (pages accountPages) createWithRole(ctx context.Context, actor accounts.Account, typed accounts.NewAccount) (accounts.Account, error) {
	switch pages.role {
	case accounts.RoleAdmin:
		return pages.site.accounts.CreateAdmin(ctx, actor, typed)
	case accounts.RoleReseller:
		return pages.site.accounts.CreateReseller(ctx, actor, typed)
	}
	return pages.site.accounts.CreateUser(ctx, actor, typed)
}

// Created is the data of the page "account-created": what creating the account did, and the
// form for a first comment on it.
type Created struct {
	Warnings []Alert // what did not work although the account exists
	Steps    []string
	Comments Form
}

// showCreated answers a create form with what was done. The page has no address of its own.
// made is what the account got beside itself, and welcomed what became of the welcome message.
func (pages accountPages) showCreated(w http.ResponseWriter, r *http.Request, actor accounts.Account, created accounts.Account, made madeWithAccount, welcomed welcomeOutcome) {
	steps := []string{
		"System user " + created.Username + " created",
		"Home folder /home/" + created.Username + " created",
	}
	steps = append(steps, made.steps...)
	steps = append(steps, "Package "+created.PackageName+" given")
	warnings := made.warnings
	if welcomed.wasStored {
		steps = append(steps, "Welcome message put into the Message system of "+created.Username)
	} else {
		warnings = append(warnings, Alert{Kind: Warning, Title: "The welcome message was not stored", Text: welcomeNotStored})
	}
	switch {
	case welcomed.wasMailed:
		steps = append(steps, "Welcome message handed to the mail server for "+created.Email)
	case welcomed.wantedMail:
		warnings = append(warnings, Alert{Kind: Warning, Title: "The welcome message was not sent by e-mail", Text: welcomed.notMailedText()})
	}
	showInFrame(w, r, http.StatusOK, actor, pages.level, "account-created", Page{
		Title:      pages.noun + " " + created.Username + " created",
		Breadcrumb: []Link{pages.home(), pages.create},
		Content:    Created{Warnings: warnings, Steps: steps, Comments: pages.commentsForm(created.Username, "")},
	})
}
