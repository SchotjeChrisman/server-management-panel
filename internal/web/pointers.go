package web

import (
	"context"
	"net/url"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds Domain pointers of User level (139): the second names of the chosen domain,
// each an alias of its site or a redirect to it, with what DNS says about where the name leads.

// fieldAlias is the tick "Create as an alias".
const fieldAlias = "alias"

var pointersPage = rowsPage{
	name:        "Domain pointers",
	segment:     "pointers",
	addSegment:  "add",
	description: "An alias shows this site under the other name. Without it the other name redirects here.",
	form: func(actor accounts.Account, domain sites.Domain, typed url.Values) SiteRows {
		// The tick is set on a first view, as drawn, and as it was sent after a refusal.
		isAlias := typed == nil || typed.Has(fieldAlias)
		return SiteRows{Add: Form{
			Submit: "Add",
			Fields: []Field{
				{
					Kind: Text, Name: sites.FieldPointer, Label: "Pointer", HidesLabel: true, Placeholder: "example.org",
					Value: typed.Get(sites.FieldPointer), Required: true, Autocomplete: "off",
				},
				{Kind: Checkbox, Name: fieldAlias, Label: "Create as an alias", Checked: isAlias},
			},
		}}
	},
	table: pointersTable,
	add: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, form url.Values, watcher steps.Watcher) (notice string, err error) {
		pointer := sites.Pointer{Name: form.Get(sites.FieldPointer), Alias: form.Has(fieldAlias)}
		return "", site.sites.AddPointer(ctx, actor, domain.Name, pointer, watcher)
	},
	remove: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, ticked []string, form url.Values, watcher steps.Watcher) (notice string, err error) {
		return "", site.sites.DeletePointers(ctx, actor, domain.Name, ticked, watcher)
	},
	whatAdds: func(domain string, form url.Values) string {
		return "Add pointer " + form.Get(sites.FieldPointer) + " to " + domain
	},
	whatDeletes:   func(domain string) string { return "Delete pointers of " + domain },
	noticeAdded:   noticePointerAdded,
	noticeDeleted: noticePointersDeleted,
}

func pointersTable(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain) (Table, error) {
	pointers, err := site.sites.Pointers(ctx, domain.Name)
	if err != nil {
		return Table{}, err
	}
	lead, err := site.sites.WherePointersLead(ctx, actor, pointers)
	if err != nil {
		return Table{}, err
	}
	table := Table{Columns: []Column{{Title: "Pointer"}, {Title: "Kind"}, {Title: "Points at this server"}}}
	for _, pointer := range pointers {
		kind := Redirecting
		if pointer.Alias {
			kind = Alias
		}
		table.Rows = append(table.Rows, Row{Key: pointer.Name, Cells: []Cell{
			{Text: pointer.Name}, {Status: kind}, {Status: statusOfPointsAt(lead[pointer.Name])},
		}})
	}
	return table, nil
}

// statusOfPointsAt is the label that says where DNS leads a pointer's name.
func statusOfPointsAt(pointsAt sites.PointsAt) Status {
	switch {
	case pointsAt.IsHere:
		return Yes
	case pointsAt.Elsewhere != "":
		return Status("No, points at " + pointsAt.Elsewhere)
	}
	return NoAddress
}
