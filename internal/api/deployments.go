package api

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/deployments"
	"serverpanel/internal/sites"
)

// The sentences of the deployment routes' refusals.
const (
	messageCannotDeploy = "This token cannot deploy this domain."
	messageNoDeployment = "Not allowed, or there is no such domain or deployment."
)

// busyRetrySeconds is when a script may ask again after a deployment was refused because others run.
const busyRetrySeconds = "10"

// startedDeployment is the answer of the route that starts one.
type startedDeployment struct {
	Number int64 `json:"deployment"`
}

// deployment is one deployment as the API gives it. Took is in milliseconds, 0 while it runs;
// Result is "running", "ended well" or "failed".
type deployment struct {
	Number  int64     `json:"deployment"`
	Commit  string    `json:"commit"`
	Message string    `json:"message"`
	Started time.Time `json:"started"`
	Took    int64     `json:"took"`
	Result  string    `json:"result"`
}

func deploymentOf(run deployments.Run) deployment {
	return deployment{
		Number:  run.Number,
		Commit:  run.Commit,
		Message: run.Message,
		Started: run.Started.UTC(),
		Took:    run.Took.Milliseconds(),
		Result:  string(run.Result),
	}
}

// startDeployment starts what "Deploy now" starts, for the domain's account, and names the
// token as the one who started it. Like a deployment from the page it writes no Activity entry.
func (api *handler) startDeployment(w http.ResponseWriter, r *http.Request) {
	from := callerOf(r)
	domain, owner, mayDeploy := api.deployableDomain(w, r, from)
	if !mayDeploy || api.isRefusedForDisk(w, r, owner.Username) {
		return
	}
	startedBy := activity.StartedByToken(from.owner.Username, from.token.Name)
	number, err := api.deployments.Deploy(r.Context(), owner, domain.Name, startedBy)
	if err != nil {
		answerDeploymentError(w, err)
		return
	}
	answer(w, http.StatusAccepted, startedDeployment{Number: number})
}

// showDeployment answers how one deployment of the domain went, or goes.
func (api *handler) showDeployment(w http.ResponseWriter, r *http.Request) {
	domain, _, mayDeploy := api.deployableDomain(w, r, callerOf(r))
	if !mayDeploy {
		return
	}
	run, err := api.deployments.Numbered(r.Context(), domain.Name, r.PathValue("number"))
	if err != nil {
		answerDeploymentError(w, err)
		return
	}
	answer(w, http.StatusOK, deploymentOf(run))
}

// deployableDomain returns the finished domain the address names and its account, when the
// token may deploy it: a token that does everything any domain its owner may see at Admin level,
// a deploy token its own domain alone, either while that domain's account is not kept out.
// Anything else is answered here.
func (api *handler) deployableDomain(w http.ResponseWriter, r *http.Request, from caller) (sites.Domain, accounts.Account, bool) {
	named := r.PathValue("domain")
	isOwnDeployDomain := from.token.Can == apitokens.CanDeploy && from.token.Domain == named
	if from.token.Can != apitokens.CanEverything && !isOwnDeployDomain {
		answerError(w, http.StatusForbidden, messageCannotDeploy)
		return sites.Domain{}, accounts.Account{}, false
	}
	all, err := api.sites.All(r.Context())
	if err != nil {
		fail(w, err)
		return sites.Domain{}, accounts.Account{}, false
	}
	position := slices.IndexFunc(all, func(domain sites.Domain) bool { return domain.Name == named && !domain.NotFinished })
	if position < 0 {
		answerError(w, http.StatusForbidden, messageNoDeployment)
		return sites.Domain{}, accounts.Account{}, false
	}
	owner, err := api.accounts.Account(r.Context(), from.owner, accounts.LevelAdmin, all[position].Username)
	if err == nil {
		// Every token deploys as the domain's account, so it is kept out with that account, reading too.
		err = api.deployments.CheckNotKeptOut(r.Context(), owner.Username)
	}
	if err != nil {
		answerDeploymentError(w, err)
		return sites.Domain{}, accounts.Account{}, false
	}
	return all[position], owner, true
}

// answerDeploymentError answers a deployment that was not started or shown: 503 while others
// run, 403 for a domain without that deployment or an account that is kept out, and 500 for a
// failure of the panel.
func answerDeploymentError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, deployments.ErrBusy):
		w.Header().Set("Retry-After", busyRetrySeconds)
		answerError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, accounts.ErrNotAllowed):
		answerError(w, http.StatusForbidden, messageNoDeployment)
	default:
		fail(w, err)
	}
}
