package rootapi

// The fields of each operation. The root service refuses a request whose fields hold a member that
// is not in the struct of its operation, a member twice, or one in other capitals.

// UserFields are the fields of create_user, delete_user, end_account_processes and remove_crontab.
type UserFields struct {
	Username string `json:"username"`
}

// DomainFields are the fields of make_site_folders, remove_site_folders, remove_site,
// read_error_pages, remove_zones, remove_all_ftp, remove_mail_domain and read_mail_usage: a domain
// and the account it belongs to.
// remove_all_ftp alone takes an empty domain, for every FTP account of the account.
type DomainFields struct {
	Username string `json:"username"`
	Domain   string `json:"domain"`
}

// SubdomainFields are the fields of make_subdomain_folder and remove_subdomain_folder.
type SubdomainFields struct {
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Label    string `json:"label"`
}

// PHPPoolFields are the fields of write_php_pool: the PHP settings of one domain.
type PHPPoolFields struct {
	Username   string         `json:"username"`
	Domain     string         `json:"domain"`
	MemoryMB   int            `json:"memory_mb"`
	UploadMB   int            `json:"upload_mb"`
	RunSeconds int            `json:"run_seconds"`
	OPcache    bool           `json:"opcache"`
	ShowErrors bool           `json:"show_errors"`
	Extra      []ExtraSetting `json:"extra"`
}

// ExtraSetting is one extra php.ini line of a domain.
type ExtraSetting struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// SiteFields are the fields of write_site: the whole description of one domain's site.
type SiteFields struct {
	Username string `json:"username"`
	Domain   string `json:"domain"`
	// Address is the account's address, which every site of the file answers on.
	Address   string `json:"address"`
	Suspended bool   `json:"suspended"`
	// CGI says whether the account's limits have CGI ticked.
	CGI        bool              `json:"cgi"`
	Subdomains []string          `json:"subdomains"`
	Pointers   []Pointer         `json:"pointers"`
	Redirects  []Redirect        `json:"redirects"`
	MimeTypes  []MimeType        `json:"mime_types"`
	Handlers   []Handler         `json:"handlers"`
	Protected  []ProtectedFolder `json:"protected"`
	// SSL says whether the account's limits have SSL ticked. Its sites are then written for port
	// 443 too, on a server whose web server has mod_ssl.
	SSL bool `json:"ssl"`
	// Certificate is the pair the sites on port 443 serve: CertificateServer or CertificateOwn.
	Certificate string `json:"certificate"`
	// HTTPSRedirect is 301 or 302 when the sites on port 80 send the names the domain's own pair
	// covers to https, and 0 when they do not. Only with SSL and CertificateOwn.
	HTTPSRedirect int `json:"https_redirect"`
}

// The pairs a domain's sites on port 443 can serve: the server's, or the domain's own in the
// store, which must be there and load.
const (
	CertificateServer = "server"
	CertificateOwn    = "own"
)

// Pointer is a second name of a domain. As an alias the domain's site answers on it; otherwise it
// redirects to the domain.
type Pointer struct {
	Name  string `json:"name"`
	Alias bool   `json:"alias"`
}

type Redirect struct {
	Path        string `json:"path"`
	Destination string `json:"destination"`
	Code        int    `json:"code"`
}

// MimeType is a type and the extensions, without their period, of the files that have it.
type MimeType struct {
	Type       string   `json:"type"`
	Extensions []string `json:"extensions"`
}

// Handler is a handler and the extensions, without their period, of the files it takes.
type Handler struct {
	Handler    string   `json:"handler"`
	Extensions []string `json:"extensions"`
}

// ProtectedFolder is a folder under the domain's public_html that asks for a password.
// Number names its password file and is never given to a second folder.
type ProtectedFolder struct {
	Number int    `json:"number"`
	Path   string `json:"path"`
	Prompt string `json:"prompt"`
}

// DefaultSitesFields are the fields of write_default_sites: every address of the IP manager.
type DefaultSitesFields struct {
	Addresses []string `json:"addresses"`
}

// DirectoryUserFields are the fields of set_directory_user.
type DirectoryUserFields struct {
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Number   int    `json:"number"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

// DirectoryUsersFields are the fields of remove_directory_users.
type DirectoryUsersFields struct {
	Username string   `json:"username"`
	Domain   string   `json:"domain"`
	Number   int      `json:"number"`
	Names    []string `json:"names"`
}

// ErrorPageFields are the fields of read_error_page and remove_error_page.
type ErrorPageFields struct {
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Code     int    `json:"code"`
}

// ErrorPageTextFields are the fields of write_error_page.
type ErrorPageTextFields struct {
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Code     int    `json:"code"`
	Text     string `json:"text"`
}

// FolderFields are the fields of list_folders. Path is a folder under the domain's public_html;
// the empty path is public_html itself.
type FolderFields struct {
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Path     string `json:"path"`
}

// LogRotationFields are the fields of write_log_rotation.
type LogRotationFields struct {
	// Keep is how many rotated logs of a site stay.
	Keep int `json:"keep"`
}

// ZonesFields are the fields of write_zones: every record of a domain, which the zone of the
// domain and the zone of each of its pointers hold under their own name.
type ZonesFields struct {
	Username string       `json:"username"`
	Domain   string       `json:"domain"`
	Pointers []string     `json:"pointers"`
	Serial   int64        `json:"serial"`
	Records  []ZoneRecord `json:"records"`
}

// ZoneRecord is a record as package dnsrules keeps it: Name is the part before the zone's name,
// "" for the zone itself; Value is the address, the target without its period or the text;
// Priority is that of an MX record and 0 for every other type.
type ZoneRecord struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Value    string `json:"value"`
	Priority int    `json:"priority"`
}

// FTPAccountFields are the fields of set_ftp_account. Access is one of package filerules'
// accesses. The account named after the user has the access "main" and no domain or local part.
type FTPAccountFields struct {
	Username string `json:"username"`
	Access   string `json:"access"`
	Domain   string `json:"domain"`
	Local    string `json:"local"`
	Password string `json:"password"`
	// Locked writes the account so that no password opens it, for an account that is kept out.
	Locked bool `json:"locked"`
}

// FTPAccountsFields are the fields of remove_ftp_accounts: FTP accounts of one domain, by the
// part of their sign-in name in front of "@".
type FTPAccountsFields struct {
	Username string   `json:"username"`
	Domain   string   `json:"domain"`
	Locals   []string `json:"locals"`
}

// LockFTPFields are the fields of lock_ftp.
type LockFTPFields struct {
	Username string `json:"username"`
	Locked   bool   `json:"locked"`
}

// FTPServerFields are the fields of write_ftp_server: the two settings it takes and every domain
// that has anonymous FTP.
type FTPServerFields struct {
	StallSeconds         int            `json:"stall_seconds"`
	AnonymousUploadBytes int64          `json:"anonymous_upload_bytes"`
	Anonymous            []AnonymousFTP `json:"anonymous"`
}

// AnonymousFTP is a domain whose anonymous visitors are served on the account's own address.
type AnonymousFTP struct {
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Address  string `json:"address"`
	Upload   bool   `json:"upload"`
}

// NoFields are the fields of reload_php, reload_web_server and reload_name_server.
type NoFields struct{}
