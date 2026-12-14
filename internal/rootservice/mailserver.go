package rootservice

import (
	"errors"
	"io/fs"
	"os"

	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

const (
	eximProgram     = "/usr/sbin/exim4"
	doveadmProgram  = "/usr/bin/doveadm"
	doveconfProgram = "/usr/bin/doveconf"
	eximUnit        = "exim4.service"
	dovecotUnit     = "dovecot.service"
)

var (
	errMailServerNotInstalled = errors.New("the mail server is not installed")
	// errMailServerNotAccepted is all the answer says of a failed test. The test's own words go
	// to the output alone, as the other services' do.
	errMailServerNotAccepted = errors.New("The mail server did not accept the change. Nothing was changed.")
	errNoMailHostname        = errors.New("the hostname breaks the hostname rule")
	// errNoMailCertificate asks for keep_server_certificate first, which hands the mail servers
	// the server's pair.
	errNoMailCertificate = errors.New("the mail servers' certificate is not there yet")
)

// mailConfiguration is one of the two configuration files, which are tested before either of them
// takes the place of the one in use.
type mailConfiguration struct {
	file    string
	content []byte
	mode    fs.FileMode
	group   string
	test    Command
}

// writeMailServer gives Exim and Dovecot their configuration for the hostname, the only value in
// it, and reloads both, or starts them. Both files are tested first; when either test fails, the
// files in use and the hostname file stay as they were.
func (job *job) writeMailServer(fields rootapi.MailServerFields) error {
	if !siterules.IsHostname(fields.Hostname) {
		return withCode(rootapi.CodeInvalid, errNoMailHostname)
	}
	if err := job.checkMailServerIsInstalled(); err != nil {
		return err
	}
	// Dovecot's test reads the pair.
	if err := job.checkMailCertificateIsThere(); err != nil {
		return err
	}
	return failedUnlessCoded(job.writeMailServerFiles(fields.Hostname))
}

func (job *job) writeMailServerFiles(hostname string) error {
	configurations := []mailConfiguration{
		{
			file: eximConfigurationFile, content: mailserver.EximConfiguration(hostname), mode: configurationFileMode, group: rootGroup,
			test: Command{Program: eximProgram, Arguments: []string{"-C", eximConfigurationFile + newFileSuffix, "-bV"}},
		},
		{
			file: dovecotConfigurationFile, content: mailserver.DovecotConfiguration(), mode: groupFileMode, group: dovecotGroup,
			test: Command{Program: doveconfProgram, Arguments: []string{"-c", dovecotConfigurationFile + newFileSuffix, "-n"}},
		},
	}
	if err := job.testMailConfigurations(configurations); err != nil {
		return err
	}
	// Exim's configuration looks the held accounts up in it.
	if err := job.makeHeldWhenMissing(); err != nil {
		return err
	}
	for _, configuration := range configurations {
		if err := job.renameNewGroupFile(configuration.file); err != nil {
			return err
		}
	}
	if err := job.replaceGroupFile(mailHostnameFile, []byte(hostname+"\n"), groupFileMode, eximGroup); err != nil {
		return err
	}
	for _, unit := range []string{eximUnit, dovecotUnit} {
		if err := job.run(Command{Program: systemctlProgram, Arguments: []string{"reload-or-restart", unit}}); err != nil {
			return err
		}
		job.say("reloaded %s", unit)
	}
	return nil
}

// testMailConfigurations writes each configuration as a new file and tests it. Of a test that
// fails, every new file is removed again.
func (job *job) testMailConfigurations(configurations []mailConfiguration) error {
	var newFiles []string
	removeNewFiles := func() error {
		var removeErr error
		for _, newFile := range newFiles {
			removeErr = errors.Join(removeErr, os.Remove(newFile))
		}
		return removeErr
	}
	for _, configuration := range configurations {
		newFile, err := job.writeNewGroupFile(configuration.file, configuration.content, configuration.mode, configuration.group)
		if err != nil {
			return errors.Join(err, removeNewFiles())
		}
		newFiles = append(newFiles, newFile)
		output, err := job.system.Run(configuration.test)
		if err != nil {
			job.sayOutputOf(output)
			job.say("%v", err)
			return errors.Join(withCode(rootapi.CodeFailed, errMailServerNotAccepted), removeNewFiles())
		}
		job.say("%s passed its test", configuration.file)
	}
	return nil
}

// checkMailCertificateIsThere answers missing unless both files of the server's pair are there.
func (job *job) checkMailCertificateIsThere() error {
	for _, file := range []string{mailCertificateFile, mailKeyFile} {
		isThere, err := exists(job.path(file))
		if err != nil {
			return err
		}
		if !isThere {
			return withCode(rootapi.CodeMissing, errNoMailCertificate)
		}
	}
	return nil
}

// checkMailServerIsInstalled answers unreachable unless the mail server is installed.
func (job *job) checkMailServerIsInstalled() error {
	isInstalled, err := job.isMailServerInstalled()
	if err != nil {
		return err
	}
	if !isInstalled {
		return withCode(rootapi.CodeUnreachable, errMailServerNotInstalled)
	}
	return nil
}

// isMailServerInstalled says whether Exim, Dovecot and the install step's two folders are there.
func (job *job) isMailServerInstalled() (bool, error) {
	for _, program := range []string{eximProgram, doveadmProgram} {
		isThere, err := job.system.PathExists(program)
		if err != nil || !isThere {
			return false, unreachableUnlessNil(err)
		}
	}
	for _, folder := range []string{mailFolder, dovecotFolder} {
		isThere, err := exists(job.path(folder))
		if err != nil || !isThere {
			return false, unreachableUnlessNil(err)
		}
	}
	return true, nil
}

func unreachableUnlessNil(err error) error {
	if err == nil {
		return nil
	}
	return withCode(rootapi.CodeUnreachable, err)
}

// replaceGroupFile writes a file a service reads through its group, or as root. The services
// read some of them at any moment, so the content arrives as a new file that has its mode and
// group before it is renamed over the old one: one that Exim's group or Dovecot cannot read yet
// would be read as broken, and a key must never be readable by more than its group.
func (job *job) replaceGroupFile(file string, content []byte, mode fs.FileMode, group string) error {
	if _, err := job.writeNewGroupFile(file, content, mode, group); err != nil {
		return err
	}
	return job.renameNewGroupFile(file)
}

// writeNewGroupFile writes the content beside the file with its mode and group, and returns where.
func (job *job) writeNewGroupFile(file string, content []byte, mode fs.FileMode, group string) (string, error) {
	newFile := job.path(file + newFileSuffix)
	if err := writeFileWithMode(newFile, content, mode); err != nil {
		return "", err
	}
	if err := job.system.SetGroup(newFile, group); err != nil {
		return "", errors.Join(err, os.Remove(newFile))
	}
	return newFile, nil
}

func (job *job) renameNewGroupFile(file string) error {
	if err := os.Rename(job.path(file+newFileSuffix), job.path(file)); err != nil {
		return err
	}
	job.say("wrote %s", file)
	return nil
}

// failedUnlessCoded gives an error of a step past the checks the code failed: such a step may
// have changed something already.
func failedUnlessCoded(err error) error {
	var alreadyCoded *codedError
	if err == nil || errors.As(err, &alreadyCoded) {
		return err
	}
	return withCode(rootapi.CodeFailed, err)
}
