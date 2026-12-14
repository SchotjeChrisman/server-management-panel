package api

import (
	"context"
	"errors"
	"maps"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
)

// This file holds the accounts of one role at one level, as the pages list them. With a base of
// /api/v1/admin/resellers the routes are:
//
//	GET    /api/v1/admin/resellers                        the list, with what each uses and has
//	POST   /api/v1/admin/resellers                        create one (create.go); not at Admin level for users
//	GET    /api/v1/admin/resellers/{username}             one account, with its domains and address
//	PATCH  /api/v1/admin/resellers/{username}             give it a package, suspend or unsuspend it
//	PUT    /api/v1/admin/resellers/{username}/limits      set its limits by hand
//	GET    /api/v1/admin/resellers/{username}/deletion    every account a delete of it removes
//	DELETE /api/v1/admin/resellers/{username}             delete it, a reseller with its users
//	GET    /api/v1/admin/resellers/{username}/comment     the comment kept on it
//	PUT    /api/v1/admin/resellers/{username}/comment     keep another comment on it
//	POST   /api/v1/admin/resellers/{username}/sessions    sign in as it; not for admins
//
// An account of another role is not found under a base: /api/v1/admin/resellers/alice answers 403
// for the user alice, as the pages of resellers do. Beside them, POST /api/v1/{admin|reseller}/passwords
// sets the password of any account the caller reaches at that level, named in the body as on the
// page where its name is typed.

// accountSet is the accounts of one role at one level, and where their routes are.
type accountSet struct {
	level accounts.Level
	role  accounts.Role
	base  string
}

var accountSets = []accountSet{
	{level: accounts.LevelAdmin, role: accounts.RoleAdmin, base: "/api/v1/admin/admins"},
	{level: accounts.LevelAdmin, role: accounts.RoleReseller, base: "/api/v1/admin/resellers"},
	{level: accounts.LevelAdmin, role: accounts.RoleUser, base: "/api/v1/admin/users"},
	{level: accounts.LevelReseller, role: accounts.RoleUser, base: "/api/v1/reseller/users"},
}

// passwordBases are where the passwords of other accounts are set, by level.
var passwordBases = map[accounts.Level]string{
	accounts.LevelAdmin:    "/api/v1/admin/passwords",
	accounts.LevelReseller: "/api/v1/reseller/passwords",
}

func (api *handler) addAccountsRoutes() {
	for _, set := range accountSets {
		api.addAccountSetRoutes(set)
	}
	for _, level := range []accounts.Level{accounts.LevelAdmin, accounts.LevelReseller} {
		api.add(route{
			method: http.MethodPost, path: passwordBases[level], level: level,
			activity: activityPhrase{what: "Set a password", when: asNoted},
			summary:  "Set the password of an account the caller reaches at this level; turn_off_two_step also turns off its two-step sign-in, but not an admin's.",
			status:   http.StatusNoContent, serve: takes(func(w http.ResponseWriter, r *http.Request, from caller, form PasswordForm) {
				api.setPassword(w, r, from, level, form)
			}),
		})
	}
}

func (api *handler) addAccountSetRoutes(set accountSet) {
	one := set.base + "/{username}"
	role := string(set.role)
	api.add(route{
		method: http.MethodGet, path: set.base, level: set.level,
		summary: "List the " + role + "s, each with its limits, what it uses and how many users and domains it has.",
		status:  http.StatusOK, answer: ManagedAccountList{}, serve: plain(set.handle(api.listManaged)),
	})
	api.add(route{
		method: http.MethodGet, path: one, level: set.level,
		summary: "Show one " + role + ", with its own domains and its address.",
		status:  http.StatusOK, answer: AccountDetails{}, serve: plain(set.handle(api.showManaged)),
	})
	api.add(route{
		method: http.MethodPatch, path: one, level: set.level,
		activity: activityPhrase{what: "Change " + role, when: asNoted},
		summary:  "Change one thing of one " + role + ": give it one of the caller's packages, or set whether it is suspended. A body with both is refused.",
		status:   http.StatusOK, answer: ManagedAccount{}, serve: takes(handleBody(set, api.changeManaged)),
	})
	api.add(route{
		method: http.MethodPut, path: one + "/limits", level: set.level,
		activity: activityPhrase{what: "Modify " + role, when: always},
		summary:  "Set every limit of one " + role + " by hand; it no longer names a package. A null number is unlimited; a limit left out is refused.",
		status:   http.StatusOK, answer: ManagedAccount{}, serve: takes(handleBody(set, api.setManagedLimits)),
	})
	api.add(route{
		method: http.MethodGet, path: one + "/deletion", level: set.level,
		summary: "List every account a delete of this " + role + " removes, a reseller's users before it, or answer why it cannot be deleted.",
		status:  http.StatusOK, answer: Deletion{}, serve: plain(set.handle(api.showDeletion)),
	})
	api.add(route{
		method: http.MethodDelete, path: one, level: set.level,
		activity: activityPhrase{what: "Delete " + role, when: asNoted},
		summary:  "Delete one " + role + " with its sites, mail and databases; a reseller goes with its users. This cannot be undone.",
		status:   http.StatusNoContent, serve: plain(set.handle(api.deleteManaged)),
	})
	api.add(route{
		method: http.MethodGet, path: one + "/comment", level: set.level,
		summary: "Show the comment kept on one " + role + ". Its owner never sees it.",
		status:  http.StatusOK, answer: Comment{}, serve: plain(set.handle(api.showComment)),
	})
	api.add(route{
		method: http.MethodPut, path: one + "/comment", level: set.level,
		activity: activityPhrase{what: "Save the comments on " + role, when: fromActingCaller},
		summary:  "Keep another comment on one " + role + ".",
		status:   http.StatusOK, answer: Comment{}, serve: takes(handleBody(set, api.saveComment)),
	})
	if set.createsAccounts() {
		api.addCreateRoute(set)
		api.addWelcomeRoutes(set)
	}
	// Nobody signs in as an admin.
	if set.role != accounts.RoleAdmin {
		api.add(route{
			method: http.MethodPost, path: one + "/sessions", level: set.level,
			activity: activityPhrase{what: "Sign in as", when: always},
			summary:  "Sign in as the " + role + ": a new session in which the caller works as it. The caller's own session stays, unless end_own_session asks otherwise.",
			status:   http.StatusCreated, answer: SignedIn{}, serve: takes(handleBody(set, api.signInAs)),
		})
	}
}

