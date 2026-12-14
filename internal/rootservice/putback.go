package rootservice

import (
	"crypto"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/certrules"
	"serverpanel/internal/dbrules"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/mailserver"
	"serverpanel/internal/mariadb"
	"serverpanel/internal/rootapi"
)

// The end of restore_backup: what the sealed part of a backup holds is put back for the ticked
// parts, each kind only where the server has that name for this account now and only in the form
// the server writes. A restore never makes the key that seals.

const (
	pemCertificate        = "CERTIFICATE"
	pemCertificateRequest = "CERTIFICATE REQUEST"
)

// partsWithSecrets are the parts whose passwords or certificates the sealed part holds.
var partsWithSecrets = []string{backupfile.PartFTPAccounts, backupfile.PartPOPAccounts, backupfile.PartDatabases, backupfile.PartDomainsDirectory}

var (
	errRequestWaits    = errors.New("a request waits for the domain already")
	errNoRequest       = errors.New("the request does not read as one")
	errRequestNotOfKey = errors.New("the request is not for its key")
)

// putBackSecrets opens the sealed part with the key file and the request's username and puts
// back what it holds, under the lock. One that does not open is not used, and no reason is
// given.
func (server *Server) putBackSecrets(job *job, restore checkedRestore, sealed []byte) rootapi.RestoredSecrets {
	// Every backup the panel makes has a sealed part, so a ticked part that needs one and finds it
	// empty or missing means a file changed since, which is told as one that does not open.
	if len(sealed) == 0 && !slices.ContainsFunc(partsWithSecrets, restore.has) {
		return rootapi.RestoredSecrets{State: rootapi.SecretsNone}
	}
	server.operationLock.Lock()
	defer server.operationLock.Unlock()
	secrets, err := job.openBackupSecrets(restore.username, sealed)
	if err != nil {
		job.say("%s", rootapi.SecretsNotOpenedSentence)
		return rootapi.RestoredSecrets{State: rootapi.SecretsNotOpened}
	}
	put := rootapi.RestoredSecrets{State: rootapi.SecretsOpened}
	if restore.has(backupfile.PartFTPAccounts) {
		put.FTP = job.putBackFTP(restore.username, secrets.FTP)
	}
	if restore.has(backupfile.PartPOPAccounts) {
		put.Mail = job.putBackMail(restore, secrets.Mail)
	}
	if restore.has(backupfile.PartDatabases) {
		put.Databases = job.putBackDatabaseHashes(restore.username, secrets.Databases)
	}
	if restore.has(backupfile.PartDomainsDirectory) {
		put.Certificates, put.NotStored = job.putBackCertificates(restore, secrets.Certificates)
	}
	return put
}

// openBackupSecrets reads the key file as it is; a key that is not there opens nothing.
func (job *job) openBackupSecrets(username string, sealed []byte) (sealedSecrets, error) {
	key, err := os.ReadFile(job.path(backupKeyFile))
	if err != nil {
		return sealedSecrets{}, err
	}
	if len(key) != backupKeyBytes {
		return sealedSecrets{}, errBackupKeyNotAsMade
	}
	return openSealed(key, username, sealed)
}

// putBackFTP sets the hash of each FTP account of the backup that is a line of this account in
// the FTP account file now. A lock's mark stays.
func (job *job) putBackFTP(username string, hashes map[string]string) rootapi.PutBack {
	lines, err := job.readFTPAccounts()
	if err != nil {
		return noneSet(job, "FTP", hashes, err)
	}
	var put rootapi.PutBack
	for _, name := range slices.Sorted(maps.Keys(hashes)) {
		index := slices.IndexFunc(lines, func(line ftpLine) bool {
			return line.name == name && line.isOf(username) && !line.isAnonymous()
		})
		if index < 0 || !ftpasswdHash.MatchString(hashes[name]) {
			put.NotSet = append(put.NotSet, name)
			continue
		}
		isLocked := strings.HasPrefix(lines[index].hash, lockedMark)
		lines[index].hash = hashes[name]
		lines[index] = lines[index].lockedAs(isLocked)
		put.Set = append(put.Set, name)
	}
	if len(put.Set) == 0 {
		return put
	}
	if err := job.writeFTPAccounts(lines); err != nil {
		return noneSet(job, "FTP", hashes, err)
	}
	return put
}

