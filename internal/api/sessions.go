package api

import (
	"errors"
	"net/http"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
	"serverpanel/internal/signin"
)

// This file holds signing in and out, the session a request comes with, the signed-in devices of
// the account, and Sign in as.
//
//	POST   /api/v1/sessions                       sign in with a username and password
//	POST   /api/v1/sessions/second-step           the code or recovery code of a sign-in that asks for it
//	GET    /api/v1/sessions/second-step/{token}   whether that sign-in still waits
//	GET    /api/v1/session                        the caller's own session
//	DELETE /api/v1/session                        sign out
//	GET    /api/v1/sessions                       the account's signed-in devices
//	DELETE /api/v1/sessions/{id}                  sign one of them out
//	POST   /api/v1/sessions/sign-out-others       sign out everywhere else
//	POST   /api/v1/accounts/{username}/sessions   sign in as the account

// The sentences of the way in.
const (
	MessageWrongNameOrPassword = "Wrong username or password."
	MessageAddressBlocked      = "Too many failed sign-ins from this address. Try again in an hour."
	MessageAccountBlocked      = "Too many wrong codes or passwords for this account. Try again in an hour."
	MessageNoSecondStep        = "No sign-in waits for its second step: it took too long, had too many wrong codes, or was finished. Sign in again."
	MessageWrongCode           = "This is not the code your authenticator app shows now."
	MessageWrongRecoveryCode   = "This is not a recovery code of your account that is still unused."
	messageCodeOrRecoveryCode  = "Give a code or a recovery code, not both."
	messageNoThirdAccount      = "Somebody who works as another account does not sign in as a third."
)

// The codes of the answers of the way in, for a client to tell them apart.
const (
	CodeWrongNameOrPassword = "wrong_name_or_password"
	CodeAddressBlocked      = "address_blocked"
	CodeNoSecondStep        = "no_second_step"
	CodeWrongCode           = "wrong_code"
)

func (api *handler) addSessionRoutes() {
	api.add(route{
		method: http.MethodPost, path: "/api/v1/sessions", reach: reachAnyone,
		summary: "Sign in with a username and password. Answers 201 with a session, or 202 when the account asks for a second step.",
		status:  http.StatusCreated, answer: SignedIn{}, serve: takes(api.signIn),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/sessions/second-step", reach: reachAnyone,
		summary: "Give the code of the authenticator app, or a recovery code, of a sign-in that asks for a second step.",
		status:  http.StatusCreated, answer: SignedIn{}, serve: takes(api.enterSecondStep),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/sessions/second-step/{token}", reach: reachAnyone,
		summary: "Show whether a sign-in with this second-step token still waits for its second step.",
		status:  http.StatusNoContent, serve: plain(api.checkSecondStep),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/session", level: accounts.LevelUser,
		summary: "Show who the caller is: its account, its levels, who works as it, its appearance.",
		status:  http.StatusOK, answer: Session{}, serve: plain(api.showSession),
	})
	api.add(route{
		method: http.MethodDelete, path: "/api/v1/session", level: accounts.LevelUser, reach: reachSessions,
		activity: activityPhrase{what: "Sign out", when: fromActingCaller}, data: addsNoData,
		summary: "Sign out: end the caller's session.",
		status:  http.StatusNoContent, serve: plain(api.signOut),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/sessions", level: accounts.LevelUser, reach: reachOwnSession,
		summary: "List the sessions of the account that still count, the one used last first.",
		status:  http.StatusOK, answer: DeviceList{}, serve: plain(api.listDevices),
	})
	api.add(route{
		method: http.MethodDelete, path: "/api/v1/sessions/{id}", level: accounts.LevelUser, reach: reachOwnSession,
		activity: activityPhrase{what: "Sign out a device", when: fromActingCaller}, data: addsNoData,
		summary: "Sign out one session of the account, named by its id.",
		status:  http.StatusNoContent, serve: plain(api.signOutDevice),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/sessions/sign-out-others", level: accounts.LevelUser, reach: reachOwnSession,
		activity: activityPhrase{what: "Sign out everywhere else", when: fromActingCaller}, data: addsNoData,
		summary: "Sign out every session of the account but the caller's, and trust no other device for the second step.",
		status:  http.StatusNoContent, serve: takes(api.signOutOthers),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/accounts/{username}/sessions", level: accounts.LevelReseller,
		activity: activityPhrase{what: "Sign in as", when: always},
		summary:  "Sign in as the account: a new session in which the caller works as it. The caller's own session stays, unless end_own_session asks otherwise.",
		status:   http.StatusCreated, answer: SignedIn{}, serve: takes(api.signInAs),
	})
}

