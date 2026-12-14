package logparse

import (
	"strings"
	"testing"
)

// ataReport has the names the plan gives for an ATA disk; no real disk's report was seen, so
// their places follow smartctl's own JSON names.
const ataReport = `{"json_format_version":[1,0],"smartctl":{"exit_status":0},"device":{"name":"/dev/sda"},
"model_name":"Samsung SSD 870 EVO 1TB","user_capacity":{"blocks":1953525168,"bytes":1000204886016},
"smart_status":{"passed":true},"temperature":{"current":34},"power_on_time":{"hours":19000},
"ata_smart_attributes":{"revision":1,"table":[{"id":9,"raw":{"value":19000}},{"id":5,"raw":{"value":3,"string":"3"}}]}}`

func TestParseSmartReport(t *testing.T) {
	report, isReport := ParseSmartReport([]byte(ataReport))
	if !isReport || report.Model != "Samsung SSD 870 EVO 1TB" || !report.IsGood || *report.SizeBytes != 1000204886016 ||
		*report.TemperatureC != 34 || *report.PoweredOnHour != 19000 || *report.BadSectors != 3 {
		t.Errorf("read %+v, %v", report, isReport)
	}

	nvme := `{"model_name":"X","smart_status":{"passed":false},"nvme_smart_health_information_log":{"media_errors":7}}`
	report, isReport = ParseSmartReport([]byte(nvme))
	if !isReport || report.IsGood || *report.BadSectors != 7 || report.SizeBytes != nil || report.TemperatureC != nil || report.PoweredOnHour != nil {
		t.Errorf("read the NVMe report as %+v, %v", report, isReport)
	}

	long := `{"model_name":"` + strings.Repeat("M", 500) + `","smart_status":{"passed":true}}`
	if report, isReport := ParseSmartReport([]byte(long)); !isReport || len(report.Model) != 500 {
		t.Errorf("a model of 500 bytes: %v, %d bytes; the root service cuts it", isReport, len(report.Model))
	}
}

// Rule: a report without smart_status.passed, or one cut off in the middle, is no report.
func TestParseSmartReportRefusesWhatIsNoReport(t *testing.T) {
	refused := map[string]string{
		"no smart_status":           `{"model_name":"X","smartctl":{"exit_status":2}}`,
		"smart_status without word": `{"model_name":"X","smart_status":{}}`,
		"cut off in the middle":     ataReport[:len(ataReport)/2],
		"a word of another type":    `{"smart_status":{"passed":"yes"}}`,
		"nothing":                   ``,
	}
	for what, content := range refused {
		if report, isReport := ParseSmartReport([]byte(content)); isReport {
			t.Errorf("%s: read as %+v", what, report)
		}
	}
}