// putBackMail sets the hash of the account's own mailbox and of each mailbox of the account's
// domains that has a line in Dovecot's passwd now, and ends the sessions of each.
func (job *job) putBackMail(restore checkedRestore, hashes map[string]string) rootapi.PutBack {
	shared, err := job.readSharedMailFiles()
	if err != nil {
		return noneSet(job, "mail", hashes, err)
	}
	passwd := slices.Clone(shared.passwd)
	var put rootapi.PutBack
	for _, name := range slices.Sorted(maps.Keys(hashes)) {
		index := slices.IndexFunc(passwd, func(line mailserver.PasswdLine) bool {
			return line.SignInName == name && line.Uid == restore.account.Uid && isMailNameOf(restore, name)
		})
		if index < 0 || mailrules.CheckHash(hashes[name]) != nil {
			put.NotSet = append(put.NotSet, name)
			continue
		}
		passwd[index].Hash = hashes[name]
		put.Set = append(put.Set, name)
	}
	if len(put.Set) == 0 {
		return put
	}
	if _, err := mailserver.ParsePasswd(mailserver.PasswdFile(passwd)); err != nil {
		return noneSet(job, "mail", hashes, err)
	}
	if err := job.writePasswd(passwd); err != nil {
		return noneSet(job, "mail", hashes, err)
	}
	if err := job.kickMailboxes(put.Set); err != nil {
		job.say("the sessions of the mailboxes were not ended: %v", err)
	}
	return put
}

// isMailNameOf says whether a sign-in name is the account's own mailbox or one of a domain of the
// request.
func isMailNameOf(restore checkedRestore, name string) bool {
	if name == restore.username {
		return true
	}
	_, domain, isOfDomain := strings.Cut(name, "@")
	return isOfDomain && slices.Contains(restore.fields.Domains, domain)
}

// putBackDatabaseHashes sets the hash of each database user of the backup that is the account's
// name and stands at the server itself with the panel's plugin, and ends its connections.
func (job *job) putBackDatabaseHashes(username string, hashes map[string]string) rootapi.PutBack {
	isInstalled, err := job.isDatabaseServerInstalled()
	if err != nil {
		return noneSet(job, "database", hashes, err)
	}
	if !isInstalled {
		return rootapi.PutBack{NotSet: slices.Sorted(maps.Keys(hashes))}
	}
	picture, err := job.readPicture()
	if err != nil {
		return noneSet(job, "database", hashes, err)
	}
	current, err := job.readHashes()
	if err != nil {
		return noneSet(job, "database", hashes, err)
	}
	var put rootapi.PutBack
	var statements []string
	for _, name := range slices.Sorted(maps.Keys(hashes)) {
		user, nameErr := dbrules.CheckUserName(username, name)
		hash, isHash := mariadb.ParseHash(hashes[name])
		account := mariadb.Account{User: name, Host: mariadb.UserHost}
		isNative := slices.ContainsFunc(current, func(user mariadb.UserHash) bool {
			return user.Account == account && user.Plugin == mariadb.NativePlugin
		})
		if nameErr != nil || !isHash || !isNative || !slices.Contains(picture.Users, account) {
			put.NotSet = append(put.NotSet, name)
			continue
		}
		statements = append(statements, mariadb.CloseDoor(user, hash), mariadb.KillUser(user))
		put.Set = append(put.Set, name)
	}
	if len(statements) == 0 {
		return put
	}
	if _, err := job.runStatements(statements...); err != nil {
		return noneSet(job, "database", hashes, err)
	}
	job.say("set the passwords of %d database users", len(put.Set))
	return put
}

// noneSet is what a kind puts back when its file or server failed: nothing, which the output says.
func noneSet(job *job, kind string, hashes map[string]string, err error) rootapi.PutBack {
	job.say("the %s passwords were not put back: %v", kind, err)
	return rootapi.PutBack{NotSet: slices.Sorted(maps.Keys(hashes))}
}

