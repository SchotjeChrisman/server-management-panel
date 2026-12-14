package api

import (
	"errors"
	"net/http"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/signin"
	"serverpanel/internal/totp"
)

// This file holds the caller's own account: its appearance, its password and its two-step sign-in.
// Everything but the appearance is about the account's own way in, for a session of the account
// itself only.
//
//	PATCH  /api/v1/account                          change the appearance
//	PUT    /api/v1/account/password                 change the own password
//	GET    /api/v1/account/two-step                 where two-step sign-in stands
//	POST   /api/v1/account/two-step/setup           start to set it up: a new key
//	POST   /api/v1/account/two-step                 turn it on with a code of the new key
//	POST   /api/v1/account/two-step/off             turn it off
//	POST   /api/v1/account/two-step/recovery-codes  new recovery codes

// authenticatorIssuer is the name an authenticator app shows the panel's key under.
const authenticatorIssuer = "Server Panel"

func (api *handler) addAccountRoutes() {
	api.add(route{
		method: http.MethodPatch, path: "/api/v1/account", level: accounts.LevelUser,
		activity: activityPhrase{what: "Change the appearance", when: fromActingCaller}, data: addsNoData,
		summary: "Change what the body names of the caller's own account: its appearance.",
		status:  http.StatusNoContent, serve: takes(api.changeOwnAccount),
	})
	api.add(route{
		method: http.MethodPut, path: "/api/v1/account/password", level: accounts.LevelUser, reach: reachOwnSession,
		activity: activityPhrase{what: "Change the own password", when: fromActingCaller}, data: addsNoData,
		summary: "Change the own password. Every session of the account ends, the caller's too.",
		status:  http.StatusNoContent, serve: takes(api.changeOwnPassword),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/account/two-step", level: accounts.LevelUser, reach: reachOwnSession,
		summary: "Show where two-step sign-in stands, with the key of a setup that was started.",
		status:  http.StatusOK, answer: TwoStep{}, serve: plain(api.showTwoStep),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/account/two-step/setup", level: accounts.LevelUser, reach: reachOwnSession,
		activity: activityPhrase{what: "Start to set up two-step sign-in", when: fromActingCaller}, data: addsNoData,
		summary: "Start to set up two-step sign-in: a new key, which does nothing until a code of it turns two-step sign-in on.",
		status:  http.StatusOK, answer: TwoStep{}, serve: plain(api.startTwoStep),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/account/two-step", level: accounts.LevelUser, reach: reachOwnSession,
		activity: activityPhrase{what: "Turn on two-step sign-in", when: always}, data: addsNoData,
		summary: "Turn two-step sign-in on with the current password and a code of the key being set up. Answers the recovery codes, this once. Every other session of the account ends.",
		status:  http.StatusOK, answer: RecoveryCodes{}, serve: takes(api.turnOnTwoStep),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/account/two-step/off", level: accounts.LevelUser, reach: reachOwnSession,
		activity: activityPhrase{what: "Turn off two-step sign-in", when: always}, data: addsNoData,
		summary: "Turn two-step sign-in off with the current password and a code or an unused recovery code.",
		status:  http.StatusNoContent, serve: takes(api.turnOffTwoStep),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/account/two-step/recovery-codes", level: accounts.LevelUser, reach: reachOwnSession,
		activity: activityPhrase{what: "Make new recovery codes", when: fromActingCaller}, data: addsNoData,
		summary: "Make new recovery codes with the current password and a code. Answers them, this once; the old ones stop working.",
		status:  http.StatusOK, answer: RecoveryCodes{}, serve: takes(api.newRecoveryCodes),
	})
}

// AccountChangeOwn is the body of PATCH /api/v1/account: each field it holds is changed.
type AccountChangeOwn struct {
	PrefersDark *bool `json:"prefers_dark,omitempty"`
}

// PasswordChange is the body that changes the own password.
type PasswordChange struct {
	CurrentPassword string `json:"current_password"`
	Password        string `json:"password"`
	RepeatPassword  string `json:"repeat_password"`
}

// TwoStep is where two-step sign-in stands. A setup that was started has its key, written as it is
// typed into an authenticator app, and as a link such an app opens.
type TwoStep struct {
	IsOn              bool   `json:"is_on"`
	RecoveryCodesLeft int    `json:"recovery_codes_left"`
	RecoveryCodeCount int    `json:"recovery_code_count"`
	Key               string `json:"key,omitempty"`
	Link              string `json:"link,omitempty"`
}

