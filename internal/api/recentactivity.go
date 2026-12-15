package api

import (
	"net/http"
	"time"

	"serverpanel/internal/accounts"
)

// This file holds what the Activity log says was done for the caller's own account.
//
//	GET  /api/v1/account/activity  the newest entries done for the caller's own account

// RecentActivityShown is how many entries GET /api/v1/account/activity gives.
const RecentActivityShown = 5

func (api *handler) addRecentActivityRoutes() {
	api.add(route{
		method: http.MethodGet, path: "/api/v1/account/activity", level: accounts.LevelUser,
		summary: "Show the 5 newest entries of the Activity log done for the caller's own account, newest first, with who started each.",
		status:  http.StatusOK, answer: RecentActivity{}, serve: plain(api.showRecentActivity),
	})
}

// RecentActivity is the newest entries done for the caller's account.
type RecentActivity struct {
	Entries []ActivityEntry `json:"entries"`
}

// ActivityEntry is one entry of the Activity log: what was done, who started it (a username,
// "chris as hostco", "chris (token CI)" or "Panel"), when, and how it ended so far: running,
// done, failed or stopped.
type ActivityEntry struct {
	What      string    `json:"what"`
	StartedBy string    `json:"started_by"`
	Started   time.Time `json:"started"`
	Result    string    `json:"result"`
}

func (api *handler) showRecentActivity(w http.ResponseWriter, r *http.Request, from caller) {
	entries, err := api.activity.NewestFor(r.Context(), from.account.Username, RecentActivityShown)
	if err != nil {
		fail(w, err)
		return
	}
	recent := RecentActivity{Entries: make([]ActivityEntry, len(entries))}
	for index, entry := range entries {
		recent.Entries[index] = ActivityEntry{What: entry.What, StartedBy: entry.StartedBy, Started: entry.Started, Result: string(entry.Result)}
	}
	answer(w, http.StatusOK, recent)
}
