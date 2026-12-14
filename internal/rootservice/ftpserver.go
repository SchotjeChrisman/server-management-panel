package rootservice

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

const (
	proftpdProgram    = "/usr/sbin/proftpd"
	ftpServerUnit     = "proftpd.service"
	ftpServerTemplate = "proftpd.conf.tmpl"
	// ftpTLSModule comes with proftpd-mod-crypto, which the certificates' install step installs.
	ftpTLSModule = "/usr/lib/proftpd/mod_tls.so"
	// The Timeout setting's range, which is ProFTPD's TimeoutStalled in full.
	minStallSeconds = 1
	maxStallSeconds = 3600
	// storeUniquePrefixLength letters and the six characters ProFTPD adds to them are one more
	// than a file name may have, so an anonymous visitor's STOU can make no file at all.
	storeUniquePrefixLength = 250
)

var (
	// errFTPServerNotAccepted is all the answer says of a failed test. The test's own words name
	// files and lines, which can be another account's, so they go to the output alone.
	errFTPServerNotAccepted    = errors.New("the FTP server did not accept its configuration; nothing was changed")
	errTooManyAnonymousDomains = fmt.Errorf("The server has at most %d domains with anonymous FTP.", filerules.MaxAnonymousFTPDomains)
)

// ftpServerView is what the FTP server's template is filled with.
type ftpServerView struct {
	StallSeconds         int
	AnonymousUploadBytes int64
	StoreUniquePrefix    string
	Anonymous            []anonymousFTPView
	// HasTLS says whether the server has mod_tls and the folder of its copy of the server's pair.
	HasTLS    bool
	PairFile  string
	ChainFile string
}

// anonymousFTPView is a domain with anonymous FTP.
type anonymousFTPView struct {
	Address string
	Domain  string
	Folder  string
	Upload  bool
	// line is the line of the FTP account file the domain's visitors run as.
	line ftpLine
}

// writeFTPServer writes the FTP server's configuration as a new file and tests it. Only a file
// that passes takes the place of the old one, together with the anonymous lines of the FTP
// account file, and the server is reloaded, or started when it is not running.
func (job *job) writeFTPServer(fields rootapi.FTPServerFields) error {
	view, err := job.ftpServerView(fields)
	if err != nil {
		return err
	}
	content, err := render(ftpServerTemplate, view)
	if err != nil {
		return err
	}
	// Read before anything is written: a file that is not as the panel wrote it changes nothing.
	lines, err := job.readFTPAccounts()
	if err != nil {
		return err
	}
	newFile := job.path(ftpServerFile + newFileSuffix)
	if err := writeFileWithMode(newFile, content, configurationFileMode); err != nil {
		return err
	}
	if err := job.testFTPServer(); err != nil {
		return errors.Join(err, os.Remove(newFile))
	}
	if err := job.writeFTPAccounts(withAnonymousLines(lines, view.Anonymous)); err != nil {
		return errors.Join(err, os.Remove(newFile))
	}
	if err := os.Rename(newFile, job.path(ftpServerFile)); err != nil {
		return err
	}
	job.say("wrote %s", ftpServerFile)
	if err := job.run(Command{Program: systemctlProgram, Arguments: []string{"reload-or-restart", ftpServerUnit}}); err != nil {
		return err
	}
	job.say("reloaded %s", ftpServerUnit)
	return nil
}

// testFTPServer tests the new file alone: a mistake in a file it included would still pass.
func (job *job) testFTPServer() error {
	output, err := job.system.Run(Command{Program: proftpdProgram, Arguments: []string{"-t", "-c", ftpServerFile + newFileSuffix}})
	if err != nil {
		job.sayOutputOf(output)
		job.say("%v", err)
		return errFTPServerNotAccepted
	}
	job.say("the configuration of %s passed its test", ftpServerUnit)
	return nil
}

// hasFTPTLS says whether the FTP server can serve the server's pair: it has mod_tls, and the folder
// the pair is handed to is there.
func (job *job) hasFTPTLS() (bool, error) {
	for _, path := range []string{ftpTLSModule, ftpCertificateFolder} {
		isThere, err := exists(job.path(path))
		if err != nil || !isThere {
			return false, err
		}
	}
	return true, nil
}

// ftpServerView checks every field of a write_ftp_server request and fills the template's view.
func (job *job) ftpServerView(fields rootapi.FTPServerFields) (ftpServerView, error) {
	view := ftpServerView{
		StallSeconds:         fields.StallSeconds,
		AnonymousUploadBytes: fields.AnonymousUploadBytes,
		StoreUniquePrefix:    strings.Repeat("x", storeUniquePrefixLength),
		PairFile:             ftpPairFile,
		ChainFile:            ftpChainFile,
	}
	hasTLS, err := job.hasFTPTLS()
	if err != nil {
		return view, err
	}
	view.HasTLS = hasTLS
	if err := checkRange("stall_seconds", int64(fields.StallSeconds), minStallSeconds, maxStallSeconds); err != nil {
		return view, err
	}
	if err := checkRange("anonymous_upload_bytes", fields.AnonymousUploadBytes, 1, maxFileBytes); err != nil {
		return view, err
	}
	if len(fields.Anonymous) > filerules.MaxAnonymousFTPDomains {
		return view, errTooManyAnonymousDomains
	}
	var addresses, domains []string
	for _, anonymous := range fields.Anonymous {
		entry, err := job.anonymousFTPView(anonymous)
		if err != nil {
			return view, err
		}
		view.Anonymous = append(view.Anonymous, entry)
		addresses = append(addresses, anonymous.Address)
		domains = append(domains, anonymous.Domain)
	}
	// ProFTPD tells the visitors of two domains apart by the address alone.
	if err := checkOnce("address", addresses); err != nil {
		return view, err
	}
	return view, checkOnce("domain", domains)
}

func (job *job) anonymousFTPView(anonymous rootapi.AnonymousFTP) (anonymousFTPView, error) {
	account, err := job.panelAccount(anonymous.Username)
	if err != nil {
		return anonymousFTPView{}, err
	}
	if err := siterules.CheckDomain(anonymous.Domain); err != nil {
		return anonymousFTPView{}, err
	}
	if err := job.checkDomainIsTheAccounts(anonymous.Username, anonymous.Domain); err != nil {
		return anonymousFTPView{}, err
	}
	if err := siterules.CheckAddress(anonymous.Address); err != nil {
		return anonymousFTPView{}, err
	}
	folder, err := filerules.AccessFTP.Folder(anonymous.Username, anonymous.Domain, "")
	if err != nil {
		return anonymousFTPView{}, err
	}
	line := ftpLine{name: anonymousLocal + "@" + anonymous.Domain, hash: lockedMark, uid: account.Uid, gid: account.Gid, folder: folder}
	if err := line.check(); err != nil {
		return anonymousFTPView{}, fmt.Errorf("the account cannot have an FTP line: %w", err)
	}
	return anonymousFTPView{Address: anonymous.Address, Domain: anonymous.Domain, Folder: folder, Upload: anonymous.Upload, line: line}, nil
}

// withAnonymousLines returns the lines with exactly one anonymous line per domain of the list.
func withAnonymousLines(lines []ftpLine, anonymous []anonymousFTPView) []ftpLine {
	lines = slices.DeleteFunc(lines, ftpLine.isAnonymous)
	for _, entry := range anonymous {
		lines = append(lines, entry.line)
	}
	return lines
}
