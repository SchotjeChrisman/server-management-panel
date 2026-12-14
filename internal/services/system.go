package services

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"
)

// The files the figures of the machine are read from, below Machine.Files.
const (
	uptimeFile    = "proc/uptime"
	loadFile      = "proc/loadavg"
	memoryFile    = "proc/meminfo"
	osReleaseFile = "etc/os-release"
)

// SystemInfo is what the machine says of itself.
type SystemInfo struct {
	Uptime time.Duration
	// Load is the load of the last 1, 5 and 15 minutes.
	Load             [3]float64
	MemoryUsedBytes  int64
	MemoryTotalBytes int64
	Processors       int
	// System is the name of the operating system, such as "Ubuntu 26.04 LTS".
	System string
}

// SystemInfo reads the figures of the machine. Memory in use is what the kernel does not count
// as available.
func (service *Service) SystemInfo() (SystemInfo, error) {
	info := SystemInfo{Processors: service.machine.Processors}
	var err error
	if info.Uptime, err = readUptime(service.machine.Files); err != nil {
		return SystemInfo{}, err
	}
	if info.Load, err = readLoad(service.machine.Files); err != nil {
		return SystemInfo{}, err
	}
	if info.MemoryUsedBytes, info.MemoryTotalBytes, err = readMemory(service.machine.Files); err != nil {
		return SystemInfo{}, err
	}
	if info.System, err = readSystemName(service.machine.Files); err != nil {
		return SystemInfo{}, err
	}
	return info, nil
}

// Uptime is how long the machine has run.
func (service *Service) Uptime() (time.Duration, error) {
	return readUptime(service.machine.Files)
}

// readUptime reads the first figure of /proc/uptime: "350735.47 234388.90".
func readUptime(files fs.FS) (time.Duration, error) {
	fields, err := fieldsOf(files, uptimeFile, 1)
	if err != nil {
		return 0, err
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", uptimeFile, err)
	}
	return time.Duration(seconds * float64(time.Second)), nil
}

// readLoad reads the first three figures of /proc/loadavg: "1.31 1.28 1.22 2/310 4711".
func readLoad(files fs.FS) ([3]float64, error) {
	var load [3]float64
	fields, err := fieldsOf(files, loadFile, len(load))
	if err != nil {
		return load, err
	}
	for position := range load {
		if load[position], err = strconv.ParseFloat(fields[position], 64); err != nil {
			return load, fmt.Errorf("read %s: %w", loadFile, err)
		}
	}
	return load, nil
}

// fieldsOf reads a one-line file of figures and returns its fields, at least atLeast of them.
func fieldsOf(files fs.FS, name string, atLeast int) ([]string, error) {
	content, err := fs.ReadFile(files, name)
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(string(content))
	if len(fields) < atLeast {
		return nil, fmt.Errorf("read %s: %d figures, want %d", name, len(fields), atLeast)
	}
	return fields, nil
}

const kibibyte = 1024

// readMemory reads MemTotal and MemAvailable of /proc/meminfo, lines such as
// "MemTotal:        8048180 kB", and returns the bytes in use and in all.
func readMemory(files fs.FS) (used, total int64, err error) {
	content, err := fs.ReadFile(files, memoryFile)
	if err != nil {
		return 0, 0, err
	}
	kibibytes := map[string]int64{}
	lines := bufio.NewScanner(bytes.NewReader(content))
	for lines.Scan() {
		name, rest, _ := strings.Cut(lines.Text(), ":")
		figure, isKibibytes := strings.CutSuffix(strings.TrimSpace(rest), " kB")
		if number, err := strconv.ParseInt(figure, 10, 64); isKibibytes && err == nil {
			kibibytes[name] = number
		}
	}
	if err := lines.Err(); err != nil {
		return 0, 0, fmt.Errorf("read %s: %w", memoryFile, err)
	}
	totalKibibytes, hasTotal := kibibytes["MemTotal"]
	availableKibibytes, hasAvailable := kibibytes["MemAvailable"]
	if !hasTotal || !hasAvailable {
		return 0, 0, fmt.Errorf("read %s: MemTotal or MemAvailable is missing", memoryFile)
	}
	return (totalKibibytes - availableKibibytes) * kibibyte, totalKibibytes * kibibyte, nil
}

const prettyNameKey = "PRETTY_NAME="

// readSystemName reads PRETTY_NAME of /etc/os-release, whose value may stand in quotes:
// PRETTY_NAME="Ubuntu 26.04 LTS".
func readSystemName(files fs.FS) (string, error) {
	content, err := fs.ReadFile(files, osReleaseFile)
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(content)) {
		value, isName := strings.CutPrefix(strings.TrimSpace(line), prettyNameKey)
		if !isName {
			continue
		}
		if unquoted, err := strconv.Unquote(value); err == nil {
			return unquoted, nil
		}
		return strings.Trim(value, `'`), nil
	}
	return "", fmt.Errorf("read %s: it has no %s line", osReleaseFile, strings.TrimSuffix(prettyNameKey, "="))
}
