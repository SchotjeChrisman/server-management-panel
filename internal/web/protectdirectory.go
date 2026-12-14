package web

import (
	"net/http"
	"net/url"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
)

// This file holds Protect a directory of User level (100): one folder of the chosen domain's
// site with its prompt, the form that sets a user's password, and the users to delete. Saving
// without the tick removes the protection with its users.

// fieldProtect is the tick "Use password protection on <folder>".
const fieldProtect = "protect"

// ProtectDirectory is the data of the page "protect-directory".
type ProtectDirectory struct {
	Form Form
	// IsProtected says the folder is protected now, and so has its users under the form.
	IsProtected bool
	// Users lists the users, each with its name as its Key.
	Users Table
	// Folder is the folder, posted along with the ticked users.
	Folder          HiddenField
	DeleteUsersPath string
}

// protectState is what the page shows beside the folder as it is stored. After a request that
// was refused or failed it holds what was typed and ticked and why nothing was done.
type protectState struct {
	// typed is the form as it was sent; nil: the folder as it is stored, with the tick set.
	typed  url.Values
	ticked []string
	why    notDone
}

// protectDirectoryForm shows the page for the folder its address names. A path that can name
// no folder is an address that is no page.
func (site *site) protectDirectoryForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	path := r.URL.Query().Get(sites.FieldPath)
	if !sites.CanBeProtected(path) {
		http.NotFound(w, r)
		return
	}
	site.showProtectDirectory(w, r, actor, domain, path, protectState{why: notDone{status: http.StatusOK}})
}

func (site *site) showProtectDirectory(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, path string, state protectState) {
	folder, isProtected, err := site.sites.ProtectedFolder(r.Context(), domain.Name, path)
	if err != nil {
		fail(w, err)
		return
	}
	form := protectionForm(domain.Name, path, folder, state.typed)
	if state.why.fieldError != nil && len(state.ticked) == 0 {
		form = form.withError(state.why.fieldError)
	}
	message := state.why.message
	if state.why.fieldError != nil && len(state.ticked) > 0 {
		message = refusalMessage(state.why.fieldError)
	}
	users := Table{Label: "Users of this directory", Form: tickedRowsForm, Columns: []Column{{Title: "User"}}}
	for _, user := range folder.Users {
		users.Rows = append(users.Rows, Row{Key: user, Ticked: slices.Contains(state.ticked, user), Cells: []Cell{{Text: user}}})
	}
	showInFrame(w, r, state.why.status, actor, accounts.LevelUser, "protect-directory", Page{
		Title:      "Protect a directory",
		Breadcrumb: domainBreadcrumb(domain.Name, Link{Name: protectedDirectoriesTitle, Path: protectedDirectoriesPath(domain.Name)}),
		Message:    message,
		Content: ProtectDirectory{
			Form: form, IsProtected: isProtected, Users: users,
			Folder:          HiddenField{Name: sites.FieldPath, Value: path},
			DeleteUsersPath: protectedDirectoriesPath(domain.Name) + "/users/delete",
		},
	})
}

// protectionForm is the form of the page: for a first view the folder's prompt as it is stored
// and the tick set, after a refusal what was typed. A password is never shown again.
func protectionForm(domain, path string, stored sites.ProtectedFolder, typed url.Values) Form {
	isTicked, prompt := true, stored.Prompt
	if typed != nil {
		isTicked, prompt = typed.Has(fieldProtect), typed.Get(sites.FieldPrompt)
	}
	return Form{
		Action:     protectedDirectoriesPath(domain) + "/protect",
		Submit:     "Save",
		CancelPath: protectedDirectoriesPath(domain),
		Hidden:     []HiddenField{{Name: sites.FieldPath, Value: path}},
		Fields: []Field{
			{
				Kind: Checkbox, Name: fieldProtect, Label: "Use password protection on " + sites.ShownFolder(domain, path), Checked: isTicked,
				Help: "Saving without the tick removes the protection, and its users with it.",
			},
			{
				Kind: Text, Name: sites.FieldPrompt, Label: "Protected directory prompt", Value: prompt, Autocomplete: "off",
				Help: "What the browser shows above the password box, such as Member's area.",
			},
			{
				Kind: Text, Name: sites.FieldDirectoryUser, Label: "Set or update user", Value: typed.Get(sites.FieldDirectoryUser), Autocomplete: "off",
				Help: "Not required. A new name adds a user.",
			},
			{Kind: Password, Name: sites.FieldDirectoryPassword, Label: "Password", Autocomplete: "new-password"},
		},
	}
}

