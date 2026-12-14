package rootservice

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"serverpanel/internal/siterules"
)

// The records are the root service's own knowledge of whose domain is whose, whatever the web
// part says: the empty file <username>/<domain> under recordsFolder.

var errDomainOfAnotherAccount = errors.New("that domain belongs to another account")

func recordFile(username, domain string) string {
	return filepath.Join(recordsFolder, username, domain)
}

// checkDomainIsNotAnothers refuses a domain that has a record under another username.
func (job *job) checkDomainIsNotAnothers(username, domain string) error {
	owners, err := os.ReadDir(job.path(recordsFolder))
	if err != nil {
		return err
	}
	for _, owner := range owners {
		if owner.Name() == username {
			continue
		}
		hasRecord, err := exists(job.path(recordFile(owner.Name(), domain)))
		if err != nil {
			return err
		}
		if hasRecord {
			return errDomainOfAnotherAccount
		}
	}
	return nil
}

func (job *job) writeRecord(username, domain string) error {
	file := job.path(recordFile(username, domain))
	if err := os.MkdirAll(filepath.Dir(file), configurationDirMode); err != nil {
		return err
	}
	return os.WriteFile(file, nil, configurationFileMode)
}

// removeRecord removes the record and the account's folder of records with its last one.
func (job *job) removeRecord(username, domain string) error {
	file := job.path(recordFile(username, domain))
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	err := os.Remove(filepath.Dir(file))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTEMPTY) {
		return nil
	}
	return err
}

func (job *job) hasRecords(username string) (bool, error) {
	records, err := os.ReadDir(job.path(filepath.Join(recordsFolder, username)))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return len(records) > 0, err
}

// accountOwningDomain returns the panel account whose record the domain is.
func (job *job) accountOwningDomain(username, domain string) (Account, error) {
	if err := siterules.CheckDomain(domain); err != nil {
		return Account{}, err
	}
	account, err := job.panelAccount(username)
	if err != nil {
		return Account{}, err
	}
	return account, job.checkDomainIsTheAccounts(username, domain)
}
