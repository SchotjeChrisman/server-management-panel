package web

import (
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/gitservers"
	"serverpanel/internal/sites"
)

// This file holds Source control of Admin level (039): the git servers whose host keys the
// admin pinned, the only ones a deployment fetches from, and the deploy keys in use. The drawn
// providers with connected accounts are not built; each domain has a deploy key of its own.

var sourceControlPage = Link{Name: "Source control", Path: "/admin/source-control"}

const addGitServerTitle = "Add a git server"

func gitServerEditPath(number int64) string {
	return sourceControlPage.Path + "/" + strconv.FormatInt(number, 10) + "/edit"
}

func (site *site) addSourceControlRoutes(mux *http.ServeMux) {
	at := func(handler levelHandler) http.Handler { return site.at(accounts.LevelAdmin, handler) }
	mux.Handle("GET "+sourceControlPage.Path, at(site.showSourceControl))
	mux.Handle("GET "+sourceControlPage.Path+"/add", at(site.showAddGitServer))
	mux.Handle("POST "+sourceControlPage.Path+"/add", at(site.addGitServer))
	mux.Handle("GET "+sourceControlPage.Path+"/{number}/edit", at(site.showEditGitServer))
	mux.Handle("POST "+sourceControlPage.Path+"/{number}/edit", at(site.editGitServer))
	mux.Handle("POST "+sourceControlPage.Path+"/delete", at(site.deleteGitServers))
}

// SourceControl is the data of the page "source-control".
type SourceControl struct {
	List TickedList
	Keys Table
}

func (site *site) showSourceControl(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showSourceControlWith(w, r, actor, http.StatusOK, nil, Alert{})
}

