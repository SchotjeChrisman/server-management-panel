package rootservice

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

// checkSitePairsLoad loads every pair that the panel's site files and its default-sites file
// name, as the web server will at its reload. Its configtest passes a key that does not fit its
// certificate, and the reload after that stops the web server for every site. Only the two paths
// the template writes are looked for, and no other file is opened.
func (job *job) checkSitePairsLoad() error {
	siteFiles, err := os.ReadDir(job.path(sitesAvailableFolder))
	if err != nil {
		return err
	}
	isServerPairNamed := false
	for _, siteFile := range siteFiles {
		if !isPanelConfiguration(siteFile.Name()) {
			continue
		}
		content, err := os.ReadFile(filepath.Join(job.path(sitesAvailableFolder), siteFile.Name()))
		if err != nil {
			return err
		}
		isServerPairNamed = isServerPairNamed || bytes.Contains(content, []byte(serverPairFile))
		domain, isOfDomain := domainOfPanelFile(siteFile.Name())
		if !isOfDomain || !bytes.Contains(content, []byte(sitePairFile(domain))) {
			continue
		}
		if _, err := job.loadPair(sitePairFile(domain)); err != nil {
			return fmt.Errorf("the certificate of %s does not load: %w", domain, err)
		}
	}
	if !isServerPairNamed {
		return nil
	}
	if _, err := job.loadPair(serverPairFile); err != nil {
		return fmt.Errorf("the server's certificate does not load: %w", err)
	}
	return nil
}
