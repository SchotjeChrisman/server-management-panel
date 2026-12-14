package ftp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds what FTP accounts (103) lists, what Create FTP account (104) and Modify FTP
// account (105) do, and its "Delete selected". Each change is a job of its own under the one lock
// of sites, on a finished domain of the account. The row is written first and the root service
// asked after it; when the root service refuses or does not answer, the row is put back as it
// was, so the rows and the lines of the account file stay one for one.

var errTaken = &accounts.FieldError{Field: FieldLocal, Message: "This domain has an FTP account of that name already."}

// Account is an FTP account as FTP accounts lists it.
type Account struct {
	// Local is the part of the sign-in name in front of "@"; empty for the account named after
	// the user.
	Local      string
	SignInName string
	Access     filerules.Access
	// Folder is the folder the account works in.
	Folder string
}

// IsNamedAfterTheUser says whether this is the FTP account every account has, which has no row
// and cannot be deleted.
func (account Account) IsNamedAfterTheUser() bool {
	return account.Access == filerules.AccessMain
}

// Accounts lists the FTP accounts of a domain: the one named after the user first, then the
// domain's own by local part.
func (service *Service) Accounts(ctx context.Context, domain sites.Domain) ([]Account, error) {
	rows, err := service.rowsOf(ctx, domain.Name)
	if err != nil {
		return nil, err
	}
	listed := make([]Account, 0, len(rows)+namedAfterTheUser)
	for _, stored := range append([]row{{access: filerules.AccessMain}}, rows...) {
		account, err := accountOf(domain, stored)
		if err != nil {
			return nil, err
		}
		listed = append(listed, account)
	}
	return listed, nil
}

// Account returns one FTP account of a domain by its local part. A local part that is not one
// of the domain's is refused like a domain of another account.
func (service *Service) Account(ctx context.Context, domain sites.Domain, local string) (Account, error) {
	stored, err := service.rowNamed(ctx, domain.Name, local)
	if err != nil {
		return Account{}, err
	}
	return accountOf(domain, stored)
}

func accountOf(domain sites.Domain, stored row) (Account, error) {
	folder, err := stored.access.Folder(domain.Username, domain.Name, stored.local)
	if err != nil {
		return Account{}, fmt.Errorf("the FTP account %q of %s: %w", stored.local, domain.Name, err)
	}
	return Account{Local: stored.local, SignInName: signInName(domain.Username, domain.Name, stored), Access: stored.access, Folder: folder}, nil
}

// signInName is the name an FTP account signs in with: the username for the one named after the
// user, else the local part with the domain.
func signInName(username, domain string, account row) string {
	if account.access == filerules.AccessMain {
		return username
	}
	return filerules.FTPSignInName(account.local, domain)
}

// IsSignInName says whether a name is the sign-in name of an FTP account of a domain. The one
// named after the user signs in with the username, which the accounts know.
func (service *Service) IsSignInName(ctx context.Context, signInName string) (bool, error) {
	position := strings.LastIndex(signInName, "@")
	if position < 0 {
		return false, nil
	}
	rows, err := service.rowsOf(ctx, signInName[position+1:])
	if err != nil {
		return false, err
	}
	_, isThere := findRow(rows, signInName[:position])
	return isThere, nil
}

// rowNamed returns the row of one FTP account of a domain; one that is not there is refused.
func (service *Service) rowNamed(ctx context.Context, domain, local string) (row, error) {
	rows, err := service.rowsOf(ctx, domain)
	if err != nil {
		return row{}, err
	}
	found, isThere := findRow(rows, local)
	if !isThere {
		return row{}, accounts.ErrNotAllowed
	}
	return found, nil
}

// findRow returns the row of a local part among rows of one domain.
func findRow(rows []row, local string) (found row, isThere bool) {
	position := slices.IndexFunc(rows, func(stored row) bool { return stored.local == local })
	if position < 0 {
		return row{}, false
	}
	return rows[position], true
}

