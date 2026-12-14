package web

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/charts"
	"serverpanel/internal/figures"
	"serverpanel/internal/monitorrules"
)

// This file holds the cards of charts the monitoring pages share (040's card): the title, the
// figure of now, the chart of the period with its top value and its peak, and the choice of the
// period above them.

// ChartCard is one card of the template "chart-card". Lines are the points of each polyline of
// the chart; IsEmpty says the period measured nothing, and the card says so in their place.
type ChartCard struct {
	Title   string
	Now     string
	IsEmpty bool
	Lines   []string
	Top     string
	Label   string
	Peak    string
}

// chartOf is what a card draws: a value of the figures of a row, the lowest top value of its
// chart, and how its values are written. nowOf writes the figure of now when it is more than the
// value, such as "3.1 GB of 8 GB"; afterPeak follows the peak's moment.
type chartOf[Row any] struct {
	title     string
	valueOf   figures.ValueOf[Row]
	floor     float64
	write     func(value float64) string
	nowOf     func(latest Row) string
	afterPeak string
}

// The floors of the charts' top values, in the unit a chart's figures are stored in: a share and
// the load would be flat lines at the top below them; every other figure has one of the unit its
// text is written in, so that the top never reads as 0.
const (
	shareFloor = 10
	loadFloor  = 1
	unitFloor  = 1
	// megabyteFloor is for sizes and rates stored in bytes, which are written in megabytes.
	megabyteFloor = carerules.BytesPerMegabyte
	// megabitFloor is for rates stored in bytes a second, which are written in megabits.
	megabitFloor = bitsPerMegabit / bitsPerByte
)

// noFigure stands where the last look has no figure.
const noFigure = "-"

var (
	processorChart   = chartOf[figures.Figures]{title: "Processor", valueOf: figures.Figures.ProcessorPercent, floor: shareFloor, write: percentText}
	memoryShareChart = chartOf[figures.Figures]{title: "Memory", valueOf: figures.Figures.MemoryPercent, floor: shareFloor, write: percentText}
	trafficChart     = chartOf[figures.Figures]{title: "Traffic", valueOf: figures.Figures.RequestsPerSecond, floor: unitFloor, write: requestsPerSecondText}
)

// cardOf draws a chart of the history.
func cardOf[Row any](chart chartOf[Row], history figures.History[Row]) ChartCard {
	// The peak is the highest figure of a row, above the average a point draws, so the scale
	// must reach it for the top value to stand at least as high as the peak.
	peak, isPeak := history.Peak(chart.valueOf)
	floor := chart.floor
	if isPeak {
		floor = max(floor, peak.Value)
	}
	drawn := charts.Draw(history.Points(chart.valueOf), history.From, history.To, floor)
	card := ChartCard{Title: chart.title, Now: noFigure, IsEmpty: drawn.IsEmpty, Lines: drawn.Lines, Top: chart.write(drawn.Top)}
	if now := history.Now(chart.valueOf); now.IsMeasured {
		card.Now = chart.write(now.Number)
	}
	if chart.nowOf != nil {
		card.Now = chart.nowOf(history.Latest)
	}
	var highest, highestAt string
	if isPeak {
		highest, highestAt = chart.write(peak.Value), peakMomentText(peak.Moment, history.Period)
		card.Peak = "Peak " + highest + " at " + highestAt + chart.afterPeak
	}
	card.Label = charts.Label(chart.title, history.Period.Title, card.Now, highest, highestAt)
	return card
}

// peakMomentText is the clock time of a peak within a day, and the date with it for a longer
// period.
func peakMomentText(moment time.Time, period monitorrules.Period) string {
	if period.ReadsHourRows {
		return momentText(moment)
	}
	return moment.In(time.Local).Format("15:04")
}

// periodAsked reads ?period=. Without it a page shows its first period; a value that names no
// period, or more than one value, is no page.
func periodAsked(r *http.Request) (period monitorrules.Period, isPeriod bool) {
	asked, isAsked := r.URL.Query()["period"]
	if !isAsked {
		return monitorrules.PeriodNamed(monitorrules.DefaultPeriodName)
	}
	if len(asked) != 1 {
		return monitorrules.Period{}, false
	}
	return monitorrules.PeriodNamed(asked[0])
}

// periodAddress is the address of a page for a period.
func periodAddress(path string, period monitorrules.Period) string {
	return path + "?period=" + period.Name
}

// periodChoice is the choice of the period above the charts, each leading to the page for it.
func periodChoice(path string, current monitorrules.Period) Filter {
	choice := Filter{ID: "period", Name: "Period", Label: current.Title}
	for _, period := range monitorrules.Periods {
		choice.Choices = append(choice.Choices, Choice{Label: period.Title, Path: periodAddress(path, period), IsCurrent: period.Name == current.Name})
	}
	return choice
}

// How figures are written: a share as a whole per cent, load with two decimals, a size as every
// page writes it, a rate with one decimal and without ".0".
const (
	bitsPerByte    = 8
	bitsPerMegabit = 1000000
)

func percentText(share float64) string {
	return strconv.FormatFloat(math.Round(share), 'f', 0, 64) + "%"
}

func bytesText(bytes float64) string {
	return carerules.SizeText(int64(bytes))
}

func megabytesPerSecondText(bytesPerSecond float64) string {
	return rateNumberText(bytesPerSecond/carerules.BytesPerMegabyte) + " MB/s"
}

func megabitsPerSecondText(bytesPerSecond float64) string {
	return rateNumberText(bytesPerSecond*bitsPerByte/bitsPerMegabit) + " Mbit/s"
}

func requestsPerSecondText(requests float64) string {
	return rateNumberText(requests) + " requests/s"
}

func oneDecimal(number float64) string {
	return strings.TrimSuffix(strconv.FormatFloat(math.Round(number*10)/10, 'f', 1, 64), ".0")
}

// rateNumberText is a rate with one decimal, and below 1 with two significant digits, where one
// decimal would round a small but real rate to 0: "0.2", "0.034".
func rateNumberText(number float64) string {
	if number == 0 || math.Abs(number) >= 1 {
		return oneDecimal(number)
	}
	scale := math.Pow(10, 1-math.Floor(math.Log10(math.Abs(number))))
	return strconv.FormatFloat(math.Round(number*scale)/scale, 'f', -1, 64)
}

// sizeOfTotal writes a size in use with the size in all from the last look: "3.1 GB of 8 GB".
func sizeOfTotal(used, total figures.ValueOf[figures.Figures]) func(figures.Figures) string {
	return func(latest figures.Figures) string {
		usedNow, totalNow := used(latest), total(latest)
		if !usedNow.IsMeasured || !totalNow.IsMeasured {
			return noFigure
		}
		return bytesText(usedNow.Number) + " of " + bytesText(totalNow.Number)
	}
}
