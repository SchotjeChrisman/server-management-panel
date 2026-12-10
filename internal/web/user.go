package web

import (
	"net/http"

	"serverpanel/internal/accounts"
)

const passwordPath = "/user/password"

// addUserRoutes registers every page of User level.
func (site *site) addUserRoutes(mux *http.ServeMux) {
	mux.Handle("GET /user", site.at(accounts.LevelUser, site.userHome))
	mux.Handle("GET "+passwordPath, site.at(accounts.LevelUser, site.passwordForm))
	mux.Handle("POST "+passwordPath, site.at(accounts.LevelUser, site.changeOwnPassword))
}

func (site *site) userHome(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	limits := actor.Limits
	showInFrame(w, http.StatusOK, actor, accounts.LevelUser, "level-home", Page{
		Title:       UserLevel.Name,
		Description: signedInAs(actor),
		Content: Home{
			Groups: []LinkGroup{{
				Title: "Your account",
				Links: []Link{{Name: "Password and sign-in", Path: passwordPath}},
			}},
			PanelTitle: "Your account",
			// Usage does not exist yet, so the limits stand alone where the drawing has "3 of 25".
			Figures: []Detail{
				figure("Disk space", megabytesText(limits.DiskSpaceMB)),
				figure("Bandwidth", megabytesText(limits.BandwidthMB)),
				figure("E-mail accounts", limitText(limits.EmailAccounts)),
				figure("FTP accounts", limitText(limits.FTPAccounts)),
				figure("Databases", limitText(limits.MySQLDatabases)),
				figure("Subdomains", limitText(limits.Subdomains)),
				figure("Domains", limitText(limits.Domains)),
			},
		},
	})
}

// ownPasswordForm builds the Change password form. Its fields carry the names the account
// service reports an error under, so Form.withError finds them.
func ownPasswordForm() Form {
	return Form{
		Action: passwordPath,
		Submit: "Submit",
		Fields: append([]Field{
			{Kind: Password, Name: accounts.FieldCurrentPassword, Label: "Current password", Required: true, Autocomplete: "current-password"},
		}, newPasswordFields()...),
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
	showPasswordPage(w, http.StatusOK, actor, ownPasswordForm())
}

func showPasswordPage(w http.ResponseWriter, status int, actor accounts.Account, form Form) {
	showInFrame(w, status, actor, accounts.LevelUser, "user-password", Page{
		Title:      "Password and sign-in",
		Breadcrumb: []Link{UserLevel},
		Content:    form,
	})
}

func (site *site) changeOwnPassword(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	newPassword := accounts.NewPassword{
		Password: r.PostFormValue(accounts.FieldPassword),
		Repeat:   r.PostFormValue(accounts.FieldRepeatPassword),
	}
	err := site.accounts.ChangeOwnPassword(r.Context(), actor, r.PostFormValue(accounts.FieldCurrentPassword), newPassword)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			showPasswordPage(w, statusRefusedForm, actor, ownPasswordForm().withError(fieldError))
		}
		return
	}
	// The new password ended every session of the account, this one included.
	clearSessionCookie(w)
	http.Redirect(w, r, "/sign-in", http.StatusSeeOther)
}