// Typed is an FTP account as the form of Create FTP account or Modify FTP account carries it.
// Modify takes no local part, and the one named after the user takes a password alone.
type Typed struct {
	Local    string
	Password string
	Access   string
}

// Create adds an FTP account to a finished domain of the account. domain is the one the page
// checked; the job checks it again once it holds the server.
func (service *Service) Create(ctx context.Context, owner accounts.Account, domain sites.Domain, typed Typed, watcher steps.Watcher) error {
	if err := filerules.CheckFTPLocalPart(typed.Local); err != nil {
		return refusedAt(FieldLocal, err)
	}
	created, err := parseAccess(typed)
	if err != nil {
		return err
	}
	created.local = typed.Local
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		if err := service.checkStillFinished(ctx, domain); err != nil {
			return err
		}
		rows, err := service.rowsOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		if _, isTaken := findRow(rows, created.local); isTaken {
			return errTaken
		}
		if err := service.checkRoomFor(ctx, owner, domain.Name); err != nil {
			return err
		}
		if err := service.insert(ctx, domain.Name, created); err != nil {
			return err
		}
		if err := service.writeAccount(ctx, owner, domain.Name, created, typed.Password, watcher); err != nil {
			return errors.Join(err, service.remove(ctx, domain.Name, created.local))
		}
		return nil
	})
}

// Modify gives an FTP account of a finished domain the typed password, which may be its old one,
// and access. A folder the account no longer works in stays.
func (service *Service) Modify(ctx context.Context, owner accounts.Account, domain sites.Domain, local string, typed Typed, watcher steps.Watcher) error {
	changed, err := parseAccess(typed)
	if err != nil {
		return err
	}
	changed.local = local
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		if err := service.checkStillFinished(ctx, domain); err != nil {
			return err
		}
		before, err := service.rowNamed(ctx, domain.Name, local)
		if err != nil {
			return err
		}
		if err := service.setAccess(ctx, domain.Name, changed); err != nil {
			return err
		}
		if err := service.writeAccount(ctx, owner, domain.Name, changed, typed.Password, watcher); err != nil {
			return errors.Join(err, service.setAccess(ctx, domain.Name, before))
		}
		return nil
	})
}

// SetMainPassword gives the FTP account named after the user the typed password. Until it has
// one nobody signs in with it.
func (service *Service) SetMainPassword(ctx context.Context, owner accounts.Account, password string, watcher steps.Watcher) error {
	if err := filerules.CheckFTPPassword(password); err != nil {
		return refusedAt(FieldPassword, err)
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		return service.writeAccount(ctx, owner, "", row{access: filerules.AccessMain}, password, watcher)
	})
}

// parseAccess reads the password and the access of a typed FTP account of a domain, each by its
// rule, into a row without its local part.
func parseAccess(typed Typed) (row, error) {
	if err := filerules.CheckFTPPassword(typed.Password); err != nil {
		return row{}, refusedAt(FieldPassword, err)
	}
	access := filerules.Access(typed.Access)
	if err := filerules.CheckAccess(access); err != nil {
		return row{}, refusedAt(FieldAccess, err)
	}
	return row{access: access}, nil
}

// writeAccount has the root service write the line of an FTP account with its password, as one
// job the watcher is told of under the account's sign-in name. domain is empty for the account
// named after the user. An account that is kept out gets its line locked.
func (service *Service) writeAccount(ctx context.Context, owner accounts.Account, domain string, account row, password string, watcher steps.Watcher) error {
	creator, err := service.accounts.Creator(ctx, owner)
	if err != nil {
		return err
	}
	fields := rootapi.FTPAccountFields{
		Username: owner.Username, Access: string(account.access), Domain: domain, Local: account.local,
		Password: password, Locked: accounts.KeptOut(owner, creator),
	}
	name := signInName(owner.Username, domain, account)
	write := steps.Step{Phrase: "Write FTP account " + name, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.SetFTPAccount(ctx, fields)
	}}
	return sites.RunSteps(ctx, watcher, name, write)
}