// saveProtection handles Save: with the tick the folder gets the prompt and, when one is
// named, the user its password; without it the protection goes.
func (site *site) saveProtection(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	path := r.PostFormValue(sites.FieldPath)
	if !r.PostForm.Has(fieldProtect) {
		site.removeProtection(w, r, actor, domain, path)
		return
	}
	protection := sites.Protection{
		Path: path, Prompt: r.PostFormValue(sites.FieldPrompt),
		User: r.PostFormValue(sites.FieldDirectoryUser), Password: r.PostFormValue(sites.FieldDirectoryPassword),
	}
	// The log asks for the name when the job begins, and so after the path passed its rule.
	watcher := site.watchJobs(r, actor.Username, func(domain string) string { return "Protect " + sites.ShownFolder(domain, path) })
	err := site.sites.Protect(r.Context(), actor, domain.Name, protection, watcher)
	site.answerProtectionChange(w, r, actor, domain, path, err, protectState{typed: r.PostForm}, protectPath(domain.Name, path), noticeDirectoryProtected)
}

// removeProtection handles Save without the tick. A folder that is not protected has nothing
// to remove, and nothing is asked of the server.
func (site *site) removeProtection(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, path string) {
	_, isProtected, err := site.sites.ProtectedFolder(r.Context(), domain.Name, path)
	if err != nil {
		fail(w, err)
		return
	}
	if !isProtected {
		http.Redirect(w, r, protectedDirectoriesPath(domain.Name), http.StatusSeeOther)
		return
	}
	watcher := site.watchJobs(r, actor.Username, func(domain string) string { return "Remove the protection of " + sites.ShownFolder(domain, path) })
	err = site.sites.Unprotect(r.Context(), actor, domain.Name, path, watcher)
	site.answerProtectionChange(w, r, actor, domain, path, err, protectState{typed: r.PostForm}, protectedDirectoriesPath(domain.Name), noticeProtectionRemoved)
}

// deleteDirectoryUsers handles "Delete selected": the ticked users of the folder that is
// posted along.
func (site *site) deleteDirectoryUsers(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	path := r.PostFormValue(sites.FieldPath)
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, protectPath(domain.Name, path), http.StatusSeeOther)
		return
	}
	watcher := site.watchJobs(r, actor.Username, func(domain string) string { return "Delete users of " + sites.ShownFolder(domain, path) })
	err := site.sites.DeleteDirectoryUsers(r.Context(), actor, domain.Name, path, ticked, watcher)
	site.answerProtectionChange(w, r, actor, domain, path, err, protectState{ticked: ticked}, protectPath(domain.Name, path), noticeDirectoryUsersDeleted)
}

// answerProtectionChange answers a request that changed the protection of a folder or its
// users. err is what the sites answered. A refusal and a failure show the page again as state
// has it, with the reason; a change that was made leads onward with its notice.
func (site *site) answerProtectionChange(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, path string, err error, state protectState, onward, notice string) {
	if err == nil {
		sendOnWithNotice(w, r, onward, notice)
		return
	}
	why, isForPage := whyNotDone(w, actor, domain, err)
	if !isForPage {
		return
	}
	state.why = why
	site.showProtectDirectory(w, r, actor, domain, path, state)
}
