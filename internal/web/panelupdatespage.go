package web

import (
	"errors"
	"log"
	"net/http"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/panelupdate"
	"serverpanel/internal/releaserules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

// This file holds Panel updates (024) at Admin level: the card "This panel" with the versions of
// both programs, the channel, the outcome of the last check with Check now, and Update panel while
// that offers a release; the card "Last update" with how the last update went; and the licences
// (licences.go). An update runs in the background; the page loads again until it has ended.

var panelUpdatesPage = Link{Name: "Panel updates", Path: "/admin/panel"}

const (
	checkPanelPath  = "/admin/panel/check"
	updatePanelPath = "/admin/panel/update"
	fieldVersion    = "version"
)

// The names of the channels, as the page and the choice of 023 show them.
var channelNames = map[string]string{
	releaserules.Stable:  "Stable",
	releaserules.Testing: "Testing",
	releaserules.Rolling: "Rolling",
}

// PanelUpdatesPage is the data of the page "panel-updates".
type PanelUpdatesPage struct {
	// Running says an update runs, with the way to its entry; no Text: none.
	Running      RunningJob
	Version      string
	RootVersion  string
	BuiltWith    string
	Channel      string
	ChannelPath  string
	Newest       NewestVersion
	CheckPath    string
	LicencesPath string
	// Offer asks before Update panel; no Title: no release is offered.
	Offer        ConfirmDialog
	OfferVersion string
	// LastUpdate is how the last update went; no Lines: no update has run.
	LastUpdate LastUpdateCard
}

// NewestVersion is the outcome of the last check as the row "Newest version" shows it.
type NewestVersion struct {
	// Label is a label in front, coloured by LabelColour, green or blue, or grey without one;
	// empty: none.
	Label       string
	LabelColour string
	Text        string
	// Link leads to the release on GitHub; no Path: none.
	Link Link
	// Checked says when and by whom; empty: not checked.
	Checked string
}

// LastUpdateCard is the card "Last update".
type LastUpdateCard struct {
	Lines   []string
	Details Link
}

// addPanelUpdatesRoutes registers Panel updates and its licences.
//
//	GET  /admin/panel            024
//	POST /admin/panel/check      Check now
//	POST /admin/panel/update     Update panel, with the version the last check offered
//	GET  /admin/panel/licences   the licences
func (site *site) addPanelUpdatesRoutes(mux *http.ServeMux) {
	at := func(handler levelHandler) http.Handler { return site.at(accounts.LevelAdmin, handler) }
	mux.Handle("GET "+panelUpdatesPage.Path, at(func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.showPanelUpdatesWith(w, r, actor, http.StatusOK, Alert{})
	}))
	mux.Handle("POST "+checkPanelPath, at(site.checkPanel))
	mux.Handle("POST "+updatePanelPath, at(site.updatePanel))
	mux.Handle("GET "+licencesPage.Path, at(site.showLicences))
}

func (site *site) showPanelUpdatesWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, message Alert) {
	updates := site.panelUpdates
	own := updates.Own()
	content := PanelUpdatesPage{
		Version:      own.Version,
		RootVersion:  site.rootVersionText(r, own.Version),
		BuiltWith:    runtime.Version(),
		Channel:      channelNames[site.settings.Current().Text(settings.ReleaseChannel)],
		ChannelPath:  adminSettingsPage.Path,
		Newest:       site.newestVersion(),
		CheckPath:    checkPanelPath,
		LicencesPath: licencesPage.Path,
		LastUpdate:   site.lastUpdateCard(r),
	}
	if running := updates.Running(); running.Entry != 0 {
		content.Running = RunningJob{
			Text:  "The panel is being updated to " + running.Version + ". It restarts and is away for up to two minutes.",
			Entry: Link{Name: "Show details", Path: activityEntryPath(addressNumber(running.Entry))},
		}
		w.Header().Set("Refresh", secondsBetweenUpdateReloads)
	}
	if last := updates.LastCheck(); last.IsOffered() && updates.CheckReach() == nil {
		version := last.Release.Version.Text
		content.OfferVersion = version
		content.Offer = ConfirmDialog{
			ID: "confirm-update", Form: "update-panel", PostsTo: updatePanelPath, Confirm: "Update",
			Title: "Update the panel to " + version + "?",
			Text:  "The panel restarts and is away for up to two minutes. If the new version does not start, the one running now is put back.",
		}
	}
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "panel-updates", Page{
		Title:      panelUpdatesPage.Name,
		Breadcrumb: []Link{AdminLevel},
		Message:    message,
		Content:    content,
	})
}

