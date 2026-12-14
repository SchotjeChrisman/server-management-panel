package web

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/signin"
)

// This file holds the API tokens of an account: its own tokens, the form that makes one, and the
// answer to it, which shows the token this once. An admin has the pages at Admin level, under
// Settings; every account has them at User level. The tokens themselves are in the package
// apitokens, what a script does with one in the package api.

// tokenPages are the token pages of one level.
type tokenPages struct {
	site  *site
	level accounts.Level
	// list is the page of the tokens; the others are below it.
	list Link
}

var tokensPage = Link{Name: "API tokens", Path: "/admin/api-tokens"}

// userTokensPage is the token pages at User level, for every account.
var userTokensPage = Link{Name: "API tokens", Path: "/user/api-tokens"}

func (pages tokenPages) createPage() Link {
	return Link{Name: "Create token", Path: pages.list.Path + "/create"}
}

func (pages tokenPages) revokePath() string {
	return pages.list.Path + "/revoke"
}

func (pages tokenPages) levelLink() Link {
	return levelLink(pages.level)
}

const (
	// fieldToken is the field the row menu names the token to revoke in, by its id.
	fieldToken = "token"
	// dateLayout is how a day is written out: "12 May 2026", in the server's time zone.
	dateLayout = "2 January 2006"
	neverText  = "Never"
)

// addTokenRoutes registers the pages of both levels:
//
//	GET  /admin/api-tokens          the admin's own tokens
//	GET  /admin/api-tokens/create   the Create token form
//	POST /admin/api-tokens/create   make the token and show it once
//	POST /admin/api-tokens/revoke   revoke the token the form names
//
// and the same under /user/api-tokens.
func (site *site) addTokenRoutes(mux *http.ServeMux) {
	for _, pages := range []tokenPages{
		{site: site, level: accounts.LevelAdmin, list: tokensPage},
		{site: site, level: accounts.LevelUser, list: userTokensPage},
	} {
		mux.Handle("GET "+pages.list.Path, site.through(pages.level, pages.showTokens))
		mux.Handle("GET "+pages.createPage().Path, site.through(pages.level, pages.createTokenForm))
		mux.Handle("POST "+pages.createPage().Path, site.through(pages.level, pages.createToken))
		mux.Handle("POST "+pages.revokePath(), site.through(pages.level, pages.revokeToken))
	}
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
func canText(token api.Token) string {
	if apitokens.Scope(token.Can) == apitokens.CanDeploy {
		return "Deploy " + token.Domain + " only"
	}
	return scopeText(apitokens.Scope(token.Can))
}

// momentOf is a moment the API leaves out when it never was, as the zero time.
func momentOf(moment *time.Time) time.Time {
	if moment == nil {
		return time.Time{}
	}
	return *moment
}

func dateText(moment time.Time) string {
	return moment.In(time.Local).Format(dateLayout)
}

// tokenList describes the tokens to the list view. They come newest first.
func (pages tokenPages) tokenList() list[api.Token] {
	lastUsed := func(token api.Token) Cell {
		if token.LastUsed == nil {
			return Cell{Text: neverText}
		}
		return Cell{Text: momentText(*token.LastUsed)}
	}
	expires := func(token api.Token) Cell {
		switch {
		case token.Ends == nil:
			return Cell{Text: neverText}
		case !pages.site.now().Before(*token.Ends):
			return Cell{Status: Expired}
		}
		return Cell{Text: dateText(*token.Ends)}
	}
	byMoment := func(moment func(api.Token) time.Time) func(a, b api.Token) int {
		return func(a, b api.Token) int { return moment(a).Compare(moment(b)) }
	}
	return list[api.Token]{
		Path:     pages.list.Path,
		SearchIn: func(token api.Token) string { return token.Name },
		Columns: []listColumn[api.Token]{
			{Key: "name", Title: "Name", Cell: func(token api.Token) Cell { return Cell{Text: token.Name} }},
			{Key: "can", Title: "Can", Cell: func(token api.Token) Cell { return Cell{Text: canText(token)} }},
			{
				Key: "created", Title: "Created",
				Cell:    func(token api.Token) Cell { return Cell{Text: dateText(token.Created)} },
				Compare: byMoment(func(token api.Token) time.Time { return token.Created }),
			},
			{
				Key: "used", Title: "Last used", Cell: lastUsed,
				Compare: byMoment(func(token api.Token) time.Time { return momentOf(token.LastUsed) }),
			},
			{
				Key: "expires", Title: "Expires", Cell: expires,
				Compare: byMoment(func(token api.Token) time.Time { return momentOf(token.Ends) }),
			},
		},
	}
}

func (pages tokenPages) showTokens(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	var tokens api.TokenList
	if err := pages.site.callAPI(r, http.MethodGet, "/api/v1/tokens", nil, &tokens); err != nil {
		answerServiceError(w, err)
		return
	}
	list := pages.tokenList()
	shown := list.show(list.query(r), tokens.Tokens)
	table := Table{Label: pages.list.Name, Columns: shown.Columns}
	for _, token := range shown.Items {
		id := strconv.FormatInt(token.ID, 10)
		table.Rows = append(table.Rows, Row{
			Cells: list.cells(token),
			Menu: RowMenu{
				ID: "row-menu-" + id, Label: "Actions for " + token.Name,
				Items: []MenuItem{{Label: "Revoke", PostsTo: pages.revokePath(), Field: fieldToken, Value: id}},
			},
		})
	}
	showInFrame(w, r, http.StatusOK, actor, pages.level, "plain-list", Page{
		Title:       pages.list.Name,
		Description: "A token lets a script do what you can do in the panel, limited to what you pick here.",
		Breadcrumb:  []Link{pages.levelLink()},
		Content: PlainList{
			Toolbar: Toolbar{Buttons: []ToolbarButton{{Label: pages.createPage().Name, Path: pages.createPage().Path}}, Paging: shown.Paging},
			Table:   table,
		},
	})
}

// createTokenFormOf builds the Create token form, holding what typed holds, with the finished
// domains to choose from for a deploy token: every one of the server at Admin level, the
// account's own at User level. A failure to read them is answered here. The password is never
// shown again.
func (pages tokenPages) createTokenFormOf(w http.ResponseWriter, r *http.Request, actor accounts.Account, typed api.NewToken) (form Form, isBuilt bool) {
	all, err := pages.site.sites.All(r.Context())
	if pages.level != accounts.LevelAdmin {
		all, err = pages.site.sites.Of(r.Context(), actor.Username)
	}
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
		Action:     pages.createPage().Path,
		Submit:     pages.createPage().Name,
		CancelPath: pages.list.Path,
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

func (pages tokenPages) createTokenForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	if form, isBuilt := pages.createTokenFormOf(w, r, actor, api.NewToken{}); isBuilt {
		pages.showCreateTokenForm(w, r, actor, http.StatusOK, form)
	}
}

func (pages tokenPages) showCreateTokenForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, form Form) {
	showInFrame(w, r, status, actor, pages.level, "one-form", Page{
		Title:       pages.createPage().Name,
		Description: "The token is shown once, in the answer to this form.",
		Breadcrumb:  []Link{pages.levelLink(), pages.list},
		Content:     form,
	})
}

