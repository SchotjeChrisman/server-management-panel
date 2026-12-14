package logparse

import (
	"testing"
	"time"
)

func TestLineMoment(t *testing.T) {
	moment := time.Date(2026, time.December, 1, 2, 44, 32, 0, serverZone)
	taken := []struct {
		form LogMomentForm
		line string
		want time.Time
	}{
		{WebErrorMoment, "[Tue Dec 01 02:44:32.429463 2026] [core:error] [pid 1] AH00126: Invalid URI", moment.Add(429463 * time.Microsecond)},
		{WebErrorMoment, "[Tue Dec  1 02:44:32 2026] [mpm_event:notice] resuming normal operations", moment},
		{PHPMoment, "[01-Dec-2026 02:44:32] WARNING: [pool alice1] server reached max_children", moment},
		{LeadingMoment, "2026-12-01 02:44:32 1tKxAB-000123-AB <= alice@host U=alice1 P=local S=311", moment},
		{LeadingMoment, "2026-12-01 02:44:32,077 server proftpd[3286] 10.0.0.146: FTP session opened.", moment},
		{LeadingMoment, "2026-12-01 02:44:32", moment},
		{TransferMoment, "Tue Dec  1 02:44:32 2026 0 10.0.0.146 6 /home/carol/f.txt b _ o r carol ftp 0 * c", moment},
	}
	for _, test := range taken {
		got, hasMoment := LineMoment(test.line, test.form, serverZone)
		if !hasMoment || !got.Equal(test.want) {
			t.Errorf("LineMoment(%q) = %v, %v; want %v", test.line, got, hasMoment, test.want)
		}
	}
	refused := []struct {
		form LogMomentForm
		line string
	}{
		{WebErrorMoment, "    at a further line of an error"},
		{WebErrorMoment, "[Tue Dec 01 02:44:32 2026"},
		{WebErrorMoment, "Tue Dec 01 02:44:32 2026] no bracket first"},
		{PHPMoment, "[Tue Dec 01 02:44:32 2026] another log's form"},
		{LeadingMoment, "2026-12-01 02:44:3"},
		{LeadingMoment, "2026-12-01 02:44:32x"},
		{LeadingMoment, "2026-13-01 02:44:32 no thirteenth month"},
		{LeadingMoment, ""},
		{TransferMoment, "2026-12-01 02:44:32 another log's form"},
		{LogMomentForm(0), "2026-12-01 02:44:32 no form"},
	}
	for _, test := range refused {
		if got, hasMoment := LineMoment(test.line, test.form, serverZone); hasMoment {
			t.Errorf("LineMoment(%q) = %v, want no moment", test.line, got)
		}
	}
}
