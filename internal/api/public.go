package api

import (
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/lostpassword"
	"serverpanel/internal/settings"
)

// This file holds the routes without a caller: first run, which creates the first admin with the
// setup code, and the lost password, while "Automatic lost password recovery" is on.
//
//	GET  /api/v1/first-run                  whether first run is still open
//	POST /api/v1/first-run                  create the first admin
//	GET  /api/v1/password-resets            whether lost password recovery is on
//	POST /api/v1/password-resets            ask for a link to choose a new password
//	GET  /api/v1/password-resets/{token}    whether the link still works
//	POST /api/v1/password-resets/{token}    choose the new password

const (
	messageFirstRunOver  = "First run is over: an account exists."
	messageRecoveryIsOff = "Automatic lost password recovery is off."
	MessageLinkGone      = "This link does not work any more. A link works once, for 1 hour, and only until a newer one is sent."
	MessageLinkSent      = "If this account exists and has an e-mail address, a message with a link is on its way. The link works for 1 hour."
	CodeFirstRunOver     = "first_run_over"
	CodeRecoveryIsOff    = "recovery_off"
	CodeLinkGone         = "link_gone"
)

func (api *handler) addPublicRoutes() {
	api.add(route{
		method: http.MethodGet, path: "/api/v1/first-run", reach: reachAnyone,
		summary: "Show whether first run is still open, and where the setup code is on the server.",
		status:  http.StatusOK, answer: FirstRun{}, serve: plain(api.showFirstRun),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/first-run", reach: reachAnyone,
		summary: "Create the first admin with the setup code. Refused once an account exists.",
		status:  http.StatusCreated, answer: Account{}, serve: takes(api.createFirstAdmin),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/password-resets", reach: reachAnyone,
		summary: "Show whether Automatic lost password recovery is on, without which the other routes of password-resets answer 404.",
		status:  http.StatusOK, answer: PasswordRecovery{}, serve: plain(api.showPasswordRecovery),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/password-resets", reach: reachAnyone,
		summary: "Ask for a link to choose a new password, mailed to the account's e-mail address. The answer is the same whatever the username.",
		status:  http.StatusAccepted, answer: Notice{}, serve: takes(api.askForLink),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/password-resets/{token}", reach: reachAnyone,
		summary: "Show whether a link to choose a new password still works.",
		status:  http.StatusNoContent, serve: plain(api.checkLink),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/password-resets/{token}", reach: reachAnyone,
		summary: "Choose the new password with a link. Every session of the account ends.",
		status:  http.StatusNoContent, serve: takes(api.resetPassword),
	})
}

// FirstRun is whether first run is still open, and where the setup code it asks for is.
type FirstRun struct {
	IsOpen        bool   `json:"is_open"`
	SetupCodePath string `json:"setup_code_path"`
}

// FirstAdmin is the body that creates the first admin.
type FirstAdmin struct {
	Username  string `json:"username"`
	Email     string `json:"email"`
	Password  string `json:"password"`
	SetupCode string `json:"setup_code"`
}

// Notice is an answer that is one sentence.
type Notice struct {
	Notice string `json:"notice"`
}

// PasswordRecovery is whether Automatic lost password recovery is on.
type PasswordRecovery struct {
	IsOn bool `json:"is_on"`
}

// PasswordResetAsk is the body that asks for a link.
type PasswordResetAsk struct {
	Username string `json:"username"`
}

// NewPassword is the body that chooses a new password, given twice.
type NewPassword struct {
	Password       string `json:"password"`
	RepeatPassword string `json:"repeat_password"`
}

func (api *handler) showFirstRun(w http.ResponseWriter, r *http.Request, _ caller) {
	isOpen, err := api.firstRun.IsOpen(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, http.StatusOK, FirstRun{IsOpen: isOpen, SetupCodePath: api.setupCodePath})
}

