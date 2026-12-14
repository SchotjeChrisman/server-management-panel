package rootservice

import (
	"bytes"
	"errors"
	"io/fs"
	"os"

	"serverpanel/internal/siterules"
)

// sweepStore removes the folder of the store of every domain that is gone: it has no record under
// any username, and its site file is not there or does not name its pair. So a delete whose last
// step never reached the root service leaves a key behind until the next sweep at the most.
func (job *job) sweepStore() error {
	folders, err := os.ReadDir(job.path(siteCertificatesFolder))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, folder := range folders {
		domain := folder.Name()
		// Only the root service names folders here; one it would not have made is left alone.
		if siterules.CheckDomain(domain) != nil {
			continue
		}
		isGone, err := job.isDomainGone(domain)
		if err != nil {
			return err
		}
		if !isGone {
			continue
		}
		if err := os.RemoveAll(job.path(siteCertificatesFolderOf(domain))); err != nil {
			return err
		}
		job.say("removed the certificates of %s, a domain that is gone", domain)
	}
	return nil
}

// isDomainGone says whether a domain has no record under any username and no site file that
// names its pair.
func (job *job) isDomainGone(domain string) (bool, error) {
	hasRecord, err := job.hasRecordUnderAnyUsername(domain)
	if err != nil || hasRecord {
		return false, err
	}
	namesPair, err := job.siteFileNamesOwnPair(domain)
	return !namesPair, err
}

func (job *job) hasRecordUnderAnyUsername(domain string) (bool, error) {
	owners, err := os.ReadDir(job.path(recordsFolder))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, owner := range owners {
		hasRecord, err := exists(job.path(recordFile(owner.Name(), domain)))
		if err != nil || hasRecord {
			return hasRecord, err
		}
	}
	return false, nil
}

// siteFileNamesOwnPair says whether the domain's site file is there and names the domain's own
// pair, which Apache would then fail to load without it.
func (job *job) siteFileNamesOwnPair(domain string) (bool, error) {
	content, err := os.ReadFile(job.path(siteFile(domain)))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return bytes.Contains(content, []byte(sitePairFile(domain))), nil
}

// SweepCertificateStore sweeps the store once, for the start of the root service, and logs what
// it removed. keep_server_certificate sweeps it again every day.
func (server *Server) SweepCertificateStore() {
	server.operationLock.Lock()
	defer server.operationLock.Unlock()
	job := &job{system: server.system, fileRoot: server.fileRoot}
	err := job.sweepStore()
	for _, line := range job.output {
		server.logger.Printf("sweep of the certificate store: %s", line)
	}
	if err != nil {
		server.logger.Printf("sweep of the certificate store failed: %q", err)
	}
}
