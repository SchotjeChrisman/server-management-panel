package charts

import (
	"bytes"
	"flag"
	"html/template"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

var updateGolden = flag.Bool("update", false, "write the golden files anew from what the package makes now")

// The golden files in testdata were read against the plan when they were made; run the tests
// with -update only after a change of the plan, and read the difference again.
func checkGolden(t *testing.T, name string, content []byte) {
	t.Helper()
	golden := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != string(want) {
		t.Errorf("%s is not what the package makes now:\n%s", golden, content)
	}
}

// chartMarkup is the markup the plan gives a chart, for the golden files.
var chartMarkup = template.Must(template.New("chart").Parse(
	`<svg viewBox="0 0 600 120" preserveAspectRatio="none" role="img" aria-label="{{.Label}}">` + "\n" +
		`<line x1="0" y1="120" x2="600" y2="120"/>` + "\n" +
		`{{range .Chart.Lines}}<polyline points="{{.}}"/>` + "\n" + `{{end}}</svg>` + "\n"))

var (
	periodStart = time.Date(2026, time.December, 10, 10, 0, 0, 0, time.UTC)
	periodEnd   = periodStart.Add(time.Hour)
)

// series makes a point every 10 minutes from the period's start; a negative number is a gap.
func series(numbers ...float64) []Point {
	points := make([]Point, len(numbers))
	for index, number := range numbers {
		points[index] = Point{
			Moment: periodStart.Add(time.Duration(index) * 10 * time.Minute),
			Value:  Value{Number: number, IsMeasured: number >= 0},
		}
	}
	return points
}

const shareFloor = 10

// Rule: a chart starts at zero; its top value is the highest value and at least the floor; each
// unbroken run of points is one polyline, a run of one point a short line; nothing is drawn
// outside the view box; a period without any value is empty.
func TestDraw(t *testing.T) {
	before := Point{Moment: periodStart.Add(-10 * time.Minute), Value: Value{Number: 99, IsMeasured: true}}
	after := Point{Moment: periodEnd.Add(10 * time.Minute), Value: Value{Number: 99, IsMeasured: true}}
	tests := map[string]struct {
		points    []Point
		wantTop   float64
		wantEmpty bool
		wantLines int
	}{
		"full":           {series(10, 30, 20, 41, 25, 31), 41, false, 1},
		"empty":          {series(-1, -1, -1), shareFloor, true, 0},
		"no points":      {nil, shareFloor, true, 0},
		"gaps":           {series(10, -1, 20, 30, -1, 5), 30, false, 3},
		"one point":      {series(-1, -1, -1, 12), 12, false, 1},
		"all zero":       {series(0, 0, 0, 0, 0, 0), shareFloor, false, 1},
		"at the floor":   {series(10, 10, 10, 10, 10, 10), shareFloor, false, 1},
		"below floor":    {series(1, 2, 3, 2, 1, 0), shareFloor, false, 1},
		"outside period": {append(append([]Point{before}, series(5, 6)...), after), shareFloor, false, 1},
		"last point at the end": {append(series(5), Point{Moment: periodEnd, Value: Value{Number: 7, IsMeasured: true}}),
			shareFloor, false, 1},
	}
	for name, test := range tests {
		chart := Draw(test.points, periodStart, periodEnd, shareFloor)
		if chart.Top != test.wantTop || chart.IsEmpty != test.wantEmpty || len(chart.Lines) != test.wantLines {
			t.Errorf("%s: %+v, want top %v, empty %v, %d lines", name, chart, test.wantTop, test.wantEmpty, test.wantLines)
		}
		for _, line := range chart.Lines {
			wantInsideViewBox(t, name, line)
		}
		var markup bytes.Buffer
		label := Label("Processor", "Last hour", "31%", "41%", "10:30")
		if err := chartMarkup.Execute(&markup, struct {
			Label string
			Chart Chart
		}{label, chart}); err != nil {
			t.Fatal(err)
		}
		checkGolden(t, "chart-"+strings.ReplaceAll(name, " ", "-")+".svg", markup.Bytes())
	}
}

// wantInsideViewBox checks that a polyline has two or more points, each x from 0 to 600 and each
// y from 0 to 120.
func wantInsideViewBox(t *testing.T, name, line string) {
	t.Helper()
	places := strings.Split(line, " ")
	if len(places) < 2 {
		t.Errorf("%s: the line %q has fewer than two points", name, line)
	}
	for _, place := range places {
		xText, yText, isPair := strings.Cut(place, ",")
		x, xErr := strconv.ParseFloat(xText, 64)
		y, yErr := strconv.ParseFloat(yText, 64)
		if !isPair || xErr != nil || yErr != nil || x < 0 || x > Width || y < 0 || y > Height {
			t.Errorf("%s: %q is outside the view box", name, place)
		}
	}
}

// Rule: the label says the figure, the period, the figure of now, and the highest with its
// moment; a period without a value says nothing was measured.
func TestLabel(t *testing.T) {
	if got, want := Label("Processor", "Last 24 hours", "31%", "41%", "09:10"),
		"Processor, last 24 hours: now 31%, highest 41% at 09:10"; got != want {
		t.Errorf("Label = %q, want %q", got, want)
	}
	if got, want := Label("Load", "Last 13 months", "1.31", "", ""), "Load, last 13 months: nothing was measured"; got != want {
		t.Errorf("Label = %q, want %q", got, want)
	}
}
