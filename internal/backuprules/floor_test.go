package backuprules

import (
	"errors"
	"io"
	"testing"
)

// Rule: the free space is asked for before the first byte and again after every FloorCheckBytes,
// and below the floor nothing more is written.
func TestTheFloorIsAskedBeforeTheFirstByteAndInTheMiddle(t *testing.T) {
	asked := 0
	isBelow := false
	floor := NewFloorWriter(io.Discard, func() (bool, error) {
		asked++
		return isBelow, nil
	})
	piece := make([]byte, 1<<20)
	if _, err := floor.Write(piece[:1]); err != nil || asked != 1 {
		t.Fatalf("the first byte: %v, asked %d times, want once", err, asked)
	}
	for written := 1; written < FloorCheckBytes; written += len(piece) {
		if _, err := floor.Write(piece[:min(len(piece), FloorCheckBytes-written)]); err != nil {
			t.Fatal(err)
		}
	}
	if asked != 1 {
		t.Fatalf("asked %d times within the first %d bytes, want once", asked, FloorCheckBytes)
	}
	isBelow = true
	count, err := floor.Write(piece[:1])
	if !errors.Is(err, ErrBelowFloor) || count != 0 || asked != 2 {
		t.Errorf("past %d bytes below the floor: wrote %d, %v, asked %d times; want nothing, ErrBelowFloor, twice", FloorCheckBytes, count, err, asked)
	}
}
