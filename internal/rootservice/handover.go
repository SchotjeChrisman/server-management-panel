package rootservice

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The hand-over copies the two pairs of the store to the services: the panel's pair to panel-web
// and nowhere else, the server's pair to the mail servers and ProFTPD and never to panel-web. So
// the one key panel-web can read is the one it serves.

var (
	mailServersTryReload = Command{Program: systemctlProgram, Arguments: []string{"try-reload-or-restart", eximUnit, dovecotUnit}}
	ftpServerTryReload   = Command{Program: systemctlProgram, Arguments: []string{"try-reload-or-restart", ftpServerUnit}}
)

// pairCopy is what the services' copies are made of, each part PEM text.
type pairCopy struct {
	key []byte
	// pairFile is the key followed by the certificates, as in the store.
	pairFile []byte
	// certificates is the certificate followed by its CA certificates.
	certificates []byte
	// chain is the CA certificates, or the certificate itself while there are none, so that a
	// file of them is never empty.
	chain []byte
}

// copyOf writes the parts of a pair anew from its parsed values.
func copyOf(pair tls.Certificate) (pairCopy, error) {
	key, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		return pairCopy{}, err
	}
	encoded := pairCopy{key: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})}
	for position, certificate := range pair.Certificate {
		block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate})
		encoded.certificates = append(encoded.certificates, block...)
		if position > 0 {
			encoded.chain = append(encoded.chain, block...)
		}
	}
	if len(encoded.chain) == 0 {
		encoded.chain = encoded.certificates
	}
	encoded.pairFile = slices.Concat(encoded.key, encoded.certificates)
	return encoded, nil
}

// handOverPanelPair copies the panel's pair for panel-web, which reads it through its group.
func (job *job) handOverPanelPair(pair tls.Certificate) error {
	encoded, err := copyOf(pair)
	if err != nil {
		return err
	}
	if err := job.makeFolderWhenMissing(panelCopyFolder, groupFolderMode, webGroup); err != nil {
		return err
	}
	_, err = job.copyWhenChanged(panelCopyFile, encoded.pairFile, groupFileMode, webGroup)
	return err
}

// handOverServerPair copies the server's pair for the mail servers, which Exim reads through its
// group, and for ProFTPD, which reads as root, each where its install step made the folder, and
// reloads those whose files changed. A service that is not running stays so.
func (job *job) handOverServerPair(pair tls.Certificate) error {
	encoded, err := copyOf(pair)
	if err != nil {
		return err
	}
	mailCopies := []fileCopy{
		{file: mailKeyFile, content: encoded.key, mode: groupFileMode, group: eximGroup},
		{file: mailCertificateFile, content: encoded.certificates, mode: configurationFileMode, group: eximGroup},
	}
	if err := job.handOver(mailCopies, mailServersTryReload); err != nil {
		return err
	}
	ftpCopies := []fileCopy{
		{file: ftpPairFile, content: encoded.pairFile, mode: privateFileMode, group: rootGroup},
		{file: ftpChainFile, content: encoded.chain, mode: configurationFileMode, group: rootGroup},
	}
	return job.handOver(ftpCopies, ftpServerTryReload)
}

// fileCopy is one file a service reads, with the mode and group it is read by.
type fileCopy struct {
	file    string
	content []byte
	mode    fs.FileMode
	group   string
}

// handOver writes the copies of one service when the folder of the first is there, and runs the
// reload when any of them changed.
func (job *job) handOver(copies []fileCopy, reload Command) error {
	isInstalled, err := exists(job.path(filepath.Dir(copies[0].file)))
	if err != nil || !isInstalled {
		return err
	}
	hasChanged := false
	for _, each := range copies {
		wrote, err := job.copyWhenChanged(each.file, each.content, each.mode, each.group)
		if err != nil {
			return err
		}
		hasChanged = hasChanged || wrote
	}
	if !hasChanged {
		return nil
	}
	if err := job.run(reload); err != nil {
		return err
	}
	job.say("reloaded %s", strings.Join(reload.Arguments[1:], " "))
	return nil
}

// copyWhenChanged writes the file when it does not hold the content yet, and says whether it did.
func (job *job) copyWhenChanged(file string, content []byte, mode fs.FileMode, group string) (wrote bool, err error) {
	old, err := os.ReadFile(job.path(file))
	if err == nil && bytes.Equal(old, content) {
		return false, nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	return true, job.replaceGroupFile(file, content, mode, group)
}
