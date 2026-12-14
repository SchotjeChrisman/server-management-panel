package main

import (
	"runtime/debug"
	"slices"
	"testing"

	"serverpanel/internal/web"
)

// Rule: the licences page has the licence of every Go module built into panel-web, and of no
// module that is not.
func TestEveryModuleOfTheBuildHasItsLicence(t *testing.T) {
	info, isRead := debug.ReadBuildInfo()
	if !isRead {
		t.Fatal("the build information was not read")
	}
	var built []string
	for _, module := range info.Deps {
		built = append(built, module.Path)
	}
	slices.Sort(built)
	if licenced := web.LicencedModules(); !slices.Equal(built, licenced) {
		t.Errorf("modules of the build %v, modules with a licence %v", built, licenced)
	}
}
