package logparse

import (
	"net/netip"
	"testing"
	"time"
)

var serverZone = time.FixedZone("server", 3600)

// Rule: a transfer line is five fields of the moment, the seconds, the client, the bytes, the
// path under /home/<name>/ (and domains/<domain>/), and three more ending in i or o; what follows
// is never read.
func TestParseFTPTransfer(t *testing.T) {
	moment := time.Date(2026, time.December, 11, 2, 47, 32, 0, serverZone)
	taken := map[string]FTPTransfer{
		"Fri Dec 11 02:47:32 2026 0 10.0.0.146 6 /home/carol/domains/example.org/public_ftp/file.txt b _ o a some one@evil.example ftp 0 * c": {
			Moment: moment, Bytes: 6, HomeName: "carol", DomainName: "example.org"},
		"Fri Dec 11 02:47:32 2026 3 10.0.0.146 1048576 /home/carol/backups/backup-Dec-11-2026-1.tar.gz b _ i r carol ftp 0 * c": {
			Moment: moment, Bytes: 1048576, HomeName: "carol"},
		// An anonymous password with spaces and a forged path, size and direction.
		"Fri Dec 11 02:47:32 2026 0 10.0.0.146 6 /home/carol/public_ftp/f.txt b _ i a x /home/alice/domains/victim.org/x 999999 b _ o ftp 0 * c": {
			Moment: moment, Bytes: 6, HomeName: "carol"},
		// A file in the domains folder itself names no domain.
		"Fri Dec 11 02:47:32 2026 0 10.0.0.146 6 /home/carol/domains/example.org b _ o r carol ftp 0 * c": {
			Moment: moment, Bytes: 6, HomeName: "carol"},
		"Fri Dec 11 02:47:32 2026 0 10.0.0.146 6 /home/carol/domains/a_name_with_spaces.txt b _ o r carol ftp 0 * c": {
			Moment: moment, Bytes: 6, HomeName: "carol"},
		// A day below 10 padded with a space, as ctime writes it.
		"Tue Dec  1 02:47:32 2026 0 10.0.0.146 6 /home/carol/f b _ o r carol ftp 0 * c": {
			Moment: time.Date(2026, time.December, 1, 2, 47, 32, 0, serverZone), Bytes: 6, HomeName: "carol"},
	}
	for line, want := range taken {
		got, isTransfer := ParseFTPTransfer(line, serverZone)
		if !isTransfer || !got.Moment.Equal(want.Moment) || got.Bytes != want.Bytes || got.HomeName != want.HomeName || got.DomainName != want.DomainName {
			t.Errorf("ParseFTPTransfer(%s) = %+v, %v; want %+v", line, got, isTransfer, want)
		}
	}
	refused := map[string]string{
		"a path outside /home":    "Fri Dec 11 02:47:32 2026 0 10.0.0.146 6 /var/www/html/x b _ o r carol ftp 0 * c",
		"a path of /homes":        "Fri Dec 11 02:47:32 2026 0 10.0.0.146 6 /homes/carol/x b _ o r carol ftp 0 * c",
		"the home itself":         "Fri Dec 11 02:47:32 2026 0 10.0.0.146 6 /home/carol b _ o r carol ftp 0 * c",
		"an empty home name":      "Fri Dec 11 02:47:32 2026 0 10.0.0.146 6 /home//x b _ o r carol ftp 0 * c",
		"a relative path":         "Fri Dec 11 02:47:32 2026 0 10.0.0.146 6 home/carol/x b _ o r carol ftp 0 * c",
		"no direction":            "Fri Dec 11 02:47:32 2026 0 10.0.0.146 6 /home/carol/x b _ d r carol ftp 0 * c",
		"too few fields":          "Fri Dec 11 02:47:32 2026 0 10.0.0.146 6 /home/carol/x b _",
		"bytes that are no count": "Fri Dec 11 02:47:32 2026 0 10.0.0.146 -6 /home/carol/x b _ o r carol ftp 0 * c",
		"a broken moment":         "Fri Dez 11 02:47:32 2026 0 10.0.0.146 6 /home/carol/x b _ o r carol ftp 0 * c",
		"nothing":                 "",
	}
	for what, line := range refused {
		if got, isTransfer := ParseFTPTransfer(line, serverZone); isTransfer {
			t.Errorf("%s: taken as %+v, want it skipped", what, got)
		}
	}
}

