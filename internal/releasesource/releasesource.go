// Package releasesource is where the panel's releases come from and what they are checked with:
// the releases address, the repository build.sh stamps, the release key built into both
// programs, and the build of the running program that a release is weighed against.
//
// A build with the tag "tryout" (tryout.go) takes its releases from a stand-in on the try-out
// container instead; a build without it (github.go) holds nothing of that, and build.sh refuses
// to sign a build that does.
package releasesource

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	_ "embed"
	"encoding/pem"
	"errors"
	"net/netip"

	"serverpanel/internal/releaserules"
	"serverpanel/internal/version"
)

// embeddedKey is the release key file as it stood when the program was built. It stays empty
// until the signing key is made; "the panel holds no release key" means it is empty.
//
//go:embed release-key.pem
var embeddedKey []byte

// Repository is "<owner>/<name>" of the repository the releases are published in. build.sh
// stamps it from GitHub Actions' GITHUB_REPOSITORY, so the name stands in no file of the project;
// a build by hand has none.
var Repository = ""

const pemType = "PUBLIC KEY"

var errNotAReleaseKey = errors.New("the release key file holds something other than one Ed25519 public key in PEM form")

// Source is where panel-web asks for releases.
type Source struct {
	// Address is the releases address, such as "https://api.github.com"; a request goes to it
	// and under it only.
	Address    string
	Repository string
	// Key is the release key; nil when the panel holds none.
	Key ed25519.PublicKey
}

// Releases returns where releases come from, for panel-web.
func Releases() (Source, error) {
	key, err := Key()
	return Source{Address: releasesAddress, Repository: repository(), Key: key}, err
}

// Key returns the release key, or nil while the panel holds none.
func Key() (ed25519.PublicKey, error) {
	content, err := keyFile()
	if err != nil {
		return nil, err
	}
	return ParseKey(content)
}

// OwnBuild is what this program carries of its build: the version, the build moment and the
// deploy number build.sh stamped. A build by hand has no build moment, 0.
func OwnBuild() releaserules.Build {
	built, _ := releaserules.ParseBuilt(version.Built)
	return releaserules.Build{Version: version.Number, Built: built, Deploy: version.DeployNumber}
}

// MayDial says whether panel-web may connect to the address for releases: a public one, or in a
// try-out build the stand-in.
func MayDial(address netip.AddrPort, isPublic func(netip.Addr) bool) bool {
	return isPublic(address.Addr()) || isTryOutStandIn(address)
}

// ParseKey reads a release key file: empty, or exactly one PEM block "PUBLIC KEY" with an Ed25519
// key, as `openssl pkey -pubout` writes it, and nothing else.
func ParseKey(content []byte) (ed25519.PublicKey, error) {
	if len(content) == 0 {
		return nil, nil
	}
	block, _ := pem.Decode(content)
	if block == nil || block.Type != pemType || len(block.Headers) != 0 {
		return nil, errNotAReleaseKey
	}
	// Decode passes text before and after the block; written anew, the block is all there is.
	if !bytes.Equal(pem.EncodeToMemory(&pem.Block{Type: pemType, Bytes: block.Bytes}), content) {
		return nil, errNotAReleaseKey
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, errNotAReleaseKey
	}
	key, isEd25519 := parsed.(ed25519.PublicKey)
	if !isEd25519 {
		return nil, errNotAReleaseKey
	}
	return key, nil
}
