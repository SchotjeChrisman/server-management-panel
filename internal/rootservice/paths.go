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
	// The mail servers' part, which the install step makes: a folder of files for Exim, which it
	// reads through its group, and one for Dovecot, which root reads; and Exim's whole
	// configuration, which Exim looks for first.
	mailFolder               = "/etc/exim4/server-panel"
	mailHostnameFile         = mailFolder + "/hostname"
	mailCertificateFile      = mailFolder + "/tls/cert.pem"
	mailKeyFile              = mailFolder + "/tls/key.pem"
	mailNamesFile            = mailFolder + "/names"
	mailLocalFile            = mailFolder + "/local"
	mailKeptOutFile          = mailFolder + "/kept_out"
	mailDomainsFolder        = mailFolder + "/domains"
	eximConfigurationFile    = "/etc/exim4/exim4.conf"
	dovecotFolder            = "/etc/dovecot/server-panel"
	dovecotConfigurationFile = dovecotFolder + "/dovecot.conf"
	dovecotPasswdFile        = dovecotFolder + "/passwd"
	dovecotLockedFile        = dovecotFolder + "/locked"
	// mailNotesFolder holds a folder per domain in which Exim notes whom an automatic reply
	// answered; Exim writes there as its own user.
	mailNotesFolder = "/var/spool/exim4/server-panel"
	eximUser        = "Debian-exim"
	eximGroup       = "Debian-exim"
	dovecotGroup    = "dovecot"
	rootGroup       = "root"
	// mailTextSuffix ends the file of an autoresponder's or vacation message's text, in a folder
	// named after its kind; a note of Exim's ends in a period and the kind.
	mailTextSuffix = ".txt"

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

func mailDomainFolder(domain string) string {
	return mailDomainsFolder + "/" + domain
}

// mailTextFolder is where the texts of one kind of automatic reply of a domain are.
func mailTextFolder(domain, kind string) string {
	return mailDomainFolder(domain) + "/" + kind
}

func mailTextFile(domain, kind, name string) string {
	return mailTextFolder(domain, kind) + "/" + name + mailTextSuffix
}

func mailNotesFolderOf(domain string) string {
	return mailNotesFolder + "/" + domain
}
