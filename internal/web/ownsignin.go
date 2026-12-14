package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/signin"
)

// This file holds the page Password and sign-in of User level: the account's own password, where
// it stands with two-step sign-in, and the devices it is signed in on. The two-step page behind
// its Change button is in twosteppage.go.

const (
	passwordPath      = "/user/password"
	signOutDevicePath = "/user/devices/sign-out"
	signOutOthersPath = "/user/devices/sign-out-others"
)

// addOwnSignInRoutes registers the pages about the account's own way in. They are for the
// account's owner only: somebody who signed in as the account is refused.
func (site *site) addOwnSignInRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+passwordPath, site.asItself(site.passwordForm))
	mux.Handle("POST "+passwordPath, site.asItself(site.changeOwnPassword))
	mux.Handle("POST "+signOutDevicePath, site.asItself(site.signOutDevice))
	mux.Handle("POST "+signOutOthersPath, site.asItself(site.signOutEverywhereElse))
	site.addTwoStepRoutes(mux)
}

// OwnSignIn is the data of the page "user-password".
type OwnSignIn struct {
	Password Form // Change password

	TwoStep     []Detail // the lines of the Two-step sign-in card
	TwoStepPath string   // where its Change button leads

	Devices           []DeviceRow
	SignOutOthersPath string // where "Sign out everywhere else" posts
}

// DeviceRow is one line of the list of signed-in devices.
type DeviceRow struct {
	Device     string
	Where      string // the address the session was last used from
	LastActive string
	Menu       RowMenu // signs the session of this row out
}

// fieldSession is the field the Sign out entry of a row posts: the public id of its session.
const fieldSession = "session"

func currentPasswordField() Field {
	return Field{Kind: Password, Name: accounts.FieldCurrentPassword, Label: "Current password", Required: true, Autocomplete: "current-password"}
}

// ownPasswordForm builds the Change password form. Its fields carry the names the account
// service reports an error under, so Form.withError finds them.
func ownPasswordForm() Form {
	return Form{
		Action: passwordPath,
		Submit: "Submit",
		Fields: append([]Field{currentPasswordField()}, newPasswordFields()...),
	}
}

// newPasswordFields is the two boxes of every form that sets a password: the new one, twice.
func newPasswordFields() []Field {
	return []Field{
		{Kind: Password, Name: accounts.FieldPassword, Label: "New password", Required: true, Help: passwordHelp, Autocomplete: "new-password"},
		{Kind: Password, Name: accounts.FieldRepeatPassword, Label: "Repeat new password", Required: true, Autocomplete: "new-password"},
	}
}

func (site *site) passwordForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showOwnSignIn(w, r, http.StatusOK, actor, ownPasswordForm())
}

func (site *site) showOwnSignIn(w http.ResponseWriter, r *http.Request, status int, actor accounts.Account, password Form) {
	var twoStep api.TwoStep
	if err := site.callAPI(r, http.MethodGet, "/api/v1/account/two-step", nil, &twoStep); err != nil {
		answerServiceError(w, err)
		return
	}
	var devices api.DeviceList
	if err := site.callAPI(r, http.MethodGet, "/api/v1/sessions", nil, &devices); err != nil {
		answerServiceError(w, err)
		return
	}
	showInFrame(w, r, status, actor, accounts.LevelUser, "user-password", Page{
		Title:      "Password and sign-in",
		Breadcrumb: []Link{UserLevel},
		Content: OwnSignIn{
			Password:          password,
			TwoStep:           twoStepLines(twoStep),
			TwoStepPath:       twoStepPath,
			Devices:           deviceRows(devices.Devices),
			SignOutOthersPath: signOutOthersPath,
		},
	})
}

func twoStepLines(state api.TwoStep) []Detail {
	if !state.IsOn {
		return []Detail{{Term: columnStatus, Value: Cell{Status: Off}}}
	}
	codesLeft := strconv.Itoa(state.RecoveryCodesLeft) + " of " + strconv.Itoa(state.RecoveryCodeCount) + " left"
	return []Detail{
		{Term: columnStatus, Value: Cell{Status: On}},
		figure("Method", "Authenticator app"),
		figure("Recovery codes", codesLeft),
	}
}

// momentLayout is how a moment is written out: "8 December 22:10", in the server's time zone.
const momentLayout = "2 January 15:04"

// deviceRows turns the account's sessions into the lines of the list. The address stands where
// the drawing has a town: a town needs an address database the panel does not have.
func deviceRows(devices []api.Device) []DeviceRow {
	var rows []DeviceRow
	for _, device := range devices {
		row := DeviceRow{
			Device:     device.Label,
			Where:      device.Address,
			LastActive: device.LastRequest.In(time.Local).Format(momentLayout),
		}
		if device.ActingFor != "" {
			row.Device = device.ActingFor + ", signed in as you"
		}
		row.Menu = RowMenu{
			ID:    "device-menu-" + device.ID,
			Label: "Actions for " + row.Device,
			Items: []MenuItem{{Label: "Sign out", PostsTo: signOutDevicePath, Field: fieldSession, Value: device.ID}},
		}
		if device.IsCurrent {
			row.Device += " (this device)"
			row.LastActive = "Now"
		}
		rows = append(rows, row)
	}
	return rows
}

func (site *site) changeOwnPassword(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	change := api.PasswordChange{
		CurrentPassword: r.PostFormValue(accounts.FieldCurrentPassword),
		Password:        r.PostFormValue(accounts.FieldPassword),
		RepeatPassword:  r.PostFormValue(accounts.FieldRepeatPassword),
	}
	err := site.callAPI(r, http.MethodPut, "/api/v1/account/password", change, nil)
	if errors.Is(err, signin.ErrAccountBlocked) {
		form := ownPasswordForm()
		form.Error = api.MessageAccountBlocked
		site.showOwnSignIn(w, r, http.StatusTooManyRequests, actor, form)
		return
	}
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			site.showOwnSignIn(w, r, statusRefusedForm, actor, ownPasswordForm().withError(fieldError))
		}
		return
	}
	// The new password ended every session of the account, this one included.
	clearSessionCookie(w)
	http.Redirect(w, r, signInPath, http.StatusSeeOther)
}

func (site *site) signOutDevice(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	// The session is named by its public id and ended only when it is one of the actor's own.
	// An empty id names no session, as an unknown one does, and is no address of the API.
	if id := r.PostFormValue(fieldSession); id != "" {
		if err := site.callAPI(r, http.MethodDelete, "/api/v1/sessions/"+url.PathEscape(id), nil, nil); err != nil {
			answerServiceError(w, err)
			return
		}
	}
	sendOnWithNotice(w, r, passwordPath, noticeDeviceSignedOut)
}

func (site *site) signOutEverywhereElse(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	form := api.SignOutOthersForm{DeviceToken: cookieValue(r, deviceCookieName)}
	if err := site.callAPI(r, http.MethodPost, "/api/v1/sessions/sign-out-others", form, nil); err != nil {
		answerServiceError(w, err)
		return
	}
	sendOnWithNotice(w, r, passwordPath, noticeOthersSignedOut)
}
