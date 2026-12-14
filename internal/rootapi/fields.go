package rootapi

// The fields of each operation. The root service refuses a request whose fields hold a member that
// is not in the struct of its operation, a member twice, or one in other capitals.

// UserFields are the fields of create_user and delete_user.
type UserFields struct {
	Username string `json:"username"`
}

// DomainFields are the fields of make_site_folders, remove_site_folders, remove_site,
// read_error_pages and remove_zones: a domain and the account it belongs to.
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
}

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

// NoFields are the fields of reload_php, reload_web_server and reload_name_server.
type NoFields struct{}
