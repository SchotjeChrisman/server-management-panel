package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/apitokens"
)

// This file holds the account's own API tokens, for a session of the account itself only: a token
// cannot make more tokens.
//
//	GET    /api/v1/tokens        the account's own tokens
//	POST   /api/v1/tokens        make one, with the current password; answers its secret this once
//	DELETE /api/v1/tokens/{id}   revoke one

func (api *handler) addTokenRoutes() {
	api.add(route{
		method: http.MethodGet, path: "/api/v1/tokens", level: accounts.LevelUser, reach: reachOwnSession,
		summary: "List the account's own API tokens, newest first. Ended ones stay listed.",
		status:  http.StatusOK, answer: TokenList{}, serve: plain(api.listTokens),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/tokens", level: accounts.LevelUser, reach: reachOwnSession,
		activity: activityPhrase{what: "Create an API token", when: asNoted}, data: addsNoData,
		summary: "Make an API token, with the current password. Answers the token with its secret, which no later answer holds.",
		status:  http.StatusCreated, answer: CreatedToken{}, serve: takes(api.createToken),
	})
	api.add(route{
		method: http.MethodDelete, path: "/api/v1/tokens/{id}", level: accounts.LevelUser, reach: reachOwnSession,
		activity: activityPhrase{what: "Revoke an API token", when: asNoted}, data: addsNoData,
		summary: "Revoke one of the account's own API tokens.",
		status:  http.StatusNoContent, serve: plain(api.revokeToken),
	})
}

// Token is one API token as its owner's list shows it. Domain is that of a deploy token. A zero
// LastUsed or Ends is left out: never used, never ends.
type Token struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	Can      string     `json:"can"`
	Domain   string     `json:"domain,omitempty"`
	Created  time.Time  `json:"created"`
	LastUsed *time.Time `json:"last_used,omitempty"`
	Ends     *time.Time `json:"ends,omitempty"`
}

type TokenList struct {
	Tokens []Token `json:"tokens"`
}

// NewToken is the body that makes a token. Can is read, everything or deploy; Lasts is 30, 90 or
// 365 days or never, and 90 when left out.
type NewToken struct {
	Name            string `json:"name"`
	Can             string `json:"can"`
	Domain          string `json:"domain,omitempty"`
	Lasts           string `json:"lasts,omitempty"`
	CurrentPassword string `json:"current_password"`
}

// CreatedToken is a token that was just made, with its secret.
type CreatedToken struct {
	Token  Token  `json:"token"`
	Secret string `json:"secret"`
}

func tokenOf(stored apitokens.Token) Token {
	token := Token{ID: stored.ID, Name: stored.Name, Can: string(stored.Can), Domain: stored.Domain, Created: stored.Created.UTC()}
	if !stored.LastUsed.IsZero() {
		lastUsed := stored.LastUsed.UTC()
		token.LastUsed = &lastUsed
	}
	if !stored.Ends.IsZero() {
		ends := stored.Ends.UTC()
		token.Ends = &ends
	}
	return token
}

func (api *handler) listTokens(w http.ResponseWriter, r *http.Request, from caller) {
	stored, err := api.tokens.Tokens(r.Context(), from.account)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	list := TokenList{Tokens: []Token{}}
	for _, token := range stored {
		list.Tokens = append(list.Tokens, tokenOf(token))
	}
	answer(w, http.StatusOK, list)
}

// createToken makes a token when the current password is right. The password check shares the
// account's brake with the other forms that ask for it. A deploy token's domain must be one the
// account may deploy.
func (api *handler) createToken(w http.ResponseWriter, r *http.Request, from caller, form NewToken) {
	var created apitokens.Token
	var secret string
	err := api.sessions.WithCurrentPassword(r.Context(), from.account.Username, form.CurrentPassword, func() error {
		if form.Can == string(apitokens.CanDeploy) {
			if _, _, err := api.domainOfOwnAccounts(r, from.account, form.Domain); errors.Is(err, accounts.ErrNotAllowed) {
				return &accounts.FieldError{Field: apitokens.FieldDomain, Message: "Choose one from the list."}
			} else if err != nil {
				return err
			}
		}
		var err error
		created, secret, err = api.tokens.Create(r.Context(), from.account, apitokens.NewToken{
			Name: form.Name, Can: form.Can, Domain: form.Domain, Lasts: form.Lasts,
		})
		return err
	})
	if err != nil {
		answerAttemptError(w, err)
		return
	}
	noteActivity(r, "Create API token "+created.Name, from.account.Username)
	answer(w, http.StatusCreated, CreatedToken{Token: tokenOf(created), Secret: secret})
}

// revokeToken revokes the token the address names by its id, when it is one of the account's own.
// Any other id, and anything that is no id, gets the refusal an id of no token gets.
func (api *handler) revokeToken(w http.ResponseWriter, r *http.Request, from caller) {
	// ParseUint takes no sign and no space.
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 63)
	if err != nil {
		answerError(w, http.StatusForbidden, messageNotAllowed)
		return
	}
	revoked, err := api.tokens.Revoke(r.Context(), from.account, int64(id))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	noteActivity(r, "Revoke API token "+revoked.Name, from.account.Username)
	answerNothing(w)
}
