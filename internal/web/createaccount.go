package web

import (
	"context"
	"net/http"

	"serverpanel/internal/accounts"
)

func (pages accountPages) createForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pages.showCreateForm(w, r, actor, http.StatusOK, accounts.NewAccount{}, nil)
}

// showCreateForm shows the create form. After a refused request, typed holds what was typed
// and fieldError what was wrong with it.
func (pages accountPages) showCreateForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, typed accounts.NewAccount, fieldError *accounts.FieldError) {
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
	// An admin has no package; a reseller or a user is given one of the creator's own.
	if kind := accounts.PackageKindFor(pages.role); kind != "" {
		packages, err := pages.site.accounts.Packages(r.Context(), actor, kind)
		if err != nil {
			fail(w, err)
			return
		}
		form.Fields = append(form.Fields, packageField("Package", typed.PackageName, packages))
	}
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
	created, err := pages.createWithRole(r.Context(), actor, typed)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showCreateForm(w, r, actor, statusRefusedForm, typed, fieldError)
		}
		return
	}
	noteActivity(r, "Create "+string(created.Role)+" "+created.Username, created.Username)
	wasWelcomed := pages.welcome(r, actor, created)
	if pages.createIsUnderList {
		notice := noticeAccountCreated
		if !wasWelcomed {
			notice = noticeAccountCreatedUnwelcomed
		}
		sendOnWithNotice(w, r, pages.list.Path, notice)
		return
	}
	pages.showCreated(w, r, actor, created, wasWelcomed)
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
	Warning  Alert // what did not work although the account exists; no Title: nothing
	Steps    []string
	Comments Form
}

// showCreated answers a create form with what was done. The page has no address of its own.
// wasWelcomed says whether the welcome message reached the new account's Message system.
func (pages accountPages) showCreated(w http.ResponseWriter, r *http.Request, actor accounts.Account, created accounts.Account, wasWelcomed bool) {
	content := Created{
		Steps: []string{
			"System user " + created.Username + " created",
			"Home folder /home/" + created.Username + " created",
			"Package " + created.PackageName + " given",
		},
		Comments: pages.commentsForm(created.Username, ""),
	}
	if wasWelcomed {
		content.Steps = append(content.Steps, "Welcome message put into the Message system of "+created.Username)
	} else {
		content.Warning = Alert{Kind: Warning, Title: "The welcome message was not stored", Text: welcomeNotStored}
	}
	showInFrame(w, r, http.StatusOK, actor, pages.level, "account-created", Page{
		Title:      pages.noun + " " + created.Username + " created",
		Breadcrumb: []Link{pages.home(), pages.create},
		Content:    content,
	})
}
