// Package charts turns figures into what a page draws: the numbers of an inline SVG chart, the 30
// day blocks of a check or a service, and the CSV of Resource history. Every function is pure;
// nothing that came from outside is written into a chart, only numbers and fixed words. It uses
// nothing of the panel but the earlier rule packages.
package charts

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// The view box of a chart is Width by Height; the highest value is drawn DrawnHeight above the
// bottom, so the line never touches the top.
const (
	Width       = 600
	Height      = 120
	DrawnHeight = 110
	// singlePointHalfWidth is half the short line a run of one point is drawn as.
	singlePointHalfWidth = 1
)

// Value is a figure, or a gap where nothing was measured.
type Value struct {
	Number     float64
	IsMeasured bool
}

// Point is a value and the moment its time begins at.
type Point struct {
	Moment time.Time
	Value  Value
}

// Chart is what a template writes into <svg viewBox="0 0 600 120">: the points attribute of one
// <polyline> per unbroken run of points, and the top value, which the page writes at the top
// left. IsEmpty says that nothing was measured in the period.
type Chart struct {
	Lines   []string
	Top     float64
	IsEmpty bool
}

// place is a point in the view box.
type place struct{ x, y float64 }

// Draw places the points of the period from..to. A point's x is its place in the period times
// Width, its y is Height less its value by the top value times DrawnHeight. The top value is the
// highest measured value and at least floor, which must be above zero, so a chart of small
// figures is no flat line at the top. A gap, and a point outside the period, ends a run; a run of
// one point is a short line.
func Draw(points []Point, from, to time.Time, floor float64) Chart {
	chart := Chart{Top: floor, IsEmpty: true}
	for _, point := range points {
		if isInside(point, from, to) {
			chart.IsEmpty = false
			chart.Top = max(chart.Top, point.Value.Number)
		}
	}
	period := to.Sub(from).Seconds()
	var run []place
	for _, point := range points {
		if !isInside(point, from, to) {
			chart.Lines = appendRun(chart.Lines, run)
			run = nil
			continue
		}
		run = append(run, place{
			x: point.Moment.Sub(from).Seconds() / period * Width,
			y: Height - point.Value.Number/chart.Top*DrawnHeight,
		})
	}
	chart.Lines = appendRun(chart.Lines, run)
	return chart
}

func isInside(point Point, from, to time.Time) bool {
	return point.Value.IsMeasured && !point.Moment.Before(from) && !point.Moment.After(to)
}

// appendRun adds a run as the points attribute of a polyline. A run of one point becomes a short
// level line that stays inside the view box.
func appendRun(lines []string, run []place) []string {
	if len(run) == 0 {
		return lines
	}
	if len(run) == 1 {
		only := run[0]
		run = []place{{max(only.x-singlePointHalfWidth, 0), only.y}, {min(only.x+singlePointHalfWidth, Width), only.y}}
	}
	written := make([]string, len(run))
	for index, each := range run {
		written[index] = twoDecimals(each.x) + "," + twoDecimals(each.y)
	}
	return append(lines, strings.Join(written, " "))
}

// twoDecimals writes a number with at most two decimals, as a chart and the CSV write them.
func twoDecimals(number float64) string {
	return strconv.FormatFloat(math.Round(number*100)/100, 'f', -1, 64)
}

// Label is the sentence a blind reader hears for a chart: "Processor, last 24 hours: now 31%,
// highest 41% at 09:10". The figures and the moment are texts the panel formatted. Without a
// highest value nothing was measured in the period, and the sentence says so.
func Label(figure, periodTitle, now, highest, highestAt string) string {
	beginning := figure + ", " + strings.ToLower(periodTitle[:1]) + periodTitle[1:] + ": "
	if highest == "" {
		return beginning + "nothing was measured"
	}
	return beginning + "now " + now + ", highest " + highest + " at " + highestAt
}