// Rule: a failed sign-in is a line that begins with a moment, holds "): USER " and after it
// " (Login failed): " or ": no such user found from "; the address is what stands in brackets
// directly before the first "): USER ", whatever the typed name holds.
func TestParseFTPSignInFailure(t *testing.T) {
	moment := time.Date(2026, time.December, 11, 2, 46, 3, 77000000, serverZone)
	clientAddress := netip.MustParseAddr("10.0.0.146")
	taken := map[string]netip.Addr{
		"2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER web@example.org (Login failed): Incorrect password":                              clientAddress,
		"2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER nobody here: no such user found from 10.0.0.146 [10.0.0.146] to 10.0.0.146:2121": clientAddress,
		"2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER x[1.2.3.4]): USER y (Login failed): Incorrect password":                          clientAddress,
		"2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER [1.2.3.4]): USER (Login failed): ":                                               clientAddress,
		"2026-12-11 02:46:03,077 server proftpd[3286] 2001:db8::5 (2001:db8::5[2001:db8::5]): USER web@example.org (Login failed): Incorrect password":                           netip.MustParseAddr("2001:db8::5"),
	}
	for line, address := range taken {
		failure, isFailure := ParseFTPSignInFailure(line, serverZone)
		if !isFailure || failure.Address != address || !failure.Moment.Equal(moment) {
			t.Errorf("ParseFTPSignInFailure(%s) = %+v, %v; want %v at %v", line, failure, isFailure, address, moment)
		}
	}
	refused := map[string]string{
		"a login that worked":       "2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER web@example.org: Login successful.",
		"no USER":                   "2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): FTP session opened.",
		"an empty address":          "2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[]): USER web (Login failed): Incorrect password",
		"no address":                "2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[host]): USER web (Login failed): Incorrect password",
		"no brackets":               "2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146): USER web (Login failed): Incorrect password",
		"no moment":                 "server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER web (Login failed): Incorrect password",
		"a moment without fraction": "2026-12-11 02:46:03 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER web (Login failed): Incorrect password",
		"no space after the moment": "2026-12-11 02:46:03,077server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER web (Login failed): Incorrect password",
		"nothing":                   "",
	}
	for what, line := range refused {
		if failure, isFailure := ParseFTPSignInFailure(line, serverZone); isFailure {
			t.Errorf("%s: taken as %+v, want it skipped", what, failure)
		}
	}
}

// Rule: the name of a failed FTP sign-in is what stands between the first "): USER " and the last
// of the two marks after it, so a name that holds a mark is read whole.
func TestParseFTPSignInFailureReadsTheTypedName(t *testing.T) {
	names := map[string]string{
		"2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER web@example.org (Login failed): Incorrect password":                                 "web@example.org",
		"2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER nobody here: no such user found from 10.0.0.146 [10.0.0.146] to 10.0.0.146:2121":    "nobody here",
		"2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER a (Login failed): b: no such user found from 10.0.0.146 [10.0.0.146] to x":          "a (Login failed): b",
		"2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER x[1.2.3.4]): USER y (Login failed): Incorrect password":                             "x[1.2.3.4]): USER y",
		"2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER a (Login failed): b (Login failed): c (Login failed): Incorrect password":           "a (Login failed): b (Login failed): c",
		"2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER a: no such user found from b: no such user found from 10.0.0.146 [10.0.0.146] to x": "a: no such user found from b",
	}
	for line, want := range names {
		if failure, _ := ParseFTPSignInFailure(line, serverZone); failure.Name != want {
			t.Errorf("ParseFTPSignInFailure(%s) named %q, want %q", line, failure.Name, want)
		}
	}
}
