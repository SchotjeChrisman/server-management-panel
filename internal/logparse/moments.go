package logparse

import (
	"strings"
	"time"
)

// LogMomentForm is how the lines of a log begin with the moment they were written.
type LogMomentForm int

const (
	// WebErrorMoment is the web server's error log: [Thu Dec 10 19:33:27.429463 2026].
	WebErrorMoment LogMomentForm = iota + 1
	// PHPMoment is PHP-FPM's log: [11-Dec-2026 02:50:56].
	PHPMoment
	// LeadingMoment is Exim's, ProFTPD's and unattended-upgrades' logs: 2026-12-11 02:44:32 at the
	// start, with whatever follows it.
	LeadingMoment
	// TransferMoment is ProFTPD's transfer log: Fri Dec 11 02:46:03 2026 at the start, a day
	// below 10 padded with a space.
	TransferMoment
)

const (
	// ctimeMomentLayout is C's ctime form, which the error log and the transfer log both write.
	// The fraction of the seconds in the error log is taken without the layout naming it.
	ctimeMomentLayout = "Mon Jan _2 15:04:05 2006"
	phpMomentLayout   = "02-Jan-2006 15:04:05"
)

// LineMoment reads the moment at the start of a line in the log's form, in the server's time
// zone. A line that does not begin so, such as a further line of an error that takes several,
// has none.
func LineMoment(line string, form LogMomentForm, location *time.Location) (time.Time, bool) {
	switch form {
	case WebErrorMoment:
		return bracketedMoment(line, ctimeMomentLayout, location)
	case PHPMoment:
		return bracketedMoment(line, phpMomentLayout, location)
	case LeadingMoment:
		return leadingMoment(line, eximMomentLayout, location)
	case TransferMoment:
		return leadingMoment(line, ctimeMomentLayout, location)
	}
	return time.Time{}, false
}

func bracketedMoment(line, layout string, location *time.Location) (time.Time, bool) {
	text, isOpened := strings.CutPrefix(line, "[")
	text, _, isClosed := strings.Cut(text, "]")
	if !isOpened || !isClosed {
		return time.Time{}, false
	}
	moment, err := time.ParseInLocation(layout, text, location)
	return moment, err == nil
}

// leadingMoment reads a moment of the layout's length at the start, which the end of the line, a
// space or a comma follows.
func leadingMoment(line, layout string, location *time.Location) (time.Time, bool) {
	if len(line) < len(layout) || len(line) > len(layout) && line[len(layout)] != ' ' && line[len(layout)] != ',' {
		return time.Time{}, false
	}
	moment, err := time.ParseInLocation(layout, line[:len(layout)], location)
	return moment, err == nil
}
