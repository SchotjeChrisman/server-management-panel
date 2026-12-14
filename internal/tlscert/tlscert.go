// Package tlscert holds the certificates the panel answers HTTPS with: a self-signed pair it
// makes and renews itself, and a pair the server's owner may put beside it. It decides for every
// connection which of the two answers.
//
//	tlscert.go      the folder, the two pairs and the choice between them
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

// The files in the folder. The owner's pair is read when the panel starts and never written.
const (
	selfSignedCertificateFile = "self-signed.pem"
	selfSignedKeyFile         = "self-signed.key"
	ownerCertificateFile      = "cert.pem"
	ownerKeyFile              = "key.pem"
)

// The folder and its files are the program's own: nobody else reads the keys.
const (
	folderMode = 0o700
	fileMode   = 0o600
)

// Certificates holds the two pairs. Its Choose is tls.Config.GetCertificate.
type Certificates struct {
	folder string
	now    func() time.Time

	// selfSigned is replaced as a whole, so a connection gets the old or the new one, never half.
	selfSigned atomic.Pointer[tls.Certificate]
	// renewLock lets one look at the self-signed pair run at a time.
	renewLock sync.Mutex

	// owner is nil when the owner put no pair there, or one that did not load.
	owner          *tls.Certificate
	ownerLoadError error
}

// Open makes the folder when it is not there, reads the owner's pair, and reads the self-signed
// pair or makes it for the hostnames the panel answers under (localhost and the loopback
// addresses are always among its names). now is the clock.
func Open(folder string, hostnames []string, now func() time.Time) (*Certificates, error) {
	if err := os.MkdirAll(folder, folderMode); err != nil {
		return nil, fmt.Errorf("make the folder of the certificates: %w", err)
	}
	certificates := &Certificates{folder: folder, now: now}
	certificates.owner, certificates.ownerLoadError = loadOwnerPair(folder)

	// A pair that is missing or cannot be read is made again like one that has run out.
	stored, err := tls.LoadX509KeyPair(filepath.Join(folder, selfSignedCertificateFile), filepath.Join(folder, selfSignedKeyFile))
	if err == nil {
		certificates.selfSigned.Store(&stored)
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
	if err := certificates.writeFile(selfSignedCertificateFile, certificatePEM); err != nil {
		return err
	}
	if err := certificates.writeFile(selfSignedKeyFile, keyPEM); err != nil {
		return err
	}
	certificates.selfSigned.Store(&made)
	return nil
}

func (certificates *Certificates) writeFile(name string, content []byte) error {
	path := filepath.Join(certificates.folder, name)
	// Removed first: a file that is already there would keep the mode it has.
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	_, err = file.Write(content)
	if err := errors.Join(err, file.Close()); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// Choose returns the certificate for one connection: the owner's when it loaded, is valid at
// this moment and is valid for the name the client asks for, and the self-signed one in every
// other case. So an owner's certificate that runs out, or a hostname it does not cover, falls
// back to the self-signed one without a restart.
func (certificates *Certificates) Choose(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	if certificates.ownerAnswers(hello.ServerName, certificates.now()) {
		return certificates.owner, nil
	}
	return certificates.selfSigned.Load(), nil
}

func (certificates *Certificates) ownerAnswers(nameAsked string, now time.Time) bool {
	if certificates.owner == nil || nameAsked == "" {
		return false
	}
	leaf := certificates.owner.Leaf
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
