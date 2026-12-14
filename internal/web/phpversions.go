package web

import (
	"errors"
	"net/http"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
)

// This file holds PHP versions of Admin level (031): the one version of PHP the server has,
// with the number of sites that use it, and the card "Defaults for new sites", which is what
// the PHP settings of a new domain start with. Saving the card touches no site.

var phpVersionsPage = Link{Name: "PHP versions", Path: "/admin/php"}

const phpDefaultsPath = "/admin/php/defaults"

// phpSupportedUntil is the month in which php.net ends the security fixes for sites.PHPVersion.
const phpSupportedUntil = "December 2029"

// addPHPVersionsRoutes registers the page. Any admin may save.
//
//	GET  /admin/php            the versions and the defaults
//	POST /admin/php/defaults   save the defaults
func (site *site) addPHPVersionsRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+phpVersionsPage.Path, site.at(accounts.LevelAdmin, site.showPHPVersions))
	mux.Handle("POST "+phpDefaultsPath, site.at(accounts.LevelAdmin, site.savePHPDefaults))
}

// PHPVersions is the data of the page "php-versions".
type PHPVersions struct {
	Versions Table
	Defaults SettingsCard
}

func phpDefaultsCard(shown shownSettings) SettingsCard {
	return SettingsCard{
		Title:  "Defaults for new sites",
		Action: phpDefaultsPath,
		Rows: [][]Field{
			{
				memoryLimitField(string(settings.PHPMemoryLimit), shown.text(settings.PHPMemoryLimit)),
				uploadLimitField(string(settings.PHPUploadLimit), shown.text(settings.PHPUploadLimit)),
				runSecondsField(string(settings.PHPRunSeconds), shown.text(settings.PHPRunSeconds)),
			},
			{opcacheField(string(settings.PHPOPcache), shown.isTicked(settings.PHPOPcache))},
		},
	}
}

func (site *site) showPHPVersions(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showPHPVersionsWith(w, r, actor, http.StatusOK, phpDefaultsCard(storedSettings(site.settings.Current())))
}

// showPHPVersionsWith shows the page with the card as it is stored, or as it was typed when it
// was refused.
func (site *site) showPHPVersionsWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, defaults SettingsCard) {
	domainCounts, err := site.sites.Counts(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	versions := Table{
		Label:   "Versions",
		Columns: []Column{{Title: "Version"}, {Title: "Status"}, {Title: "Sites using it"}, {Title: "Supported until"}},
		Rows: []Row{{Cells: []Cell{
			{Text: "PHP " + sites.PHPVersion}, {Status: DefaultForNewSites}, {Text: strconv.Itoa(total(domainCounts))}, {Text: phpSupportedUntil},
		}}},
	}
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "php-versions", Page{
		Title:      phpVersionsPage.Name,
		Breadcrumb: []Link{AdminLevel},
		Content:    PHPVersions{Versions: versions, Defaults: defaults},
	})
}

// savePHPDefaults handles Save of the card: all four defaults or none.
func (site *site) savePHPDefaults(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	err := site.settings.Save(r.Context(), settings.CardPHP, settingsOfForm(r))
	var fieldError *settings.FieldError
	if errors.As(err, &fieldError) {
		site.showPHPVersionsWith(w, r, actor, statusRefusedForm, phpDefaultsCard(typedSettings(r)).withError(fieldError))
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	sendOnWithNotice(w, r, phpVersionsPage.Path, noticePHPDefaultsSaved)
}
