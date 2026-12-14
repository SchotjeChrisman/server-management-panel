package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"serverpanel/internal/version"
)

// Rule: panel-web version prints the version, the build moment and the deploy number, and opens
// nothing.
func TestTheVersionArgument(t *testing.T) {
	if os.Getenv("PANEL_WEB_RUN_MAIN") == "1" {
		os.Args = []string{"panel-web", versionArgument}
		main()
		return
	}
	command := exec.Command(os.Args[0], "-test.run=^TestTheVersionArgument$")
	command.Env = append(os.Environ(), "PANEL_WEB_RUN_MAIN=1")
	command.Dir = t.TempDir()
	output, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	if first := strings.SplitN(string(output), "\n", 2)[0]; first != version.Line() {
		t.Errorf("printed %q, want %q", first, version.Line())
	}
}