// showSourceControlWith shows the page. After a refused delete, ticked holds the rows that were
// ticked and message says why nothing was deleted.
func (site *site) showSourceControlWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, ticked []string, message Alert) {
	servers, err := site.gitServers.All(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	uses, err := site.deployments.Uses(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	keys, err := site.deployments.KeysInUse(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	table := Table{Label: "Git servers", Columns: []Column{{Title: "Host"}, {Title: "Fingerprints"}, {Title: "Used by"}}}
	for _, server := range servers {
		number := strconv.FormatInt(server.Number, 10)
		fingerprints := make([]string, len(server.Keys))
		for position, key := range server.Keys {
			fingerprints[position] = key.Fingerprint()
		}
		table.Rows = append(table.Rows, Row{Key: number, Label: server.KnownHostsName(), Ticked: slices.Contains(ticked, number), Cells: []Cell{
			{Text: server.KnownHostsName(), Path: gitServerEditPath(server.Number)},
			{Text: strings.Join(fingerprints, " ")},
			{Text: counted(uses[server.Place], "site")},
		}})
	}
	keyTable := Table{Label: "Deploy keys in use", Columns: []Column{{Title: "Domain"}, {Title: "Account"}, {Title: "Fingerprint"}}}
	for _, key := range keys {
		keyTable.Rows = append(keyTable.Rows, Row{Cells: []Cell{{Text: key.Domain}, {Text: key.Username}, {Text: key.Fingerprint}}})
	}
	toolbar := Toolbar{Buttons: []ToolbarButton{{Label: addGitServerTitle, Path: sourceControlPage.Path + "/add"}}}
	question := ConfirmDialog{
		Title:   "Delete the ticked git servers?",
		Text:    "Sites can no longer deploy from them. A server that a site deploys from is not deleted.",
		Confirm: "Delete selected",
		PostsTo: sourceControlPage.Path + "/delete",
	}
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "source-control", Page{
		Title:       sourceControlPage.Name,
		Description: "The git servers sites may deploy from over SSH. A deployment trusts only the host keys pinned here.",
		Breadcrumb:  []Link{levelLink(accounts.LevelAdmin)},
		Message:     message,
		Content:     SourceControl{List: newTickedList(table, toolbar, question), Keys: keyTable},
	})
}

// hostKeysField is the box the host key lines are pasted into.
func hostKeysField(value string) Field {
	return Field{
		Kind: Textarea, Name: gitservers.FieldKeys, Label: "Host key lines", Value: value, Rows: 5, IsCode: true, Required: true,
		Help: "What ssh-keyscan <host> prints, without the host in front: one line per key, such as ssh-ed25519 AAAA... " +
			"Compare the fingerprints on the list with the ones the provider publishes.",
	}
}

func gitServerForm(host, port, keys string) Form {
	return Form{
		Action:     sourceControlPage.Path + "/add",
		Submit:     "Add",
		CancelPath: sourceControlPage.Path,
		IsCode:     true,
		Fields: []Field{
			{Kind: Text, Name: gitservers.FieldHost, Label: "Host", Value: host, Required: true, IsCode: true, Autocomplete: "off", Placeholder: "github.com"},
			{Kind: Text, Name: gitservers.FieldPort, Label: "Port", Value: port, IsCode: true, Autocomplete: "off", Placeholder: "22", Help: "Empty for 22."},
			hostKeysField(keys),
		},
	}
}

func (site *site) showAddGitServer(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	showGitServerForm(w, r, actor, addGitServerTitle, "", gitServerForm("", "", ""), notDone{status: http.StatusOK})
}

func showGitServerForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, title, description string, form Form, why notDone) {
	if why.fieldError != nil {
		form = form.withError(why.fieldError)
	}
	showInFrame(w, r, why.status, actor, accounts.LevelAdmin, "one-form", Page{
		Title:       title,
		Description: description,
		Breadcrumb:  []Link{levelLink(accounts.LevelAdmin), sourceControlPage},
		Message:     why.message,
		Content:     form,
	})
}

func (site *site) addGitServer(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	host, port, keys := r.PostFormValue(gitservers.FieldHost), r.PostFormValue(gitservers.FieldPort), r.PostFormValue(gitservers.FieldKeys)
	err := site.gitServers.Add(r.Context(), host, port, keys)
	if err == nil {
		sendOnWithNotice(w, r, sourceControlPage.Path, noticeGitServerAdded)
		return
	}
	if why, isForPage := whyServerChangeNotDone(w, err); isForPage {
		showGitServerForm(w, r, actor, addGitServerTitle, "", gitServerForm(host, port, keys), why)
	}
}

// editGitServerForm changes the host key lines of a server and nothing else.
func editGitServerForm(server gitservers.Server, keys string) (title, description string, form Form) {
	form = Form{
		Action: gitServerEditPath(server.Number), Submit: "Save", CancelPath: sourceControlPage.Path, IsCode: true,
		Fields: []Field{hostKeysField(keys)},
	}
	return "Edit " + server.KnownHostsName(), "The host and the port stay, and so do the sites that deploy from them; only the host key lines change.", form
}

func keyLinesOf(server gitservers.Server) string {
	lines := make([]string, len(server.Keys))
	for position, key := range server.Keys {
		lines[position] = key.Line()
	}
	return strings.Join(lines, "\n")
}

func (site *site) showEditGitServer(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	server, err := site.gitServers.Numbered(r.Context(), r.PathValue("number"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	title, description, form := editGitServerForm(server, keyLinesOf(server))
	showGitServerForm(w, r, actor, title, description, form, notDone{status: http.StatusOK})
}

func (site *site) editGitServer(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	server, err := site.gitServers.Numbered(r.Context(), r.PathValue("number"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	keys := r.PostFormValue(gitservers.FieldKeys)
	err = site.gitServers.EditKeys(r.Context(), server.Number, keys)
	if err == nil {
		sendOnWithNotice(w, r, sourceControlPage.Path, noticeGitServerSaved)
		return
	}
	if why, isForPage := whyServerChangeNotDone(w, err); isForPage {
		title, description, form := editGitServerForm(server, keys)
		showGitServerForm(w, r, actor, title, description, form, why)
	}
}

func (site *site) deleteGitServers(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, sourceControlPage.Path, http.StatusSeeOther)
		return
	}
	uses, err := site.deployments.Uses(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	err = site.gitServers.Delete(r.Context(), ticked, uses)
	if err == nil {
		sendOnWithNotice(w, r, sourceControlPage.Path, noticeGitServersDeleted)
		return
	}
	if why, isForPage := whyServerChangeNotDone(w, err); isForPage {
		if why.fieldError != nil {
			why.message = refusalMessage(why.fieldError)
		}
		site.showSourceControlWith(w, r, actor, why.status, ticked, why.message)
	}
}

// whyServerChangeNotDone sorts the error a change of the git servers or the backup storages was
// answered with, as whyNotDone does for a domain: a failure of the server and a refusal are for
// the page to show; anything else is answered here, and isForPage is false.
func whyServerChangeNotDone(w http.ResponseWriter, err error) (why notDone, isForPage bool) {
	var failed *sites.FailedError
	if errors.As(err, &failed) {
		log.Printf("a change of the server's settings failed: %v", err)
		message := Alert{Kind: Failure, Title: "The server did not do this", Text: failed.Reason}
		return notDone{status: http.StatusInternalServerError, message: message}, true
	}
	fieldError := errorForForm(w, err)
	if fieldError == nil {
		return notDone{}, false
	}
	return notDone{status: statusRefusedForm, fieldError: fieldError}, true
}
