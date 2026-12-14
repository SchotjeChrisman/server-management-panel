// Package version holds the version of the panel. Both programs carry it, so that a half-done update shows.
package version

// Number is "dev" in a build made by hand. A release build sets it to the release's version with
// -ldflags "-X serverpanel/internal/version.Number=<version>"; see deploy/release/build.sh.
var Number = "dev"
