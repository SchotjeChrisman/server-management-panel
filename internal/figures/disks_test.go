package figures

import (
	"errors"
	"testing"
	"time"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

func fileSystemUsing(mountPoint string, usedBytes uint64) rootapi.FileSystem {
	return rootapi.FileSystem{Source: "/dev/sda2", MountPoint: mountPoint, SizeBytes: 1000, UsedBytes: usedBytes, Inodes: 50, InodesUsed: 5}
}

func figure(number int64) *int64 { return &number }

// Rule: the first hourly look of a day writes each file system's row of that day, and the later
// looks of the day leave it as it is; a failed read of the file systems still has the disks read.
func TestTheFirstLookOfADayWritesTheFileSystemsDay(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.clock.set(time.Date(2026, 12, 11, 0, 30, 0, 0, zone))
	fixture.fileSystems = []rootapi.FileSystem{fileSystemUsing("/", 100), fileSystemUsing("/home", 200)}
	mustLookAtDisks(t, fixture)
	fixture.clock.set(time.Date(2026, 12, 11, 1, 30, 0, 0, zone))
	fixture.fileSystems = []rootapi.FileSystem{fileSystemUsing("/", 150)}
	mustLookAtDisks(t, fixture)
	fixture.clock.set(time.Date(2026, 12, 12, 0, 30, 0, 0, zone))
	mustLookAtDisks(t, fixture)
	fixture.clock.set(time.Date(2026, 12, 13, 0, 30, 0, 0, zone))
	fixture.fileSystemsErr = errors.New("df failed")
	fixture.diskHealth = rootapi.DiskHealth{Disks: []rootapi.Disk{{Name: "sda", IsGood: true}}}
	if err := fixture.service.LookAtDisks(ctx); err == nil {
		t.Error("a failed read of the file systems was no failure")
	}
	want(t, "the day rows", fixture.rowsOf("SELECT mount_point, day, used, size, inodes_used, inodes FROM file_system_days ORDER BY day, mount_point"), []string{
		"/ 2026-12-11 100 1000 5 50", "/home 2026-12-11 200 1000 5 50", "/ 2026-12-12 150 1000 5 50",
	})
	want(t, "the disks read after the failure", fixture.rowsOf("SELECT disk FROM disk_health"), []string{"sda"})
}

func mustLookAtDisks(t *testing.T, fixture *fixture) {
	t.Helper()
	if err := fixture.service.LookAtDisks(ctx); err != nil {
		t.Fatal(err)
	}
}

// Rule: every hourly look replaces the disks' health with what they say now, a figure a disk did
// not give stays empty; a server without smartctl has none; a read that failed otherwise keeps
// the read before.
func TestTheLookReplacesTheDisksHealth(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.clock.set(tenOClock)
	fixture.diskHealth = rootapi.DiskHealth{Disks: []rootapi.Disk{
		{Name: "sdb", Model: "Old disk", IsGood: false, BadSectors: figure(12)},
		{Name: "nvme0n1", Model: "Samsung PM9A3", SizeBytes: figure(160 << 30), IsGood: true, TemperatureC: figure(34), PoweredOnHour: figure(18400), BadSectors: figure(0)},
	}}
	mustLookAtDisks(t, fixture)
	wantDisks := []string{
		"nvme0n1 Samsung PM9A3 171798691840 1 34 18400 0 " + at(tenOClock),
		"sdb Old disk - 0 - - 12 " + at(tenOClock),
	}
	want(t, "the disks", fixture.rowsOf("SELECT disk, model, size, good, temperature, hours, bad_sectors, read FROM disk_health ORDER BY disk"), wantDisks)
	disks, err := fixture.service.DiskHealth(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the disks read back", disks, []rootapi.Disk{fixture.diskHealth.Disks[1], fixture.diskHealth.Disks[0]})

	fixture.diskHealthErr = errors.New("the root service is busy")
	if err := fixture.service.LookAtDisks(ctx); err == nil {
		t.Error("a failed read of the disks was no failure")
	}
	want(t, "the disks after a failed read", fixture.rowsOf("SELECT disk, model, size, good, temperature, hours, bad_sectors, read FROM disk_health ORDER BY disk"), wantDisks)

	fixture.diskHealthErr = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	mustLookAtDisks(t, fixture)
	want(t, "the disks without smartctl", fixture.rowsOf("SELECT disk FROM disk_health"), []string(nil))
}

// putFileSystemDay stores the used bytes of a file system on a day, as the hourly look does.
func (fixture *fixture) putFileSystemDay(mountPoint string, day time.Time, used int64) {
	fixture.t.Helper()
	const statement = "INSERT INTO file_system_days (mount_point, day, used, size, inodes_used, inodes) VALUES (?, ?, ?, 0, 0, 0)"
	if _, err := fixture.database.Exec(statement, mountPoint, dayKey(day), used); err != nil {
		fixture.t.Fatal(err)
	}
}

// Rule: the growth a day is today's used bytes less those of the row 7 days back, by 7; with
// fewer days, less those of the oldest row, by the days between; none with less than 2 days,
// without today's row, or without growth. A row older than 7 days is not counted.
func TestTheGrowthADayOfTheFileSystems(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	today := time.Date(2026, 12, 11, 15, 0, 0, 0, zone)
	fixture.clock.set(today)
	daysBack := func(days int) time.Time { return today.AddDate(0, 0, -days) }
	// A week of rows, with one older than the week.
	fixture.putFileSystemDay("/", daysBack(8), 0)
	fixture.putFileSystemDay("/", daysBack(7), 1000)
	fixture.putFileSystemDay("/", daysBack(3), 1100)
	fixture.putFileSystemDay("/", today, 8000)
	// Three days of rows.
	fixture.putFileSystemDay("/home", daysBack(3), 600)
	fixture.putFileSystemDay("/home", daysBack(1), 700)
	fixture.putFileSystemDay("/home", today, 900)
	// Today alone.
	fixture.putFileSystemDay("/boot", today, 500)
	// No row of today.
	fixture.putFileSystemDay("/srv", daysBack(2), 100)
	fixture.putFileSystemDay("/srv", daysBack(1), 900)
	// Shrank.
	fixture.putFileSystemDay("/var", daysBack(4), 900)
	fixture.putFileSystemDay("/var", today, 100)
	growths, err := fixture.service.GrowthPerDay(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the growths", growths, map[string]int64{"/": 1000, "/home": 100})
}

// Rule: the count at 00:10 removes the file systems' day rows older than 400 days.
func TestOldDaysOfTheFileSystemsAreRemoved(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	now := time.Date(2026, 12, 11, 0, 10, 0, 0, zone)
	fixture.clock.set(now)
	daysKept := now.AddDate(0, 0, -monitorrules.DayRowsKeptDays)
	fixture.putFileSystemDay("/", daysKept.AddDate(0, 0, -1), 1)
	fixture.putFileSystemDay("/", daysKept, 1)
	if err := fixture.service.RemoveOld(ctx); err != nil {
		t.Fatal(err)
	}
	want(t, "the day rows", fixture.rowsOf("SELECT day FROM file_system_days"), []string{dayKey(daysKept)})
}
