package rootservice

import (
	"errors"

	"serverpanel/internal/rootapi"
)

const systemctlProgram = "/usr/bin/systemctl"

// reloadedService is a service that loads staged files: how its configuration is tested and
// which unit is reloaded after the test.
type reloadedService struct {
	stagedFolder string
	test         Command
	unit         string
	// errNotAccepted is all the answer's error says of a failed test. The test's own words name
	// files and lines, which can be another account's, so they go to the output alone.
	errNotAccepted error
	// afterPuttingBack sets right what hangs on the staged files, once they are back.
	afterPuttingBack func(*job) error
}

var (
	php = reloadedService{
		stagedFolder:   poolsFolder,
		test:           Command{Program: "/usr/sbin/php-fpm8.5", Arguments: []string{"--test"}},
		unit:           "php8.5-fpm.service",
		errNotAccepted: errors.New("PHP did not accept its configuration; every file was put back"),
	}
	webServer = reloadedService{
		stagedFolder:     sitesAvailableFolder,
		test:             Command{Program: "/usr/sbin/apache2ctl", Arguments: []string{"configtest"}},
		unit:             "apache2.service",
		errNotAccepted:   errors.New("the web server did not accept its configuration; every file was put back"),
		afterPuttingBack: (*job).matchSitesToFiles,
	}
)

func (job *job) reloadPHP(rootapi.NoFields) error {
	return job.testAndReload(php)
}

func (job *job) reloadWebServer(rootapi.NoFields) error {
	return job.testAndReload(webServer)
}

// testAndReload tests the configuration as the staged files make it. When it passes, what was
// kept is dropped and the service loads the files. When it does not, every staged file becomes
// what it was at the last reload and nothing is loaded.
func (job *job) testAndReload(service reloadedService) error {
	output, err := job.system.Run(service.test)
	if err != nil {
		job.sayOutputOf(output)
		job.say("%v", err)
		return errors.Join(service.errNotAccepted, job.putBack(service))
	}
	job.say("the configuration of %s passed its test", service.unit)
	if err := job.dropKept(service.stagedFolder); err != nil {
		return err
	}
	if err := job.run(Command{Program: systemctlProgram, Arguments: []string{"reload", service.unit}}); err != nil {
		return err
	}
	job.say("reloaded %s", service.unit)
	return nil
}

func (job *job) putBack(service reloadedService) error {
	if err := job.putBackKept(service.stagedFolder); err != nil {
		return err
	}
	if service.afterPuttingBack == nil {
		return nil
	}
	return service.afterPuttingBack(job)
}
