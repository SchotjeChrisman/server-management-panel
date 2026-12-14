package web

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/api"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/signin"
	"serverpanel/internal/sshkeys"
	"serverpanel/internal/steps"
)

// This file holds SSH keys (030) at Admin level: the switch of password logins, which asks
// first, and the keys with Add key, which asks for the current password because a key is a way
// in that outlives the session. Add key is the page sent with the dialog open, at an address of
// its own, and the switch's question is the page sent back with it open, so both work without a
// script.

var sshKeysPage = Link{Name: "SSH keys", Path: "/admin/ssh-keys"}

const (
	addKeyPath         = "/admin/ssh-keys/add"
	deleteKeyPath      = "/admin/ssh-keys/delete"
	passwordLoginsPath = "/admin/ssh-keys/password-logins"
)

// The fields of the switch. fieldPasswordLoginsConfirmed is posted by the button of its question.
const (
	fieldPasswordLoginsOff       = "off"
	fieldPasswordLoginsConfirmed = "confirmed"
	passwordLoginsConfirmedValue = "yes"
)

// sshNotAccepted is shown when the root service did not take a file; the program's words are in
// Activity and the server's log.
const sshNotAccepted = "The SSH server's files did not take the change. Nothing was changed."

// What the Fingerprint column calls each type of key, as ssh-keygen -t names them.
var shortKeyTypes = map[string]string{
	"ssh-ed25519":                        "ed25519",
	"ssh-rsa":                            "rsa",
	"ecdsa-sha2-nistp256":                "ecdsa",
	"ecdsa-sha2-nistp384":                "ecdsa",
	"ecdsa-sha2-nistp521":                "ecdsa",
	"sk-ssh-ed25519@openssh.com":         "ed25519-sk",
	"sk-ecdsa-sha2-nistp256@openssh.com": "ecdsa-sk",
}

// fingerprintEnds is how many characters of the fingerprint the column keeps at each end.
const fingerprintEnds = 4

// SSHKeysPage is the data of the page "ssh-keys".
type SSHKeysPage struct {
	// IsInstalled is false when the server has no SSH server: the page says so and shows nothing else.
	IsInstalled bool
	Switch      Form
	AddKeyPath  string
	Keys        Table
	// RootsOwnNote says where the keys without a menu are kept; empty: there are none.
	RootsOwnNote string
	// Dialog is Add key, sent open; no Title: none.
	Dialog FormDialog
	// Question is what the switch asks before it writes; no Title: none. QuestionButton is the
	// label of its button.
	Question       Question
	QuestionButton string
}

// sshKeysView is what 030 shows beside the rows: the outcome of a change and what is open.
type sshKeysView struct {
	status         int
	message        Alert
	dialog         FormDialog
	question       Question
	questionButton string
}

// addSSHKeysRoutes registers SSH keys and what changes it.
//
//	GET  /admin/ssh-keys                   030
//	GET  /admin/ssh-keys/add               030 with Add key open
//	POST /admin/ssh-keys/add               add a key
//	POST /admin/ssh-keys/delete            delete the ticked key
//	POST /admin/ssh-keys/password-logins   turn password logins off or on, after its question
func (site *site) addSSHKeysRoutes(mux *http.ServeMux) {
	at := func(handler func(w http.ResponseWriter, r *http.Request, actor accounts.Account)) http.Handler {
		return site.at(accounts.LevelAdmin, handler)
	}
	mux.Handle("GET "+sshKeysPage.Path, at(func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.showSSHKeysWith(w, r, actor, sshKeysView{})
	}))
	mux.Handle("GET "+addKeyPath, at(func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		if dialog, isBuilt := site.addKeyDialog(w, r, sshkeys.TypedKey{Login: sshkeys.RootLogin}); isBuilt {
			site.showSSHKeysWith(w, r, actor, sshKeysView{dialog: dialog})
		}
	}))
	mux.Handle("POST "+addKeyPath, at(site.addSSHKey))
	mux.Handle("POST "+deleteKeyPath, at(site.deleteSSHKey))
	mux.Handle("POST "+passwordLoginsPath, at(site.setPasswordLogins))
}

