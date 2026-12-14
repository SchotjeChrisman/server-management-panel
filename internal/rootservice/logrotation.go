package rootservice

import (
	"fmt"
	"os"

	"serverpanel/internal/rootapi"
)

// The same bounds as Administrator settings' "Apache log backups to keep".
const (
	minLogBackups = 1
	maxLogBackups = 99
)

var errLogBackups = fmt.Errorf("Give a whole number from %d to %d.", minLogBackups, maxLogBackups)

type logRotationView struct {
	LogsFolder string
	Group      string
	Keep       int
}

// writeLogRotation writes the one file that tells logrotate how to rotate the logs of all sites.
// logrotate reads it at its next run, so nothing is reloaded.
func (job *job) writeLogRotation(fields rootapi.LogRotationFields) error {
	if fields.Keep < minLogBackups || fields.Keep > maxLogBackups {
		return errLogBackups
	}
	content, err := render(logRotationTemplate, logRotationView{LogsFolder: siteLogsFolder, Group: webGroup, Keep: fields.Keep})
	if err != nil {
		return err
	}
	// Written in place: logrotate reads every file of its folder, a half-way name included.
	if err := os.WriteFile(job.path(logRotationFile), content, configurationFileMode); err != nil {
		return err
	}
	job.say("wrote %s", logRotationFile)
	return nil
}