// TwoStepForm is the body of the forms of two-step sign-in: the current password and a code.
type TwoStepForm struct {
	CurrentPassword string `json:"current_password"`
	Code            string `json:"code"`
}

// RecoveryCodes are recovery codes that were just made, shown this once.
type RecoveryCodes struct {
	RecoveryCodes []string `json:"recovery_codes"`
}

func (api *handler) changeOwnAccount(w http.ResponseWriter, r *http.Request, from caller, change AccountChangeOwn) {
	if change.PrefersDark != nil {
		if err := api.accounts.SetAppearance(r.Context(), from.account, *change.PrefersDark); err != nil {
			fail(w, err)
			return
		}
	}
	answerNothing(w)
}

func (api *handler) changeOwnPassword(w http.ResponseWriter, r *http.Request, from caller, change PasswordChange) {
	newPassword := accounts.NewPassword{Password: change.Password, Repeat: change.RepeatPassword}
	err := api.sessions.Attempt(from.account.Username, func(time.Time) (secretWasWrong bool, err error) {
		err = api.accounts.ChangeOwnPassword(r.Context(), from.account, change.CurrentPassword, newPassword)
		return isWrongCurrentPassword(err), err
	})
	if err != nil {
		answerAttemptError(w, err)
		return
	}
	answerNothing(w)
}

// isWrongCurrentPassword says whether a form was refused because the current password it gave was
// not right, which is what the account's brake counts.
func isWrongCurrentPassword(err error) bool {
	var fieldError *accounts.FieldError
	return errors.As(err, &fieldError) && fieldError.Field == accounts.FieldCurrentPassword
}

// answerAttemptError answers a form that asks for a password or a code and was not carried out:
// 429 while the account's brake holds, and the errors of the services otherwise.
func answerAttemptError(w http.ResponseWriter, err error) {
	if errors.Is(err, signin.ErrAccountBlocked) {
		answer(w, http.StatusTooManyRequests, ErrorAnswer{Error: MessageAccountBlocked, Code: CodeAccountBlocked})
		return
	}
	answerServiceError(w, err)
}

func (api *handler) showTwoStep(w http.ResponseWriter, r *http.Request, from caller) {
	state, err := api.sessions.TwoStep(r.Context(), from.account.Username)
	if err != nil {
		fail(w, err)
		return
	}
	shown := TwoStep{IsOn: state.IsOn, RecoveryCodesLeft: state.RecoveryCodesLeft, RecoveryCodeCount: signin.RecoveryCodeCount}
	if state.KeyBeingSetUp != nil {
		shown.Key = totp.EncodeKey(state.KeyBeingSetUp)
		shown.Link = totp.Link(authenticatorIssuer, from.account.Username, state.KeyBeingSetUp)
	}
	answer(w, http.StatusOK, shown)
}

func (api *handler) startTwoStep(w http.ResponseWriter, r *http.Request, from caller) {
	if err := api.sessions.StartTwoStep(r.Context(), from.account.Username); err != nil {
		answerServiceError(w, err)
		return
	}
	api.showTwoStep(w, r, from)
}

func (api *handler) turnOnTwoStep(w http.ResponseWriter, r *http.Request, from caller, form TwoStepForm) {
	recoveryCodes, err := api.sessions.TurnOnTwoStep(r.Context(), from.account.Username, from.sessionToken, form.CurrentPassword, form.Code)
	answerRecoveryCodes(w, recoveryCodes, err)
}

func (api *handler) newRecoveryCodes(w http.ResponseWriter, r *http.Request, from caller, form TwoStepForm) {
	recoveryCodes, err := api.sessions.NewRecoveryCodes(r.Context(), from.account.Username, form.CurrentPassword, form.Code)
	answerRecoveryCodes(w, recoveryCodes, err)
}

func answerRecoveryCodes(w http.ResponseWriter, recoveryCodes []string, err error) {
	if err != nil {
		answerAttemptError(w, err)
		return
	}
	answer(w, http.StatusOK, RecoveryCodes{RecoveryCodes: recoveryCodes})
}

func (api *handler) turnOffTwoStep(w http.ResponseWriter, r *http.Request, from caller, form TwoStepForm) {
	if err := api.sessions.TurnOffTwoStep(r.Context(), from.account.Username, form.CurrentPassword, form.Code); err != nil {
		answerAttemptError(w, err)
		return
	}
	answerNothing(w)
}
