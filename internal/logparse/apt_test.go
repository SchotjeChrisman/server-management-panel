package logparse

import (
	"strings"
	"testing"
)

// Rule: Inst <package> [<installed>] (<available> <suite>[, <suite>...] [<architecture>]), with
// the package and versions by their rules; a suite ending in -security makes it a security update.
func TestParseInstLine(t *testing.T) {
	taken := map[string]WaitingUpdate{
		"Inst tar [1.35+dfsg-4ubuntu0.4] (1.35+dfsg-4ubuntu0.5 Ubuntu:26.04/resolute-security [amd64])": {
			Package: "tar", Installed: "1.35+dfsg-4ubuntu0.4", Available: "1.35+dfsg-4ubuntu0.5", IsSecurity: true},
		"Inst linux-image-7.0.0-45-generic (7.0.0-45.45 Ubuntu:26.04/resolute-updates [amd64])": {
			Package: "linux-image-7.0.0-45-generic", Available: "7.0.0-45.45"},
		"Inst libssl3t64 [3.5.0-1ubuntu1] (3.5.0-1ubuntu1.2 Ubuntu:26.04/resolute-updates, Ubuntu:26.04/resolute-security [amd64])": {
			Package: "libssl3t64", Installed: "3.5.0-1ubuntu1", Available: "3.5.0-1ubuntu1.2", IsSecurity: true},
		"Inst libc6:i386 [2.42-0ubuntu3] (2.42-0ubuntu3.1 Ubuntu:26.04/resolute-updates [i386])": {
			Package: "libc6:i386", Installed: "2.42-0ubuntu3", Available: "2.42-0ubuntu3.1"},
		"Inst tzdata [2026a-1] (2026b-0ubuntu1 Ubuntu:26.04/resolute-updates [all]) []": {
			Package: "tzdata", Installed: "2026a-1", Available: "2026b-0ubuntu1"},
		"Inst libc-bin [1:2.42-0ubuntu3] (1:2.42-0ubuntu3.1 Ubuntu:26.04/resolute-updates [amd64]) [libc6:amd64 libc6 ]": {
			Package: "libc-bin", Installed: "1:2.42-0ubuntu3", Available: "1:2.42-0ubuntu3.1"},
		"Inst 7zip [24.09+dfsg-4] (24.09+dfsg-4ubuntu0.1 Ubuntu:26.04/resolute-updates [amd64])": {
			Package: "7zip", Installed: "24.09+dfsg-4", Available: "24.09+dfsg-4ubuntu0.1"},
	}
	for line, want := range taken {
		if got, isUpdate := ParseInstLine(line); !isUpdate || got != want {
			t.Errorf("ParseInstLine(%s) = %+v, %v; want %+v", line, got, isUpdate, want)
		}
	}
	refused := map[string]string{
		"a Conf line":                  "Conf tar (1.35+dfsg-4ubuntu0.5 Ubuntu:26.04/resolute-security [amd64])",
		"a Remv line":                  "Remv tar [1.35+dfsg-4ubuntu0.4]",
		"a package in capitals":        "Inst Tar [1] (2 Ubuntu:26.04/resolute-updates [amd64])",
		"a package that begins with -": "Inst -tar [1] (2 Ubuntu:26.04/resolute-updates [amd64])",
		"a package of one letter":      "Inst t [1] (2 Ubuntu:26.04/resolute-updates [amd64])",
		"a package of 101 bytes":       "Inst " + strings.Repeat("a", 101) + " [1] (2 Ubuntu:26.04/resolute-updates [amd64])",
		"a version of 101 bytes":       "Inst tar [1] (" + strings.Repeat("1", 101) + " Ubuntu:26.04/resolute-updates [amd64])",
		"a version with a slash":       "Inst tar [1/2] (2 Ubuntu:26.04/resolute-updates [amd64])",
		"no architecture":              "Inst tar [1] (2 Ubuntu:26.04/resolute-updates)",
		"no suite":                     "Inst tar [1] (2 [amd64])",
		"an empty suite":               "Inst tar [1] (2 Ubuntu:26.04/resolute-updates,  [amd64])",
		"an unclosed installed":        "Inst tar [1 (2 Ubuntu:26.04/resolute-updates [amd64])",
		"an unclosed candidate":        "Inst tar [1] (2 Ubuntu:26.04/resolute-updates [amd64]",
		"words behind it":              "Inst tar [1] (2 Ubuntu:26.04/resolute-updates [amd64]) and more",
		"a broken list of no names":    "Inst tar [1] (2 Ubuntu:26.04/resolute-updates [amd64]) [<script>]",
		"two spaces":                   "Inst  tar [1] (2 Ubuntu:26.04/resolute-updates [amd64])",
		"nothing":                      "",
	}
	for what, line := range refused {
		if got, isUpdate := ParseInstLine(line); isUpdate {
			t.Errorf("%s: taken as %+v, want it skipped", what, got)
		}
	}
}
