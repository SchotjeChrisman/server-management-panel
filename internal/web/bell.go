package web

import (
	"net/http"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/alerts"
)

// This file holds the bell (147): for an admin, on every page, the alerts that are open.

// bellKey is the key under which at keeps how to read the bell for the account.
type bellKey struct{}

// bellRead reads the bell of one request; nil for an account without Admin level, which has none.
type bellRead func() (*AlertsBell, error)

// AlertsBell is what the bell's button and list show: how many alerts are open and the newest.
type AlertsBell struct {
	Label   string // "Alerts, 3 open"
	Count   int    // how many are open, on the bell's badge
	Heading string // "3 alerts are open"
	Items   []BellItem
	Path    string
}

// BellItem is one alert of the bell's list with its severity and age.
type BellItem struct {
	Title string
	Path  string
	Line  string
}

// bellOf returns how to read the bell for the account of a request. Like the count of messages it
// is read when the page is put together.
func (site *site) bellOf(r *http.Request, account accounts.Account) bellRead {
	if !accounts.HasLevel(account.Role, accounts.LevelAdmin) {
		return nil
	}
	return func() (*AlertsBell, error) {
		bell, err := site.alerts.Bell(r.Context())
		if err != nil {
			return nil, err
		}
		return alertsBellOf(bell, site.now()), nil
	}
}

// bellFor reads the bell of a request that passed at; nil: no bell.
func bellFor(r *http.Request) (*AlertsBell, error) {
	read, _ := r.Context().Value(bellKey{}).(bellRead)
	if read == nil {
		return nil, nil
	}
	return read()
}

func alertsBellOf(bell alerts.Bell, now time.Time) *AlertsBell {
	shown := &AlertsBell{
		Label: "Alerts, " + strconv.Itoa(bell.OpenCount) + " open", Count: bell.OpenCount, Heading: openAlertsText(bell.OpenCount), Path: alertsPage.Path,
	}
	for _, alert := range bell.Newest {
		shown.Items = append(shown.Items, BellItem{
			Title: alert.Title, Path: alerts.AlertPath(alert.Number),
			Line: alerts.SeverityText(alert.Severity) + "  ·  " + lowerFirstLetter(lastTriedText(alert.Began, now)),
		})
	}
	return shown
}

// openAlertsText is "3 alerts are open", "1 alert is open" or "No alert is open".
func openAlertsText(count int) string {
	switch count {
	case 0:
		return "No alert is open"
	case 1:
		return "1 alert is open"
	}
	return strconv.Itoa(count) + " alerts are open"
}