func (api *handler) createFirstAdmin(w http.ResponseWriter, r *http.Request, _ caller, form FirstAdmin) {
	started := api.now()
	created, err := api.firstRun.CreateFirstAdmin(r.Context(), form.SetupCode, accounts.NewAccount{
		Username: form.Username, Email: form.Email, Password: form.Password,
	})
	if errors.Is(err, accounts.ErrAccountsExist) {
		answer(w, http.StatusGone, ErrorAnswer{Error: messageFirstRunOver, Code: CodeFirstRunOver})
		return
	}
	if err != nil {
		answerServiceError(w, err)
		return
	}
	// Nobody is signed in at first run: the admin that now exists is who started it.
	api.recordActivity(r.Context(), activity.Entry{
		What: "Create admin " + created.Username, For: created.Username, StartedBy: created.Username,
		Started: started, Took: api.now().Sub(started), Result: activity.Done,
	})
	answer(w, http.StatusCreated, accountOf(created))
}

func (api *handler) showPasswordRecovery(w http.ResponseWriter, _ *http.Request, _ caller) {
	answer(w, http.StatusOK, PasswordRecovery{IsOn: api.lostPassword.IsOn()})
}

// isRecoveryOn answers a request while lost password recovery is off, and says whether it is on.
func (api *handler) isRecoveryOn(w http.ResponseWriter) bool {
	if !api.lostPassword.IsOn() {
		answer(w, http.StatusNotFound, ErrorAnswer{Error: messageRecoveryIsOff, Code: CodeRecoveryIsOff})
		return false
	}
	return true
}

// askForLink answers the same for every request. Up to the answer only the client's brake is
// looked at; the account is read later, by lostpassword's Run.
func (api *handler) askForLink(w http.ResponseWriter, r *http.Request, _ caller, form PasswordResetAsk) {
	if !api.isRecoveryOn(w) {
		return
	}
	if err := api.lostPassword.Ask(r.Context(), form.Username, clientOf(r), api.panelAddress(r)); err != nil {
		log.Print(err)
	}
	answer(w, http.StatusAccepted, Notice{Notice: MessageLinkSent})
}

// panelAddress is the address of the panel under its hostname, with the port the request came in
// on, for links in mail; empty while the panel has no hostname.
func (api *handler) panelAddress(r *http.Request) string {
	hostname := api.settings.Current().Text(settings.Hostname)
	if hostname == "" {
		return ""
	}
	local, isTCP := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !isTCP {
		return "https://" + hostname
	}
	return "https://" + net.JoinHostPort(hostname, strconv.Itoa(local.Port))
}

// clientOf returns the address a request came from.
func clientOf(r *http.Request) netip.Addr {
	addressPort, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	return addressPort.Addr().Unmap()
}

func (api *handler) checkLink(w http.ResponseWriter, r *http.Request, _ caller) {
	if !api.isRecoveryOn(w) {
		return
	}
	if _, err := api.lostPassword.AccountOf(r.Context(), r.PathValue("token")); err != nil {
		answerLinkError(w, err)
		return
	}
	answerNothing(w)
}

func (api *handler) resetPassword(w http.ResponseWriter, r *http.Request, _ caller, form NewPassword) {
	if !api.isRecoveryOn(w) {
		return
	}
	started := api.now()
	username, err := api.lostPassword.Reset(r.Context(), r.PathValue("token"), accounts.NewPassword{Password: form.Password, Repeat: form.RepeatPassword})
	var fieldError *accounts.FieldError
	if errors.As(err, &fieldError) {
		answerServiceError(w, err)
		return
	}
	if err != nil {
		answerLinkError(w, err)
		return
	}
	// Nobody is signed in: whoever had the account's mailbox started it, which stands for the account.
	api.recordActivity(r.Context(), activity.Entry{
		What: "Reset password by e-mail", For: username, StartedBy: username,
		Started: started, Took: api.now().Sub(started), Result: activity.Done,
	})
	answerNothing(w)
}

// answerLinkError answers a link that does not work as gone, and any other error as a failure.
func answerLinkError(w http.ResponseWriter, err error) {
	if !errors.Is(err, lostpassword.ErrLinkGone) {
		fail(w, err)
		return
	}
	answer(w, http.StatusGone, ErrorAnswer{Error: MessageLinkGone, Code: CodeLinkGone})
}