// Delete deletes ticked FTP accounts of a finished domain, each named by its local part and each
// once. A name that is not one of the domain's refuses the whole request before anything
// changes. The lines go first and then the rows. Of an account with the access User the folder
// goes when it is empty and no subdomain has its name; every other folder stays.
func (service *Service) Delete(ctx context.Context, owner accounts.Account, domain sites.Domain, ticked []string, watcher steps.Watcher) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		if err := service.checkStillFinished(ctx, domain); err != nil {
			return err
		}
		going, err := service.rowsNamed(ctx, domain.Name, ticked)
		if err != nil {
			return err
		}
		subdomains, err := service.sites.Subdomains(ctx, domain.Name)
		if err != nil {
			return err
		}
		list := []steps.Step{service.removeAccounts(domain, going)}
		for _, account := range going {
			if account.access == filerules.AccessUser && !slices.Contains(subdomains, account.local) {
				list = append(list, service.removeFolderWhenEmpty(domain, account.local))
			}
		}
		return sites.RunSteps(ctx, watcher, domain.Name, list...)
	})
}

// rowsNamed returns the rows of the ticked local parts, each once, by local part.
func (service *Service) rowsNamed(ctx context.Context, domain string, ticked []string) ([]row, error) {
	rows, err := service.rowsOf(ctx, domain)
	if err != nil {
		return nil, err
	}
	var named []row
	for _, local := range slices.Compact(slices.Sorted(slices.Values(ticked))) {
		found, isThere := findRow(rows, local)
		if !isThere {
			return nil, accounts.ErrNotAllowed
		}
		named = append(named, found)
	}
	return named, nil
}

// removeAccounts has the root service remove the lines of the FTP accounts and, once it has,
// removes their rows.
func (service *Service) removeAccounts(domain sites.Domain, going []row) steps.Step {
	locals, names := make([]string, len(going)), make([]string, len(going))
	for position, account := range going {
		locals[position] = account.local
		names[position] = signInName(domain.Username, domain.Name, account)
	}
	return steps.Step{Phrase: "Remove FTP accounts " + strings.Join(names, ", "), Run: func(ctx context.Context) ([]string, error) {
		output, err := service.rootService.RemoveFTPAccounts(ctx, rootapi.FTPAccountsFields{Username: domain.Username, Domain: domain.Name, Locals: locals})
		if err != nil {
			return output, err
		}
		for _, local := range locals {
			if err := service.remove(ctx, domain.Name, local); err != nil {
				return output, err
			}
		}
		return output, nil
	}}
}

// removeFolderWhenEmpty has the root service remove the folder of an FTP account with the access
// User when it holds nothing.
func (service *Service) removeFolderWhenEmpty(domain sites.Domain, local string) steps.Step {
	inHome := "domains/" + domain.Name + "/public_html/" + local
	fields := rootapi.PathFields{Username: domain.Username, Path: inHome}
	return steps.Step{Phrase: "Remove folder /home/" + domain.Username + "/" + inHome + " when it is empty", Run: func(ctx context.Context) ([]string, error) {
		return nil, service.rootService.RemoveEmptyFolder(ctx, fields)
	}}
}

// checkStillFinished checks, once the job holds the server, that the domain a page checked is
// still a finished domain of the same account: in between it may have been deleted, or deleted
// and added again by another account.
func (service *Service) checkStillFinished(ctx context.Context, domain sites.Domain) error {
	_, err := service.stillFinished(ctx, domain)
	return err
}

// stillFinished is checkStillFinished that returns the domain as it stands now.
func (service *Service) stillFinished(ctx context.Context, domain sites.Domain) (sites.Domain, error) {
	own, err := service.sites.Of(ctx, domain.Username)
	if err != nil {
		return sites.Domain{}, err
	}
	position := slices.IndexFunc(own, func(stored sites.Domain) bool {
		return stored.Name == domain.Name && !stored.NotFinished
	})
	if position < 0 {
		return sites.Domain{}, accounts.ErrNotAllowed
	}
	return own[position], nil
}

func refusedAt(field string, err error) error {
	return &accounts.FieldError{Field: field, Message: err.Error()}
}
