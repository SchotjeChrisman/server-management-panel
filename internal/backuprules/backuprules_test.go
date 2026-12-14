package backuprules

import (
	"strings"
	"testing"
	"time"
)

func TestBackupNamesOverAMonthsEnd(t *testing.T) {
	zone := time.FixedZone("server", 2*60*60)
	cases := []struct {
		moment time.Time
		number int
		want   string
	}{
		{time.Date(2026, time.December, 10, 3, 0, 0, 0, zone), 1, "backup-Dec-10-2026-1.tar.gz"},
		{time.Date(2026, time.November, 30, 23, 59, 59, 0, zone), 2, "backup-Nov-30-2026-2.tar.gz"},
		{time.Date(2026, time.December, 1, 0, 0, 0, 0, zone), 99, "backup-Dec-1-2026-99.tar.gz"},
		{time.Date(2026, time.December, 31, 23, 0, 0, 0, zone), 1, "backup-Dec-31-2026-1.tar.gz"},
	}
	for _, each := range cases {
		if got := BackupName(each.moment, each.number); got != each.want {
			t.Errorf("BackupName(%v, %d) = %q, want %q", each.moment, each.number, got, each.want)
		}
	}
	// The day is the server's: 23:30 UTC is already the next day two hours east.
	late := time.Date(2026, time.November, 30, 23, 30, 0, 0, time.UTC).In(zone)
	if got := BackupName(late, 1); got != "backup-Dec-1-2026-1.tar.gz" {
		t.Errorf("a backup at 01:30 in the server's zone is named %q", got)
	}
}

func TestExportNamesOverAMonthsEnd(t *testing.T) {
	zone := time.FixedZone("server", 2*60*60)
	cases := []struct {
		moment time.Time
		number int
		want   string
	}{
		{time.Date(2026, time.November, 30, 23, 59, 59, 0, zone), 1, "alice_shop-Nov-30-2026-1.sql.gz"},
		{time.Date(2026, time.December, 1, 0, 0, 0, 0, zone), 99, "alice_shop-Dec-1-2026-99.sql.gz"},
	}
	for _, each := range cases {
		if got := ExportName("alice_shop", each.moment, each.number); got != each.want {
			t.Errorf("ExportName(%v, %d) = %q, want %q", each.moment, each.number, got, each.want)
		}
	}
}

func TestAnExportIsNamedAfterItsDatabase(t *testing.T) {
	if !IsExportOf("alice_shop", "alice_shop-Dec-1-2026-99.sql.gz") {
		t.Error("the export of alice_shop is not taken")
	}
	for _, name := range []string{"alice_blog-Dec-1-2026-1.sql.gz", "alice_shop-Dec-1-2026-1.sql", "alice_shop.sql.gz", "../alice_shop-x.sql.gz", "alice_shop-\x01.sql.gz"} {
		if IsExportOf("alice_shop", name) {
			t.Errorf("%q is taken as an export of alice_shop", name)
		}
	}
}

func TestAnImportTakesSQLAndCompressedSQL(t *testing.T) {
	for path, isCompressed := range map[string]bool{"dump.sql": false, "backups/alice_shop-Dec-1-2026-1.sql.gz": true} {
		if !IsImportable(path) || IsCompressedSQL(path) != isCompressed {
			t.Errorf("%q: importable %t, compressed %t", path, IsImportable(path), IsCompressedSQL(path))
		}
	}
	for _, path := range []string{"dump.sql.zip", "dump.gz", "dump.SQL", "dump.tar.gz", "dump"} {
		if IsImportable(path) {
			t.Errorf("%q is importable", path)
		}
	}
}

func TestOnlyShowableNamesEndingInTarGzAreBackups(t *testing.T) {
	for _, name := range []string{"backup-Dec-10-2026-1.tar.gz", "site.tar.gz", "a b.tar.gz"} {
		if !IsBackupFileName(name) {
			t.Errorf("%q is not listed", name)
		}
	}
	for _, name := range []string{"backup.tar", "backup.tgz", ".tar.gz.part", "a/b.tar.gz", "..", "bad\x01.tar.gz", ""} {
		if IsBackupFileName(name) {
			t.Errorf("%q is listed", name)
		}
	}
}

func TestTheFloorIsATenthOfTheDisk(t *testing.T) {
	cases := []struct {
		available, total uint64
		isBelow          bool
	}{
		{100, 1000, false},
		{99, 1000, true},
		{0, 1000, true},
		{1000, 1000, false},
		{1, 11, true},
		{2, 11, false},
	}
	for _, each := range cases {
		if got := IsBelowFloor(each.available, each.total); got != each.isBelow {
			t.Errorf("IsBelowFloor(%d, %d) = %t", each.available, each.total, got)
		}
	}
}

func TestALineFromOutsideIsCutAndMadePrintable(t *testing.T) {
	if got := ShownLine("ERROR 1045 (28000): \x1b[31mdenied\tü"); got != "ERROR 1045 (28000): ?[31mdenied???" {
		t.Errorf("ShownLine = %q", got)
	}
	long := strings.Repeat("a", 401)
	if got := ShownLine(long); len(got) != 400 {
		t.Errorf("a line of 401 bytes is shown with %d", len(got))
	}
}
