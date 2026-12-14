package web

import (
	"embed"
	"io/fs"
	"net/http"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
)

// This file holds the licences page of Panel updates: the licence text of Go, of every Go module
// in the build, of PatternFly's stylesheet and of its fonts. The texts are files in licences/,
// a module's under its module path; a test of cmd/panel-web compares the modules of the build
// with them.

//go:embed licences
var licenceFiles embed.FS

const (
	licencesFolder       = "licences"
	moduleLicencesFolder = licencesFolder + "/modules"
	licenceSuffix        = ".txt"
)

var licencesPage = Link{Name: "Licences", Path: panelUpdatesPage.Path + "/licences"}

// LicencesPage is the data of the page "licences".
type LicencesPage struct {
	Licences []Licence
}

// Licence is one piece of software with its licence text.
type Licence struct {
	Name string
	Text string
}

// LicencedModules is the paths of the Go modules the panel has licence texts of.
func LicencedModules() []string {
	var modules []string
	fs.WalkDir(licenceFiles, moduleLicencesFolder, func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			modules = append(modules, strings.TrimSuffix(strings.TrimPrefix(name, moduleLicencesFolder+"/"), licenceSuffix))
		}
		return err
	})
	slices.Sort(modules)
	return modules
}

// licences returns every text: Go first, the modules in the order of their paths, then PatternFly
// and its fonts.
func licences() ([]Licence, error) {
	pieces := []Licence{{Name: "Go", Text: licencesFolder + "/go.txt"}}
	for _, module := range LicencedModules() {
		pieces = append(pieces, Licence{Name: module, Text: moduleLicencesFolder + "/" + module + licenceSuffix})
	}
	pieces = append(pieces,
		Licence{Name: "PatternFly", Text: licencesFolder + "/patternfly.txt"},
		Licence{Name: "The fonts of PatternFly", Text: licencesFolder + "/fonts.txt"},
	)
	for position, piece := range pieces {
		text, err := licenceFiles.ReadFile(piece.Text)
		if err != nil {
			return nil, err
		}
		pieces[position].Text = string(text)
	}
	return pieces, nil
}

func (site *site) showLicences(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pieces, err := licences()
	if err != nil {
		fail(w, err)
		return
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "licences", Page{
		Title:      licencesPage.Name,
		Breadcrumb: []Link{AdminLevel, panelUpdatesPage},
		Content:    LicencesPage{Licences: pieces},
	})
}
