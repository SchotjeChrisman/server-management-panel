package web

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/signin"
)

// This file holds the API tokens of Admin level: the admin's own tokens, the form that makes
// one, and the answer to it, which shows the token this once. The tokens themselves are in
// the package apitokens, what a script does with one in the package api.

var (
	tokensPage      = Link{Name: "API tokens", Path: "/admin/api-tokens"}
	createTokenPage = Link{Name: "Create token", Path: tokensPage.Path + "/create"}
)

const (
	revokeTokenPath = "/admin/api-tokens/revoke"
	// fieldToken is the field the row menu names the token to revoke in, by its id.
	fieldToken = "token"
	// dateLayout is how a day is written out: "12 May 2026", in the server's time zone.
	dateLayout = "2 January 2006"
	neverText  = "Never"
)

// addTokenRoutes registers the pages:
//
//	GET  /admin/api-tokens          the admin's own tokens
//	GET  /admin/api-tokens/create   the Create token form
//	POST /admin/api-tokens/create   make the token and show it once
//	POST /admin/api-tokens/revoke   revoke the token the form names
func (site *site) addTokenRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+tokensPage.Path, site.at(accounts.LevelAdmin, site.showTokens))
	mux.Handle("GET "+createTokenPage.Path, site.at(accounts.LevelAdmin, site.createTokenForm))
	mux.Handle("POST "+createTokenPage.Path, site.at(accounts.LevelAdmin, site.createToken))
	mux.Handle("POST "+revokeTokenPath, site.at(accounts.LevelAdmin, site.revokeToken))
}

// scopeText is a kind of token as the Create token form offers it.
func scopeText(can apitokens.Scope) string {
	switch can {
	case apitokens.CanEverything:
		return "Everything"
	case apitokens.CanDeploy:
		return "Deploy one site only"
	}
	return "Read everything"
}

// canText is what a token can do as its list shows it, with the domain of a deploy token.
func canText(token apitokens.Token) string {
	if token.Can == apitokens.CanDeploy {
		return "Deploy " + token.Domain + " only"
	}
	return scopeText(token.Can)
}

func dateText(moment time.Time) string {
	return moment.In(time.Local).Format(dateLayout)
}

// tokenList describes the tokens to the list view. They come newest first.
func (site *site) tokenList() list[apitokens.Token] {
	lastUsed := func(token apitokens.Token) Cell {
		if token.LastUsed.IsZero() {
			return Cell{Text: neverText}
		}
		return Cell{Text: momentText(token.LastUsed)}
	}
	expires := func(token apitokens.Token) Cell {
		switch {
		case token.Ends.IsZero():
			return Cell{Text: neverText}
		case token.HasEnded(site.now()):
			return Cell{Status: Expired}
		}
		return Cell{Text: dateText(token.Ends)}
	}
	byMoment := func(moment func(apitokens.Token) time.Time) func(a, b apitokens.Token) int {
		return func(a, b apitokens.Token) int { return moment(a).Compare(moment(b)) }
	}
	return list[apitokens.Token]{
		Path:     tokensPage.Path,
		SearchIn: func(token apitokens.Token) string { return token.Name },
		Columns: []listColumn[apitokens.Token]{
			{Key: "name", Title: "Name", Cell: func(token apitokens.Token) Cell { return Cell{Text: token.Name} }},
			{Key: "can", Title: "Can", Cell: func(token apitokens.Token) Cell { return Cell{Text: canText(token)} }},
			{
				Key: "created", Title: "Created",
				Cell:    func(token apitokens.Token) Cell { return Cell{Text: dateText(token.Created)} },
				Compare: byMoment(func(token apitokens.Token) time.Time { return token.Created }),
			},
			{
				Key: "used", Title: "Last used", Cell: lastUsed,
				Compare: byMoment(func(token apitokens.Token) time.Time { return token.LastUsed }),
			},
			{
				Key: "expires", Title: "Expires", Cell: expires,
				Compare: byMoment(func(token apitokens.Token) time.Time { return token.Ends }),
			},
		},
	}
}

func (site *site) showTokens(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	tokens, err := site.tokens.Tokens(r.Context(), actor)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	list := site.tokenList()
	shown := list.show(list.query(r), tokens)
	table := Table{Label: tokensPage.Name, Columns: shown.Columns}
	for _, token := range shown.Items {
		id := strconv.FormatInt(token.ID, 10)
		table.Rows = append(table.Rows, Row{
			Cells: list.cells(token),
			Menu: RowMenu{
				ID: "row-menu-" + id, Label: "Actions for " + token.Name,
				Items: []MenuItem{{Label: "Revoke", PostsTo: revokeTokenPath, Field: fieldToken, Value: id}},
			},
		})
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "plain-list", Page{
		Title:       tokensPage.Name,
		Description: "A token lets a script do what you can do in the panel, limited to what you pick here.",
		Breadcrumb:  []Link{AdminLevel},
		Content: PlainList{
			Toolbar: Toolbar{Buttons: []ToolbarButton{{Label: createTokenPage.Name, Path: createTokenPage.Path}}, Paging: shown.Paging},
			Table:   table,
		},
	})
}

