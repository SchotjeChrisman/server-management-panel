package rootservice

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509/pkix"
	"errors"
	"io/fs"
	"os"
	"time"

	"serverpanel/internal/certrules"
	"serverpanel/internal/rootapi"
)

// The store holds every pair the root service keeps. A pair file is written only from parsed
// values by certrules.PairFile, which hands back bytes only when they load, and arrives as a new
// file that is renamed into place: a pair file in the store loads at every moment.

// makeStore makes the folders of the store that are missing, so a server without the
// certificates' install step still keeps its self-signed pairs.
func (job *job) makeStore() error {
	for _, folder := range []string{certificateStore, certificateStore + "/server", certificateStore + "/panel", siteCertificatesFolder} {
		if err := job.makeFolderWhenMissing(folder, privateFolderMode, rootGroup); err != nil {
			return err
		}
	}
	return nil
}

// makeFolderWhenMissing makes a folder with its mode and group. One that is there is left as the
// install step or an earlier run made it.
func (job *job) makeFolderWhenMissing(folder string, mode fs.FileMode, group string) error {
	path := job.path(folder)
	err := os.Mkdir(path, mode)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	// Mkdir takes the umask off the mode.
	if err := os.Chmod(path, mode); err != nil {
		return err
	}
	if err := job.system.SetGroup(path, group); err != nil {
		return err
	}
	job.say("made %s", folder)
	return nil
}

// loadPair reads a pair file of the store, or one of the copies.
func (job *job) loadPair(file string) (tls.Certificate, error) {
	content, err := os.ReadFile(job.path(file))
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(content, content)
}

// storeFile writes a file into the store, readable by root alone: a pair file, or a waiting
// request or its key.
func (job *job) storeFile(file string, content []byte) error {
	return job.replaceGroupFile(file, content, privateFileMode, rootGroup)
}

// selfSignedCommonName is the subject of every certificate the panel signs for itself, as
// package tlscert names its own.
const selfSignedCommonName = "Server Panel"

// newSelfSignedPair makes a key and a certificate for the one name and returns the bytes of
// their pair file.
func newSelfSignedPair(name string, now time.Time) ([]byte, error) {
	key, err := certrules.NewKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	certificate, err := certrules.NewSelfSigned(key, pkix.Name{CommonName: selfSignedCommonName}, []string{name}, nil, now, rand.Reader)
	if err != nil {
		return nil, err
	}
	return certrules.PairFile(key, certificate, nil)
}

// factsOf works out the facts of a pair's certificate. A certificate whose names break the rule
// of the facts has none, and is not to be stored.
func factsOf(pair tls.Certificate) (rootapi.CertificateFacts, error) {
	facts, err := certrules.FactsOf(pair.Leaf, len(pair.Certificate)-1)
	if err != nil {
		return rootapi.CertificateFacts{}, err
	}
	return rootapi.CertificateFacts{
		Fingerprint:    facts.Fingerprint,
		IssuedBy:       facts.IssuedBy,
		Names:          facts.Names,
		ValidFromUnix:  facts.ValidFrom.Unix(),
		ValidUntilUnix: facts.ValidUntil.Unix(),
		IsSelfSigned:   facts.IsSelfSigned,
		AuthorityCount: facts.AuthorityCount,
	}, nil
}