// putBackCertificates stores, for each domain of the request, its pair and its request from the
// backup, each through the checks a pasted one or a made one passes.
func (job *job) putBackCertificates(restore checkedRestore, certificates map[string]sealedCertificate) (stored []rootapi.RestoredCertificate, notStored []string) {
	stored = []rootapi.RestoredCertificate{}
	for _, domain := range restore.fields.Domains {
		certificate, isInBackup := certificates[domain]
		if !isInBackup {
			continue
		}
		restored := rootapi.RestoredCertificate{Domain: domain}
		if certificate.Pair != nil {
			facts, err := job.restorePair(domain, certificate.Pair)
			if err != nil {
				job.say("the certificate of %s was not stored: %v", domain, err)
			}
			restored.HasPair, restored.Facts = err == nil, facts
		}
		if certificate.Request != nil {
			request, err := job.restoreRequest(domain, certificate.RequestKey, certificate.Request)
			if err != nil {
				job.say("the certificate request of %s was not stored: %v", domain, err)
			}
			restored.Request = string(request)
		}
		isWhole := (certificate.Pair == nil || restored.HasPair) && (certificate.Request == nil || restored.Request != "")
		if !isWhole {
			notStored = append(notStored, domain)
		}
		if restored.HasPair || restored.Request != "" {
			stored = append(stored, restored)
		}
	}
	return stored, notStored
}

// restorePair stores a pair file of a backup as the domain's pair once its key and certificate
// pass the rules of a paste with the names of the domain's site file as they are now, and its CA
// certificates the rules of pasted CA certificates.
func (job *job) restorePair(domain string, pair []byte) (rootapi.CertificateFacts, error) {
	names, err := job.namesOfDomain(domain)
	if err != nil {
		return rootapi.CertificateFacts{}, err
	}
	keyAndCertificate, authoritiesText := splitPairFile(pair)
	now := time.Now()
	pasted, err := certrules.ReadPasted(keyAndCertificate, nil, names, now)
	if err != nil {
		return rootapi.CertificateFacts{}, err
	}
	var authorities [][]byte
	if authoritiesText != "" {
		read, err := certrules.ReadAuthorities(authoritiesText, pasted.Certificate, now)
		if err != nil {
			return rootapi.CertificateFacts{}, err
		}
		for _, authority := range read {
			authorities = append(authorities, authority.Raw)
		}
	}
	content, err := certrules.PairFile(pasted.Key, pasted.Certificate.Raw, authorities)
	if err != nil {
		return rootapi.CertificateFacts{}, err
	}
	return job.storeSitePair(domain, content)
}

// splitPairFile parts a pair file into what a paste holds, the key and the first certificate, and
// the CA certificates behind them.
func splitPairFile(pair []byte) (keyAndCertificate, authorities string) {
	var pasted, behind strings.Builder
	hasCertificate := false
	for rest := pair; ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return pasted.String(), behind.String()
		}
		if block.Type == pemCertificate && hasCertificate {
			pem.Encode(&behind, block)
			continue
		}
		hasCertificate = hasCertificate || block.Type == pemCertificate
		pem.Encode(&pasted, block)
	}
}

// restoreRequest writes a request of a backup with its key, as the domain's waiting request, when
// none waits, the key loads, the request's signature holds and its public key is that key's. It
// returns the request as written.
func (job *job) restoreRequest(domain string, keyFile, requestFile []byte) ([]byte, error) {
	isWaiting, err := exists(job.path(siteRequestKeyFile(domain)))
	if err != nil {
		return nil, err
	}
	if isWaiting {
		return nil, errRequestWaits
	}
	key, err := certrules.ReadKeyFile(keyFile)
	if err != nil {
		return nil, err
	}
	request, err := requestOfKey(requestFile, key)
	if err != nil {
		return nil, err
	}
	writtenKey, err := certrules.KeyFile(key)
	if err != nil {
		return nil, err
	}
	writtenRequest := pem.EncodeToMemory(&pem.Block{Type: pemCertificateRequest, Bytes: request.Raw})
	if err := job.makeSiteCertificatesFolder(domain); err != nil {
		return nil, err
	}
	if err := job.storeFile(siteRequestKeyFile(domain), writtenKey); err != nil {
		return nil, err
	}
	if err := job.storeFile(siteRequestFile(domain), writtenRequest); err != nil {
		return nil, err
	}
	job.say("stored the certificate request of %s", domain)
	return writtenRequest, nil
}

func requestOfKey(requestFile []byte, key crypto.Signer) (*x509.CertificateRequest, error) {
	block, _ := pem.Decode(requestFile)
	if block == nil || block.Type != pemCertificateRequest {
		return nil, errNoRequest
	}
	request, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, errNoRequest
	}
	if err := request.CheckSignature(); err != nil {
		return nil, err
	}
	public, canCompare := key.Public().(interface{ Equal(crypto.PublicKey) bool })
	if !canCompare || !public.Equal(request.PublicKey) {
		return nil, errRequestNotOfKey
	}
	return request, nil
}
