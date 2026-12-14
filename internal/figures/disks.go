package figures

import (
	"context"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/rootapi"
)

// This file holds what the hourly look writes of the disks and what Disk usage reads back: the
// first look of a day writes each file system's row of that day, which the growth a day is worked
// out from, and every look replaces what the disks said of themselves.

// diskSchema holds the day rows of the file systems and the last read of the disks' health. A
// day is the server's date as the other day tables write it; a figure a disk did not give is
// empty; read is the moment of the look, in seconds since 1970.
const diskSchema = `
CREATE TABLE file_system_days (
	mount_point TEXT    NOT NULL,
	day         TEXT    NOT NULL,
	used        INTEGER NOT NULL,
	size        INTEGER NOT NULL,
	inodes_used INTEGER NOT NULL,
	inodes      INTEGER NOT NULL,
	PRIMARY KEY (mount_point, day)
) STRICT, WITHOUT ROWID;

CREATE TABLE disk_health (
	disk        TEXT    PRIMARY KEY,
	model       TEXT    NOT NULL,
	size        INTEGER,
	good        INTEGER NOT NULL,
	temperature INTEGER,
	hours       INTEGER,
	bad_sectors INTEGER,
	read        INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
`

// growthDays is how many days back the growth of a file system is measured from.
const growthDays = 7

// LookAtDisks is the monitoring's part of the hourly look: it writes today's row of each file
// system unless an earlier look of the day did, and replaces the disks' health with what they
// say now. A part that fails does not stop the other.
func (service *Service) LookAtDisks(ctx context.Context) error {
	return errors.Join(service.writeFileSystemDays(ctx), service.writeDiskHealth(ctx))
}

func (service *Service) writeFileSystemDays(ctx context.Context) error {
	fileSystems, err := service.reach.FileSystems(ctx)
	if err != nil {
		return fmt.Errorf("read the file systems for their day rows: %w", err)
	}
	day := dayKey(service.now())
	for _, fileSystem := range fileSystems {
		const statement = `INSERT INTO file_system_days (mount_point, day, used, size, inodes_used, inodes) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (mount_point, day) DO NOTHING`
		_, err := service.database.ExecContext(ctx, statement, fileSystem.MountPoint, day,
			int64(fileSystem.UsedBytes), int64(fileSystem.SizeBytes), int64(fileSystem.InodesUsed), int64(fileSystem.Inodes))
		if err != nil {
			return fmt.Errorf("write the day row of file system %s: %w", fileSystem.MountPoint, err)
		}
	}
	return nil
}

// writeDiskHealth replaces the disks' health with the read of now. A server without smartctl has
// no disk that answers; a read that failed otherwise keeps the read before.
func (service *Service) writeDiskHealth(ctx context.Context) error {
	health, err := service.reach.ReadDiskHealth(ctx)
	var refused *rootapi.RefusedError
	if errors.As(err, &refused) && refused.Reason == rootapi.CodeUnreachable {
		health, err = rootapi.DiskHealth{}, nil
	}
	if err != nil {
		return fmt.Errorf("read the disks' health: %w", err)
	}
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("write the disks' health: %w", err)
	}
	defer transaction.Rollback()
	if _, err := transaction.ExecContext(ctx, "DELETE FROM disk_health"); err != nil {
		return fmt.Errorf("write the disks' health: %w", err)
	}
	read := service.now().Unix()
	for _, disk := range health.Disks {
		const statement = `INSERT INTO disk_health (disk, model, size, good, temperature, hours, bad_sectors, read) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`
		_, err := transaction.ExecContext(ctx, statement, disk.Name, disk.Model, disk.SizeBytes, disk.IsGood, disk.TemperatureC, disk.PoweredOnHour, disk.BadSectors, read)
		if err != nil {
			return fmt.Errorf("write the health of disk %s: %w", disk.Name, err)
		}
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("write the disks' health: %w", err)
	}
	return nil
}

// DiskHealth is what the disks said of themselves at the last hourly look, by name.
func (service *Service) DiskHealth(ctx context.Context) ([]rootapi.Disk, error) {
	const query = "SELECT disk, model, size, good, temperature, hours, bad_sectors FROM disk_health ORDER BY disk"
	rows, err := service.database.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("read the disks' health: %w", err)
	}
	defer rows.Close()
	var disks []rootapi.Disk
	for rows.Next() {
		var disk rootapi.Disk
		if err := rows.Scan(&disk.Name, &disk.Model, &disk.SizeBytes, &disk.IsGood, &disk.TemperatureC, &disk.PoweredOnHour, &disk.BadSectors); err != nil {
			return nil, fmt.Errorf("read the disks' health: %w", err)
		}
		disks = append(disks, disk)
	}
	return disks, rows.Err()
}

// fileSystemDay is the used bytes of a file system on a day.
type fileSystemDay struct {
	day  time.Time
	used int64
}

// GrowthPerDay is how many bytes each file system grows a day, by its mount point: the used bytes
// of today's row less those of the row growthDays back, by growthDays; with fewer days, less
// those of the oldest row, by the days between. A file system without today's row, without an
// earlier row, or that did not grow, has none.
func (service *Service) GrowthPerDay(ctx context.Context) (map[string]int64, error) {
	today := dayKey(service.now())
	const query = `SELECT mount_point, day, used FROM file_system_days WHERE day >= ? AND day <= ? ORDER BY mount_point, day`
	rows, err := service.database.QueryContext(ctx, query, dayKey(service.now().AddDate(0, 0, -growthDays)), today)
	if err != nil {
		return nil, fmt.Errorf("read the day rows of the file systems: %w", err)
	}
	defer rows.Close()
	oldest, newest := map[string]fileSystemDay{}, map[string]fileSystemDay{}
	for rows.Next() {
		var mountPoint, day string
		var used int64
		if err := rows.Scan(&mountPoint, &day, &used); err != nil {
			return nil, fmt.Errorf("read the day rows of the file systems: %w", err)
		}
		parsed, err := time.Parse(time.DateOnly, day)
		if err != nil {
			return nil, fmt.Errorf("read the day rows of the file systems: %w", err)
		}
		if _, isThere := oldest[mountPoint]; !isThere {
			oldest[mountPoint] = fileSystemDay{day: parsed, used: used}
		}
		newest[mountPoint] = fileSystemDay{day: parsed, used: used}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the day rows of the file systems: %w", err)
	}
	growths := map[string]int64{}
	for mountPoint, last := range newest {
		if last.day.Format(time.DateOnly) != today {
			continue
		}
		if perDay, hasGrown := growthPerDay(oldest[mountPoint], last); hasGrown {
			growths[mountPoint] = perDay
		}
	}
	return growths, nil
}

// growthPerDay is the growth from the first day's row to the last's by the days between. The days
// are dates read in UTC, so a change of the clock does not make one shorter.
func growthPerDay(first, last fileSystemDay) (perDay int64, hasGrown bool) {
	days := int64(last.day.Sub(first.day) / (24 * time.Hour))
	if days < 1 {
		return 0, false
	}
	perDay = (last.used - first.used) / days
	return perDay, perDay > 0
}
