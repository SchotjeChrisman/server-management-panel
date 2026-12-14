package rootservice

import (
	"io/fs"
	"strings"

	"serverpanel/internal/rootapi"
)

// Where the root service keeps the configuration of the sites. Everything here belongs to root.
const (
	sitesAvailableFolder = "/etc/apache2/sites-available"
	sitesEnabledFolder   = "/etc/apache2/sites-enabled"
	poolsFolder          = "/etc/php/8.5/fpm/pool.d"
	// recordsFolder holds an empty file <username>/<domain> per domain: the root service's own
	// record of whose domain it is.
	recordsFolder   = "/etc/server-panel/sites"
	passwordsFolder = "/etc/server-panel/htpasswd"
	siteLogsFolder  = rootapi.SiteLogsFolder
	logRotationFile = "/etc/logrotate.d/server-panel-sites"
	// The name server's part, which the install step makes: a folder per domain with a zone file
	// per zone name, and the list of zones that named.conf.local includes.
	nameServerFolder = "/etc/bind/server-panel"
	zonesFolder      = nameServerFolder + "/zones"
	zoneListFileName = "zones.conf"
	zoneListFile     = nameServerFolder + "/" + zoneListFileName
	zoneFileSuffix   = ".db"
	// The FTP server's part, which the install step makes and nothing of Ubuntu's package reads:
	// the server's whole configuration and the file of FTP accounts it reads at every sign-in.
	ftpFolder      = "/etc/proftpd/server-panel"
	ftpServerFile  = ftpFolder + "/proftpd.conf"
	ftpAccountFile = ftpFolder + "/ftpd.passwd"

	panelFilePrefix      = "panel-"
	configurationSuffix  = ".conf"
	defaultSitesFileName = "000-panel-default.conf"

	// webServerGroup is the group Apache runs as, webGroup the one panel-web runs as.
	webServerGroup = "www-data"
	webGroup       = "panel"

	configurationFileMode fs.FileMode = 0o644
	configurationDirMode  fs.FileMode = 0o755
	// Apache and panel-web get into the folders of passwords and logs through their group.
	groupFolderMode fs.FileMode = 0o750
	groupFileMode   fs.FileMode = 0o640
)

// panelFileName is the name of a domain's file among the web server's sites and among PHP's pools.
func panelFileName(domain string) string {
	return panelFilePrefix + domain + configurationSuffix
}

func siteFile(domain string) string {
	return sitesAvailableFolder + "/" + panelFileName(domain)
}

func poolFile(domain string) string {
	return poolsFolder + "/" + panelFileName(domain)
}

func passwordsFolderOf(domain string) string {
	return passwordsFolder + "/" + domain
}

func siteLogsFolderOf(domain string) string {
	return siteLogsFolder + "/" + domain
}

func zonesFolderOf(domain string) string {
	return zonesFolder + "/" + domain
}

// zoneFile is the file of one zone of a domain: the domain's own or a pointer's.
func zoneFile(domain, zone string) string {
	return zonesFolderOf(domain) + "/" + zone + zoneFileSuffix
}

// isPanelConfiguration says whether a file in a folder the panel shares with others (Ubuntu's own
// sites and pool) is one the root service wrote.
func isPanelConfiguration(fileName string) bool {
	if fileName == defaultSitesFileName {
		return true
	}
	return strings.HasPrefix(fileName, panelFilePrefix) && strings.HasSuffix(fileName, configurationSuffix)
}

// domainOfPanelFile returns the domain a site file or pool file is for.
func domainOfPanelFile(fileName string) (domain string, isOfDomain bool) {
	if fileName == defaultSitesFileName || !isPanelConfiguration(fileName) {
		return "", false
	}
	return strings.TrimSuffix(strings.TrimPrefix(fileName, panelFilePrefix), configurationSuffix), true
}
