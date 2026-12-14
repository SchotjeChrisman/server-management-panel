package logparse

import "encoding/json/v2"

// SmartReport is what smartctl --json=c --info --health --attributes says of a disk. Each figure
// is nil when the report does not hold it; a report without smart_status.passed is no report.
type SmartReport struct {
	Model         string
	SizeBytes     *int64
	IsGood        bool
	TemperatureC  *int64
	PoweredOnHour *int64
	BadSectors    *int64
}

// reallocatedSectorsAttribute is the ATA attribute whose raw value counts the bad sectors.
const reallocatedSectorsAttribute = 5

// smartJSON holds the names of smartctl's JSON the panel reads; none of them was seen for a real
// disk, so each may be missing.
type smartJSON struct {
	ModelName    string `json:"model_name"`
	UserCapacity *struct {
		Bytes *int64 `json:"bytes"`
	} `json:"user_capacity"`
	SmartStatus *struct {
		Passed *bool `json:"passed"`
	} `json:"smart_status"`
	Temperature *struct {
		Current *int64 `json:"current"`
	} `json:"temperature"`
	PowerOnTime *struct {
		Hours *int64 `json:"hours"`
	} `json:"power_on_time"`
	ATAAttributes *struct {
		Table []struct {
			ID  int `json:"id"`
			Raw struct {
				Value *int64 `json:"value"`
			} `json:"raw"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`
	NVMeHealth *struct {
		MediaErrors *int64 `json:"media_errors"`
	} `json:"nvme_smart_health_information_log"`
}

// ParseSmartReport reads the JSON smartctl wrote for one disk. A file cut off in the middle, or
// one whose names have other types than smartctl gives them, is no report.
func ParseSmartReport(content []byte) (SmartReport, bool) {
	var parsed smartJSON
	if err := json.Unmarshal(content, &parsed); err != nil || parsed.SmartStatus == nil || parsed.SmartStatus.Passed == nil {
		return SmartReport{}, false
	}
	report := SmartReport{Model: parsed.ModelName, IsGood: *parsed.SmartStatus.Passed}
	if parsed.UserCapacity != nil {
		report.SizeBytes = parsed.UserCapacity.Bytes
	}
	if parsed.Temperature != nil {
		report.TemperatureC = parsed.Temperature.Current
	}
	if parsed.PowerOnTime != nil {
		report.PoweredOnHour = parsed.PowerOnTime.Hours
	}
	report.BadSectors = badSectors(parsed)
	return report, true
}

// badSectors is the raw value of the ATA attribute 5, or NVMe's media errors.
func badSectors(parsed smartJSON) *int64 {
	if parsed.NVMeHealth != nil && parsed.NVMeHealth.MediaErrors != nil {
		return parsed.NVMeHealth.MediaErrors
	}
	if parsed.ATAAttributes == nil {
		return nil
	}
	for _, attribute := range parsed.ATAAttributes.Table {
		if attribute.ID == reallocatedSectorsAttribute {
			return attribute.Raw.Value
		}
	}
	return nil
}
