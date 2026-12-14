package backuprules

import (
	"errors"
	"io"
)

// ErrBelowFloor ends the writing of a backup file on a filesystem below the free-space floor.
var ErrBelowFloor = errors.New("Less than 10 % of the disk is free.")

// FloorWriter keeps a file from being written into the last tenth of its disk: it asks before
// the first byte and again after every FloorCheckBytes, and below the floor it takes no more.
// Whoever writes a backup file wraps the file in one: the copy in the home, the root service in
// a run's folder.
type FloorWriter struct {
	to           io.Writer
	isBelowFloor func() (bool, error)
	sinceAsked   int64
}

// NewFloorWriter writes to the file; isBelowFloor asks the filesystem the file lies on.
func NewFloorWriter(to io.Writer, isBelowFloor func() (bool, error)) *FloorWriter {
	return &FloorWriter{to: to, isBelowFloor: isBelowFloor, sinceAsked: FloorCheckBytes}
}

func (floor *FloorWriter) Write(written []byte) (int, error) {
	if floor.sinceAsked >= FloorCheckBytes {
		isBelow, err := floor.isBelowFloor()
		if err != nil {
			return 0, err
		}
		if isBelow {
			return 0, ErrBelowFloor
		}
		floor.sinceAsked = 0
	}
	count, err := floor.to.Write(written)
	floor.sinceAsked += int64(count)
	return count, err
}