// SignInForm is the body of a sign-in. DeviceToken is the one a sign-in before handed out, by
// which a device that is trusted skips the second step.
type SignInForm struct {
	Username     string `json:"username"`
	Password     string `json:"password"`
	KeepSignedIn bool   `json:"keep_signed_in"`
	DeviceToken  string `json:"device_token,omitempty"`
}

// SecondStepForm is the body of the second step: a code or a recovery code, not both.
// TrustDevice lets the password alone sign in from this device for the next 30 days; it counts
// with a code only.
type SecondStepForm struct {
	SecondStepToken string `json:"second_step_token"`
	Code            string `json:"code,omitempty"`
	RecoveryCode    string `json:"recovery_code,omitempty"`
	TrustDevice     bool   `json:"trust_device,omitempty"`
	DeviceToken     string `json:"device_token,omitempty"`
}

// SignedIn is the answer of a sign-in. A session has Token, with KeepSignedIn saying it lasts 30
// days whatever its use, and NewDeviceToken for a device that sent none; a sign-in that asks for
// a second step has SecondStepToken alone, which the second step takes within 5 minutes.
type SignedIn struct {
	Token           string   `json:"token,omitempty"`
	KeepSignedIn    bool     `json:"keep_signed_in,omitempty"`
	NewDeviceToken  string   `json:"new_device_token,omitempty"`
	SecondStepToken string   `json:"second_step_token,omitempty"`
	Account         *Account `json:"account,omitempty"`
}

// Session is who a request comes from.
type Session struct {
	Account Account `json:"account"`
	// Levels are the levels the account has, the highest first.
	Levels []string `json:"levels"`
	// ID names the session in the list of signed-in devices; empty for an API token.
	ID string `json:"id,omitempty"`
	// ActingFor is who signed in as the account; empty when nobody did.
	ActingFor string `json:"acting_for,omitempty"`
	// Token is the name of the API token the request came with; empty for a session.
	Token       string `json:"token,omitempty"`
	PrefersDark bool   `json:"prefers_dark"`
}

// Device is one session of the account in its list of signed-in devices.
type Device struct {
	ID          string    `json:"id"`
	Label       string    `json:"label"`
	Address     string    `json:"address"`
	LastRequest time.Time `json:"last_request"`
	ActingFor   string    `json:"acting_for,omitempty"`
	IsCurrent   bool      `json:"is_current"`
}

// DeviceList is the answer of the list of the account's signed-in devices.
type DeviceList struct {
	Devices []Device `json:"devices"`
}

// SignOutOthersForm names the device the caller is on, which stays trusted.
type SignOutOthersForm struct {
	DeviceToken string `json:"device_token,omitempty"`
}

// SignInAsForm is the body of Sign in as: the level the caller works at, and whether its own
// session ends, as it does on the pages.
type SignInAsForm struct {
	Level         string `json:"level"`
	EndOwnSession bool   `json:"end_own_session,omitempty"`
}

// browserOf gathers what signin is told about where a request comes from.
func browserOf(r *http.Request, deviceToken string) signin.Browser {
	return signin.Browser{RemoteAddr: r.RemoteAddr, UserAgent: r.UserAgent(), DeviceToken: deviceToken}
}