// rootVersionText is what the root service reports of itself, and that an update is half done
// when it is not the version of this panel-web.
func (site *site) rootVersionText(r *http.Request, own string) string {
	answered, err := site.panelUpdates.RootVersion(r.Context())
	if err != nil {
		log.Printf("the root service's version was not read: %v", err)
		return "Not known: the root service did not answer"
	}
	if answered != own {
		return answered + ", differs from the web part: an update is half done"
	}
	return answered
}

// newestVersion is the row "Newest version": the outcome of the last check of the chosen channel,
// or, while the panel cannot check, why not.
func (site *site) newestVersion() NewestVersion {
	updates := site.panelUpdates
	if err := updates.CheckReach(); err != nil {
		return NewestVersion{Text: err.Error()}
	}
	outcome := updates.LastCheck()
	channel := channelNames[outcome.Channel]
	newest := NewestVersion{}
	switch outcome.Kind {
	case panelupdate.NotChecked:
		return NewestVersion{Text: "Not checked yet"}
	case panelupdate.UpToDate:
		newest.Label, newest.LabelColour = "Up to date", "green"
	case panelupdate.Available:
		newest.Label, newest.LabelColour = outcome.Release.Version.Text+" is available", "blue"
	case panelupdate.NewerThanChannel:
		newest.Label = "Newer than " + channel
		newest.Text = newerThanChannelText(updates.Own(), outcome, channel)
	case panelupdate.NeedsInstallSteps:
		newest.Text = panelupdate.InstallStepsSentence(outcome.Release.Version.Text)
		address := updates.ReleaseAddress(outcome.Release.Version)
		newest.Link = Link{Name: address, Path: address}
	case panelupdate.BuiltByHand:
		newest.Text = "This panel was built by hand (version dev) and is not updated from releases."
	case panelupdate.NoRelease:
		newest.Text = "The " + channel + " channel has no release yet."
	default:
		newest.Text = outcome.Reason
	}
	newest.Checked = "Checked " + momentText(outcome.Moment) + " by " + outcome.By
	return newest
}

// newerThanChannelText says that this panel stays on what it runs until the channel has a newer
// version.
func newerThanChannelText(own releaserules.Build, outcome panelupdate.Outcome, channel string) string {
	runs := own.Version + ", which is"
	if version, isVersion := releaserules.ParseVersion(own.Version); isVersion && version.IsRolling {
		runs = "a build of " + momentText(time.Unix(own.Built, 0)) + ","
	}
	newest := outcome.Release.Version.Text
	return "This panel runs " + runs + " newer than " + newest + ", the newest of " + channel + ". It stays until " + channel + " has a newer version."
}