// TokenCreated is the data of the page "api-token-created".
type TokenCreated struct {
	Token    string // the token itself, which no later page can show
	DonePath string
}

// createToken makes a token when the current password is right, which the API checks behind the
// account's brake.
func (pages tokenPages) createToken(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := api.NewToken{
		Name:            r.PostFormValue(apitokens.FieldName),
		Can:             r.PostFormValue(apitokens.FieldCan),
		Domain:          r.PostFormValue(apitokens.FieldDomain),
		Lasts:           r.PostFormValue(apitokens.FieldLasts),
		CurrentPassword: r.PostFormValue(accounts.FieldCurrentPassword),
	}
	var created api.CreatedToken
	err := pages.site.callAPI(r, http.MethodPost, "/api/v1/tokens", typed, &created)
	status, refusal := statusRefusedForm, (*accounts.FieldError)(nil)
	if errors.Is(err, signin.ErrAccountBlocked) {
		status, refusal = http.StatusTooManyRequests, &accounts.FieldError{Message: api.MessageAccountBlocked}
	} else if err != nil {
		refusal = errorForForm(w, err)
		if refusal == nil {
			return
		}
	}
	if refusal != nil {
		if form, isBuilt := pages.createTokenFormOf(w, r, actor, typed); isBuilt {
			pages.showCreateTokenForm(w, r, actor, status, form.withError(refusal))
		}
		return
	}
	// The token has no address of its own: it is in this answer and nowhere else.
	showInFrame(w, r, http.StatusOK, actor, pages.level, "api-token-created", Page{
		Title:      "Token created",
		Breadcrumb: []Link{pages.levelLink(), pages.list},
		Content:    TokenCreated{Token: created.Secret, DonePath: pages.list.Path},
	})
}

// revokeToken revokes the token the form names by its id, when it is one of the account's own.
// Any other id, and anything that is no id, gets the refusal an id of no token gets.
func (pages tokenPages) revokeToken(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	// ParseUint takes no sign and no space.
	id, err := strconv.ParseUint(r.PostFormValue(fieldToken), 10, 63)
	if err != nil {
		refuse(w)
		return
	}
	if err := pages.site.callAPI(r, http.MethodDelete, "/api/v1/tokens/"+strconv.FormatUint(id, 10), nil, nil); err != nil {
		answerServiceError(w, err)
		return
	}
	sendOnWithNotice(w, r, pages.list.Path, noticeTokenRevoked)
}
