package api

import (
	"context"
	"net/http"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/usage"
)

// This file holds the bandwidth per day that the dashboards chart.
//
//	GET  /api/v1/account/bandwidth  the caller's own account, per day
//	GET  /api/v1/admin/bandwidth    the whole server, per day

// BandwidthDaysShown is how many days before today the bandwidth per day covers.
const BandwidthDaysShown = 30

func (api *handler) addBandwidthRoutes() {
	api.add(route{
		method: http.MethodGet, path: "/api/v1/account/bandwidth", level: accounts.LevelUser,
		summary: "Show the bandwidth of the caller's own account on each of the 30 days before today, the oldest first.",
		status:  http.StatusOK, answer: BandwidthHistory{}, serve: plain(api.showOwnBandwidth),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/admin/bandwidth", level: accounts.LevelAdmin,
		summary: "Show the bandwidth of every account together on each of the 30 days before today, the oldest first.",
		status:  http.StatusOK, answer: BandwidthHistory{}, serve: plain(api.showServerBandwidth),
	})
}

// BandwidthHistory is the bandwidth per day, the oldest day first; a day nothing was counted on
// has 0 bytes.
type BandwidthHistory struct {
	Days []BandwidthDay `json:"days"`
}

// BandwidthDay is the bytes of one day, written YYYY-MM-DD.
type BandwidthDay struct {
	Day   string `json:"day"`
	Bytes int64  `json:"bytes"`
}

func (api *handler) showOwnBandwidth(w http.ResponseWriter, r *http.Request, from caller) {
	api.answerBandwidth(w, r, func(ctx context.Context) ([]usage.DayBytes, error) {
		return api.usage.AccountBandwidthDays(ctx, from.account.Username, BandwidthDaysShown)
	})
}

func (api *handler) showServerBandwidth(w http.ResponseWriter, r *http.Request, _ caller) {
	api.answerBandwidth(w, r, func(ctx context.Context) ([]usage.DayBytes, error) {
		return api.usage.ServerBandwidthDays(ctx, BandwidthDaysShown)
	})
}

func (api *handler) answerBandwidth(w http.ResponseWriter, r *http.Request, read func(context.Context) ([]usage.DayBytes, error)) {
	days, err := read(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	history := BandwidthHistory{Days: make([]BandwidthDay, len(days))}
	for index, day := range days {
		history.Days[index] = BandwidthDay{Day: day.Day.Format(time.DateOnly), Bytes: day.Bytes}
	}
	answer(w, http.StatusOK, history)
}