// handle gives a handler of a set the set.
func (set accountSet) handle(handle func(w http.ResponseWriter, r *http.Request, from caller, set accountSet)) func(http.ResponseWriter, *http.Request, caller) {
	return func(w http.ResponseWriter, r *http.Request, from caller) { handle(w, r, from, set) }
}

// handleBody gives a handler of a set that reads a body the set.
func handleBody[T any](set accountSet, handle func(w http.ResponseWriter, r *http.Request, from caller, set accountSet, body T)) func(http.ResponseWriter, *http.Request, caller, T) {
	return func(w http.ResponseWriter, r *http.Request, from caller, body T) { handle(w, r, from, set, body) }
}

// Account is an account as a session names it. It holds no password hash and no comment.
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

// ManagedAccount is an account as the list of its role shows it. Package is "" for limits set by
// hand. Users is how many users a reseller created, 0 for the others; Domains is how many domains
// the account has, a reseller's with those of its users, as they count against its limit.
type ManagedAccount struct {
	Username              string `json:"username"`
	Role                  string `json:"role"`
	Creator               string `json:"creator"`
	Email                 string `json:"email"`
	Package               string `json:"package"`
	Suspended             bool   `json:"suspended"`
	SuspendedForBandwidth bool   `json:"suspended_for_bandwidth"`
	NotFinished           bool   `json:"not_finished"`
	Limits                Limits `json:"limits"`
	Usage                 Usage  `json:"usage"`
	Users                 int    `json:"users"`
	Domains               int    `json:"domains"`
}

// ManagedAccountList is the answer of a list.
type ManagedAccountList struct {
	Accounts []ManagedAccount `json:"accounts"`
}

// AccountDetails is one account with its own domains, the first made first, and the address its
// sites answer on, "" while it has none.
type AccountDetails struct {
	Account    ManagedAccount `json:"account"`
	OwnDomains []string       `json:"own_domains"`
	IP         string         `json:"ip"`
}

// AccountChange is the body of PATCH: the one field it holds is changed. Both at once are refused,
// so that a refusal of the second never leaves the first changed.
type AccountChange struct {
	Package   *string `json:"package,omitempty"`
	Suspended *bool   `json:"suspended,omitempty"`
}

// Deletion is every account a delete removes, in the order they go.
type Deletion struct {
	Accounts []string `json:"accounts"`
}

// Comment is the comment kept on an account.
type Comment struct {
	Comment string `json:"comment"`
}

// PasswordForm is the body that sets the password of another account.
type PasswordForm struct {
	Username       string `json:"username"`
	Password       string `json:"password"`
	RepeatPassword string `json:"repeat_password"`
	TurnOffTwoStep bool   `json:"turn_off_two_step,omitempty"`
}

// SignInAsForm is the body of sign in as. With EndOwnSession the caller's own session ends, as on
// the pages; an API token has no session to end.
type SignInAsForm struct {
	EndOwnSession bool `json:"end_own_session,omitempty"`
}

// accountFigures is what the lists show beside an account, read once for a whole answer.
type accountFigures struct {
	usage                   func(username string) Usage
	isSuspendedForBandwidth func(username string) bool
	users                   map[string]int
	domains                 map[string]int
}

