package api

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/deployments"
	"serverpanel/internal/sites"
)

// This file holds the deployments a script starts and follows, for a CI run.
//
//	POST /api/v1/domains/{domain}/deployments            start a deployment, as "Deploy now" does
//	GET  /api/v1/domains/{domain}/deployments/{number}   how one deployment of the domain went
//
// A deploy token reaches these two routes of its own domain and nothing else.

func (api *handler) addDeploymentRoutes() {
	api.add(route{
		method: http.MethodPost, path: "/api/v1/domains/{domain}/deployments", level: accounts.LevelUser, reach: reachDeployers,
		activity: activityPhrase{what: "Deploy a site", when: asNotedWhenActing}, data: addsData,
		summary: "Start a deployment of the domain, as Deploy now does.",
		status:  http.StatusAccepted, answer: StartedDeployment{}, serve: plain(api.startDeployment),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/domains/{domain}/deployments/{number}", level: accounts.LevelUser, reach: reachDeployers,
		summary: "Show how one deployment of the domain went, or goes.",
		status:  http.StatusOK, answer: Deployment{}, serve: plain(api.showDeployment),
	})
}

// messageNoDeployment is the one refusal of a domain or deployment the caller may not see.
const messageNoDeployment = "Not allowed, or there is no such domain or deployment."

// busyRetrySeconds is when a script may ask again after a deployment was refused because others run.
const busyRetrySeconds = "10"

// StartedDeployment is the answer of the route that starts one.
type StartedDeployment struct {
	Number int64 `json:"deployment"`
}

// Deployment is one deployment as the API gives it. Took is in milliseconds, 0 while it runs;
// Result is "running", "ended well" or "failed".
type Deployment struct {
	Number  int64     `json:"deployment"`
	Commit  string    `json:"commit"`
	Message string    `json:"message"`
	Started time.Time `json:"started"`
	Took    int64     `json:"took"`
	Result  string    `json:"result"`
}

func deploymentOf(run deployments.Run) Deployment {
	return Deployment{
		Number:  run.Number,
		Commit:  run.Commit,
		Message: run.Message,
		Started: run.Started.UTC(),
		Took:    run.Took.Milliseconds(),
		Result:  string(run.Result),
	}
}

// startDeployment starts what "Deploy now" starts, for the domain's account, and names the caller
// as the one who started it. The domain's account is held to its disk space limit as well as the
// caller's own.
func (api *handler) startDeployment(w http.ResponseWriter, r *http.Request, from caller) {
	domain, owner, mayDeploy := api.deployableDomain(w, r, from)
	if !mayDeploy {
		return
	}
	if owner.Username != from.account.Username && api.isRefusedForDisk(w, r, owner.Username) {
		return
	}
	number, err := api.deployments.Deploy(r.Context(), owner, domain.Name, from.startedBy())
	if err != nil {
		answerDeploymentError(w, err)
		return
	}
	noteActivity(r, "Deploy "+domain.Name, owner.Username)
	answer(w, http.StatusAccepted, StartedDeployment{Number: number})
}

// showDeployment answers how one deployment of the domain went, or goes.
func (api *handler) showDeployment(w http.ResponseWriter, r *http.Request, from caller) {
	domain, _, mayDeploy := api.deployableDomain(w, r, from)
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

// deployableDomain returns the finished domain the address names and its account, when the caller
// may deploy it, while that account is not kept out. Anything else is answered here.
func (api *handler) deployableDomain(w http.ResponseWriter, r *http.Request, from caller) (sites.Domain, accounts.Account, bool) {
	domain, owner, err := api.domainOfOwnAccounts(r, from.account, r.PathValue("domain"))
	if err == nil {
		// Every caller deploys as the domain's account, so it is kept out with that account, reading too.
		err = api.deployments.CheckNotKeptOut(r.Context(), owner.Username)
	}
	if err != nil {
		answerDeploymentError(w, err)
		return sites.Domain{}, accounts.Account{}, false
	}
	return domain, owner, true
}

// domainOfOwnAccounts returns a finished domain and its account when the account is the caller's
// own or one the caller may see at its highest level, and accounts.ErrNotAllowed for any other
// name, which is also the answer for a domain that does not exist.
func (api *handler) domainOfOwnAccounts(r *http.Request, account accounts.Account, name string) (sites.Domain, accounts.Account, error) {
	all, err := api.sites.All(r.Context())
	if err != nil {
		return sites.Domain{}, accounts.Account{}, err
	}
	position := slices.IndexFunc(all, func(domain sites.Domain) bool { return domain.Name == name && !domain.NotFinished })
	if position < 0 {
		return sites.Domain{}, accounts.Account{}, accounts.ErrNotAllowed
	}
	if all[position].Username == account.Username {
		return all[position], account, nil
	}
	owner, err := api.accounts.Account(r.Context(), account, highestLevel(account), all[position].Username)
	return all[position], owner, err
}

// highestLevel is the highest of the levels an account has.
func highestLevel(account accounts.Account) accounts.Level {
	return accounts.Levels(account.Role)[0]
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
