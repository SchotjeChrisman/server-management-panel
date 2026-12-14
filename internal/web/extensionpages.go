package web

import (
	"context"
	"net/url"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds Mime types (136) and Apache handlers (137) of User level: two lists of the
// chosen domain that give extensions a type or a handler.

// extensionsField is the box both pages take the extensions of a new row in.
func extensionsField(typed url.Values) Field {
	return Field{
		Kind: Text, Name: sites.FieldExtensions, Label: "Extensions", HidesLabel: true,
		Placeholder: "Extensions without the period, such as abc xyz",
		Value:       typed.Get(sites.FieldExtensions), Required: true, Autocomplete: "off",
	}
}

// extensionsRow is a row of both lists: what the extensions get, and the extensions.
func extensionsRow(name string, extensions []string) Row {
	return Row{Key: name, Cells: []Cell{{Text: name}, {Text: strings.Join(extensions, " ")}}}
}

var mimeTypesPage = rowsPage{
	name:        "Mime types",
	segment:     "mime-types",
	addSegment:  "add",
	description: "Tells browsers what kind of file an extension is. These are the ones added for this domain.",
	form: func(actor accounts.Account, domain sites.Domain, typed url.Values) SiteRows {
		return SiteRows{Add: Form{
			Submit: "Add",
			Fields: []Field{
				{
					Kind: Text, Name: sites.FieldMimeType, Label: "Mime type", HidesLabel: true, Placeholder: "text/x-example",
					Value: typed.Get(sites.FieldMimeType), Required: true, Autocomplete: "off",
				},
				extensionsField(typed),
			},
		}}
	},
	table: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain) (Table, error) {
		mimeTypes, err := site.sites.MimeTypes(ctx, domain.Name)
		if err != nil {
			return Table{}, err
		}
		table := Table{Columns: []Column{{Title: "Mime type"}, {Title: "Extensions"}}}
		for _, mimeType := range mimeTypes {
			table.Rows = append(table.Rows, extensionsRow(mimeType.Type, mimeType.Extensions))
		}
		return table, nil
	},
	add: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, form url.Values, watcher steps.Watcher) (notice string, err error) {
		return "", site.sites.AddMimeType(ctx, actor, domain.Name, form.Get(sites.FieldMimeType), form.Get(sites.FieldExtensions), watcher)
	},
	remove: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, ticked []string, form url.Values, watcher steps.Watcher) (notice string, err error) {
		return "", site.sites.DeleteMimeTypes(ctx, actor, domain.Name, ticked, watcher)
	},
	whatAdds: func(domain string, form url.Values) string {
		return "Add mime type " + form.Get(sites.FieldMimeType) + " to " + domain
	},
	whatDeletes:   func(domain string) string { return "Delete mime types of " + domain },
	noticeAdded:   noticeMimeTypeAdded,
	noticeDeleted: noticeMimeTypesDeleted,
}

var handlersPage = rowsPage{
	name:        "Apache handlers",
	segment:     "handlers",
	addSegment:  "add",
	description: "Tells the web server what to do with a file before sending it.",
	form: func(actor accounts.Account, domain sites.Domain, typed url.Values) SiteRows {
		return SiteRows{Add: Form{
			Submit: "Add",
			Fields: []Field{
				{
					Kind: Select, Name: sites.FieldHandler, Label: "Handler", HidesLabel: true,
					Value: typed.Get(sites.FieldHandler), Options: handlerChoices(actor),
				},
				extensionsField(typed),
			},
		}}
	},
	table: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain) (Table, error) {
		handlers, err := site.sites.Handlers(ctx, domain.Name)
		if err != nil {
			return Table{}, err
		}
		table := Table{Columns: []Column{{Title: "Handler"}, {Title: "Extensions"}}}
		for _, handler := range handlers {
			table.Rows = append(table.Rows, extensionsRow(handler.Handler, handler.Extensions))
		}
		return table, nil
	},
	add: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, form url.Values, watcher steps.Watcher) (notice string, err error) {
		return "", site.sites.AddHandler(ctx, actor, domain.Name, form.Get(sites.FieldHandler), form.Get(sites.FieldExtensions), watcher)
	},
	remove: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, ticked []string, form url.Values, watcher steps.Watcher) (notice string, err error) {
		return "", site.sites.DeleteHandlers(ctx, actor, domain.Name, ticked, watcher)
	},
	whatAdds: func(domain string, form url.Values) string {
		return "Add handler " + form.Get(sites.FieldHandler) + " to " + domain
	},
	whatDeletes:   func(domain string) string { return "Delete handlers of " + domain },
	noticeAdded:   noticeHandlerAdded,
	noticeDeleted: noticeHandlersDeleted,
}

// handlerChoices are the handlers the form offers: a fixed choice, not a text box, and
// cgi-script only for an account whose limits have CGI.
func handlerChoices(actor accounts.Account) []Option {
	var choices []Option
	for _, handler := range sites.HandlersFor(actor) {
		choices = append(choices, Option{Value: handler, Label: handler})
	}
	return choices
}
