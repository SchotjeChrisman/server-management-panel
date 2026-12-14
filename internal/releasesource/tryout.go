//go:build tryout

package releasesource

import (
	"errors"
	"io/fs"
	"net/netip"
	"os"
)

// A try-out build asks the stand-in for GitHub that the try-out container runs, under a
// repository name of its own, and checks with a key made for one run of the walk.
const (
	releasesAddress   = "https://localhost:8443"
	tryOutRepository  = "try-out/server-panel"
	tryOutStandInPort = 8443
)

// tryOutKeyFile is where the walk puts the public half of its key. build.sh looks for this
// symbol to refuse signing a try-out build.
var tryOutKeyFile = "/etc/server-panel/try-out/release-key.pem"

func repository() string {
	return tryOutRepository
}

// keyFile reads the walk's key; no such file is no key.
func keyFile() ([]byte, error) {
	content, err := os.ReadFile(tryOutKeyFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return content, err
}

func isTryOutStandIn(address netip.AddrPort) bool {
	return address.Addr().IsLoopback() && address.Port() == tryOutStandInPort
}