func (api *handler) signIn(w http.ResponseWriter, r *http.Request, _ caller, form SignInForm) {
	signedIn, secondStepToken, err := api.sessions.SignIn(r.Context(), form.Username, form.Password, form.KeepSignedIn, browserOf(r, form.DeviceToken))
	switch {
	case errors.Is(err, signin.ErrWrongNameOrPassword):
		answer(w, http.StatusUnauthorized, ErrorAnswer{Error: MessageWrongNameOrPassword, Code: CodeWrongNameOrPassword})
	case errors.Is(err, signin.ErrBlocked):
		answer(w, http.StatusTooManyRequests, ErrorAnswer{Error: MessageAddressBlocked, Code: CodeAddressBlocked})
	case err != nil:
		fail(w, err)
	case secondStepToken != "":
		answer(w, http.StatusAccepted, SignedIn{SecondStepToken: secondStepToken})
	default:
		api.letIn(w, r, signedIn)
	}
}

func (api *handler) enterSecondStep(w http.ResponseWriter, r *http.Request, _ caller, form SecondStepForm) {
	if form.Code != "" && form.RecoveryCode != "" {
		answer(w, http.StatusUnprocessableEntity, ErrorAnswer{Error: messageCodeOrRecoveryCode, Field: signin.FieldCode})
		return
	}
	browser := browserOf(r, form.DeviceToken)
	var signedIn signin.SignedIn
	var err error
	wrongCode := MessageWrongCode
	// A body with neither is a wrong code, which the brakes count as any other.
	if form.RecoveryCode == "" {
		signedIn, err = api.sessions.EnterCode(r.Context(), form.SecondStepToken, form.Code, form.TrustDevice, browser)
	} else {
		wrongCode = MessageWrongRecoveryCode
		signedIn, err = api.sessions.EnterRecoveryCode(r.Context(), form.SecondStepToken, form.RecoveryCode, browser)
	}
	switch {
	case errors.Is(err, signin.ErrNoPendingSignIn):
		answer(w, http.StatusUnauthorized, ErrorAnswer{Error: MessageNoSecondStep, Code: CodeNoSecondStep})
	case errors.Is(err, signin.ErrWrongCode):
		answer(w, http.StatusUnprocessableEntity, ErrorAnswer{Error: wrongCode, Field: signin.FieldCode, Code: CodeWrongCode})
	case errors.Is(err, signin.ErrBlocked):
		answer(w, http.StatusTooManyRequests, ErrorAnswer{Error: MessageAddressBlocked, Code: CodeAddressBlocked})
	case errors.Is(err, signin.ErrAccountBlocked):
		answer(w, http.StatusTooManyRequests, ErrorAnswer{Error: MessageAccountBlocked, Code: CodeAccountBlocked})
	case err != nil:
		fail(w, err)
	default:
		api.letIn(w, r, signedIn)
	}
}

func (api *handler) checkSecondStep(w http.ResponseWriter, r *http.Request, _ caller) {
	isPending, err := api.sessions.HasPendingSignIn(r.Context(), r.PathValue("token"))
	switch {
	case err != nil:
		fail(w, err)
	case !isPending:
		answer(w, http.StatusUnauthorized, ErrorAnswer{Error: MessageNoSecondStep, Code: CodeNoSecondStep})
	default:
		answerNothing(w)
	}
}

// letIn answers a session the account itself has just begun. An admin's sign-in tells the
// settings under which name the panel was reached, which after a change of the hostname proves
// that the new name reaches it, and a sign-in of an admin from a new device is told to the admins.
func (api *handler) letIn(w http.ResponseWriter, r *http.Request, signedIn signin.SignedIn) {
	if signedIn.Account.Role == accounts.RoleAdmin {
		if err := api.settings.HostnameReached(r.Context(), settings.NameAsked(r.Host)); err != nil {
			fail(w, err)
			return
		}
		if signedIn.IsFromNewDevice {
			api.notifications.SignedInFromNewDevice(signedIn.Account.Username, r.RemoteAddr)
		}
	}
	account := accountOf(signedIn.Account)
	answer(w, http.StatusCreated, SignedIn{
		Token: signedIn.SessionToken, KeepSignedIn: signedIn.IsKept, NewDeviceToken: signedIn.NewDeviceToken, Account: &account,
	})
}

