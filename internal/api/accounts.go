package api

import (
	"net/http"

	"serverpanel/internal/accounts"
)

// This file holds the accounts.
//
//	GET   /api/v1/accounts               every account, or those of ?role=admin|reseller|user
//	GET   /api/v1/accounts/{username}    one account
//	PATCH /api/v1/accounts/{username}    change what the body names: whether it is suspended

const messageWrongRole = "The role is admin, reseller or user."

func (api *handler) addAccountsRoutes() {
	api.add(route{
		method: http.MethodGet, path: "/api/v1/accounts", level: accounts.LevelAdmin,
		summary: "List every account, or those of ?role=admin|reseller|user.",
		status:  http.StatusOK, answer: AccountList{}, serve: plain(api.listAccounts),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/accounts/{username}", level: accounts.LevelAdmin,
		summary: "Show one account.",
		status:  http.StatusOK, answer: Account{}, serve: plain(api.showAccount),
	})
	api.add(route{
		method: http.MethodPatch, path: "/api/v1/accounts/{username}", level: accounts.LevelAdmin,
		activity: activityPhrase{what: "Change an account", when: asNoted},
		summary:  "Change what the body names of one account: whether it is suspended.",
		status:   http.StatusOK, answer: Account{}, serve: takes(api.changeAccount),
	})
}

// Account is one account as the API gives it. It holds no password hash and no comment.
type Account struct {
	Username    string `json:"username"`
	Role        string `json:"role"`
	Creator     string `json:"creator"`
	Email       string `json:"email"`
	Package     string `json:"package"`
	Suspended   bool   `json:"suspended"`
	NotFinished bool   `json:"not_finished"`
}

func accountOf(stored accounts.Account) Account {
	return Account{
		Username:    stored.Username,
		Role:        string(stored.Role),
		Creator:     stored.Creator,
		Email:       stored.Email,
		Package:     stored.PackageName,
		Suspended:   stored.Suspended,
		NotFinished: stored.NotFinished,
	}
}

// AccountList is the answer of the list. It is an object so that it can grow, by paging for one.
type AccountList struct {
	Accounts []Account `json:"accounts"`
}

// AccountChange is the body of PATCH: each field it holds is changed, each it leaves out stays.
type AccountChange struct {
	Suspended *bool `json:"suspended,omitempty"`
}

var everyRole = []accounts.Role{accounts.RoleAdmin, accounts.RoleReseller, accounts.RoleUser}

func (api *handler) listAccounts(w http.ResponseWriter, r *http.Request, from caller) {
	roles := everyRole
	if asked := accounts.Role(r.URL.Query().Get("role")); asked != "" {
		if asked != accounts.RoleAdmin && asked != accounts.RoleReseller && asked != accounts.RoleUser {
			answerError(w, http.StatusUnprocessableEntity, messageWrongRole)
			return
		}
		roles = []accounts.Role{asked}
	}
	list := AccountList{Accounts: []Account{}}
	for _, role := range roles {
		withRole, err := api.accounts.Accounts(r.Context(), from.account, accounts.LevelAdmin, role)
		if err != nil {
			answerServiceError(w, err)
			return
		}
		for _, stored := range withRole {
			list.Accounts = append(list.Accounts, accountOf(stored))
		}
	}
	answer(w, http.StatusOK, list)
}

func (api *handler) showAccount(w http.ResponseWriter, r *http.Request, from caller) {
	stored, err := api.accounts.Account(r.Context(), from.account, accounts.LevelAdmin, r.PathValue("username"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	answer(w, http.StatusOK, accountOf(stored))
}

// changeAccount sets the suspended mark to what the body says, whatever the mark was.
func (api *handler) changeAccount(w http.ResponseWriter, r *http.Request, from caller, change AccountChange) {
	username := r.PathValue("username")
	if change.Suspended != nil {
		err := api.accounts.SetSuspended(r.Context(), from.account, accounts.LevelAdmin, username, *change.Suspended)
		if err != nil {
			answerServiceError(w, err)
			return
		}
	}
	// The account service found the account, so the name in the address is a username as stored.
	stored, err := api.accounts.Account(r.Context(), from.account, accounts.LevelAdmin, username)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	if change.Suspended != nil {
		verb := "Unsuspend"
		if *change.Suspended {
			verb = "Suspend"
		}
		noteActivity(r, verb+" "+string(stored.Role)+" "+username, username)
	}
	answer(w, http.StatusOK, accountOf(stored))
}