// lastUpdateCard says how the last update went, as the root service reads it. A server that cannot
// install updates has none to say.
func (site *site) lastUpdateCard(r *http.Request) LastUpdateCard {
	update, err := site.panelUpdates.LastUpdate(r.Context())
	if err != nil {
		if !panelupdate.IsNotInstalled(err) {
			log.Printf("the last update of the panel was not read: %v", err)
		}
		return LastUpdateCard{}
	}
	if update.Result == nil {
		return LastUpdateCard{}
	}
	result := *update.Result
	card := LastUpdateCard{
		Lines:   []string{lastUpdateSentence(result)},
		Details: Link{Name: "Show details", Path: activityEntryPath(addressNumber(result.Entry))},
	}
	if result.State == rootapi.UpdateDone {
		card.Lines = append(card.Lines, "The update replaced panel-web and panel-root and nothing else. It runs no install script and installs no unit file. The release's deploy folder is in /var/lib/server-panel-update/current, with its README.md.")
	}
	if update.PreviousVersion != "" {
		card.Lines = append(card.Lines, "The programs from before the last update are kept in /var/lib/server-panel-update/previous; deploy/README.md says how to put them back by hand.")
	}
	return card
}

func lastUpdateSentence(result rootapi.UpdateResult) string {
	moment := momentText(time.Unix(result.Ended, 0))
	switch {
	case result.State == rootapi.UpdateDone:
		return "Updated from " + result.From + " to " + result.To + " on " + moment + "."
	case result.State == rootapi.UpdateNotPutBack:
		return "Updating to " + result.To + " failed on " + moment + ", and " + result.From + " could not be put back: " + reasonClause(result.Reason) +
			". The previous programs and the database copy are in /var/lib/server-panel-update/previous: put them back by hand as deploy/README.md says."
	case result.State != rootapi.UpdateFailed:
		return "The update to " + result.To + " has not ended yet."
	case result.Reason == rootapi.UpdateReasonCutOff:
		return "The update to " + result.To + " was cut off before it ended."
	case result.Reason == rootapi.UpdateReasonNotKeptAlive:
		return "Updating to " + result.To + " failed on " + moment + ": the new version did not start, so " + result.From + " was put back."
	}
	return "Updating to " + result.To + " failed on " + moment + ": " + reasonClause(result.Reason) + "."
}

// reasonClause fits a reason the root service wrote as a sentence into a sentence of the page: its
// first letter small and without its full stop.
func reasonClause(reason string) string {
	reason = strings.TrimSuffix(reason, ".")
	first, size := utf8.DecodeRuneInString(reason)
	return string(unicode.ToLower(first)) + reason[size:]
}

// checkPanel is Check now.
func (site *site) checkPanel(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	updates := site.panelUpdates
	if err := updates.CheckReach(); err != nil {
		site.showPanelUpdatesWith(w, r, actor, http.StatusUnprocessableEntity, Alert{Kind: Failure, Title: err.Error()})
		return
	}
	if updates.Running().Entry != 0 {
		answerBusy(w)
		return
	}
	if _, err := updates.Check(r.Context(), actor.Username); err != nil {
		fail(w, err)
		return
	}
	sendOnWithNotice(w, r, panelUpdatesPage.Path, noticePanelChecked)
}

// updatePanel is Update panel: it starts the update to the version the last check offered.
func (site *site) updatePanel(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	updates := site.panelUpdates
	if updates.Running().Entry != 0 {
		answerBusy(w)
		return
	}
	version := r.PostFormValue(fieldVersion)
	watcher := site.watchJobs(r, activity.ForServer, func(string) string { return panelupdate.WhatUpdate(version) })
	err := updates.Update(r.Context(), version, watcher)
	var busy *panelupdate.BusyError
	switch {
	case err == nil:
		sendOnWithNotice(w, r, panelUpdatesPage.Path, noticePanelUpdateStarted)
	case errors.Is(err, panelupdate.ErrUpdateRuns):
		answerBusy(w)
	case errors.As(err, &busy), errors.Is(err, panelupdate.ErrNoKey), errors.Is(err, panelupdate.ErrNoRepository),
		errors.Is(err, panelupdate.ErrNotOffered), errors.Is(err, panelupdate.ErrNotInstalled), errors.Is(err, panelupdate.ErrNotPutBack):
		site.showPanelUpdatesWith(w, r, actor, http.StatusUnprocessableEntity, Alert{Kind: Failure, Title: err.Error()})
	default:
		fail(w, err)
	}
}
