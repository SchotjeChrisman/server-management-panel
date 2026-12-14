// Package tlscert holds the certificates the panel answers HTTPS with: a self-signed pair it
// makes and renews itself and keeps in memory only, a pair the server's owner may put beside it,
// and the panel's pair for the hostname, which the root service keeps and copies for it. It
// decides for every connection which of the three answers.
//
//	tlscert.go      the folder, the three pairs and the choice between them
//	selfsigned.go   making the self-signed pair, and when it must be made again
package tlscert

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// Folder is where the certificate files live on the server.
const Folder = "/var/lib/server-panel/tls"

// The files in the folder. The owner's pair is read when the panel starts and never written. The
// self-signed pair was kept in the folder before the root service kept the panel's pair; the
// panel removes those two files, since the only key file panel-web reads of its own is the
// panel's pair.
const (
	selfSignedCertificateFile = "self-signed.pem"
	selfSignedKeyFile         = "self-signed.key"
	ownerCertificateFile      = "cert.pem"
	ownerKeyFile              = "key.pem"
)

// The folder is the program's own: nobody else reads the owner's key.
const folderMode = 0o700

// Certificates holds the three pairs. Its Choose is tls.Config.GetCertificate.
type Certificates struct {
	now func() time.Time

	// panelPairFile is the root service's copy of the panel's pair, which is read again while
	// the panel runs. panel is nil while that file is missing or does not load, and is replaced
	// as a whole.
	panelPairFile string
	panel         atomic.Pointer[tls.Certificate]

	// selfSigned is replaced as a whole, so a connection gets the old or the new one, never half.
	selfSigned atomic.Pointer[tls.Certificate]
	// renewLock lets one look at the self-signed pair run at a time.
	renewLock sync.Mutex

	// owner is nil when the owner put no pair there, or one that did not load.
	owner          *tls.Certificate
	ownerLoadError error
}

// Open makes the folder when it is not there, reads the owner's pair, removes the self-signed
// pair an earlier version kept there, and makes the self-signed pair for the hostnames the panel
// answers under (localhost and the loopback addresses are always among its names). The panel's
// pair is the file panelPairFile, which ReadPanelPair reads, at start too. now is the clock.
func Open(folder, panelPairFile string, hostnames []string, now func() time.Time) (*Certificates, error) {
	if err := os.MkdirAll(folder, folderMode); err != nil {
		return nil, fmt.Errorf("make the folder of the certificates: %w", err)
	}
	certificates := &Certificates{now: now, panelPairFile: panelPairFile}
	certificates.owner, certificates.ownerLoadError = loadOwnerPair(folder)
	for _, file := range []string{selfSignedKeyFile, selfSignedCertificateFile} {
		if err := os.Remove(filepath.Join(folder, file)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("remove the self-signed pair an earlier version kept: %w", err)
		}
	}
	if err := certificates.KeepSelfSigned(hostnames); err != nil {
		return nil, err
	}
	return certificates, nil
}

// loadOwnerPair reads the pair the server's owner put in the folder. No pair at all is no error.
func loadOwnerPair(folder string) (*tls.Certificate, error) {
	certificatePath := filepath.Join(folder, ownerCertificateFile)
	keyPath := filepath.Join(folder, ownerKeyFile)
	if !exists(certificatePath) && !exists(keyPath) {
		return nil, nil
	}
	pair, err := tls.LoadX509KeyPair(certificatePath, keyPath)
	if err != nil {
		return nil, fmt.Errorf("read the certificate %s and its key %s: %w", certificatePath, keyPath, err)
	}
	return &pair, nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

// KeepSelfSigned looks at the self-signed pair and makes it again when it is for other names
// than these hostnames or within 30 days of its end. Call it when the panel starts, once a day
// and when the hostname is saved.
func (certificates *Certificates) KeepSelfSigned(hostnames []string) error {
	certificates.renewLock.Lock()
	defer certificates.renewLock.Unlock()

	names := selfSignedNames(hostnames)
	now := certificates.now()
	if current := certificates.selfSigned.Load(); current != nil && !MustBeMade(current.Leaf, names, now) {
		return nil
	}
	certificatePEM, keyPEM, err := NewPair(names, loopbackAddresses, now)
	if err != nil {
		return err
	}
	made, err := tls.X509KeyPair(certificatePEM, keyPEM)
	if err != nil {
		return fmt.Errorf("read the self-signed certificate that was just made: %w", err)
	}
	certificates.selfSigned.Store(&made)
	return nil
}

// ReadPanelPair reads the panel's pair: when the panel starts, and again after the root service
// may have copied a new one. A file that is not there is no error; one that does not load is not
// used, and the error says why.
func (certificates *Certificates) ReadPanelPair() error {
	pair, err := tls.LoadX509KeyPair(certificates.panelPairFile, certificates.panelPairFile)
	if err != nil {
		certificates.panel.Store(nil)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read the panel's certificate %s: %w", certificates.panelPairFile, err)
	}
	certificates.panel.Store(&pair)
	return nil
}

// Choose returns the certificate for one connection: of the owner's and then the panel's pair,
// the first that loaded, is valid at this moment and is valid for the name the client asks for,
// and the self-signed one in every other case. So the owner's pair keeps its place, localhost
// keeps the self-signed one, and a pair that runs out, or a hostname it does not cover, steps
// aside without a restart.
func (certificates *Certificates) Choose(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	now := certificates.now()
	for _, pair := range []*tls.Certificate{certificates.owner, certificates.panel.Load()} {
		if answers(pair, hello.ServerName, now) {
			return pair, nil
		}
	}
	return certificates.selfSigned.Load(), nil
}

// answers says whether a pair is there, valid at this moment and valid for the name asked.
func answers(pair *tls.Certificate, nameAsked string, now time.Time) bool {
	if pair == nil || nameAsked == "" {
		return false
	}
	leaf := pair.Leaf
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return false
	}
	return leaf.VerifyHostname(nameAsked) == nil
}

// OwnerLoadError says why the pair the owner put in the folder is not used at all, or nil.
func (certificates *Certificates) OwnerLoadError() error {
	return certificates.ownerLoadError
}

// OwnerRanOut says whether the owner's certificate has run out, and when it did.
func (certificates *Certificates) OwnerRanOut() (end time.Time, ranOut bool) {
	if certificates.owner == nil {
		return time.Time{}, false
	}
	end = certificates.owner.Leaf.NotAfter
	return end, certificates.now().After(end)
}
