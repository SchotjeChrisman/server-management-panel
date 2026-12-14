package figures

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"syscall"
)

// This file holds the look's read of the sites' access logs: what was added to each log since the
// place stored for it, the rest of the rotated file first when the log was rotated, at most
// maxLogBytesPerLook of one log in one look.

// VisitLog is the access log of a site: the domain it counts for, which is a subdomain's own
// domain, and the path of the file.
type VisitLog struct {
	Domain string
	Path   string
}

const (
	// maxLogBytesPerLook is the most one look reads of one log; the rest is skipped and the
	// server's log says how much.
	maxLogBytesPerLook = 16 * 1024 * 1024
	// rotatedLogEnd names the file logrotate moved a log to, until it compresses it a rotation
	// later.
	rotatedLogEnd = ".1"
)

// logPosition is where the look stopped in a log: the file by its inode, and the offset after the
// last whole line it read.
type logPosition struct {
	inode  uint64
	offset int64
}

// readVisitLog hands countLine every whole line added to the log since the stored position and
// answers the new one. A log without a stored position starts at its end. When the inode changed,
// the rest of the rotated file comes first if it is the stored one, then the new file from its
// start; a log that shrank was emptied and is read from its start. A line cut at the end of the
// log is left for the next look. isThere is false for a log the web server has not written yet.
func readVisitLog(path string, stored logPosition, isStored bool, countLine func(line string)) (next logPosition, isThere bool, err error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return logPosition{}, false, nil
	}
	if err != nil {
		return logPosition{}, false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return logPosition{}, false, err
	}
	now := logPosition{inode: inodeOf(info), offset: info.Size()}
	if !isStored {
		return now, true, nil
	}
	budget := int64(maxLogBytesPerLook)
	from := stored.offset
	if stored.inode != now.inode {
		taken, err := readRotatedRest(path+rotatedLogEnd, stored, budget, countLine)
		if err != nil {
			return logPosition{}, false, err
		}
		budget -= taken
		from = 0
	} else if now.offset < from {
		from = 0
	}
	end, err := readWholeLines(file, path, from, now.offset, budget, countLine)
	if err != nil {
		return logPosition{}, false, err
	}
	return logPosition{inode: now.inode, offset: end}, true, nil
}

// readRotatedRest reads the rest of the rotated file after the stored offset when it is the file
// the position was stored for, and answers how much of the budget it took.
func readRotatedRest(path string, stored logPosition, budget int64, countLine func(line string)) (taken int64, err error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return 0, err
	}
	if inodeOf(info) != stored.inode || info.Size() <= stored.offset {
		return 0, nil
	}
	if _, err := readWholeLines(file, path, stored.offset, info.Size(), budget, countLine); err != nil {
		return 0, err
	}
	return min(info.Size()-stored.offset, budget), nil
}

// readWholeLines hands countLine each whole line between from and to, reading at most budget
// bytes, and answers the offset after the last whole line. When more than the budget was added,
// the rest is skipped up to to, and the server's log says so.
func readWholeLines(file io.ReaderAt, path string, from, to, budget int64, countLine func(line string)) (end int64, err error) {
	added := max(0, to-from)
	reader := bufio.NewReader(io.NewSectionReader(file, from, min(added, budget)))
	end = from
	for {
		line, err := reader.ReadString('\n')
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("read %s: %w", path, err)
		}
		end += int64(len(line))
		countLine(line[:len(line)-1])
	}
	if added > budget {
		log.Printf("the look skipped %d bytes of %s: more than %d were added since the look before", to-end, path, budget)
		return to, nil
	}
	return end, nil
}

// inodeOf is the inode of a file the system opened.
func inodeOf(info fs.FileInfo) uint64 {
	if status, isStatus := info.Sys().(*syscall.Stat_t); isStatus {
		return status.Ino
	}
	return 0
}

// readLogPositions reads the stored positions by the logs' paths.
func readLogPositions(ctx context.Context, database executor) (map[string]logPosition, error) {
	rows, err := database.QueryContext(ctx, "SELECT log, inode, position FROM log_positions")
	if err != nil {
		return nil, fmt.Errorf("read the positions in the logs: %w", err)
	}
	defer rows.Close()
	positions := map[string]logPosition{}
	for rows.Next() {
		var path string
		var inode, offset int64
		if err := rows.Scan(&path, &inode, &offset); err != nil {
			return nil, fmt.Errorf("read the positions in the logs: %w", err)
		}
		positions[path] = logPosition{inode: uint64(inode), offset: offset}
	}
	return positions, rows.Err()
}
