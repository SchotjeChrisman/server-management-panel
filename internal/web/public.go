package web

import (
	"errors"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/settings"
	"serverpanel/internal/signin"
)

const (
	signInPath             = "/sign-in"
	signInCodePath         = "/sign-in/code"
	signInRecoveryCodePath = "/sign-in/recovery-code"
)

// addPublicRoutes registers the pages without a level: the way into the panel and out of it.
func (site *site) addPublicRoutes(mux *http.ServeMux) {
	// "/{$}" is the address "/" alone; a bare "/" would take every address no other route has.
	// Every account has User level, so this is "any session".
	mux.Handle("GET /{$}", site.at(accounts.LevelUser, site.sendToHighestLevel))
	mux.HandleFunc("GET /first-run", site.firstRunForm)
	mux.HandleFunc("POST /first-run", site.createFirstAdmin)
	mux.HandleFunc("GET "+signInPath, site.signInForm)
	mux.HandleFunc("POST "+signInPath, site.signIn)
	mux.HandleFunc("GET "+signInCodePath, site.codeForm)
	mux.HandleFunc("POST "+signInCodePath, site.enterCode)
	mux.HandleFunc("GET "+signInRecoveryCodePath, site.recoveryCodeForm)
	mux.HandleFunc("POST "+signInRecoveryCodePath, site.enterRecoveryCode)
	mux.Handle("POST /sign-out", site.at(accounts.LevelUser, site.signOut))
	mux.Handle("POST "+appearancePath, site.at(accounts.LevelUser, site.turnAppearance))
	mux.HandleFunc("GET /signed-out", site.signedOut)
	site.addLostPasswordRoutes(mux)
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
	started := site.now()
	created, err := site.firstRun.CreateFirstAdmin(r.Context(), page.SetupCode, form)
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
	// Nobody is signed in at first run: the admin that now exists is who started it.
	site.recordActivity(r.Context(), activity.Entry{
		What: "Create admin " + created.Username, For: created.Username, StartedBy: created.Username,
		Started: started, Took: site.took(started), Result: activity.Done,
	})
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
	showPage(w, http.StatusOK, "sign-in", SignIn{CanRecoverPassword: site.lostPassword.IsOn(), Notice: noticeOf(r)})
}

// What the sign-in pages say when a brake holds.
const (
	blockedAddressMessage = "Too many failed sign-ins from this address. Try again in an hour."
	blockedAccountMessage = "Too many wrong codes or passwords for this account. Try again in an hour."
)

func (site *site) signIn(w http.ResponseWriter, r *http.Request) {
	page := SignIn{
		Username: r.PostFormValue(accounts.FieldUsername), KeepSignedIn: r.PostForm.Has(fieldKeepSignedIn),
		CanRecoverPassword: site.lostPassword.IsOn(),
	}
	signedIn, pendingToken, err := site.sessions.SignIn(r.Context(), page.Username, r.PostFormValue(accounts.FieldPassword), page.KeepSignedIn, browserOf(r))
	switch {
	case errors.Is(err, signin.ErrWrongNameOrPassword):
		page.Error = "Wrong username or password."
		showPage(w, statusRefusedForm, "sign-in", page)
	case errors.Is(err, signin.ErrBlocked):
		page.Error = blockedAddressMessage
		showPage(w, http.StatusTooManyRequests, "sign-in", page)
	case err != nil:
		fail(w, err)
	case pendingToken != "":
		// The right password made no session yet: the account asks for a second step.
		setCookie(w, signInCookieName, pendingToken, signin.PendingSignInLasts)
		http.Redirect(w, r, signInCodePath, http.StatusSeeOther)
	default:
		site.letIn(w, r, signedIn)
	}
}

// letIn hands the browser the cookies of a session the account itself has just begun and sends
// it into the panel.
func (site *site) letIn(w http.ResponseWriter, r *http.Request, signedIn signin.SignedIn) {
	if err := site.noteHostnameReached(r, signedIn.Account); err != nil {
		fail(w, err)
		return
	}
	if signedIn.IsFromNewDevice && signedIn.Account.Role == accounts.RoleAdmin {
		site.notifications.SignedInFromNewDevice(signedIn.Account.Username, r.RemoteAddr)
	}
	setSessionCookie(w, signedIn)
	if signedIn.NewDeviceToken != "" {
		setCookie(w, deviceCookieName, signedIn.NewDeviceToken, signin.DeviceRemembered)
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// noteHostnameReached tells the settings under which name an admin has just signed in. After the
// hostname was changed on the page, that is the proof that the new name reaches the panel; until
// then the previous name keeps answering, so a wrong name shuts no admin out.
func (site *site) noteHostnameReached(r *http.Request, account accounts.Account) error {
	if account.Role != accounts.RoleAdmin {
		return nil
	}
	return site.settings.HostnameReached(r.Context(), settings.NameAsked(r.Host))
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
