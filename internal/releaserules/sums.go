package releaserules

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// The bounds of a release's files, in bytes.
const (
	MaxSumsBytes    = 4096
	SignatureBytes  = ed25519.SignatureSize
	MaxTarballBytes = 268435456
)

// The reasons a sums file or a tarball refuses a release, each the end of a sentence "The release
// 0.11.0 was not installed: ...".
var (
	ErrSignature    = errors.New("its signature does not match the panel's release key")
	ErrSum          = errors.New("its tarball does not match its SHA-256 sum")
	ErrOtherVersion = errors.New("its sums file names another version")
	ErrTooLarge     = errors.New("its files are larger than a release may be")
	ErrSumsForm     = errors.New("its sums file is not in the form of a release's")
)

// NotInstalled is the sentence of a release an update refused, and NotOffered of one a check
// refused.
func NotInstalled(version string, reason error) string {
	return fmt.Sprintf("The release %s was not installed: %v.", version, reason)
}

func NotOffered(version string, reason error) string {
	return fmt.Sprintf("The release %s was not offered: %v.", version, reason)
}

// Sums is what a release's sums file says: the tarball's SHA-256 and the release's build.
type Sums struct {
	TarballSum [sha256.Size]byte
	Build      Build
}

// CheckSums checks the sums file of the release of this version with the signature and the key:
// the signature over every byte, then the file's three lines, the first naming exactly this
// version's tarball.
func CheckSums(key ed25519.PublicKey, sums, signature []byte, version string) (Sums, error) {
	if len(sums) > MaxSumsBytes {
		return Sums{}, ErrTooLarge
	}
	if len(key) != ed25519.PublicKeySize || len(signature) != SignatureBytes || !ed25519.Verify(key, sums, signature) {
		return Sums{}, ErrSignature
	}
	return parseSums(sums, version)
}

// parseSums reads the three lines, each ending in a line feed: the sum, two spaces and the
// tarball's name; "built <moment>"; "deploy <number>".
func parseSums(sums []byte, version string) (Sums, error) {
	text, isEnded := strings.CutSuffix(string(sums), "\n")
	lines := strings.Split(text, "\n")
	if !isEnded || len(lines) != 3 {
		return Sums{}, ErrSumsForm
	}
	sumText, name, hasName := strings.Cut(lines[0], "  ")
	sum, err := hex.DecodeString(sumText)
	if !hasName || len(sumText) != 2*sha256.Size || err != nil || strings.ToLower(sumText) != sumText {
		return Sums{}, ErrSumsForm
	}
	builtText, isBuilt := strings.CutPrefix(lines[1], "built ")
	built, isMoment := ParseBuilt(builtText)
	deployText, isDeploy := strings.CutPrefix(lines[2], "deploy ")
	deploy, isNumber := wholeNumber(deployText, 1)
	if !isBuilt || !isMoment || !isDeploy || !isNumber {
		return Sums{}, ErrSumsForm
	}
	if name != TarballName(version) {
		if _, isTarball := versionOfTarball(name); isTarball {
			return Sums{}, ErrOtherVersion
		}
		return Sums{}, ErrSumsForm
	}
	checked := Sums{Build: Build{Version: version, Built: built, Deploy: deploy}}
	copy(checked.TarballSum[:], sum)
	return checked, nil
}

// CheckTarballSum reads the tarball to its end and checks its SHA-256 against the sums file's.
func CheckTarballSum(sums Sums, tarball io.Reader) error {
	hash := sha256.New()
	if _, err := io.Copy(hash, tarball); err != nil {
		return err
	}
	if !bytes.Equal(hash.Sum(nil), sums.TarballSum[:]) {
		return ErrSum
	}
	return nil
}

// SumsText writes the sums file of a release, as build.sh writes it; the tests sign it.
func SumsText(tarballSum []byte, version string, built int64, deploy int) []byte {
	return fmt.Appendf(nil, "%s  %s\nbuilt %s\ndeploy %d\n", hex.EncodeToString(tarballSum), TarballName(version), strconv.FormatInt(built, 10), deploy)
}
