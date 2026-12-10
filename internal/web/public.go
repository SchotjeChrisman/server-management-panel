package web

import (
	"errors"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/signin"
)

// addPublicRoutes registers the pages without a level: the way into the panel and out of it.
func (site *site) addPublicRoutes(mux *http.ServeMux) {
	// "/{$}" is the address "/" alone; a bare "/" would take every address no other route has.
	// Every account has User level, so this is "any session".
	mux.Handle("GET /{$}", site.at(accounts.LevelUser, site.sendToHighestLevel))
	mux.HandleFunc("GET /first-run", site.firstRunForm)
	mux.HandleFunc("POST /first-run", site.createFirstAdmin)
	mux.HandleFunc("GET /sign-in", site.signInForm)
	mux.HandleFunc("POST /sign-in", site.signIn)
	mux.Handle("POST /sign-out", site.at(accounts.LevelUser, site.signOut))
	mux.HandleFunc("GET /signed-out", site.signedOut)
}

func (site *site) sendToHighestLevel(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	highest := accounts.Levels(actor.Role)[0]
	http.Redirect(w, r, levelLink(highest).Path, http.StatusSeeOther)
}

func (site *site) firstRunForm(w http.ResponseWriter, r *http.Request) {
	if !site.firstRunIsOpen(w, r) {
		return
	}
	showPage(w, http.StatusOK, "first-run", FirstRun{SetupCodePath: site.setupCodePath})
}

// firstRunIsOpen says whether the first admin is still to be created. Once an account exists it
// answers the request itself: first run is not there any more.
func (site *site) firstRunIsOpen(w http.ResponseWriter, r *http.Request) bool {
	isOpen, err := site.firstRun.IsOpen(r.Context())
	if err != nil {
		fail(w, err)
		return false
	}
	if !isOpen {
		http.NotFound(w, r)
	}
	return isOpen
}

func (site *site) createFirstAdmin(w http.ResponseWriter, r *http.Request) {
	if !site.firstRunIsOpen(w, r) {
		return
	}
	page := FirstRun{
		SetupCodePath: site.setupCodePath,
		Username:      r.PostFormValue(accounts.FieldUsername),
		Email:         r.PostFormValue(accounts.FieldEmail),
		SetupCode:     r.PostFormValue(signin.FieldSetupCode),
	}
	password := r.PostFormValue(accounts.FieldPassword)
	if r.PostFormValue(fieldPasswordRepeat) != password {
		page.PasswordRepeatError = "The two passwords are not the same."
		showPage(w, statusRefusedForm, "first-run", page)
		return
	}
	form := accounts.NewAccount{Username: page.Username, Email: page.Email, Password: password}
	_, err := site.firstRun.CreateFirstAdmin(r.Context(), page.SetupCode, form)
	if errors.Is(err, accounts.ErrAccountsExist) {
		// Someone else finished first run between the check above and this one.
		http.NotFound(w, r)
		return
	}
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			showPage(w, statusRefusedForm, "first-run", page.withError(fieldError))
		}
		return
	}
	http.Redirect(w, r, "/sign-in", http.StatusSeeOther)
}

// withError returns the page with the error under the field it names, or above the fields.
func (page FirstRun) withError(fieldError *accounts.FieldError) FirstRun {
	switch fieldError.Field {
	case accounts.FieldUsername:
		page.UsernameError = fieldError.Message
	case accounts.FieldEmail:
		page.EmailError = fieldError.Message
	case accounts.FieldPassword:
		page.PasswordError = fieldError.Message
	case signin.FieldSetupCode:
		page.SetupCodeError = fieldError.Message
	default:
		page.Error = fieldError.Message
	}
	return page
}

func (site *site) signInForm(w http.ResponseWriter, r *http.Request) {
	showPage(w, http.StatusOK, "sign-in", SignIn{})
}

func (site *site) signIn(w http.ResponseWriter, r *http.Request) {
	username := r.PostFormValue(accounts.FieldUsername)
	// RemoteAddr is the address the connection comes from; forwarding headers are not looked at.
	token, err := site.sessions.SignIn(r.Context(), username, r.PostFormValue(accounts.FieldPassword), r.RemoteAddr)
	switch {
	case errors.Is(err, signin.ErrWrongNameOrPassword):
		showPage(w, statusRefusedForm, "sign-in", SignIn{Username: username, Error: "Wrong username or password."})
	case errors.Is(err, signin.ErrBlocked):
		const message = "Too many failed sign-ins from this address. Try again in an hour."
		showPage(w, http.StatusTooManyRequests, "sign-in", SignIn{Username: username, Error: message})
	case err != nil:
		fail(w, err)
	default:
		setSessionCookie(w, token)
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}

func (site *site) signOut(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	if err := site.sessions.SignOut(r.Context(), sessionToken(r)); err != nil {
		fail(w, err)
		return
	}
	clearSessionCookie(w)
	http.Redirect(w, r, "/signed-out", http.StatusSeeOther)
}

func (site *site) signedOut(w http.ResponseWriter, r *http.Request) {
	showPage(w, http.StatusOK, "signed-out", nil)
}
