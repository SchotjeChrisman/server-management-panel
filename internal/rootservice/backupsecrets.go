package rootservice

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/dbrules"
	"serverpanel/internal/mailserver"
	"serverpanel/internal/mariadb"
)

// readSecrets reads, for the ticked parts of a backup, what only root has of the account: the
// hashes of its FTP accounts, of its mailboxes and of its database users, and the certificate
// keys of its domains. A server without FTP, mail or MariaDB has none of that kind.
func (job *job) readSecrets(backup checkedBackup, hashes []mariadb.UserHash) (sealedSecrets, error) {
	secrets := sealedSecrets{Username: backup.username}
	var err error
	if backup.has(backupfile.PartFTPAccounts) {
		if secrets.FTP, err = job.ftpHashesOf(backup.username); err != nil {
			return sealedSecrets{}, err
		}
	}
	if backup.has(backupfile.PartPOPAccounts) {
		if secrets.Mail, err = job.mailHashesOf(backup.account.Uid); err != nil {
			return sealedSecrets{}, err
		}
	}
	if backup.has(backupfile.PartDatabases) {
		secrets.Databases = databaseHashesOf(backup.username, hashes)
	}
	if backup.has(backupfile.PartDomainsDirectory) {
		if secrets.Certificates, err = job.certificatesOf(backup); err != nil {
			return sealedSecrets{}, err
		}
	}
	return secrets, nil
}

// ftpHashesOf are the hashes of the account's lines in the FTP account file, without a lock's
// mark; the anonymous lines have none.
func (job *job) ftpHashesOf(username string) (map[string]string, error) {
	lines, err := job.readFTPAccounts()
	if err != nil {
		return nil, err
	}
	hashes := map[string]string{}
	for _, line := range lines {
		if line.isOf(username) && !line.isAnonymous() {
			hashes[line.name] = strings.TrimPrefix(line.hash, lockedMark)
		}
	}
	return hashes, nil
}

// mailHashesOf are the hashes of the lines of Dovecot's passwd that sign in as the account.
func (job *job) mailHashesOf(uid uint32) (map[string]string, error) {
	content, err := os.ReadFile(job.path(dovecotPasswdFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	lines, err := mailserver.ParsePasswd(content)
	if err != nil {
		return nil, err
	}
	hashes := map[string]string{}
	for _, line := range lines {
		if line.Uid == uid {
			hashes[line.SignInName] = line.Hash
		}
	}
	return hashes, nil
}

// databaseHashesOf are the hashes of the account's database users at the server itself, of the
// panel's plugin and form.
func databaseHashesOf(username string, hashes []mariadb.UserHash) map[string]string {
	found := map[string]string{}
	for _, user := range hashes {
		hash, isHash := user.Hash()
		if _, err := dbrules.CheckUserName(username, user.User); err == nil && user.Host == mariadb.UserHost && isHash {
			found[user.User] = hash.String()
		}
	}
	return found
}

// certificatesOf are, per domain, its pair when panel-web names it as pasted, and its waiting
// request with the request's key. A Let's Encrypt certificate is asked for again after a
// restore and a self-signed one made again, so neither is sealed.
func (job *job) certificatesOf(backup checkedBackup) (map[string]sealedCertificate, error) {
	certificates := map[string]sealedCertificate{}
	for _, domain := range backup.fields.Domains {
		var certificate sealedCertificate
		var err error
		if slices.Contains(backup.fields.Pasted, domain) {
			if certificate.Pair, err = job.readStoreFile(sitePairFile(domain)); err != nil {
				return nil, err
			}
		}
		if certificate.RequestKey, err = job.readStoreFile(siteRequestKeyFile(domain)); err != nil {
			return nil, err
		}
		if certificate.Request, err = job.readStoreFile(siteRequestFile(domain)); err != nil {
			return nil, err
		}
		if certificate.RequestKey == nil || certificate.Request == nil {
			certificate.RequestKey, certificate.Request = nil, nil
		}
		if certificate.Pair != nil || certificate.Request != nil {
			certificates[domain] = certificate
		}
	}
	return certificates, nil
}

// readStoreFile reads a file of the store; one that is not there is nil.
func (job *job) readStoreFile(file string) ([]byte, error) {
	content, err := os.ReadFile(job.path(file))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return content, err
}
