package web

import (
	"context"
	"net/url"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds Subdomains of User level (084): the subdomains of the chosen domain, each a
// site of its own in a folder of the domain's site, with the links to its two logs.

// fieldRemoveContents is the tick beside "Delete selected": the folders go with the subdomains.
const fieldRemoveContents = "remove_contents"

// The two logs of a subdomain's site, as the list calls its columns and their links.
const (
	usageLog = "Usage log"
	errorLog = "Error log"
)

var subdomainsPage = rowsPage{
	name:       "Subdomains",
	segment:    "subdomains",
	addSegment: "create",
	form: func(actor accounts.Account, domain sites.Domain, typed url.Values) SiteRows {
		return SiteRows{
			Add: Form{
				Submit: "Create",
				Fields: []Field{{
					Kind: Text, Name: sites.FieldSubdomain, Label: "Subdomain", HidesLabel: true,
					Value: typed.Get(sites.FieldSubdomain), Required: true, Autocomplete: "off",
				}},
			},
			Suffix: "." + domain.Name,
		}
	},
	table: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain) (Table, error) {
		labels, err := site.sites.Subdomains(ctx, domain.Name)
		if err != nil {
			return Table{}, err
		}
		table := Table{Columns: []Column{{Title: "Subdomain"}, {Title: usageLog}, {Title: errorLog}}}
		for _, label := range labels {
			table.Rows = append(table.Rows, Row{Key: label, Cells: []Cell{
				{Text: sites.SubdomainName(label, domain.Name)},
				{Text: usageLog, Path: siteLogPath(domain.Name, label, logOfVisits)},
				{Text: errorLog, Path: siteLogPath(domain.Name, label, logOfErrors)},
			}})
		}
		return table, nil
	},
	add: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, form url.Values, watcher steps.Watcher) (notice string, err error) {
		return site.sites.CreateSubdomain(ctx, actor, domain.Name, form.Get(sites.FieldSubdomain), watcher)
	},
	remove: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, ticked []string, form url.Values, watcher steps.Watcher) (notice string, err error) {
		return site.sites.DeleteSubdomains(ctx, actor, domain.Name, ticked, form.Has(fieldRemoveContents), watcher)
	},
	whatAdds: func(domain string, form url.Values) string {
		return "Create subdomain " + sites.SubdomainName(form.Get(sites.FieldSubdomain), domain)
	},
	whatDeletes:    func(domain string) string { return "Delete subdomains of " + domain },
	noticeAdded:    noticeSubdomainCreated,
	noticeDeleted:  noticeSubdomainsDeleted,
	deleteIsDanger: true,
	deleteTick:     Field{Name: fieldRemoveContents, Label: "Remove directory contents"},
}
