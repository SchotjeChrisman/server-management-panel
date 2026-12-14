package web

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/deployments"
	"serverpanel/internal/sites"
)

// This file holds Deployments of User level (142): a domain's repository, its deploy key and
// script, and the history of its deployments with each one's output. A deployment runs in the
// background; while one runs the page loads again every 2 seconds. Deployments write no
// Activity entry: like an upload they change the account's own content, and they have their own
// history.

const deploymentsTitle = "Deployments"

func deploymentsPath(domain string) string {
	return "/user/domains/" + domain + "/deployments"
}

func deploymentPath(domain string, number int64) string {
	return deploymentsPath(domain) + "/" + strconv.FormatInt(number, 10)
}

func (site *site) addDeploymentRoutes(mux *http.ServeMux) {
	const page = domainPagesPath + "deployments"
	mux.Handle("GET "+page, site.atFinishedDomain(site.showDeployments))
	mux.Handle("GET "+page+"/edit", site.atFinishedDomain(site.showRepositoryForm))
	mux.Handle("POST "+page+"/edit", site.atFinishedDomain(site.saveRepository))
	mux.Handle("POST "+page+"/key", site.atFinishedDomain(site.makeDeployKey))
	mux.Handle("POST "+page+"/script", site.atFinishedDomain(site.saveDeployScript))
	mux.Handle("POST "+page+"/deploy", site.atFinishedDomain(site.deployNow))
	mux.Handle("POST "+page+"/{number}/again", site.atFinishedDomain(site.deployAgain))
	mux.Handle("GET "+page+"/{number}", site.atFinishedDomain(site.showDeploymentOutput))
	mux.Handle("POST "+page+"/remove", site.atFinishedDomain(site.removeDeployment))
}

// DeploymentsPage is the data of the page "deployments". Without a repository only SetUpPath
// is shown.
type DeploymentsPage struct {
	HasRepository bool
	SetUpPath     string
	Repository    []Detail
	EditPath      string
	// KeyLine is the deploy key as the git server takes it, with the panel's comment.
	KeyLine    string
	NewKeyPath string
	Script     Form
	DeployPath string
	History    Table
	Remove     ConfirmDialog
}

func (site *site) showDeployments(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	site.showDeploymentsWith(w, r, actor, domain, notDone{status: http.StatusOK}, "")
}

// showDeploymentsWith shows the page; why is the answer's status and what was not done, and
// typedScript the script as typed into a form that was refused.
func (site *site) showDeploymentsWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, why notDone, typedScript string) {
	deployment, found, err := site.deployments.Of(r.Context(), domain.Name)
	if err != nil {
		fail(w, err)
		return
	}
	page := Page{Title: deploymentsTitle, Breadcrumb: domainBreadcrumb(domain.Name), Message: why.message}
	path := deploymentsPath(domain.Name)
	if !found {
		page.Content = DeploymentsPage{SetUpPath: path + "/edit"}
		showInFrame(w, r, why.status, actor, accounts.LevelUser, "deployments", page)
		return
	}
	runs, err := site.deployments.Runs(r.Context(), domain.Name)
	if err != nil {
		fail(w, err)
		return
	}
	if why.fieldError == nil {
		typedScript = deployment.Script
	}
	script := Form{
		Action: path + "/script",
		Submit: "Save script",
		Fields: []Field{{
			Kind: Textarea, Name: deployments.FieldScript, Label: "Deploy script", Value: typedScript, Rows: 5, IsCode: true,
			Help: "Runs with /bin/sh in public_html as " + domain.Username + " after each checkout. Empty: nothing runs.",
		}},
	}
	if why.fieldError != nil {
		script = script.withError(why.fieldError)
	}
	page.Content = DeploymentsPage{
		HasRepository: true,
		Repository: []Detail{
			{Term: "Repository", Value: Cell{Text: deployment.Repository}},
			{Term: "Branch", Value: Cell{Text: deployment.Branch}},
			{Term: "Deploys", Value: Cell{Text: "When Deploy now is pressed or the API is called"}},
			{Term: "Keeps", Value: Cell{Text: "The last 20 deployments; each can be deployed again"}},
		},
		EditPath:   path + "/edit",
		KeyLine:    "ssh-ed25519 " + deployment.PublicKey + " " + domain.Name + " deploy key",
		NewKeyPath: path + "/key",
		Script:     script,
		DeployPath: path + "/deploy",
		History:    historyTable(domain.Name, runs),
		Remove: ConfirmDialog{
			ID: "confirm-remove", Form: "remove-deployment", PostsTo: path + "/remove", Confirm: "Remove deployment",
			Title: "Remove the deployment?",
			Text:  "The repository, the script and the history go. The files in public_html and the deploy folder stay.",
		},
	}
	if isAnyRunning(runs) {
		w.Header().Set("Refresh", secondsBetweenReloads)
	}
	showInFrame(w, r, why.status, actor, accounts.LevelUser, "deployments", page)
}

