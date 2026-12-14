package charts

import (
	"strconv"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/monitorrules"
)

// Colour is how a day block is coloured; the page's class for it rests on PatternFly's status
// tokens. The colour is never the only carrier: the label and each block's title say the same.
type Colour string

const (
	ColourGreen  Colour = "green"
	ColourYellow Colour = "yellow"
	ColourRed    Colour = "red"
)

// DaysShown is the number of day blocks of a check or a service.
const DaysShown = 30

const dayTitleLayout = "2 January"

// DownDay is one day of a check or a service and the seconds it was down that day.
type DownDay struct {
	Day         time.Time
	SecondsDown int64
}

// Block is one day: its title ("3 December: 4 minutes down") and its colour.
type Block struct {
	Title  string
	Colour Colour
}

// DayBlocks are the blocks of the last days and the label of the element that holds them
// ("Last 30 days: 2 days with an outage").
type DayBlocks struct {
	Blocks []Block
	Label  string
}

// BlocksOfDays makes a block per day, oldest first as given: green without time down, yellow
// with less than monitorrules.RedDaySecondsDown seconds down, red with more.
func BlocksOfDays(days []DownDay) DayBlocks {
	blocks := DayBlocks{Blocks: make([]Block, len(days))}
	daysWithAnOutage := 0
	for index, day := range days {
		blocks.Blocks[index] = blockOf(day)
		if day.SecondsDown > 0 {
			daysWithAnOutage++
		}
	}
	blocks.Label = "Last " + strconv.Itoa(DaysShown) + " days: " + outageCountText(daysWithAnOutage)
	return blocks
}

func blockOf(day DownDay) Block {
	date := day.Day.Format(dayTitleLayout)
	switch {
	case day.SecondsDown <= 0:
		return Block{Title: date + ": no outage", Colour: ColourGreen}
	case day.SecondsDown < monitorrules.RedDaySecondsDown:
		return Block{Title: date + ": " + downText(day.SecondsDown), Colour: ColourYellow}
	default:
		return Block{Title: date + ": " + downText(day.SecondsDown), Colour: ColourRed}
	}
}

func downText(seconds int64) string {
	return carerules.DurationText(time.Duration(seconds)*time.Second) + " down"
}

func outageCountText(days int) string {
	switch days {
	case 0:
		return "no outage"
	case 1:
		return "1 day with an outage"
	default:
		return strconv.Itoa(days) + " days with an outage"
	}
}
