package web

import (
	"errors"
	"html/template"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/signin"
	"serverpanel/internal/totp"
)

// This file holds the two-step page behind the Change button of Password and sign-in: setting
// two-step sign-in up, turning it off and making new recovery codes.

const (
	twoStepPath          = "/user/two-step"
	startTwoStepPath     = twoStepPath + "/start"
	turnOffTwoStepPath   = twoStepPath + "/off"
	newRecoveryCodesPath = twoStepPath + "/recovery-codes"
	twoStepTitle         = "Two-step sign-in"
	authenticatorIssuer  = "Server Panel"
)

func (site *site) addTwoStepRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+twoStepPath, site.asItself(site.twoStepForm))
	mux.Handle("POST "+twoStepPath, site.asItself(site.turnOnTwoStep))
	mux.Handle("POST "+startTwoStepPath, site.asItself(site.startTwoStep))
	mux.Handle("POST "+turnOffTwoStepPath, site.asItself(site.turnOffTwoStep))
	mux.Handle("POST "+newRecoveryCodesPath, site.asItself(site.newRecoveryCodes))
}

// TwoStepPage is the data of the page "user-two-step". It shows one of four things: recovery
// codes that were just made, the form of an account that has two-step sign-in on, the key of a
// setup that was started with the form that finishes it, or the button that starts one.
type TwoStepPage struct {
	RecoveryCodes []string // shown once, right after they were made
	DonePath      string   // where the button under the codes leads

	IsOn bool
	Form Form // on: new recovery codes or turn off; setting up: turn on

	Key  string       // the key being set up, as it is typed into an authenticator app
	Link template.URL // the same key as a link an authenticator app opens

	StartPath string // where "Set up" posts
}

func codeField(help string) Field {
	return Field{Kind: Text, Name: signin.FieldCode, Label: "Code", Required: true, Help: help, Autocomplete: "one-time-code"}
}

func (site *site) twoStepForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showTwoStep(w, r, actor, http.StatusOK, nil)
}

// showTwoStep shows the two-step page as the account stands now. After a refused form, refusal
// says what was wrong with it.
func (site *site) showTwoStep(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, refusal *accounts.FieldError) {
	state, err := site.sessions.TwoStep(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	page := TwoStepPage{IsOn: state.IsOn, StartPath: startTwoStepPath}
	switch {
	case state.IsOn:
		page.Form = Form{
			Action:       newRecoveryCodesPath,
			Submit:       "Make new recovery codes",
			OtherSubmits: []Link{{Name: "Turn off two-step sign-in", Path: turnOffTwoStepPath}},
			CancelPath:   passwordPath,
			Fields: []Field{
				currentPasswordField(),
				codeField("The 6-digit code your authenticator app shows. To turn two-step sign-in off, an unused recovery code works as well."),
			},
		}
	case state.KeyBeingSetUp != nil:
		page.Key = totp.EncodeKey(state.KeyBeingSetUp)
		// html/template writes "#ZgotmplZ" for an address of a scheme it does not know. This one
		// is safe to write out: it is made of the key the panel made and the session's username,
		// which hold ASCII letters and digits only.
		page.Link = template.URL(totp.Link(authenticatorIssuer, actor.Username, state.KeyBeingSetUp))
		page.Form = Form{
			Action:     twoStepPath,
			Submit:     "Turn on",
			CancelPath: passwordPath,
			Fields:     []Field{currentPasswordField(), codeField("The 6-digit code your authenticator app shows for this key.")},
		}
	}
	if refusal != nil {
		page.Form = page.Form.withError(refusal)
	}
	site.showTwoStepPage(w, r, actor, status, page)
}

func (site *site) showTwoStepPage(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, page TwoStepPage) {
	showInFrame(w, r, status, actor, accounts.LevelUser, "user-two-step", Page{
		Title:      twoStepTitle,
		Breadcrumb: []Link{UserLevel, {Name: "Password and sign-in", Path: passwordPath}},
		Content:    page,
	})
}

func (site *site) startTwoStep(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	if err := site.sessions.StartTwoStep(r.Context(), actor.Username); err != nil {
		fail(w, err)
		return
	}
	http.Redirect(w, r, twoStepPath, http.StatusSeeOther)
}

func (site *site) turnOnTwoStep(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	recoveryCodes, err := site.sessions.TurnOnTwoStep(r.Context(), actor.Username, sessionToken(r),
		r.PostFormValue(accounts.FieldCurrentPassword), r.PostFormValue(signin.FieldCode))
	site.showRecoveryCodes(w, r, actor, recoveryCodes, err)
}

func (site *site) newRecoveryCodes(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	recoveryCodes, err := site.sessions.NewRecoveryCodes(r.Context(), actor.Username,
		r.PostFormValue(accounts.FieldCurrentPassword), r.PostFormValue(signin.FieldCode))
	site.showRecoveryCodes(w, r, actor, recoveryCodes, err)
}

// showRecoveryCodes answers a form that makes recovery codes: with the codes, which are shown
// this once and have no address of their own, or with the form again.
func (site *site) showRecoveryCodes(w http.ResponseWriter, r *http.Request, actor accounts.Account, recoveryCodes []string, err error) {
	if site.refusedTwoStepForm(w, r, actor, err) {
		return
	}
	site.showTwoStepPage(w, r, actor, http.StatusOK, TwoStepPage{RecoveryCodes: recoveryCodes, DonePath: passwordPath})
}

func (site *site) turnOffTwoStep(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	err := site.sessions.TurnOffTwoStep(r.Context(), actor.Username,
		r.PostFormValue(accounts.FieldCurrentPassword), r.PostFormValue(signin.FieldCode))
	if site.refusedTwoStepForm(w, r, actor, err) {
		return
	}
	sendOnWithNotice(w, r, passwordPath, noticeTwoStepOff)
}

// refusedTwoStepForm says whether a form of the two-step page was not carried out, and answers
// the request when it was not: with the page again and what was wrong, or as a failure.
func (site *site) refusedTwoStepForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, signin.ErrAccountBlocked) {
		site.showTwoStep(w, r, actor, http.StatusTooManyRequests, &accounts.FieldError{Message: blockedAccountMessage})
		return true
	}
	if fieldError := errorForForm(w, err); fieldError != nil {
		site.showTwoStep(w, r, actor, statusRefusedForm, fieldError)
	}
	return true
}