func isAnyRunning(runs []deployments.Run) bool {
	for _, run := range runs {
		if run.Result == deployments.Running {
			return true
		}
	}
	return false
}

// shortCommitDigits is how much of a commit the history shows, as git does.
const shortCommitDigits = 7

// historyTable is the history of a domain, newest first, each row with its output and, when it
// came as far as a commit, "Deploy this commit again".
func historyTable(domain string, runs []deployments.Run) Table {
	table := Table{
		Label:   "History",
		Columns: []Column{{Title: "Commit"}, {Title: "Message"}, {Title: "Started"}, {Title: "Took"}, {Title: "Result"}},
	}
	for _, run := range runs {
		number := strconv.FormatInt(run.Number, 10)
		menu := RowMenu{ID: "deployment-" + number, Label: "Actions for deployment " + number, Items: []MenuItem{
			{Label: "Show output", Path: deploymentPath(domain, run.Number)},
		}}
		if run.Commit != "" {
			menu.Items = append(menu.Items, MenuItem{Label: "Deploy this commit again", PostsTo: deploymentPath(domain, run.Number) + "/again"})
		}
		table.Rows = append(table.Rows, Row{Key: number, Menu: menu, Cells: []Cell{
			{Text: shortCommit(run.Commit), Path: deploymentPath(domain, run.Number)},
			{Text: run.Message},
			{Text: momentText(run.Started)},
			{Text: runTookText(run)},
			{Status: runStatus(run)},
		}})
	}
	return table
}

func shortCommit(commit string) string {
	if len(commit) > shortCommitDigits {
		return commit[:shortCommitDigits]
	}
	return commit
}

// runTookText is how long a deployment took, as Activity writes it; one that runs took nothing yet.
func runTookText(run deployments.Run) string {
	if run.Result == deployments.Running {
		return ""
	}
	if run.Took < time.Minute {
		return strconv.Itoa(int(run.Took/time.Second)) + " s"
	}
	return strconv.Itoa(int(run.Took/time.Minute)) + " min"
}

// runStatus is the label of a deployment: the newest that ended well is live, the earlier ones
// that did were replaced.
func runStatus(run deployments.Run) Status {
	switch {
	case run.Result == deployments.Running:
		return Running
	case run.IsLive:
		return Live
	case run.Result == deployments.EndedWell:
		return Replaced
	}
	return Failed
}

// repositoryForm is the form that sets the repository, with what was typed or stored.
func repositoryForm(domain, repository, branch string) Form {
	return Form{
		Action:     deploymentsPath(domain) + "/edit",
		Submit:     "Save",
		CancelPath: deploymentsPath(domain),
		IsCode:     true,
		Fields: []Field{
			{
				Kind: Text, Name: deployments.FieldRepository, Label: "Repository", Value: repository, Required: true, IsCode: true, Autocomplete: "off",
				Placeholder: "git@github.com:example/site.git",
				Help:        "An SSH address of a git server the administrator added to Source control. The first save makes the deploy key.",
			},
			{Kind: Text, Name: deployments.FieldBranch, Label: "Branch", Value: branch, Required: true, IsCode: true, Autocomplete: "off"},
		},
	}
}

func (site *site) showRepositoryForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	deployment, found, err := site.deployments.Of(r.Context(), domain.Name)
	if err != nil {
		fail(w, err)
		return
	}
	if !found {
		deployment.Branch = "main"
	}
	showRepositoryPage(w, r, actor, domain, repositoryForm(domain.Name, deployment.Repository, deployment.Branch), notDone{status: http.StatusOK})
}

func showRepositoryPage(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, form Form, why notDone) {
	if why.fieldError != nil {
		form = form.withError(why.fieldError)
	}
	showInFrame(w, r, why.status, actor, accounts.LevelUser, "one-form", Page{
		Title:      "Edit repository",
		Breadcrumb: domainBreadcrumb(domain.Name, Link{Name: deploymentsTitle, Path: deploymentsPath(domain.Name)}),
		Message:    why.message,
		Content:    form,
	})
}