// createTokenFormOf builds the Create token form, holding what typed holds, with the finished
// domains of the server to choose from for a deploy token. A failure to read them is answered
// here. The password is never shown again.
func (site *site) createTokenFormOf(w http.ResponseWriter, r *http.Request, typed apitokens.NewToken) (form Form, isBuilt bool) {
	all, err := site.sites.All(r.Context())
	if err != nil {
		fail(w, err)
		return Form{}, false
	}
	var domains []Option
	for _, name := range finishedDomainNames(all) {
		domains = append(domains, Option{Value: name, Label: name})
	}
	if typed.Lasts == "" {
		typed.Lasts = apitokens.DefaultLasts
	}
	return Form{
		Action:     createTokenPage.Path,
		Submit:     createTokenPage.Name,
		CancelPath: tokensPage.Path,
		Fields: []Field{
			{
				Kind: Text, Name: apitokens.FieldName, Label: "Name", Value: typed.Name, Required: true, Autocomplete: "off",
				Help: "What the token is for, such as the script that uses it. Up to 64 characters.",
			},
			{Kind: Select, Name: apitokens.FieldCan, Label: "Can", Value: typed.Can, Options: []Option{
				{Value: string(apitokens.CanRead), Label: scopeText(apitokens.CanRead)},
				{Value: string(apitokens.CanEverything), Label: scopeText(apitokens.CanEverything)},
				{Value: string(apitokens.CanDeploy), Label: scopeText(apitokens.CanDeploy)},
			}},
			{
				Kind: Select, Name: apitokens.FieldDomain, Label: "Domain", Value: typed.Domain, Options: domains,
				Help: "The one site a token that deploys one site only may deploy.",
			},
			{Kind: Select, Name: apitokens.FieldLasts, Label: "Expires", Value: typed.Lasts, Options: []Option{
				{Value: "30", Label: "After 30 days"},
				{Value: "90", Label: "After 90 days"},
				{Value: "365", Label: "After 365 days"},
				{Value: apitokens.LastsNever, Label: neverText},
			}},
			{
				Kind: Password, Name: accounts.FieldCurrentPassword, Label: "Current password", Required: true,
				Autocomplete: "current-password",
			},
		},
	}, true
}

func (site *site) createTokenForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	if form, isBuilt := site.createTokenFormOf(w, r, apitokens.NewToken{}); isBuilt {
		site.showCreateTokenForm(w, r, actor, http.StatusOK, form)
	}
}

func (site *site) showCreateTokenForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, form Form) {
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "one-form", Page{
		Title:       createTokenPage.Name,
		Description: "The token is shown once, in the answer to this form.",
		Breadcrumb:  []Link{AdminLevel, tokensPage},
		Content:     form,
	})
}

// TokenCreated is the data of the page "api-token-created".
type TokenCreated struct {
	Token    string // the token itself, which no later page can show
	DonePath string
}

// createToken makes a token when the current password is right. The password check shares the
// account's brake with the other forms that ask for it.
func (site *site) createToken(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := apitokens.NewToken{
		Name:   r.PostFormValue(apitokens.FieldName),
		Can:    r.PostFormValue(apitokens.FieldCan),
		Domain: r.PostFormValue(apitokens.FieldDomain),
		Lasts:  r.PostFormValue(apitokens.FieldLasts),
	}
	var created apitokens.Token
	var secret string
	err := site.sessions.WithCurrentPassword(r.Context(), actor.Username, r.PostFormValue(accounts.FieldCurrentPassword), func() (err error) {
		created, secret, err = site.tokens.Create(r.Context(), actor, typed)
		return err
	})
	if errors.Is(err, signin.ErrAccountBlocked) {
		blocked := &accounts.FieldError{Message: blockedAccountMessage}
		if form, isBuilt := site.createTokenFormOf(w, r, typed); isBuilt {
			site.showCreateTokenForm(w, r, actor, http.StatusTooManyRequests, form.withError(blocked))
		}
		return
	}
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			if form, isBuilt := site.createTokenFormOf(w, r, typed); isBuilt {
				site.showCreateTokenForm(w, r, actor, statusRefusedForm, form.withError(fieldError))
			}
		}
		return
	}
	noteActivity(r, "Create API token "+created.Name, actor.Username)
	// The token has no address of its own: it is in this answer and nowhere else.
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "api-token-created", Page{
		Title:      "Token created",
		Breadcrumb: []Link{AdminLevel, tokensPage},
		Content:    TokenCreated{Token: secret, DonePath: tokensPage.Path},
	})
}

// revokeToken revokes the token the form names by its id, when it is one of the admin's own.
// Any other id, and anything that is no id, gets the refusal an id of no token gets.
func (site *site) revokeToken(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	// ParseUint takes no sign and no space.
	id, err := strconv.ParseUint(r.PostFormValue(fieldToken), 10, 63)
	if err != nil {
		refuse(w)
		return
	}
	revoked, err := site.tokens.Revoke(r.Context(), actor, int64(id))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	noteActivity(r, "Revoke API token "+revoked.Name, actor.Username)
	sendOnWithNotice(w, r, tokensPage.Path, noticeTokenRevoked)
}
