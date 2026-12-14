// Package version holds the version of the panel. Both programs carry it, so that a half-done update shows.
package version

import "fmt"

// Number is "dev" in a build made by hand. A release build sets it to the release's version with
// -ldflags "-X serverpanel/internal/version.Number=<version>"; see deploy/release/build.sh.
var Number = "dev"

// Built is the build moment: the Unix seconds of the commit a release was built from, stamped by
// build.sh as Number is. It is empty in a build made by hand.
var Built = ""

// DeployNumber is raised by hand in the commit that changes a unit file, the sysusers file or an
// install script in a way an installed server needs. The panel installs no release whose number
// is higher than its own: such a release needs its install steps run by hand.
const DeployNumber = 1

// Line is what the argument "version" of both programs prints, and what build.sh compares with
// the release's sums file.
func Line() string {
	return fmt.Sprintf("%s built %s deploy %d", Number, Built, DeployNumber)
}
