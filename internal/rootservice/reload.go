package rootservice

import (
	"errors"

	"serverpanel/internal/rootapi"
)

const systemctlProgram = "/usr/bin/systemctl"

// reloadedService is a service that loads staged files: where they are, how its configuration is
// tested and which unit is reloaded after the test.
type reloadedService struct {
	// keptFiles lists what is kept beside the service's staged files.
	keptFiles func(*job) ([]string, error)
	test      Command
	unit      string
	// checkStagedFiles, when there is one, looks at the staged files before the test; what it
	// refuses counts as a failed test.
	checkStagedFiles func(*job) error
	// errNotAccepted is all the answer's error says of a failed test. The test's own words name
	// files and lines, which can be another account's, so they go to the output alone.
	errNotAccepted error
	// afterPuttingBack sets right what hangs on the staged files, once they are back.
	afterPuttingBack func(*job) error
	// afterDropping tidies up once the staged files passed their test and the reload ran.
	afterDropping func(*job) error
	// isPutBackAfterFailedReload: a reload that fails puts every staged file back, as a failed
	// test does. A name server that is stopped passes the test, fails the reload and loads the
	// files when it starts, so they must be what the panel last loaded. For the other services a
	// test that passed counts as loaded, as milestone 3 has it.
	isPutBackAfterFailedReload bool
}

var (
	php = reloadedService{
		keptFiles:      keptPanelConfigurationIn(poolsFolder),
		test:           Command{Program: "/usr/sbin/php-fpm8.5", Arguments: []string{"--test"}},
		unit:           "php8.5-fpm.service",
		errNotAccepted: errors.New("PHP did not accept its configuration; every file was put back"),
	}
	webServer = reloadedService{
		keptFiles:        keptPanelConfigurationIn(sitesAvailableFolder),
		checkStagedFiles: (*job).checkSitePairsLoad,
		test:             Command{Program: "/usr/sbin/apache2ctl", Arguments: []string{"configtest"}},
		unit:             "apache2.service",
		errNotAccepted:   errors.New("the web server did not accept its configuration; every file was put back"),
		afterPuttingBack: (*job).matchSitesToFiles,
	}
)

// keptPanelConfigurationIn lists what is kept of the panel's files in a folder it shares with
// Ubuntu's own configuration.
func keptPanelConfigurationIn(folder string) func(*job) ([]string, error) {
	return func(job *job) ([]string, error) {
		return job.keptFiles(folder, isPanelConfiguration)
	}
}

func (job *job) reloadPHP(rootapi.NoFields) error {
	return job.testAndReload(php)
}

func (job *job) reloadWebServer(rootapi.NoFields) error {
	return job.testAndReload(webServer)
}

// testAndReload tests the configuration as the staged files make it. When it passes, the service
// loads the files and what was kept is dropped. When it does not, every staged file becomes what
// it was at the last reload and nothing is loaded.
func (job *job) testAndReload(service reloadedService) error {
	if service.checkStagedFiles != nil {
		if err := service.checkStagedFiles(job); err != nil {
			job.say("%v", err)
			return errors.Join(service.errNotAccepted, job.putBack(service))
		}
	}
	output, err := job.system.Run(service.test)
	if err != nil {
		job.sayOutputOf(output)
		job.say("%v", err)
		return errors.Join(service.errNotAccepted, job.putBack(service))
	}
	job.say("the configuration of %s passed its test", service.unit)
	if err := job.run(Command{Program: systemctlProgram, Arguments: []string{"reload", service.unit}}); err != nil {
		if service.isPutBackAfterFailedReload {
			return errors.Join(err, job.putBack(service))
		}
		return errors.Join(err, job.dropKeptOf(service))
	}
	job.say("reloaded %s", service.unit)
	return job.dropKeptOf(service)
}

// dropKeptOf forgets what was kept beside the service's staged files, which are loaded.
func (job *job) dropKeptOf(service reloadedService) error {
	kept, err := service.keptFiles(job)
	if err != nil {
		return err
	}
	if err := job.dropKept(kept); err != nil {
		return err
	}
	if service.afterDropping == nil {
		return nil
	}
	return service.afterDropping(job)
}

func (job *job) putBack(service reloadedService) error {
	kept, err := service.keptFiles(job)
	if err != nil {
		return err
	}
	if err := job.putBackKept(kept); err != nil {
		return err
	}
	if service.afterPuttingBack == nil {
		return nil
	}
	return service.afterPuttingBack(job)
}