func (site *site) showSSHKeysWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, view sshKeysView) {
	overview, err := site.sshKeys.Overview(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if view.status == 0 {
		view.status = http.StatusOK
	}
	showInFrame(w, r, view.status, actor, accounts.LevelAdmin, "ssh-keys", Page{
		Title:      sshKeysPage.Name,
		Breadcrumb: []Link{AdminLevel},
		Message:    view.message,
		Content: SSHKeysPage{
			IsInstalled:    overview.IsInstalled,
			Switch:         passwordLoginsForm(overview.ArePasswordLoginsOff),
			AddKeyPath:     addKeyPath,
			Keys:           site.keysTable(overview.Keys),
			RootsOwnNote:   rootsOwnNote(overview.Keys),
			Dialog:         view.dialog,
			Question:       view.question,
			QuestionButton: view.questionButton,
		},
	})
}

// passwordLoginsForm is the switch of 030. It stands as sshd -T reports, whatever the panel's
// setting says, since a server whose setting is empty keeps its own.
func passwordLoginsForm(areOff bool) Form {
	return Form{
		Action: passwordLoginsPath, Submit: "Save",
		Fields: []Field{{
			Kind: Switch, Name: fieldPasswordLoginsOff, Label: "Password logins over SSH are off", Checked: areOff,
			Help: "Only keys can log in: the ones below, and those of system users the panel does not manage.",
		}},
	}
}

func (site *site) keysTable(keys []sshkeys.ShownKey) Table {
	table := Table{Label: "SSH keys", Columns: []Column{{Title: "Name"}, {Title: "Fingerprint"}, {Title: "Logs in as"}, {Title: "Added"}, {Title: "Last used"}}}
	now := site.now()
	for _, key := range keys {
		row := Row{Cells: []Cell{
			{Text: textOrNone(key.Name)}, {Text: shortFingerprint(key.Fingerprint, key.Type)}, {Text: key.Login},
			{Text: noneShown}, {Text: noneShown},
		}}
		if !key.LastUsed.IsZero() {
			row.Cells[4].Text = takenText(key.LastUsed, now)
		}
		if !key.IsRootsOwn() {
			number := strconv.FormatInt(key.Number, 10)
			row.Key = number
			row.Cells[3].Text = dateText(key.Added)
			row.Menu = RowMenu{ID: "row-menu-key-" + number, Label: "Actions for the key " + key.Name, Items: []MenuItem{
				{Label: "Delete", PostsTo: deleteKeyPath, Field: TickedField, Value: number, IsDanger: true},
			}}
		}
		table.Rows = append(table.Rows, row)
	}
	return table
}

// shortFingerprint is a fingerprint as drawn, shortened, with its type behind it:
// "SHA256:Zt4k...p9Q1 (ed25519)".
func shortFingerprint(fingerprint, keyType string) string {
	const prefix = "SHA256:"
	digest := fingerprint[min(len(prefix), len(fingerprint)):]
	if len(digest) > 2*fingerprintEnds {
		digest = digest[:fingerprintEnds] + "..." + digest[len(digest)-fingerprintEnds:]
	}
	return prefix + digest + " (" + shortKeyTypes[keyType] + ")"
}

func rootsOwnNote(keys []sshkeys.ShownKey) string {
	for _, key := range keys {
		if key.IsRootsOwn() {
			return "Keys without a menu are in root's own files, /root/.ssh/authorized_keys and authorized_keys2. " +
				"The panel lists them and never changes them."
		}
	}
	return ""
}

// addKeyDialog builds Add key holding what typed holds, with root and every account with shell
// access to choose from. A failure to read the accounts is answered here. The password is never
// shown again.
func (site *site) addKeyDialog(w http.ResponseWriter, r *http.Request, typed sshkeys.TypedKey) (dialog FormDialog, isBuilt bool) {
	logins, err := site.sshKeys.Logins(r.Context())
	if err != nil {
		fail(w, err)
		return FormDialog{}, false
	}
	options := make([]Option, len(logins))
	for position, login := range logins {
		options[position] = Option{Value: login, Label: login}
	}
	return FormDialog{Title: "Add key", Form: Form{
		Action: addKeyPath, Submit: "Add key", CancelPath: sshKeysPage.Path,
		Fields: []Field{
			{
				Kind: Text, Name: sshkeys.FieldName, Label: "Name", Value: typed.Name, Placeholder: "Chris, laptop", Required: true, Autocomplete: "off", Autofocus: true,
				Help: "Whose key this is or what it is for. Up to 64 characters.",
			},
			{
				Kind: Text, Name: sshkeys.FieldKey, Label: "Public key", Value: typed.Line, Placeholder: "ssh-ed25519 AAAA...", Required: true, Autocomplete: "off", IsCode: true,
				Help: "One line, such as the content of id_ed25519.pub.",
			},
			{Kind: Select, Name: sshkeys.FieldLogin, Label: "Logs in as", Value: typed.Login, Options: options, Help: "Root, or an account with shell access."},
			{Kind: Password, Name: accounts.FieldCurrentPassword, Label: "Current password", Required: true, Autocomplete: "current-password"},
		},
	}}, true
}

// addSSHKey adds a key when the current password is right. The password check shares the
// account's brake with the other forms that ask for it.
func (site *site) addSSHKey(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := sshkeys.TypedKey{
		Name: r.PostFormValue(sshkeys.FieldName), Line: r.PostFormValue(sshkeys.FieldKey), Login: r.PostFormValue(sshkeys.FieldLogin),
	}
	watcher := site.watchJobs(r, activity.ForServer, sshkeys.AddKeyPhrase)
	err := site.sessions.WithCurrentPassword(r.Context(), actor.Username, r.PostFormValue(accounts.FieldCurrentPassword), func() error {
		return site.sshKeys.AddKey(r.Context(), typed, watcher)
	})
	showAgain := func(status int, refusal *accounts.FieldError) {
		if dialog, isBuilt := site.addKeyDialog(w, r, typed); isBuilt {
			dialog.Form = dialog.Form.withError(refusal)
			site.showSSHKeysWith(w, r, actor, sshKeysView{status: status, dialog: dialog})
		}
	}
	if errors.Is(err, signin.ErrAccountBlocked) {
		showAgain(http.StatusTooManyRequests, &accounts.FieldError{Message: api.MessageAccountBlocked})
		return
	}
	site.answerSSHChange(w, r, err, noticeKeyAdded, showAgain)
}

func (site *site) deleteSSHKey(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	err := site.sshKeys.DeleteKey(r.Context(), r.PostForm[TickedField], site.watchJobs(r, activity.ForServer, sshkeys.DeleteKeyPhrase))
	site.answerSSHChange(w, r, err, noticeKeyDeleted, func(status int, refusal *accounts.FieldError) {
		site.showSSHKeysWith(w, r, actor, sshKeysView{status: status, message: refusalMessage(refusal)})
	})
}

// setPasswordLogins handles the switch. Without the question's answer it asks the question, which
// names what the change means.
func (site *site) setPasswordLogins(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	turnOff := r.PostForm.Has(fieldPasswordLoginsOff)
	if r.PostFormValue(fieldPasswordLoginsConfirmed) != passwordLoginsConfirmedValue {
		question, button := passwordLoginsQuestion(turnOff)
		site.showSSHKeysWith(w, r, actor, sshKeysView{question: question, questionButton: button})
		return
	}
	phrase := sshkeys.PasswordLoginsPhrase(turnOff)
	watcher := site.watchJobs(r, activity.ForServer, func(string) string { return phrase })
	err := site.sshKeys.SetPasswordLogins(r.Context(), turnOff, watcher)
	site.answerSSHChange(w, r, err, noticePasswordLoginsSaved, func(status int, refusal *accounts.FieldError) {
		site.showSSHKeysWith(w, r, actor, sshKeysView{status: status, message: refusalMessage(refusal)})
	})
}

func passwordLoginsQuestion(turnOff bool) (Question, string) {
	question := Question{
		Title: "Turn password logins on?",
		Text: "Root and the other system users the panel does not manage can then log in over SSH with their password. " +
			"Panel accounts still log in with keys only.",
		PostsTo:  passwordLoginsPath,
		Fields:   []HiddenField{{Name: fieldPasswordLoginsConfirmed, Value: passwordLoginsConfirmedValue}},
		PagePath: sshKeysPage.Path,
	}
	if !turnOff {
		return question, "Turn on"
	}
	question.Title = "Turn password logins off?"
	question.Text = "Then only keys can log in over SSH: the ones on this page, and those of system users the panel does not manage. " +
		"Whoever has only a password can no longer log in over SSH."
	question.Fields = append(question.Fields, HiddenField{Name: fieldPasswordLoginsOff, Value: "on"})
	return question, "Turn off"
}

// answerSSHChange answers a request that changed a key or the switch. A change that worked sends
// the browser on to 030 with the notice of the key. A refusal shows the page again through
// showAgain with 422, and a file the root service did not take with 500 and why, its cause in
// the server's log. Anything else is answered as errorForForm does.
func (site *site) answerSSHChange(w http.ResponseWriter, r *http.Request, err error, noticeKey string, showAgain func(status int, refusal *accounts.FieldError)) {
	if err == nil {
		sendOnWithNotice(w, r, sshKeysPage.Path, noticeKey)
		return
	}
	var failed *steps.FailedError
	if errors.As(err, &failed) {
		log.Printf("a change of SSH failed: %v", err)
		showAgain(http.StatusInternalServerError, &accounts.FieldError{Message: sshRefusalReason(err)})
		return
	}
	if refusal := errorForForm(w, err); refusal != nil {
		showAgain(statusRefusedForm, refusal)
	}
}

// sshRefusalReason is why the root service did not take a file, as the page says it.
func sshRefusalReason(err error) string {
	var refused *rootapi.RefusedError
	if errors.As(err, &refused) && refused.Reason == rootapi.CodeUnreachable {
		return "There is no SSH server on this server, so nothing was written."
	}
	return sshNotAccepted
}