func (api *handler) showSession(w http.ResponseWriter, r *http.Request, from caller) {
	isDark, err := api.accounts.PrefersDark(r.Context(), from.account)
	if err != nil {
		fail(w, err)
		return
	}
	session := Session{
		Account: accountOf(from.account), ID: from.session.PublicID, ActingFor: from.session.ActingFor,
		Token: from.token.Name, PrefersDark: isDark,
	}
	for _, level := range accounts.Levels(from.account.Role) {
		session.Levels = append(session.Levels, string(level))
	}
	answer(w, http.StatusOK, session)
}

func (api *handler) signOut(w http.ResponseWriter, r *http.Request, from caller) {
	if err := api.sessions.SignOut(r.Context(), from.sessionToken); err != nil {
		fail(w, err)
		return
	}
	answerNothing(w)
}

func (api *handler) listDevices(w http.ResponseWriter, r *http.Request, from caller) {
	stored, err := api.sessions.Devices(r.Context(), from.account.Username)
	if err != nil {
		fail(w, err)
		return
	}
	list := DeviceList{Devices: []Device{}}
	for _, device := range stored {
		list.Devices = append(list.Devices, Device{
			ID: device.PublicID, Label: device.Label, Address: device.Address, LastRequest: device.LastRequest.UTC(),
			ActingFor: device.ActingFor, IsCurrent: device.PublicID == from.session.PublicID,
		})
	}
	answer(w, http.StatusOK, list)
}

// signOutDevice ends a session named by its id, when it is one of the account's own. Any other id
// changes nothing and is answered as if it had been signed out.
func (api *handler) signOutDevice(w http.ResponseWriter, r *http.Request, from caller) {
	if err := api.sessions.SignOutDevice(r.Context(), from.account.Username, r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	answerNothing(w)
}

func (api *handler) signOutOthers(w http.ResponseWriter, r *http.Request, from caller, form SignOutOthersForm) {
	if err := api.sessions.SignOutEverywhereElse(r.Context(), from.account.Username, from.sessionToken, form.DeviceToken); err != nil {
		fail(w, err)
		return
	}
	answerNothing(w)
}

// signInAs begins a session in which the caller works as the account in the path. Somebody who
// works as another account already does not go on to a third. With end_own_session the caller's
// own session ends, as on the pages, which have no way back.
func (api *handler) signInAs(w http.ResponseWriter, r *http.Request, from caller, form SignInAsForm) {
	if from.isActing() {
		answerError(w, http.StatusForbidden, messageNoThirdAccount)
		return
	}
	level := accounts.Level(form.Level)
	if !accounts.HasLevel(from.account.Role, level) || level == accounts.LevelUser {
		answer(w, http.StatusUnprocessableEntity, ErrorAnswer{Error: "The level is admin or reseller, one the caller has.", Field: "level"})
		return
	}
	browser := browserOf(r, "")
	var signedIn signin.SignedIn
	var err error
	if form.EndOwnSession && !from.isToken() {
		signedIn, err = api.sessions.SignInAs(r.Context(), from.sessionToken, level, r.PathValue("username"), browser)
	} else {
		signedIn, err = api.sessions.SignInAsBeside(r.Context(), from.account, level, r.PathValue("username"), browser)
	}
	switch {
	case errors.Is(err, signin.ErrNotSignedIn):
		answerNoSecret(w)
	case err != nil:
		answerServiceError(w, err)
	default:
		account := accountOf(signedIn.Account)
		answer(w, http.StatusCreated, SignedIn{Token: signedIn.SessionToken, Account: &account})
	}
}