// figuresFor reads what the list of a set shows beside each account. A reseller's domains are its
// own and those of its users with them.
func (api *handler) figuresFor(ctx context.Context, from caller, set accountSet) (accountFigures, error) {
	counted, err := api.usage.Figures(ctx)
	if err != nil {
		return accountFigures{}, err
	}
	own, err := api.sites.Counts(ctx)
	if err != nil {
		return accountFigures{}, err
	}
	figures := accountFigures{
		usage:                   func(username string) Usage { return usageOf(counted.Of(username)) },
		isSuspendedForBandwidth: counted.IsSuspendedForBandwidth,
		users:                   map[string]int{},
		domains:                 own,
	}
	if set.role != accounts.RoleReseller {
		return figures, nil
	}
	users, err := api.accounts.Accounts(ctx, from.account, set.level, accounts.RoleUser)
	if err != nil {
		return accountFigures{}, err
	}
	figures.domains = maps.Clone(own)
	for _, user := range users {
		figures.users[user.Creator]++
		figures.domains[user.Creator] += own[user.Username]
	}
	return figures, nil
}

func (figures accountFigures) managed(stored accounts.Account) ManagedAccount {
	limits := LimitsOf(stored.Limits)
	if stored.Role == accounts.RoleUser {
		limits = limitsOfUser(stored.Limits)
	}
	return ManagedAccount{
		Username: stored.Username, Role: string(stored.Role), Creator: stored.Creator, Email: stored.Email,
		Package: stored.PackageName, Suspended: stored.Suspended, NotFinished: stored.NotFinished,
		SuspendedForBandwidth: figures.isSuspendedForBandwidth(stored.Username),
		Limits:                limits, Usage: figures.usage(stored.Username),
		Users: figures.users[stored.Username], Domains: figures.domains[stored.Username],
	}
}

// accountIn returns the account of the set whose username is in the path. One the caller does not
// reach at the set's level, or of another role, is not allowed.
func (api *handler) accountIn(r *http.Request, from caller, set accountSet) (accounts.Account, error) {
	stored, err := api.accounts.Account(r.Context(), from.account, set.level, r.PathValue("username"))
	if err != nil {
		return accounts.Account{}, err
	}
	if stored.Role != set.role {
		return accounts.Account{}, accounts.ErrNotAllowed
	}
	return stored, nil
}

// answerManaged answers with the account of the set in the path as it stands now.
func (api *handler) answerManaged(w http.ResponseWriter, r *http.Request, from caller, set accountSet) {
	stored, err := api.accountIn(r, from, set)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	figures, err := api.figuresFor(r.Context(), from, set)
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, http.StatusOK, figures.managed(stored))
}

func (api *handler) listManaged(w http.ResponseWriter, r *http.Request, from caller, set accountSet) {
	listed, err := api.accounts.Accounts(r.Context(), from.account, set.level, set.role)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	figures, err := api.figuresFor(r.Context(), from, set)
	if err != nil {
		fail(w, err)
		return
	}
	list := ManagedAccountList{Accounts: []ManagedAccount{}}
	for _, stored := range listed {
		list.Accounts = append(list.Accounts, figures.managed(stored))
	}
	answer(w, http.StatusOK, list)
}

func (api *handler) showManaged(w http.ResponseWriter, r *http.Request, from caller, set accountSet) {
	stored, err := api.accountIn(r, from, set)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	figures, err := api.figuresFor(r.Context(), from, set)
	if err != nil {
		fail(w, err)
		return
	}
	domains, err := api.sites.Of(r.Context(), stored.Username)
	if err != nil {
		fail(w, err)
		return
	}
	address, _, err := api.ips.AddressOf(r.Context(), stored)
	if err != nil {
		fail(w, err)
		return
	}
	details := AccountDetails{Account: figures.managed(stored), OwnDomains: domainNames(domains), IP: address}
	answer(w, http.StatusOK, details)
}

func domainNames(domains []sites.Domain) []string {
	names := []string{}
	for _, domain := range domains {
		names = append(names, domain.Name)
	}
	return names
}

func (api *handler) changeManaged(w http.ResponseWriter, r *http.Request, from caller, set accountSet, change AccountChange) {
	stored, err := api.accountIn(r, from, set)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	if change.Package != nil && change.Suspended != nil {
		answerError(w, http.StatusUnprocessableEntity, messageOneChange)
		return
	}
	// The account service found the account, so its name is a username as stored.
	named := string(stored.Role) + " " + stored.Username
	if change.Package != nil {
		if err := api.accounts.GivePackage(r.Context(), from.account, set.level, stored.Username, *change.Package); err != nil {
			answerServiceError(w, err)
			return
		}
		noteActivity(r, "Modify "+named, stored.Username)
	}
	if change.Suspended != nil {
		if err := api.accounts.SetSuspended(r.Context(), from.account, set.level, stored.Username, *change.Suspended); err != nil {
			answerServiceError(w, err)
			return
		}
		verb := "Unsuspend"
		if *change.Suspended {
			verb = "Suspend"
		}
		noteActivity(r, verb+" "+named, stored.Username)
	}
	api.answerManaged(w, r, from, set)
}

