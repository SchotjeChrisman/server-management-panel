package figures

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/logparse"
)

// The files of the machine a look reads, below Reach.Machine.
const (
	cpuFile        = "proc/stat"
	loadFile       = "proc/loadavg"
	memoryFile     = "proc/meminfo"
	diskStatsFile  = "proc/diskstats"
	blockFolder    = "sys/block"
	deviceEntry    = "device"
	bytesPerSector = 512
	kibibyte       = 1024
	hundredths     = 100
)

// machineReading is what one look read of the machine: the counters it works out growth from,
// each nil when it could not be read, and the figures that stand as read.
type machineReading struct {
	moment  time.Time
	cpu     *logparse.CPUTimes
	disk    *diskSectors
	network *Counters
	gauges  Figures
}

// diskSectors are the sectors the server's disks read and wrote since the server started.
type diskSectors struct {
	read    uint64
	written uint64
}

// readMachine reads the machine at a look's moment. A part that cannot be read stays empty and
// the others are read all the same; what went wrong comes back joined.
func readMachine(ctx context.Context, reach Reach, moment time.Time) (machineReading, error) {
	reading := machineReading{moment: moment}
	var problems []error
	var err error
	if reading.cpu, err = readCPUTimes(reach.Machine); err != nil {
		problems = append(problems, err)
	}
	if reading.gauges[Load], err = readLoad(reach.Machine); err != nil {
		problems = append(problems, err)
	}
	if err := readMemory(reach.Machine, &reading.gauges); err != nil {
		problems = append(problems, err)
	}
	if reading.disk, err = readDiskSectors(reach.Machine); err != nil {
		problems = append(problems, err)
	}
	counters, isThere, err := reach.InterfaceCounters(ctx)
	if err != nil {
		problems = append(problems, err)
	} else if isThere {
		reading.network = &counters
	}
	return reading, errors.Join(problems...)
}

// readCPUTimes reads the first line of /proc/stat.
func readCPUTimes(machine fs.FS) (*logparse.CPUTimes, error) {
	content, err := fs.ReadFile(machine, cpuFile)
	if err != nil {
		return nil, err
	}
	firstLine, _, _ := strings.Cut(string(content), "\n")
	times, isLine := logparse.ParseCPUTimes(firstLine)
	if !isLine {
		return nil, fmt.Errorf("read %s: its first line has not the form of the processors' times", cpuFile)
	}
	return &times, nil
}

// readLoad reads the first figure of /proc/loadavg ("1.31 1.28 1.22 2/310 4711") in hundredths.
func readLoad(machine fs.FS) (sql.NullInt64, error) {
	content, err := fs.ReadFile(machine, loadFile)
	if err != nil {
		return sql.NullInt64{}, err
	}
	first, _, _ := strings.Cut(strings.TrimSpace(string(content)), " ")
	load, err := strconv.ParseFloat(first, 64)
	if err != nil || math.IsNaN(load) || math.IsInf(load, 0) || load < 0 {
		return sql.NullInt64{}, fmt.Errorf("read %s: %q is no load", loadFile, first)
	}
	return measured(int64(math.Round(load * hundredths))), nil
}

// readMemory reads the memory and the swap in use and in all from /proc/meminfo: memory in use is
// what the kernel does not count as available, swap in use what is not free.
func readMemory(machine fs.FS, figures *Figures) error {
	content, err := fs.ReadFile(machine, memoryFile)
	if err != nil {
		return err
	}
	kibibytes := logparse.ParseMeminfo(string(content))
	memoryTotal, hasMemoryTotal := kibibytes["MemTotal"]
	memoryAvailable, hasMemoryAvailable := kibibytes["MemAvailable"]
	swapTotal, hasSwapTotal := kibibytes["SwapTotal"]
	swapFree, hasSwapFree := kibibytes["SwapFree"]
	if hasMemoryTotal && hasMemoryAvailable {
		figures[MemoryUsed] = measured((memoryTotal - memoryAvailable) * kibibyte)
		figures[MemoryTotal] = measured(memoryTotal * kibibyte)
	}
	if hasSwapTotal && hasSwapFree {
		figures[SwapUsed] = measured((swapTotal - swapFree) * kibibyte)
		figures[SwapTotal] = measured(swapTotal * kibibyte)
	}
	if !hasMemoryTotal || !hasMemoryAvailable || !hasSwapTotal || !hasSwapFree {
		return fmt.Errorf("read %s: MemTotal, MemAvailable, SwapTotal or SwapFree is missing", memoryFile)
	}
	return nil
}

// readDiskSectors adds up the sectors of every name in /sys/block that has a device entry. Loop,
// ram and device-mapper names have none, so no byte is counted twice.
func readDiskSectors(machine fs.FS) (*diskSectors, error) {
	disks, err := diskNames(machine)
	if err != nil {
		return nil, err
	}
	content, err := fs.ReadFile(machine, diskStatsFile)
	if err != nil {
		return nil, err
	}
	var sectors diskSectors
	for line := range strings.Lines(string(content)) {
		stats, isLine := logparse.ParseDiskStats(line)
		if isLine && disks[stats.Name] {
			sectors.read += stats.SectorsRead
			sectors.written += stats.SectorsWritten
		}
	}
	return &sectors, nil
}

// diskNames returns the names in /sys/block that are disks: those with a device entry.
func diskNames(machine fs.FS) (map[string]bool, error) {
	entries, err := fs.ReadDir(machine, blockFolder)
	if err != nil {
		return nil, err
	}
	disks := map[string]bool{}
	for _, entry := range entries {
		if _, err := fs.Stat(machine, path.Join(blockFolder, entry.Name(), deviceEntry)); err == nil {
			disks[entry.Name()] = true
		}
	}
	return disks, nil
}

func measured(number int64) sql.NullInt64 {
	return sql.NullInt64{Int64: number, Valid: true}
}
