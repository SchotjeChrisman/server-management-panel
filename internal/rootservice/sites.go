package rootservice

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

const maxDefaultSiteAddresses = 256

var errTooManyAddresses = fmt.Errorf("The server has at most %d addresses.", maxDefaultSiteAddresses)

// writeSite stages the site file of a domain and makes what the file names: the log folder and
// the password files of its protected folders. Nothing is loaded before reload_web_server.
func (job *job) writeSite(site rootapi.SiteFields) error {
	if err := checkSite(site); err != nil {
		return err
	}
	if _, err := job.panelAccount(site.Username); err != nil {
		return err
	}
	if err := job.checkDomainIsNotAnothers(site.Username, site.Domain); err != nil {
		return err
	}
	if err := job.checkNamesAreFree(site.Domain, answeredNames(site)); err != nil {
		return err
	}
	content, err := siteFileContent(site)
	if err != nil {
		return err
	}
	if err := job.writeRecord(site.Username, site.Domain); err != nil {
		return err
	}
	if err := job.makeGroupFolder(siteLogsFolderOf(site.Domain), webGroup); err != nil {
		return err
	}
	if err := job.matchPasswordFiles(site.Domain, site.Protected); err != nil {
		return err
	}
	if err := job.stage(siteFile(site.Domain), content); err != nil {
		return err
	}
	return job.enableSite(panelFileName(site.Domain))
}

// removeSite removes everything the root service keeps of a domain outside the home folder.
func (job *job) removeSite(fields rootapi.DomainFields) error {
	if _, err := job.accountOfDomain(fields.Username, fields.Domain); err != nil {
		return err
	}
	if err := job.stageRemoval(siteFile(fields.Domain)); err != nil {
		return err
	}
	if err := job.stageRemoval(poolFile(fields.Domain)); err != nil {
		return err
	}
	if err := job.disableSite(panelFileName(fields.Domain)); err != nil {
		return err
	}
	for _, folder := range []string{passwordsFolderOf(fields.Domain), siteLogsFolderOf(fields.Domain)} {
		if err := job.removeFolder(folder); err != nil {
			return err
		}
	}
	return job.removeRecord(fields.Username, fields.Domain)
}

// removeFolder removes a folder with all in it; one that is not there is fine.
func (job *job) removeFolder(folder string) error {
	isThere, err := exists(job.path(folder))
	if err != nil || !isThere {
		return err
	}
	if err := os.RemoveAll(job.path(folder)); err != nil {
		return err
	}
	job.say("removed %s", folder)
	return nil
}

type defaultSiteView struct {
	Address string
	// Label makes the site's name: an address is no hostname label with its periods.
	Label string
}

func (job *job) writeDefaultSites(fields rootapi.DefaultSitesFields) error {
	if len(fields.Addresses) > maxDefaultSiteAddresses {
		return errTooManyAddresses
	}
	sites := make([]defaultSiteView, 0, len(fields.Addresses))
	for _, address := range fields.Addresses {
		if err := siterules.CheckAddress(address); err != nil {
			return err
		}
		sites = append(sites, defaultSiteView{Address: address, Label: strings.ReplaceAll(address, ".", "-")})
	}
	if err := checkOnce("address", fields.Addresses); err != nil {
		return err
	}
	content, err := render(defaultSitesTemplate, sites)
	if err != nil {
		return err
	}
	if err := job.stage(filepath.Join(sitesAvailableFolder, defaultSitesFileName), content); err != nil {
		return err
	}
	return job.enableSite(defaultSitesFileName)
}

// makeGroupFolder makes a folder that one group gets into and nobody else but root.
func (job *job) makeGroupFolder(folder, groupName string) error {
	path := job.path(folder)
	if err := os.Mkdir(path, groupFolderMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := job.system.SetGroup(path, groupName); err != nil {
		return err
	}
	// Mkdir takes the umask off the mode.
	return os.Chmod(path, groupFolderMode)
}

// matchPasswordFiles makes the password file of every protected folder that has none, empty, and
// removes the files of folders that are no longer protected. The passwords are in these files
// and nowhere else; htpasswd keeps owner, group and mode when it changes one.
func (job *job) matchPasswordFiles(domain string, protectedFolders []rootapi.ProtectedFolder) error {
	folder := passwordsFolderOf(domain)
	if err := job.makeGroupFolder(folder, webServerGroup); err != nil {
		return err
	}
	isWanted := make(map[string]bool, len(protectedFolders))
	for _, protected := range protectedFolders {
		isWanted[strconv.Itoa(protected.Number)] = true
		if err := job.makePasswordFile(passwordFile(domain, protected.Number)); err != nil {
			return err
		}
	}
	files, err := os.ReadDir(job.path(folder))
	if err != nil {
		return err
	}
	for _, file := range files {
		if isWanted[file.Name()] {
			continue
		}
		if err := os.Remove(filepath.Join(job.path(folder), file.Name())); err != nil {
			return err
		}
		job.say("removed %s", filepath.Join(folder, file.Name()))
	}
	return nil
}

func (job *job) makePasswordFile(file string) error {
	path := job.path(file)
	created, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, groupFileMode)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	// OpenFile takes the umask off the mode.
	if err := errors.Join(created.Chmod(groupFileMode), created.Close()); err != nil {
		return err
	}
	if err := job.system.SetGroup(path, webServerGroup); err != nil {
		return err
	}
	job.say("made %s", file)
	return nil
}

// enableSite makes the link in sites-enabled that has the web server read a site file, as
// Ubuntu's a2ensite makes it.
func (job *job) enableSite(fileName string) error {
	link := filepath.Join(job.path(sitesEnabledFolder), fileName)
	target := "../sites-available/" + fileName
	if current, err := os.Readlink(link); err == nil && current == target {
		return nil
	}
	if err := os.Remove(link); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Symlink(target, link)
}

func (job *job) disableSite(fileName string) error {
	err := os.Remove(filepath.Join(job.path(sitesEnabledFolder), fileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// matchSitesToFiles makes the links and the log folders what the panel's site files need, after
// site files were put back: a file that came back gets its link and its log folder again (the
// web server does not start without the folder of a log it is told to write), and the link of
// a file that went again goes with it.
func (job *job) matchSitesToFiles() error {
	siteFiles, err := os.ReadDir(job.path(sitesAvailableFolder))
	if err != nil {
		return err
	}
	for _, siteFile := range siteFiles {
		if !isPanelConfiguration(siteFile.Name()) {
			continue
		}
		if err := job.enableSite(siteFile.Name()); err != nil {
			return err
		}
		if domain, isOfDomain := domainOfPanelFile(siteFile.Name()); isOfDomain {
			if err := job.makeGroupFolder(siteLogsFolderOf(domain), webGroup); err != nil {
				return err
			}
		}
	}
	links, err := os.ReadDir(job.path(sitesEnabledFolder))
	if err != nil {
		return err
	}
	for _, link := range links {
		if !isPanelConfiguration(link.Name()) {
			continue
		}
		hasFile, err := exists(filepath.Join(job.path(sitesAvailableFolder), link.Name()))
		if err != nil {
			return err
		}
		if !hasFile {
			if err := job.disableSite(link.Name()); err != nil {
				return err
			}
		}
	}
	return nil
}
