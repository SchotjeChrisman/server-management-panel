package rootservice

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/rootapi"
)

// The sealed part of a backup: what only root has of an account (password hashes and certificate
// keys), as JSON encrypted with AES-256 in GCM under the server's key file. The account holds its
// backup but cannot read or change the sealed part; it opens only on a server with the same key
// file, and only for an account of the same username.

const (
	// backupKeyFile is the key that seals; backupKeyMark says it was made, so a key that is gone
	// is never made again without a word.
	backupKeyFile  = "/etc/server-panel/backup-secrets.key"
	backupKeyMark  = "/etc/server-panel/backup-secrets.made"
	backupKeyBytes = 32
	backupKeyMode  = 0o600
	// sealedPurpose begins the associated data, which ends with the username.
	sealedPurpose = "server-panel backup secrets 1\n"
)

var (
	errBackupKeyGone = withCode(rootapi.CodeKeyGone, errors.New("The key file /etc/server-panel/backup-secrets.key is gone. Put the copy back. "+
		"To go on with a new key remove /etc/server-panel/backup-secrets.made; passwords and certificate keys in earlier backups can then never be read again."))
	errBackupKeyNotAsMade = errors.New("the key file /etc/server-panel/backup-secrets.key does not hold 32 bytes")
	errSealedTooLarge     = errors.New("the passwords and certificate keys of the account are more than a sealed part holds")
	errSealedNotOpened    = errors.New("the sealed part does not open with this server's key for this account")
)

// sealedSecrets is what a sealed part holds, for the ticked parts only. Names are the sign-in
// names of FTP and mail and the database users; certificates are per domain.
type sealedSecrets struct {
	Username     string                       `json:"username"`
	FTP          map[string]string            `json:"ftp,omitzero"`
	Mail         map[string]string            `json:"mail,omitzero"`
	Databases    map[string]string            `json:"databases,omitzero"`
	Certificates map[string]sealedCertificate `json:"certificates,omitzero"`
}

// sealedCertificate is a domain's pasted pair, or its waiting request with its key.
type sealedCertificate struct {
	Pair       []byte `json:"pair,omitzero"`
	RequestKey []byte `json:"request_key,omitzero"`
	Request    []byte `json:"request,omitzero"`
}

func (secrets sealedSecrets) isEmpty() bool {
	return len(secrets.FTP) == 0 && len(secrets.Mail) == 0 && len(secrets.Databases) == 0 && len(secrets.Certificates) == 0
}

// keyForSealing returns the key file's key, and makes it with its mark when both are missing. A
// key that is gone while the mark is there is refused, for every backup until the server's owner
// puts the key back or removes the mark.
func (job *job) keyForSealing() ([]byte, error) {
	key, err := os.ReadFile(job.path(backupKeyFile))
	if errors.Is(err, fs.ErrNotExist) {
		return job.makeBackupKey()
	}
	if err != nil {
		return nil, err
	}
	if len(key) != backupKeyBytes {
		return nil, errBackupKeyNotAsMade
	}
	return key, job.writeBackupKeyMark()
}

func (job *job) makeBackupKey() ([]byte, error) {
	isMarked, err := exists(job.path(backupKeyMark))
	if err != nil {
		return nil, err
	}
	if isMarked {
		return nil, errBackupKeyGone
	}
	key := make([]byte, backupKeyBytes)
	rand.Read(key)
	if err := replaceFile(job.path(backupKeyFile), key, backupKeyMode); err != nil {
		return nil, err
	}
	job.say("made the key file %s", backupKeyFile)
	return key, job.writeBackupKeyMark()
}

// writeBackupKeyMark writes the empty mark beside a key that is there, when it is missing.
func (job *job) writeBackupKeyMark() error {
	isMarked, err := exists(job.path(backupKeyMark))
	if err != nil || isMarked {
		return err
	}
	return replaceFile(job.path(backupKeyMark), nil, backupKeyMode)
}

// seal encrypts the secrets of an account for its backup. Nothing to seal is no sealed part.
func seal(key []byte, secrets sealedSecrets) ([]byte, error) {
	if secrets.isEmpty() {
		return nil, nil
	}
	text, err := json.Marshal(secrets)
	if err != nil {
		return nil, err
	}
	sealer, err := sealerOf(key)
	if err != nil {
		return nil, err
	}
	sealed := sealer.Seal(nil, nil, text, associatedData(secrets.Username))
	if len(sealed) > backupfile.MaxSealedBytes {
		return nil, errSealedTooLarge
	}
	return sealed, nil
}

// openSealed opens a sealed part for the account. A part that does not open, or whose inner
// username is another, is refused without a reason.
func openSealed(key []byte, username string, sealed []byte) (sealedSecrets, error) {
	if len(sealed) == 0 || len(sealed) > backupfile.MaxSealedBytes {
		return sealedSecrets{}, errSealedNotOpened
	}
	sealer, err := sealerOf(key)
	if err != nil {
		return sealedSecrets{}, err
	}
	text, err := sealer.Open(nil, nil, sealed, associatedData(username))
	if err != nil {
		return sealedSecrets{}, errSealedNotOpened
	}
	var secrets sealedSecrets
	if err := json.Unmarshal(text, &secrets, json.RejectUnknownMembers(true)); err != nil || secrets.Username != username {
		return sealedSecrets{}, errSealedNotOpened
	}
	return secrets, nil
}

// sealerOf is AES-256 in GCM with a random 96-bit nonce in front of what it seals.
func sealerOf(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func associatedData(username string) []byte {
	return []byte(sealedPurpose + username)
}
