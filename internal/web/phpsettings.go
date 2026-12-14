package web

import (
	"net/http"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
)

// This file holds PHP settings of User level (141): the settings of the chosen domain's PHP
// pool. Save and "Reset to server defaults" write the pool again and reload PHP, each as a job
// with its entry in Activity.

const phpSettingsTitle = "PHP settings"

// The two switches of the form. The other fields carry the names sites refuses them under.
const (
	fieldOPcache    = "opcache"
	fieldShowErrors = "show_errors"
)

func phpSettingsPath(domain string) string {
	return "/user/domains/" + domain + "/php"
}

func (site *site) addPHPSettingsRoutes(mux *http.ServeMux) {
	const page = domainPagesPath + "php"
	mux.Handle("GET "+page, site.atDomain(site.showPHPSettings))
	mux.Handle("POST "+page, site.atDomain(site.savePHPSettings))
	mux.Handle("POST "+page+"/reset", site.atDomain(site.resetPHPSettings))
}

// phpSettingsForm is the form with what shown holds: the stored settings, or what was typed
// into a form that was not saved.
func phpSettingsForm(domain string, shown sites.PHPForm) Form {
	extraHelp := "One setting on each line, as name = value. Only these are taken: " + strings.Join(sites.ExtraSettingNames(), ", ") + "."
	version := phpVersionField()
	version.Help = "Saving reloads PHP."
	version.Wide = true
	opcache := opcacheField(fieldOPcache, shown.OPcache)
	opcache.Wide = true
	return Form{
		Action:      phpSettingsPath(domain),
		Columns:     3,
		Submit:      "Save",
		LinkSubmits: []Link{{Name: "Reset to server defaults", Path: phpSettingsPath(domain) + "/reset"}},
		Fields: []Field{
			version,
			memoryLimitField(sites.FieldMemoryLimit, shown.MemoryLimit),
			uploadLimitField(sites.FieldUploadLimit, shown.UploadLimit),
			runSecondsField(sites.FieldRunSeconds, shown.RunSeconds),
			opcache,
			{
				Kind: Switch, Name: fieldShowErrors, Label: "Show errors on the page", Checked: shown.ShowErrors,
				Help: "Leave off on a live site. Errors still go to the log.", Wide: true,
			},
			{Kind: Textarea, Name: sites.FieldExtraLines, Label: "Extra php.ini lines", Value: shown.ExtraLines, Rows: 5, Help: extraHelp, Wide: true},
		},
	}
}

func (site *site) showPHPSettings(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	site.showStoredPHPSettings(w, r, actor, domain, notDone{status: http.StatusOK})
}

// showStoredPHPSettings shows the form with the settings as they are stored; why is the
// answer's status and, after a reset that was not done, the reason.
func (site *site) showStoredPHPSettings(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, why notDone) {
	stored, err := site.sites.PHPForm(r.Context(), domain)
	if err != nil {
		fail(w, err)
		return
	}
	showPHPSettingsForm(w, r, actor, domain, stored, why)
}

func showPHPSettingsForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, shown sites.PHPForm, why notDone) {
	form := phpSettingsForm(domain.Name, shown)
	if why.fieldError != nil {
		form = form.withError(why.fieldError)
	}
	showInFrame(w, r, why.status, actor, accounts.LevelUser, "one-form", Page{
		Title:      phpSettingsTitle,
		Breadcrumb: domainBreadcrumb(domain.Name),
		Message:    why.message,
		Content:    form,
	})
}

// savePHPSettings handles Save. A form that is refused or that the server did not take is
// shown again as it was typed.
func (site *site) savePHPSettings(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	typed := sites.PHPForm{
		Version:     r.PostFormValue(sites.FieldPHPVersion),
		MemoryLimit: r.PostFormValue(sites.FieldMemoryLimit),
		UploadLimit: r.PostFormValue(sites.FieldUploadLimit),
		RunSeconds:  r.PostFormValue(sites.FieldRunSeconds),
		OPcache:     r.PostForm.Has(fieldOPcache),
		ShowErrors:  r.PostForm.Has(fieldShowErrors),
		ExtraLines:  r.PostFormValue(sites.FieldExtraLines),
	}
	watcher := site.watchJobs(r, actor.Username, func(domain string) string { return "Save PHP settings of " + domain })
	err := site.sites.SavePHP(r.Context(), actor, domain.Name, typed, watcher)
	if err == nil {
		sendOnWithNotice(w, r, phpSettingsPath(domain.Name), noticePHPSaved)
		return
	}
	if why, isForPage := whyNotDone(w, actor, domain, err); isForPage {
		showPHPSettingsForm(w, r, actor, domain, typed, why)
	}
}

// resetPHPSettings handles "Reset to server defaults". What the form held is not looked at.
func (site *site) resetPHPSettings(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	watcher := site.watchJobs(r, actor.Username, func(domain string) string { return "Reset PHP settings of " + domain })
	err := site.sites.ResetPHP(r.Context(), actor, domain.Name, watcher)
	if err == nil {
		sendOnWithNotice(w, r, phpSettingsPath(domain.Name), noticePHPReset)
		return
	}
	if why, isForPage := whyNotDone(w, actor, domain, err); isForPage {
		site.showStoredPHPSettings(w, r, actor, domain, why)
	}
}
