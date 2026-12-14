package rootservice

import (
	"encoding/json/jsontext"
	"errors"
	"os"
	"syscall"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// The operations whose work is inside an account's home folder. The root service checks the
// request and the account; the work itself is done by the account-work copy, as the account.

// homeFolderMode lets the account do everything in its home, the web server's group pass through
// and read what everyone may read, and no other account in at all.
const homeFolderMode = 0o750

func (job *job) makeSiteFolders(fields rootapi.DomainFields) error {
	account, err := job.accountOfDomain(fields.Username, fields.Domain)
	if err != nil {
		return err
	}
	if err := job.openHomeForWebServer(account); err != nil {
		return err
	}
	_, err = job.accountWork(account, AccountTask{Operation: rootapi.MakeSiteFolders, Domain: fields.Domain})
	return err
}

// openHomeForWebServer is done as root: the account cannot give its home to a group it is not in.
func (job *job) openHomeForWebServer(account Account) error {
	home := job.path(account.Home)
	info, err := os.Lstat(home)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != account.Uid {
		return errors.New("the home folder is not a folder of that account")
	}
	if err := job.system.SetGroup(home, webServerGroup); err != nil {
		return err
	}
	return os.Chmod(home, homeFolderMode)
}

func (job *job) removeSiteFolders(fields rootapi.DomainFields) error {
	account, err := job.accountOfDomain(fields.Username, fields.Domain)
	if err != nil {
		return err
	}
	_, err = job.accountWork(account, AccountTask{Operation: rootapi.RemoveSiteFolders, Domain: fields.Domain})
	return err
}

func (job *job) makeSubdomainFolder(fields rootapi.SubdomainFields) error {
	return job.subdomainFolderWork(rootapi.MakeSubdomainFolder, fields)
}

func (job *job) removeSubdomainFolder(fields rootapi.SubdomainFields) error {
	return job.subdomainFolderWork(rootapi.RemoveSubdomainFolder, fields)
}

func (job *job) subdomainFolderWork(operation rootapi.Operation, fields rootapi.SubdomainFields) error {
	if err := siterules.CheckSubdomainLabel(fields.Label); err != nil {
		return err
	}
	account, err := job.accountOfDomain(fields.Username, fields.Domain)
	if err != nil {
		return err
	}
	_, err = job.accountWork(account, AccountTask{Operation: operation, Domain: fields.Domain, Label: fields.Label})
	return err
}

func (job *job) readErrorPages(fields rootapi.DomainFields) (jsontext.Value, error) {
	account, err := job.accountOfDomain(fields.Username, fields.Domain)
	if err != nil {
		return nil, err
	}
	return job.accountWork(account, AccountTask{Operation: rootapi.ReadErrorPages, Domain: fields.Domain})
}

func (job *job) readErrorPage(fields rootapi.ErrorPageFields) (jsontext.Value, error) {
	return job.errorPageWork(rootapi.ReadErrorPage, fields, "")
}

func (job *job) writeErrorPage(fields rootapi.ErrorPageTextFields) error {
	if err := siterules.CheckErrorPageText(fields.Text); err != nil {
		return err
	}
	page := rootapi.ErrorPageFields{Username: fields.Username, Domain: fields.Domain, Code: fields.Code}
	_, err := job.errorPageWork(rootapi.WriteErrorPage, page, fields.Text)
	return err
}

func (job *job) removeErrorPage(fields rootapi.ErrorPageFields) error {
	_, err := job.errorPageWork(rootapi.RemoveErrorPage, fields, "")
	return err
}

func (job *job) errorPageWork(operation rootapi.Operation, page rootapi.ErrorPageFields, text string) (jsontext.Value, error) {
	if err := siterules.CheckErrorPageCode(page.Code); err != nil {
		return nil, err
	}
	account, err := job.accountOfDomain(page.Username, page.Domain)
	if err != nil {
		return nil, err
	}
	return job.accountWork(account, AccountTask{Operation: operation, Domain: page.Domain, Code: page.Code, Text: text})
}

func (job *job) listFolders(fields rootapi.FolderFields) (jsontext.Value, error) {
	if err := siterules.CheckFolderPath(fields.Path); err != nil {
		return nil, err
	}
	account, err := job.accountOfDomain(fields.Username, fields.Domain)
	if err != nil {
		return nil, err
	}
	return job.accountWork(account, AccountTask{Operation: rootapi.ListFolders, Domain: fields.Domain, Path: fields.Path})
}

// accountOfDomain checks the two fields every one of these operations has: a domain recorded
// under another username is not this account's to work on.
func (job *job) accountOfDomain(username, domain string) (Account, error) {
	if err := siterules.CheckDomain(domain); err != nil {
		return Account{}, err
	}
	account, err := job.panelAccount(username)
	if err != nil {
		return Account{}, err
	}
	return account, job.checkDomainIsNotAnothers(username, domain)
}
