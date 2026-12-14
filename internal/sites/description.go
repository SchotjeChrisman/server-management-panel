package sites

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

// RootService is the part of the root service the domains need. Its errors are those of
// rootapi.Client, and so is the output beside them: a *rootapi.RefusedError when the root
// service answered that it will not do this, anything else when no answer came.
type RootService interface {
	MakeSiteFolders(ctx context.Context, fields rootapi.DomainFields) ([]string, error)
	RemoveSiteFolders(ctx context.Context, fields rootapi.DomainFields) ([]string, error)
	MakeSubdomainFolder(ctx context.Context, fields rootapi.SubdomainFields) ([]string, error)
	RemoveSubdomainFolder(ctx context.Context, fields rootapi.SubdomainFields) ([]string, error)
	WritePHPPool(ctx context.Context, fields rootapi.PHPPoolFields) ([]string, error)
	ReloadPHP(ctx context.Context) ([]string, error)
	WriteSite(ctx context.Context, fields rootapi.SiteFields) ([]string, error)
	RemoveSite(ctx context.Context, fields rootapi.DomainFields) ([]string, error)
	ReloadWebServer(ctx context.Context) ([]string, error)
	WriteDefaultSites(ctx context.Context, fields rootapi.DefaultSitesFields) ([]string, error)
	WriteLogRotation(ctx context.Context, fields rootapi.LogRotationFields) ([]string, error)
	ListFolders(ctx context.Context, fields rootapi.FolderFields) (rootapi.FolderList, error)
	SetDirectoryUser(ctx context.Context, fields rootapi.DirectoryUserFields) ([]string, error)
	RemoveDirectoryUsers(ctx context.Context, fields rootapi.DirectoryUsersFields) ([]string, error)
	ReadErrorPages(ctx context.Context, fields rootapi.DomainFields) (rootapi.ErrorPages, error)
	ReadErrorPage(ctx context.Context, fields rootapi.ErrorPageFields) (rootapi.ErrorPage, error)
	WriteErrorPage(ctx context.Context, fields rootapi.ErrorPageTextFields) ([]string, error)
	RemoveErrorPage(ctx context.Context, fields rootapi.ErrorPageFields) ([]string, error)
	RemoveCertificate(ctx context.Context, fields rootapi.RemoveCertificateFields) ([]string, error)
}

func domainFields(domain Domain) rootapi.DomainFields {
	return rootapi.DomainFields{Username: domain.Username, Domain: domain.Name}
}

// poolFields is the PHP pool of a domain as the root service writes it: the settings of the
// domain's row and its extra php.ini lines.
func poolFields(domain Domain, extra []ExtraSetting) rootapi.PHPPoolFields {
	fields := rootapi.PHPPoolFields{
		Username: domain.Username, Domain: domain.Name,
		MemoryMB: domain.PHP.MemoryMB, UploadMB: domain.PHP.UploadMB, RunSeconds: domain.PHP.RunSeconds,
		OPcache: domain.PHP.OPcache, ShowErrors: domain.PHP.ShowErrors,
	}
	for _, setting := range extra {
		fields.Extra = append(fields.Extra, rootapi.ExtraSetting(setting))
	}
	return fields
}

// siteFields is the whole description of a domain's site as the root service writes it: for the
// address its account has at this moment, with CGI and SSL as the account's limits say, with the
// pair domain names, suspended when the domain is or its account is kept out of the panel, and
// with the rows that hang on the domain as they stand now. The redirect to https goes along only
// for a domain served on port 443 with a pair of its own; otherwise its row does nothing.
func (service *Service) siteFields(ctx context.Context, domain Domain) (rootapi.SiteFields, error) {
	owner, found, err := service.accounts.Account(ctx, domain.Username)
	if err != nil {
		return rootapi.SiteFields{}, err
	}
	if !found {
		return rootapi.SiteFields{}, fmt.Errorf("the domain %s has no account %s", domain.Name, domain.Username)
	}
	creator, err := service.accounts.Creator(ctx, owner)
	if err != nil {
		return rootapi.SiteFields{}, err
	}
	address, hasAddress, err := service.addresses.AddressOf(ctx, owner)
	if err != nil {
		return rootapi.SiteFields{}, err
	}
	if !hasAddress {
		return rootapi.SiteFields{}, fmt.Errorf("the account %s of the domain %s has no IP address", owner.Username, domain.Name)
	}
	fields := rootapi.SiteFields{
		Username:    owner.Username,
		Domain:      domain.Name,
		Address:     address,
		Suspended:   domain.Suspended || accounts.KeptOut(owner, creator),
		CGI:         owner.Limits.CGI,
		SSL:         owner.Limits.SSL,
		Certificate: domain.Certificate,
	}
	if fields.Subdomains, err = service.Subdomains(ctx, domain.Name); err != nil {
		return rootapi.SiteFields{}, err
	}
	if fields.Pointers, err = service.Pointers(ctx, domain.Name); err != nil {
		return rootapi.SiteFields{}, err
	}
	if fields.Redirects, err = service.Redirects(ctx, domain.Name); err != nil {
		return rootapi.SiteFields{}, err
	}
	if fields.MimeTypes, err = service.MimeTypes(ctx, domain.Name); err != nil {
		return rootapi.SiteFields{}, err
	}
	handlers, err := service.Handlers(ctx, domain.Name)
	if err != nil {
		return rootapi.SiteFields{}, err
	}
	fields.Handlers = handlersToWrite(handlers, owner.Limits.CGI)
	protected, err := service.ProtectedFolders(ctx, domain.Name)
	if err != nil {
		return rootapi.SiteFields{}, err
	}
	fields.Protected = protectedToWrite(protected)
	if owner.Limits.SSL && domain.Certificate == rootapi.CertificateOwn {
		if fields.HTTPSRedirect, err = service.httpsRedirectOf(ctx, domain.Name); err != nil {
			return rootapi.SiteFields{}, err
		}
	}
	return fields, nil
}
