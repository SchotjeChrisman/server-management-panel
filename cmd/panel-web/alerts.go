package main

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"serverpanel/internal/alerts"
	"serverpanel/internal/certificates"
	"serverpanel/internal/checks"
	"serverpanel/internal/figures"
	"serverpanel/internal/firewall"
	"serverpanel/internal/messages"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/notify"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/serverbackups"
	"serverpanel/internal/services"
	"serverpanel/internal/settings"
	"serverpanel/internal/usage"
)

// alertSources are the services the alert rules read through the program.
type alertSources struct {
	figures       *figures.Service
	usage         *usage.Service
	services      *services.Service
	checks        *checks.Service
	certificates  *certificates.Service
	firewall      *firewall.Service
	serverBackups *serverbackups.Service
	settings      *settings.Store
	notifications *notify.Service
	panelAddress  messages.PanelAddress
}

// newAlerts returns the alerts with a function for each thing a rule can watch.
func newAlerts(database *sql.DB, sources alertSources) *alerts.Service {
	return alerts.New(database, alerts.Reach{
		MinuteRows:          minuteRowsOf(sources.figures),
		FileSystems:         fileSystemsOf(sources.usage, sources.figures),
		Disks:               disksOf(sources.figures),
		Units:               unitsOf(sources.services),
		Checks:              adminChecksOf(sources.checks),
		Certificates:        servedCertificatesOf(sources.certificates),
		FailedSignInsSince:  sources.firewall.FailuresSince,
		Backup:              backupOf(sources.serverBackups),
		SecurityUpdateSince: func() time.Time { return sources.settings.Current().SecurityUpdateSince() },
		QueueAlert:          sources.notifications.QueueAlert,
		PanelAddress:        sources.panelAddress,
	}, time.Now)
}

// minuteRowsOf hands the rules the figures they compare from the server's minute rows: a share
// only where both its parts were measured and the whole is not zero.
func minuteRowsOf(serverFigures *figures.Service) func(ctx context.Context, from time.Time) ([]alerts.MinuteRow, error) {
	return func(ctx context.Context, from time.Time) ([]alerts.MinuteRow, error) {
		read, err := serverFigures.MinutesSince(ctx, from)
		if err != nil {
			return nil, err
		}
		rows := make([]alerts.MinuteRow, 0, len(read))
		for _, row := range read {
			measured := row.Average
			values := map[monitorrules.Watch]int64{}
			setIfMeasured(values, monitorrules.WatchProcessor, measured[figures.Processor])
			setIfMeasured(values, monitorrules.WatchLoad, measured[figures.Load])
			setIfMeasured(values, monitorrules.WatchMailQueue, measured[figures.MailWaiting])
			setShare(values, monitorrules.WatchMemory, measured[figures.MemoryUsed], measured[figures.MemoryTotal])
			setShare(values, monitorrules.WatchSwap, measured[figures.SwapUsed], measured[figures.SwapTotal])
			rows = append(rows, alerts.MinuteRow{Moment: row.Moment, Values: values})
		}
		return rows, nil
	}
}

func setIfMeasured(values map[monitorrules.Watch]int64, watch monitorrules.Watch, figure sql.NullInt64) {
	if figure.Valid {
		values[watch] = figure.Int64
	}
}

// setShare sets part of whole in hundredths of a per cent.
func setShare(values map[monitorrules.Watch]int64, watch monitorrules.Watch, part, whole sql.NullInt64) {
	if part.Valid && whole.Valid && whole.Int64 > 0 {
		values[watch] = part.Int64 * 100 * monitorrules.HundredthsPerUnit / whole.Int64
	}
}

// fileSystemsOf hands the rules milestone 10's read of the file systems with their growth.
func fileSystemsOf(usageCount *usage.Service, serverFigures *figures.Service) func(ctx context.Context) ([]alerts.FileSystem, error) {
	return func(ctx context.Context) ([]alerts.FileSystem, error) {
		read, err := usageCount.FileSystems(ctx)
		if err != nil {
			return nil, err
		}
		growths, err := serverFigures.GrowthPerDay(ctx)
		if err != nil {
			return nil, err
		}
		systems := make([]alerts.FileSystem, 0, len(read))
		for _, system := range read {
			growth, hasGrowth := growths[system.MountPoint]
			systems = append(systems, alerts.FileSystem{
				MountPoint: system.MountPoint, UsedBytes: system.UsedBytes, AvailableBytes: system.AvailableBytes,
				GrowthPerDay: growth, HasGrowth: hasGrowth,
			})
		}
		return systems, nil
	}
}

