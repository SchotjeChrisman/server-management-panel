package sites

import (
	"context"
	"fmt"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
	"serverpanel/internal/steps"
)

// This file holds the mime types of a domain: what kind of file an extension is.

// MimeType is a type and the extensions that have it, kept as the root service is told of it.
type MimeType = rootapi.MimeType

func (service *Service) mimeTypeRows() rowKind[MimeType] {
	return rowKind[MimeType]{
		list:   service.MimeTypes,
		name:   func(mimeType MimeType) string { return mimeType.Type },
		insert: insertMimeType,
		remove: deleteMimeType,
	}
}

// MimeTypes lists the mime types of a domain by type.
func (service *Service) MimeTypes(ctx context.Context, domain string) ([]MimeType, error) {
	return read(ctx, service.database, scanMimeType, "SELECT type, extensions FROM mime_types WHERE domain = ? ORDER BY type", domain)
}

// AddMimeType gives a finished domain of an account a mime type and has the site written again
// and loaded. typedExtensions is the form's field: the extensions without their period, a
// space between them.
func (service *Service) AddMimeType(ctx context.Context, owner accounts.Account, domain, mimeType, typedExtensions string, watcher steps.Watcher) error {
	return service.changeSite(ctx, owner, domain, watcher, func(ctx context.Context, domain Domain) (siteChange, error) {
		row, err := service.newMimeType(ctx, domain.Name, mimeType, typedExtensions)
		if err != nil {
			return siteChange{}, err
		}
		return siteChange{
			write: []statement{insertMimeType(domain.Name, row)},
			undo:  []statement{deleteMimeType(domain.Name, row.Type)},
		}, nil
	})
}

// newMimeType checks what was typed for a new mime type of a domain: the type and the
// extensions follow their rules, the domain has neither the type nor one of the extensions
// among its mime types yet, and the cap leaves room.
func (service *Service) newMimeType(ctx context.Context, domain, mimeType, typedExtensions string) (MimeType, error) {
	if err := siterules.CheckMimeType(mimeType); err != nil {
		return MimeType{}, refusedAt(FieldMimeType, err.Error())
	}
	extensions, err := siterules.ParseExtensions(typedExtensions)
	if err != nil {
		return MimeType{}, refusedAt(FieldExtensions, err.Error())
	}
	existing, err := service.MimeTypes(ctx, domain)
	if err != nil {
		return MimeType{}, err
	}
	taken := make([][]string, len(existing))
	for position, row := range existing {
		if row.Type == mimeType {
			return MimeType{}, refusedAt(FieldMimeType, "This domain has this mime type already.")
		}
		taken[position] = row.Extensions
	}
	if err := checkExtensionsAreFree(extensions, taken, "mime type"); err != nil {
		return MimeType{}, err
	}
	if len(existing) >= siterules.MaxMimeTypes {
		return MimeType{}, refusedAt(FieldMimeType, fmt.Sprintf("A domain has at most %d mime types.", siterules.MaxMimeTypes))
	}
	return MimeType{Type: mimeType, Extensions: extensions}, nil
}

// checkExtensionsAreFree refuses an extension that another row of the same list has: an
// extension occurs once among a domain's mime types and once among its handlers. kind names the
// rows of the list, "mime type" or "handler".
func checkExtensionsAreFree(extensions []string, taken [][]string, kind string) error {
	for _, extension := range extensions {
		if slices.ContainsFunc(taken, func(row []string) bool { return slices.Contains(row, extension) }) {
			return refusedAt(FieldExtensions, "The extension "+extension+" has a "+kind+" already.")
		}
	}
	return nil
}

// DeleteMimeTypes handles "Delete selected" of Mime types: types are the ticked rows.
func (service *Service) DeleteMimeTypes(ctx context.Context, owner accounts.Account, domain string, types []string, watcher steps.Watcher) error {
	return deleteRows(ctx, service, owner, domain, service.mimeTypeRows(), types, watcher)
}
