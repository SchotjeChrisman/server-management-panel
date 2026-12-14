package sites

import (
	"context"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

// This file holds how the logs of the sites are rotated: the root service writes the one file
// that tells logrotate, from the number of backups Administrator settings keeps. It is written
// when the panel starts and when that setting is saved.

// WriteLogRotation has the root service write the log rotation again, after "Apache log
// backups to keep" was saved. logrotate reads the file at its next run, so nothing is reloaded.
func (service *Service) WriteLogRotation(ctx context.Context) error {
	ctx, end, err := service.begin(ctx)
	if err != nil {
		return err
	}
	defer end()
	return run(ctx, nil, "", nil, service.writeLogRotation())
}

// writeLogRotation keeps as many rotated logs of a site as Administrator settings says.
func (service *Service) writeLogRotation() step {
	keep := service.settings.Current().Number(settings.ApacheLogBackups)
	return operation("Write log rotation", func(ctx context.Context) ([]string, error) {
		return service.rootService.WriteLogRotation(ctx, rootapi.LogRotationFields{Keep: keep})
	})
}
