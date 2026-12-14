package rootapi

import (
	"context"
	"fmt"
	"strings"
)

// One method per operation. A method that changes the system returns the root service's output,
// also beside an error: what a failed operation did before it failed, and what its program said.

// CreateUser makes the system user with its home folder.
func (client Client) CreateUser(ctx context.Context, username string) error {
	return client.askAboutUser(ctx, CreateUser, username)
}

// DeleteUser ends the processes of the system user and removes it with its home folder; a user
// that is already gone is no error. It is refused while the user still has a domain, an FTP
// account, or anything in the database server under its prefix.
func (client Client) DeleteUser(ctx context.Context, username string) error {
	if err := ValidUsername(username); err != nil {
		return err
	}
	output, err := client.change(ctx, DeleteUser, UserFields{Username: username})
	if err != nil && len(output) > 0 {
		// A refusal names in its output what still holds the username, such as a database made
		// by hand under its prefix; the server's log is where the owner of the server reads it.
		return fmt.Errorf("%w: %s", err, strings.Join(output, "; "))
	}
	return err
}

// askAboutUser sends nothing for a name that is no username: such a request is the web part's own
// mistake, and its error is no refusal by the root service.
func (client Client) askAboutUser(ctx context.Context, operation Operation, username string) error {
	if err := ValidUsername(username); err != nil {
		return err
	}
	_, err := client.change(ctx, operation, UserFields{Username: username})
	return err
}

// MakeSiteFolders opens the home folder for the web server and makes the folders of a domain in it.
func (client Client) MakeSiteFolders(ctx context.Context, fields DomainFields) ([]string, error) {
	return client.change(ctx, MakeSiteFolders, fields)
}

// RemoveSiteFolders removes the folders of a domain with everything in them.
func (client Client) RemoveSiteFolders(ctx context.Context, fields DomainFields) ([]string, error) {
	return client.change(ctx, RemoveSiteFolders, fields)
}

// MakeSubdomainFolder makes the folder of a subdomain's site; one that is there already is used.
func (client Client) MakeSubdomainFolder(ctx context.Context, fields SubdomainFields) ([]string, error) {
	return client.change(ctx, MakeSubdomainFolder, fields)
}

// RemoveSubdomainFolder removes the folder of a subdomain's site with everything in it.
func (client Client) RemoveSubdomainFolder(ctx context.Context, fields SubdomainFields) ([]string, error) {
	return client.change(ctx, RemoveSubdomainFolder, fields)
}

// WritePHPPool writes the PHP configuration of a domain. It takes effect with ReloadPHP.
func (client Client) WritePHPPool(ctx context.Context, fields PHPPoolFields) ([]string, error) {
	return client.change(ctx, WritePHPPool, fields)
}

// ReloadPHP tests the PHP configuration and loads it. When the test fails every file written since
// the last reload is put back and the error is a refusal.
func (client Client) ReloadPHP(ctx context.Context) ([]string, error) {
	return client.change(ctx, ReloadPHP, NoFields{})
}

// WriteSite writes the web server configuration of a domain. It takes effect with ReloadWebServer.
func (client Client) WriteSite(ctx context.Context, fields SiteFields) ([]string, error) {
	return client.change(ctx, WriteSite, fields)
}

// RemoveSite removes the web server and PHP configuration of a domain, its password files, its
// logs and the root service's record of it. It takes effect with the two reloads.
func (client Client) RemoveSite(ctx context.Context, fields DomainFields) ([]string, error) {
	return client.change(ctx, RemoveSite, fields)
}

// WriteDefaultSites writes the sites that answer 404 for a name no domain has.
func (client Client) WriteDefaultSites(ctx context.Context, fields DefaultSitesFields) ([]string, error) {
	return client.change(ctx, WriteDefaultSites, fields)
}

// ReloadWebServer tests the web server configuration and loads it. When the test fails every file
// written since the last reload is put back and the error is a refusal.
func (client Client) ReloadWebServer(ctx context.Context) ([]string, error) {
	return client.change(ctx, ReloadWebServer, NoFields{})
}

// SetDirectoryUser adds a user to a protected folder or gives it a new password.
func (client Client) SetDirectoryUser(ctx context.Context, fields DirectoryUserFields) ([]string, error) {
	return client.change(ctx, SetDirectoryUser, fields)
}

