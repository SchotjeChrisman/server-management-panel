//go:build !tryout

package releasesource

import "net/netip"

// releasesAddress is GitHub's API, where the releases of every repository are listed.
const releasesAddress = "https://api.github.com"

func repository() string {
	return Repository
}

func keyFile() ([]byte, error) {
	return embeddedKey, nil
}

func isTryOutStandIn(netip.AddrPort) bool {
	return false
}
