package web

import (
	"errors"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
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
	mux.Handle("POST /sign-out", site.through(accounts.LevelUser, site.signOut))
	mux.Handle("POST "+appearancePath, site.through(accounts.LevelUser, site.turnAppearance))
	mux.HandleFunc("GET /signed-out", site.signedOut)
	site.addLostPasswordRoutes(mux)
}

func (site *site) sendToHighestLevel(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	highest := accounts.Levels(actor.Role)[0]
	http.Redirect(w, r, levelLink(highest).Path, http.StatusSeeOther)
}

func (site *site) firstRunForm(w http.ResponseWriter, r *http.Request) {
	firstRun, isOpen := site.openFirstRun(w, r)
	if !isOpen {
		return
	}
	showPage(w, http.StatusOK, "first-run", FirstRun{SetupCodePath: firstRun.SetupCodePath})
}

// openFirstRun returns first run while the first admin is still to be created, and says whether
// it is. Once an account exists it answers the request itself: first run is not there any more.
func (site *site) openFirstRun(w http.ResponseWriter, r *http.Request) (api.FirstRun, bool) {
	var firstRun api.FirstRun
	if err := site.callAPI(r, http.MethodGet, "/api/v1/first-run", nil, &firstRun); err != nil {
		fail(w, err)
		return firstRun, false
	}
	if !firstRun.IsOpen {
		http.NotFound(w, r)
	}
	return firstRun, firstRun.IsOpen
}

func (site *site) createFirstAdmin(w http.ResponseWriter, r *http.Request) {
	firstRun, isOpen := site.openFirstRun(w, r)
	if !isOpen {
		return
	}
	page := FirstRun{
		SetupCodePath: firstRun.SetupCodePath,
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
	form := api.FirstAdmin{Username: page.Username, Email: page.Email, Password: password, SetupCode: page.SetupCode}
	err := site.callAPI(r, http.MethodPost, "/api/v1/first-run", form, nil)
	if isAPIError(err, api.CodeFirstRunOver) {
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
	canRecover, err := site.canRecoverPassword(r)
	if err != nil {
		fail(w, err)
		return
	}
	showPage(w, http.StatusOK, "sign-in", SignIn{CanRecoverPassword: canRecover, Notice: noticeOf(r)})
}

// canRecoverPassword says whether Automatic lost password recovery is on.
func (site *site) canRecoverPassword(r *http.Request) (bool, error) {
	var recovery api.PasswordRecovery
	err := site.callAPI(r, http.MethodGet, "/api/v1/password-resets", nil, &recovery)
	return recovery.IsOn, err
}

func (site *site) signIn(w http.ResponseWriter, r *http.Request) {
	canRecover, err := site.canRecoverPassword(r)
	if err != nil {
		fail(w, err)
		return
	}
	page := SignIn{
		Username: r.PostFormValue(accounts.FieldUsername), KeepSignedIn: r.PostForm.Has(fieldKeepSignedIn),
		CanRecoverPassword: canRecover,
	}
	form := api.SignInForm{
		Username: page.Username, Password: r.PostFormValue(accounts.FieldPassword), KeepSignedIn: page.KeepSignedIn,
		DeviceToken: cookieValue(r, deviceCookieName),
	}
	var signedIn api.SignedIn
	err = site.callAPI(r, http.MethodPost, "/api/v1/sessions", form, &signedIn)
	var refused *apiError
	switch {
	case errors.As(err, &refused) && (refused.answer.Code == api.CodeWrongNameOrPassword || refused.answer.Code == api.CodeAddressBlocked):
		page.Error = refused.answer.Error
		showPage(w, statusOfSignIn(refused), "sign-in", page)
	case err != nil:
		fail(w, err)
	case signedIn.SecondStepToken != "":
		// The right password made no session yet: the account asks for a second step.
		setCookie(w, signInCookieName, signedIn.SecondStepToken, signin.PendingSignInLasts)
		http.Redirect(w, r, signInCodePath, http.StatusSeeOther)
	default:
		letIn(w, r, signedIn)
	}
}

// statusOfSignIn is the status of a sign-in form shown again: 429 while a brake holds, and that
// of a form shown again with what was wrong otherwise.
func statusOfSignIn(refused *apiError) int {
	if refused.status == http.StatusTooManyRequests {
		return http.StatusTooManyRequests
	}
	return statusRefusedForm
}

// letIn hands the browser the cookies of a session the account itself has just begun and sends
// it into the panel.
func letIn(w http.ResponseWriter, r *http.Request, signedIn api.SignedIn) {
	setSessionCookie(w, signedIn.Token, signedIn.KeepSignedIn)
	if signedIn.NewDeviceToken != "" {
		setCookie(w, deviceCookieName, signedIn.NewDeviceToken, signin.DeviceRemembered)
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (site *site) signOut(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	if err := site.callAPI(r, http.MethodDelete, "/api/v1/session", nil, nil); err != nil {
		fail(w, err)
		return
	}
	clearSessionCookie(w)
	http.Redirect(w, r, "/signed-out", http.StatusSeeOther)
}

func (site *site) signedOut(w http.ResponseWriter, r *http.Request) {
	showPage(w, http.StatusOK, "signed-out", nil)
}