func (site *site) saveRepository(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	repository, branch := r.PostFormValue(deployments.FieldRepository), r.PostFormValue(deployments.FieldBranch)
	err := site.deployments.SaveRepository(r.Context(), domain.Username, domain.Name, repository, branch)
	if err == nil {
		sendOnWithNotice(w, r, deploymentsPath(domain.Name), noticeRepositorySaved)
		return
	}
	if why, isForPage := whyNotDone(w, actor, domain, err); isForPage {
		showRepositoryPage(w, r, actor, domain, repositoryForm(domain.Name, repository, branch), why)
	}
}

func (site *site) makeDeployKey(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	err := site.deployments.MakeNewKey(r.Context(), domain.Username, domain.Name)
	site.answerDeploymentChange(w, r, actor, domain, err, noticeKeyMade)
}

func (site *site) saveDeployScript(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	script := r.PostFormValue(deployments.FieldScript)
	err := site.deployments.SaveScript(r.Context(), domain.Name, script)
	if err == nil {
		sendOnWithNotice(w, r, deploymentsPath(domain.Name), noticeScriptSaved)
		return
	}
	if why, isForPage := whyNotDone(w, actor, domain, err); isForPage {
		site.showDeploymentsWith(w, r, actor, domain, why, script)
	}
}

func (site *site) removeDeployment(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	err := site.deployments.Remove(r.Context(), domain.Name)
	site.answerDeploymentChange(w, r, actor, domain, err, noticeDeploymentRemoved)
}

// answerDeploymentChange answers a change of the page that has no form of its own: on to the
// notice, or the page with why it was not done.
func (site *site) answerDeploymentChange(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, err error, notice string) {
	if err == nil {
		sendOnWithNotice(w, r, deploymentsPath(domain.Name), notice)
		return
	}
	if why, isForPage := whyNotDone(w, actor, domain, err); isForPage {
		if why.fieldError != nil {
			why.message, why.fieldError = refusalMessage(why.fieldError), nil
		}
		site.showDeploymentsWith(w, r, actor, domain, why, "")
	}
}

func (site *site) deployNow(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	_, err := site.deployments.Deploy(r.Context(), actor, domain.Name, startedBy(sessionOf(r)))
	answerDeployStart(w, r, domain, err)
}

func (site *site) deployAgain(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	_, err := site.deployments.DeployAgain(r.Context(), actor, domain.Name, r.PathValue("number"), startedBy(sessionOf(r)))
	answerDeployStart(w, r, domain, err)
}

// deployBusyRetrySeconds is when the browser may ask again after a deployment was refused
// because others run.
const deployBusyRetrySeconds = "10"

// answerDeployStart answers "Deploy now" and "Deploy this commit again".
func answerDeployStart(w http.ResponseWriter, r *http.Request, domain sites.Domain, err error) {
	switch {
	case err == nil:
		sendOnWithNotice(w, r, deploymentsPath(domain.Name), noticeDeploymentStarted)
	case errors.Is(err, deployments.ErrBusy):
		w.Header().Set("Retry-After", deployBusyRetrySeconds)
		showProblem(w, http.StatusServiceUnavailable, Problem{
			Title: "The server is busy", Text: err.Error(), Back: Link{Name: "Back to Deployments", Path: deploymentsPath(domain.Name)},
		})
	default:
		answerServiceError(w, err)
	}
}

// DeploymentOutput is the data of the page "deployment-output".
type DeploymentOutput struct {
	Output   string
	BackPath string
}

// showDeploymentOutput shows the kept output of one deployment of the domain, each byte outside
// the printable ones written '?' when it was kept, and escaped like every text.
func (site *site) showDeploymentOutput(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	run, err := site.deployments.Numbered(r.Context(), domain.Name, r.PathValue("number"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	description := "Started by " + run.StartedBy + " at " + momentText(run.Started)
	if took := runTookText(run); took != "" {
		description += ", took " + took
	}
	if run.Result == deployments.Running {
		w.Header().Set("Refresh", secondsBetweenReloads)
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelUser, "deployment-output", Page{
		Title:       "Deployment " + strconv.FormatInt(run.Number, 10),
		TitleLabel:  runStatus(run),
		Description: description + ".",
		Breadcrumb:  domainBreadcrumb(domain.Name, Link{Name: deploymentsTitle, Path: deploymentsPath(domain.Name)}),
		Content:     DeploymentOutput{Output: run.Output, BackPath: deploymentsPath(domain.Name)},
	})
}
