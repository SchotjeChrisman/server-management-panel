package rootservice

import (
	"encoding/json/jsontext"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

// This file holds read_disk_health: what each disk says of itself. The root unit keeps
// PrivateDevices, so smartctl runs in a unit of its own per disk, which writes its JSON to a file
// that only root reads. A disk's name reaches the unit's name only after its rule; the model the
// disk reports is a stranger's text and is cut and made printable.

const (
	blockDevicesFolder = "/sys/block"
	smartFolder        = "/var/lib/server-panel-smart"
	smartctlProgram    = "/usr/sbin/smartctl"
	smartUnitPrefix    = "server-panel-smart@"
	smartUnitSuffix    = ".service"
	smartUnitLimit     = 30 * time.Second
	maxSmartReportSize = 1048576
)

// diskName is the rule of a disk's name: sd and one or two letters, or nvme, one or two digits, n
// and one or two digits.
var diskName = regexp.MustCompile(`^(sd[a-z]{1,2}|nvme[0-9]{1,2}n[0-9]{1,2})$`)

var (
	errSmartctlNotInstalled = errors.New("smartmontools is not installed")
	errSmartReportTooLarge  = errors.New("the report is larger than a disk's report is")
)

func (job *job) prepareDiskHealth(rootapi.NoFields) (func() (jsontext.Value, error), error) {
	return job.readDiskHealth, nil
}

// readDiskHealth has smartctl read each disk, one after the other, and answers the disks whose
// report holds a health word.
func (job *job) readDiskHealth() (jsontext.Value, error) {
	if err := job.checkInstalled(errSmartctlNotInstalled, smartctlProgram); err != nil {
		return nil, err
	}
	names, err := job.diskNames()
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	health := rootapi.DiskHealth{Disks: []rootapi.Disk{}}
	for _, name := range names {
		if disk, isReported := job.diskReport(name); isReported {
			health.Disks = append(health.Disks, disk)
		}
	}
	return marshalResult(health)
}

// diskNames lists the names in /sys/block that follow the rule, by name, at most MaxDisks.
func (job *job) diskNames() ([]string, error) {
	entries, err := os.ReadDir(job.path(blockDevicesFolder))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if diskName.MatchString(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	return names[:min(len(names), monitorrules.MaxDisks)], nil
}

// diskReport starts the disk's smart unit and reads the report it wrote. A disk whose unit failed
// or whose report holds no health word is left out, with why in the output.
func (job *job) diskReport(name string) (rootapi.Disk, bool) {
	if err := job.run(Command{Program: systemctlProgram, Arguments: []string{"start", smartUnitPrefix + name + smartUnitSuffix}, Timeout: smartUnitLimit}); err != nil {
		job.say("left %s out: %v", name, err)
		return rootapi.Disk{}, false
	}
	content, err := readSmartReport(job.path(smartFolder + "/" + name + ".json"))
	if err != nil {
		job.say("left %s out: %v", name, err)
		return rootapi.Disk{}, false
	}
	report, isReport := logparse.ParseSmartReport(content)
	if !isReport {
		job.say("left %s out: its report holds no health word", name)
		return rootapi.Disk{}, false
	}
	return rootapi.Disk{
		Name: name, Model: printableASCII(report.Model, rootapi.MaxDiskModelBytes), SizeBytes: report.SizeBytes, IsGood: report.IsGood,
		TemperatureC: report.TemperatureC, PoweredOnHour: report.PoweredOnHour, BadSectors: report.BadSectors,
	}, true
}

// readSmartReport reads a regular file, reached without a link, of at most maxSmartReportSize.
func readSmartReport(path string) ([]byte, error) {
	file, _, err := openTextFile(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxSmartReportSize+1))
	if err == nil && len(content) > maxSmartReportSize {
		err = errSmartReportTooLarge
	}
	return content, err
}