func (api *handler) setManagedLimits(w http.ResponseWriter, r *http.Request, from caller, set accountSet, limits Limits) {
	stored, err := api.accountIn(r, from, set)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	// A caller that may not change the account learns nothing from how its body would be refused.
	if !accounts.May(from.account, set.level, accounts.ActionModify, stored) {
		answerServiceError(w, accounts.ErrNotAllowed)
		return
	}
	if answerUnfitLimits(w, limits, set.role == accounts.RoleUser) {
		return
	}
	if err := api.accounts.SetLimits(r.Context(), from.account, set.level, stored.Username, limits.form()); err != nil {
		answerServiceError(w, err)
		return
	}
	api.answerManaged(w, r, from, set)
}

func (api *handler) showDeletion(w http.ResponseWriter, r *http.Request, from caller, set accountSet) {
	stored, err := api.accountIn(r, from, set)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	goes, err := api.accounts.ToDelete(r.Context(), from.account, set.level, []string{stored.Username})
	if err != nil {
		answerServiceError(w, err)
		return
	}
	deletion := Deletion{Accounts: []string{}}
	for _, account := range goes {
		deletion.Accounts = append(deletion.Accounts, account.Username)
	}
	answer(w, http.StatusOK, deletion)
}

func (api *handler) deleteManaged(w http.ResponseWriter, r *http.Request, from caller, set accountSet) {
	stored, err := api.accountIn(r, from, set)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	if err := api.accounts.Delete(r.Context(), from.account, set.level, []string{stored.Username}); err != nil {
		answerServiceError(w, err)
		return
	}
	noteActivity(r, "Delete "+string(stored.Role)+" "+stored.Username, stored.Username)
	answerNothing(w)
}

func (api *handler) showComment(w http.ResponseWriter, r *http.Request, from caller, set accountSet) {
	stored, err := api.accountIn(r, from, set)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	comment, err := api.accounts.Comment(r.Context(), from.account, set.level, stored.Username)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	answer(w, http.StatusOK, Comment{Comment: comment})
}

func (api *handler) saveComment(w http.ResponseWriter, r *http.Request, from caller, set accountSet, comment Comment) {
	stored, err := api.accountIn(r, from, set)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	if err := api.accounts.SetComment(r.Context(), from.account, set.level, stored.Username, comment.Comment); err != nil {
		answerServiceError(w, err)
		return
	}
	answer(w, http.StatusOK, comment)
}

const (
	messageOneChange    = "Give a package or set the suspension, not both in one request."
	messageLimitLeftOut = "Give every limit; null is unlimited."
)

// messageTwoStepOfAdmin refuses the tick that turns off an admin's two-step sign-in: a new
// password from another admin must not get past that admin's second step.
const messageTwoStepOfAdmin = "The two-step sign-in of an admin is turned off by that admin, or on the server with panel-web two-step-off."

// FieldTurnOffTwoStep is the name of the tick that turns off two-step sign-in with the new password.
const FieldTurnOffTwoStep = "turn_off_two_step"

// setPassword sets the password of the account the body names. A name the caller does not reach
// at this level is refused on the username.
func (api *handler) setPassword(w http.ResponseWriter, r *http.Request, from caller, level accounts.Level, form PasswordForm) {
	username := form.Username
	if form.TurnOffTwoStep {
		stored, err := api.accounts.Account(r.Context(), from.account, level, username)
		if err != nil && !errors.Is(err, accounts.ErrNotAllowed) {
			fail(w, err)
			return
		}
		// A name the caller does not reach passes here, and the account service answers for it.
		if err == nil && stored.Role == accounts.RoleAdmin {
			answer(w, http.StatusUnprocessableEntity, ErrorAnswer{Error: messageTwoStepOfAdmin, Field: FieldTurnOffTwoStep})
			return
		}
	}
	newPassword := accounts.NewPassword{Password: form.Password, Repeat: form.RepeatPassword}
	if err := api.accounts.SetPassword(r.Context(), from.account, level, username, newPassword); err != nil {
		answerServiceError(w, err)
		return
	}
	// The account service found the account, so the name is a username and no longer typed text.
	noteActivity(r, "Set the password of "+username, username)
	if form.TurnOffTwoStep {
		if err := api.sessions.RemoveTwoStep(r.Context(), username); err != nil {
			fail(w, err)
			return
		}
		noteActivity(r, "Turn off the two-step sign-in of "+username, username)
	}
	answerNothing(w)
}