// RemoveDirectoryUsers removes users of a protected folder; one that is not there is no error.
func (client Client) RemoveDirectoryUsers(ctx context.Context, fields DirectoryUsersFields) ([]string, error) {
	return client.change(ctx, RemoveDirectoryUsers, fields)
}

// ReadErrorPages says which error pages of a domain are the account's own.
func (client Client) ReadErrorPages(ctx context.Context, fields DomainFields) (ErrorPages, error) {
	return read[ErrorPages](ctx, client, ReadErrorPages, fields)
}

func (client Client) ReadErrorPage(ctx context.Context, fields ErrorPageFields) (ErrorPage, error) {
	return read[ErrorPage](ctx, client, ReadErrorPage, fields)
}

func (client Client) WriteErrorPage(ctx context.Context, fields ErrorPageTextFields) ([]string, error) {
	return client.change(ctx, WriteErrorPage, fields)
}

// RemoveErrorPage removes the account's own page, so the site shows the server's again.
func (client Client) RemoveErrorPage(ctx context.Context, fields ErrorPageFields) ([]string, error) {
	return client.change(ctx, RemoveErrorPage, fields)
}

// ListFolders lists the folders in one folder of a domain's site.
func (client Client) ListFolders(ctx context.Context, fields FolderFields) (FolderList, error) {
	return read[FolderList](ctx, client, ListFolders, fields)
}

// WriteLogRotation writes how the logs of all sites are rotated.
func (client Client) WriteLogRotation(ctx context.Context, fields LogRotationFields) ([]string, error) {
	return client.change(ctx, WriteLogRotation, fields)
}

// WriteZones writes the zone files of a domain and its pointers and removes those of pointers that
// are gone. They take effect with ReloadNameServer.
func (client Client) WriteZones(ctx context.Context, fields ZonesFields) ([]string, error) {
	return client.change(ctx, WriteZones, fields)
}

// RemoveZones removes the zone files of a domain and its pointers. It takes effect with
// ReloadNameServer.
func (client Client) RemoveZones(ctx context.Context, fields DomainFields) ([]string, error) {
	return client.change(ctx, RemoveZones, fields)
}

// ReloadNameServer lists the zones anew, tests the name server's configuration with every zone
// loaded and reloads the name server. When the test fails every file written since the last
// reload is put back and the error is a refusal.
func (client Client) ReloadNameServer(ctx context.Context) ([]string, error) {
	return client.change(ctx, ReloadNameServer, NoFields{})
}

// SetFTPAccount writes the line of an FTP account with a new password and makes its folder when
// it is missing. A line of that name is replaced.
func (client Client) SetFTPAccount(ctx context.Context, fields FTPAccountFields) ([]string, error) {
	return client.change(ctx, SetFTPAccount, fields)
}

// RemoveFTPAccounts removes FTP accounts of a domain; one that is not there is no error.
func (client Client) RemoveFTPAccounts(ctx context.Context, fields FTPAccountsFields) ([]string, error) {
	return client.change(ctx, RemoveFTPAccounts, fields)
}

// RemoveAllFTP removes every FTP account of a domain, the anonymous one included, or with an
// empty domain every FTP account of the account.
func (client Client) RemoveAllFTP(ctx context.Context, fields DomainFields) ([]string, error) {
	return client.change(ctx, RemoveAllFTP, fields)
}

// LockFTP makes every FTP account of the account refuse every password, or opens them again
// with the passwords they had.
func (client Client) LockFTP(ctx context.Context, fields LockFTPFields) ([]string, error) {
	return client.change(ctx, LockFTP, fields)
}

// EndAccountProcesses ends everything the account runs, its FTP sessions and PHP workers too.
func (client Client) EndAccountProcesses(ctx context.Context, fields UserFields) ([]string, error) {
	return client.change(ctx, EndAccountProcesses, fields)
}

// WriteFTPServer writes the FTP server's configuration, tests it and reloads the server. When the
// test fails nothing is changed and the error is a refusal.
func (client Client) WriteFTPServer(ctx context.Context, fields FTPServerFields) ([]string, error) {
	return client.change(ctx, WriteFTPServer, fields)
}
