package web

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/api"
	"serverpanel/internal/carerules"
	"serverpanel/internal/charts"
)

// This file holds the dashboard of a level: a row of tiles, then rows of cards on PatternFly's
// grid of 12 columns. The cards of one row share its height.

// Dashboard is the data of the page "level-home".
type Dashboard struct {
	Tiles []Tile
	Rows  [][]DashboardCard
}

// TileColumns is how many of the 12 columns each tile takes, so the tiles fill one row.
func (dashboard Dashboard) TileColumns() int {
	return 12 / max(1, len(dashboard.Tiles))
}

// Tile is one figure in the top row: "1.3 GB" with "of 5 GB" beside it, and a bar when it has a
// limit.
type Tile struct {
	Icon       string // a Font Awesome icon, such as "hdd"
	Term       string
	Value      string
	Of         string // empty: no limit
	HasBar     bool
	BarPercent int
}

// tileOf is the tile of a figure of a home page, its value split from the limit it is of.
func tileOf(icon string, figure Detail) Tile {
	value, limit, hasLimit := strings.Cut(figure.Value.Text, " of ")
	tile := Tile{Icon: icon, Term: figure.Term, Value: value, HasBar: figure.HasBar, BarPercent: figure.BarPercent}
	if hasLimit {
		tile.Of = "of " + limit
	}
	return tile
}

// DashboardCard is one card of a row. It holds one kind of body: a chart, gauges, actions or
// items.
type DashboardCard struct {
	Title   string
	More    Link // the page the card is a glimpse of; no Path: none
	Columns int  // 6 or 12
	Chart   *ChartCard
	Gauges  []Detail
	Actions []Action
	Items   []Item
	// Empty is what the card says when it has no items.
	Empty string
	// Note is a line under the title, such as the counts of what the items are part of.
	Note string
}

// Action is a page a card offers as a large button.
type Action struct {
	Link
	Icon string
}

// Item is one line of a card: what it is, a line about it, and its state as the label every
// list shows; no Status: none.
type Item struct {
	Icon   string
	Link   Link // no Path: text
	Text   string
	Status Status
}

// bandwidthCard draws the bandwidth per day, the oldest first, as the monitoring pages draw a
// chart; its figure is what the days add up to.
func bandwidthCard(days []api.BandwidthDay) ChartCard {
	points := make([]charts.Point, 0, len(days))
	var sum int64
	peak := api.BandwidthDay{}
	for _, day := range days {
		moment, err := time.Parse(time.DateOnly, day.Day)
		if err != nil {
			continue
		}
		points = append(points, charts.Point{Moment: moment, Value: charts.Value{Number: float64(day.Bytes), IsMeasured: true}})
		sum += day.Bytes
		if day.Bytes > peak.Bytes {
			peak = day
		}
	}
	card := ChartCard{Now: carerules.SizeText(sum) + " in " + countWithNoun(len(days), "day", "days"), IsEmpty: true}
	if len(points) == 0 {
		return card
	}
	drawn := charts.Draw(points, points[0].Moment, points[len(points)-1].Moment, megabyteFloor)
	card.IsEmpty, card.Lines, card.Top = drawn.IsEmpty, drawn.Lines, carerules.SizeText(int64(drawn.Top))
	card.Label = "Bandwidth per day, " + card.Now + ": nothing was counted"
	if peak.Bytes > 0 {
		card.Peak = "Peak " + carerules.SizeText(peak.Bytes) + " on " + dayText(peak.Day)
		card.Label = "Bandwidth per day, " + card.Now + ": highest " + carerules.SizeText(peak.Bytes) + " on " + dayText(peak.Day)
	}
	return card
}

// dayText writes a day of the API as the pages do: "3 Dec".
func dayText(day string) string {
	parsed, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return parsed.Format("2 Jan")
}

// bandwidthChart reads the bandwidth per day at path of the API, as the session's account.
func (site *site) bandwidthChart(r *http.Request, path string) (*ChartCard, error) {
	var history api.BandwidthHistory
	if err := site.callAPI(r, http.MethodGet, path, nil, &history); err != nil {
		return nil, err
	}
	card := bandwidthCard(history.Days)
	return &card, nil
}

// offeredAction is a page a dashboard offers as an action when the account has it, by its name.
type offeredAction struct {
	name string
	icon string
}

// actionsAmong are the offered pages that groups hold, in the order offered. A page the groups
// leave out, the account may not open, so the card leaves it out too.
func actionsAmong(groups []LinkGroup, offered []offeredAction) []Action {
	var actions []Action
	for _, wanted := range offered {
		for _, group := range groups {
			for _, link := range group.Links {
				if link.Name == wanted.name {
					actions = append(actions, Action{Link: link, Icon: wanted.icon})
				}
			}
		}
	}
	return actions
}

// countWithNoun is "1 subdomain" or "3 subdomains".
func countWithNoun(count int, one, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return strconv.Itoa(count) + " " + many
}
