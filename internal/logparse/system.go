package logparse

import (
	"strconv"
	"strings"
)

// FileSystem is a row of df --block-size=1 --output=source,fstype,size,used,avail,target.
type FileSystem struct {
	Source     string
	Type       string
	Size       uint64
	Used       uint64
	Available  uint64
	MountPoint string
}

// dfFieldsBeforeMountPoint are source, type, size, used and available.
const dfFieldsBeforeMountPoint = 5

// ParseDFRow reads a row of df: five fields separated by runs of spaces, and the mount point as
// the rest of the line, which may hold spaces. df's heading has no numbers and is not a row.
func ParseDFRow(line string) (FileSystem, bool) {
	if isTooLong(line) {
		return FileSystem{}, false
	}
	var fields []string
	rest := line
	for range dfFieldsBeforeMountPoint {
		var field string
		var hasMore bool
		field, rest, hasMore = strings.Cut(strings.TrimLeft(rest, " "), " ")
		if !hasMore || field == "" {
			return FileSystem{}, false
		}
		fields = append(fields, field)
	}
	mountPoint := strings.TrimLeft(rest, " ")
	size, sizeErr := strconv.ParseUint(fields[2], 10, 64)
	used, usedErr := strconv.ParseUint(fields[3], 10, 64)
	available, availableErr := strconv.ParseUint(fields[4], 10, 64)
	if mountPoint == "" || sizeErr != nil || usedErr != nil || availableErr != nil {
		return FileSystem{}, false
	}
	return FileSystem{Source: fields[0], Type: fields[1], Size: size, Used: used, Available: available, MountPoint: mountPoint}, true
}

// ParseShowBlocks reads what systemctl show prints for several units: one block of Name=value
// lines per unit, the blocks separated by an empty line, in the order the units were named. A
// value is the rest of its line after the first "="; a line without "=" is left out.
func ParseShowBlocks(output string) []map[string]string {
	var blocks []map[string]string
	var block map[string]string
	for line := range strings.Lines(output) {
		line = strings.TrimSuffix(line, "\n")
		if line == "" {
			block = nil
			continue
		}
		name, value, isProperty := strings.Cut(line, "=")
		if !isProperty || name == "" {
			continue
		}
		if block == nil {
			block = map[string]string{}
			blocks = append(blocks, block)
		}
		block[name] = value
	}
	return blocks
}