// disksOf hands the rules what the disks said at the last hourly look; a disk that told no count
// of bad sectors has none to warn of.
func disksOf(serverFigures *figures.Service) func(ctx context.Context) ([]alerts.Disk, error) {
	return func(ctx context.Context) ([]alerts.Disk, error) {
		read, err := serverFigures.DiskHealth(ctx)
		if err != nil {
			return nil, err
		}
		disks := make([]alerts.Disk, 0, len(read))
		for _, disk := range read {
			disks = append(disks, alerts.Disk{Name: disk.Name, IsGood: disk.IsGood, BadSectors: valueOrZero(disk.BadSectors)})
		}
		return disks, nil
	}
}

func valueOrZero(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

// unitsOf hands the rules what the services' last look found.
func unitsOf(serverServices *services.Service) func(ctx context.Context) ([]alerts.Unit, error) {
	return func(context.Context) ([]alerts.Unit, error) {
		read, err := serverServices.DownUnits()
		if err != nil {
			return nil, err
		}
		units := make([]alerts.Unit, 0, len(read))
		for _, unit := range read {
			units = append(units, alerts.Unit(unit))
		}
		return units, nil
	}
}

// adminChecksOf hands the rules the site checks of the Admin level that are not paused: a user's
// check opens no alert, and a paused one is no subject.
func adminChecksOf(siteChecks *checks.Service) func(ctx context.Context) ([]alerts.Check, error) {
	return func(ctx context.Context) ([]alerts.Check, error) {
		all, err := siteChecks.All(ctx)
		if err != nil {
			return nil, err
		}
		var watched []alerts.Check
		for _, check := range all {
			if check.Owner.IsUser() || check.IsPaused {
				continue
			}
			watched = append(watched, alerts.Check{
				Number: check.Number, Name: check.Name, Host: check.Address.Host, IsDown: check.IsDown(),
				FailuresInRow: check.State.FailuresInRow, LastFailure: check.State.LastResult.Failure.Text(check.Address.Host),
				WarnsOfCertificate: check.WarnsOfCertificate, CertificateEnds: check.State.CertificateEnds,
			})
		}
		return watched, nil
	}
}

// servedCertificatesOf hands the rules the rows of Certificates.
func servedCertificatesOf(serverCertificates *certificates.Service) func(ctx context.Context) ([]alerts.Certificate, error) {
	return func(ctx context.Context) ([]alerts.Certificate, error) {
		listed, err := serverCertificates.List(ctx)
		if err != nil {
			return nil, err
		}
		served := make([]alerts.Certificate, 0, len(listed))
		for _, each := range listed {
			served = append(served, alerts.Certificate{Name: each.Name, Ends: each.Ends(), HasRenewalFailed: each.HasRenewalFailed})
		}
		return served, nil
	}
}

// backupOf hands the rules how the nightly runs stand: whether the last one that ended failed, and
// when the last complete one ended. Runs started by hand count for neither, and while the schedule
// is off there is no nightly run to wait for.
func backupOf(serverBackups *serverbackups.Service) func(ctx context.Context) (alerts.Backup, error) {
	return func(ctx context.Context) (alerts.Backup, error) {
		if !serverBackups.ScheduleNow().IsOn {
			return alerts.Backup{}, nil
		}
		runs, err := serverBackups.Runs(ctx)
		if err != nil {
			return alerts.Backup{}, err
		}
		var backup alerts.Backup
		hasLastEnded := false
		for _, run := range runs {
			if !run.IsScheduled || run.State == serverbackups.RunRunning {
				continue
			}
			if !hasLastEnded {
				backup.HasLastFailed, hasLastEnded = run.State == serverbackups.RunFailed, true
			}
			if run.State == serverbackups.RunComplete {
				backup.HasComplete, backup.LastCompleteEnd = true, run.Ended
				break
			}
		}
		return backup, nil
	}
}

// mailForNotifications hands notify the mail the panel sends, with the root service's refusal of
// a mail past the hour's count as notify's own error, which an alert's event names.
func mailForNotifications(send func(ctx context.Context, to, subject, text string) error) notify.SendMail {
	return func(ctx context.Context, to, subject, text string) error {
		err := send(ctx, to, subject, text)
		var refused *rootapi.RefusedError
		if errors.As(err, &refused) && refused.Reason == rootapi.CodeTooMany {
			return notify.ErrMailsOfHourSent
		}
		return err
	}
}
