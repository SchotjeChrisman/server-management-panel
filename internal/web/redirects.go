package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds Site redirection of User level (138): the paths of the chosen domain's site
// that send a visitor on to another address.

// redirectKinds are the two kinds of a redirect, as the form offers them and the list names them.
var redirectKinds = []Option{
	{Value: strconv.Itoa(http.StatusMovedPermanently), Label: "Permanent (301)"},
	{Value: strconv.Itoa(http.StatusFound), Label: "Temporary (302)"},
}

var redirectsPage = rowsPage{
	name:        "Site redirection",
	segment:     "redirects",
	addSegment:  "add",
	description: "A single / as the path sends every visitor of the domain to the destination.",
	form: func(actor accounts.Account, domain sites.Domain, typed url.Values) SiteRows {
		return SiteRows{HasLabels: true, Add: Form{
			Submit: "Save",
			Fields: []Field{
				{Kind: Text, Name: sites.FieldPath, Label: "Local URL path", Value: typed.Get(sites.FieldPath), Required: true, Autocomplete: "off"},
				{Kind: Text, Name: sites.FieldDestination, Label: "Destination URL", Value: typed.Get(sites.FieldDestination), Required: true, Autocomplete: "off"},
				{Kind: Select, Name: sites.FieldCode, Label: "Kind", Value: typed.Get(sites.FieldCode), Options: redirectKinds},
			},
		}}
	},
	table: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain) (Table, error) {
		redirects, err := site.sites.Redirects(ctx, domain.Name)
		if err != nil {
			return Table{}, err
		}
		table := Table{Columns: []Column{{Title: "From"}, {Title: "To"}, {Title: "Kind"}}}
		if domain.HTTPSRedirect != 0 {
			redirects = append(redirects, sites.Redirect{Path: sites.HTTPSRedirectPath, Destination: sites.HTTPSRedirectDestination, Code: domain.HTTPSRedirect})
		}
		for _, redirect := range redirects {
			table.Rows = append(table.Rows, Row{Key: redirect.Path, Cells: []Cell{
				{Text: redirect.Path}, {Text: redirect.Destination}, {Text: redirectKindText(redirect.Code)},
			}})
		}
		return table, nil
	},
	add: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, form url.Values, watcher steps.Watcher) (notice string, err error) {
		// A kind that is no number becomes 0, which the rule of a redirect refuses at its field.
		code, _ := strconv.Atoi(form.Get(sites.FieldCode))
		redirect := sites.Redirect{Path: form.Get(sites.FieldPath), Destination: form.Get(sites.FieldDestination), Code: code}
		return "", site.sites.AddRedirect(ctx, actor, domain.Name, redirect, watcher)
	},
	remove: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, ticked []string, form url.Values, watcher steps.Watcher) (notice string, err error) {
		return "", site.sites.DeleteRedirects(ctx, actor, domain.Name, ticked, watcher)
	},
	whatAdds: func(domain string, form url.Values) string {
		return "Add redirect " + form.Get(sites.FieldPath) + " to " + domain
	},
	whatDeletes:   func(domain string) string { return "Delete redirects of " + domain },
	noticeAdded:   noticeRedirectAdded,
	noticeDeleted: noticeRedirectsDeleted,
}

// redirectKindText names the kind of a stored redirect as the form's list does.
func redirectKindText(code int) string {
	for _, kind := range redirectKinds {
		if kind.Value == strconv.Itoa(code) {
			return kind.Label
		}
	}
	return strconv.Itoa(code)
}
