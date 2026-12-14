package rootservice

import (
	"bytes"
	"embed"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// The configuration files the root service writes are text/template files. Nothing is escaped:
// every value in them passed its rule before it got here.
//
//go:embed templates/*.tmpl
var templateFiles embed.FS

var templates = template.Must(template.New("").Funcs(template.FuncMap{
	"challengeLookAhead": func() string { return challengeLookAhead },
}).ParseFS(templateFiles, "templates/*.tmpl"))

// challengeLookAhead begins every pattern of a redirect the root service writes, after its "^":
// no redirect takes the challenge path, which the alias of the certificates' install step serves
// to Let's Encrypt under every name.
const challengeLookAhead = `(?!/\.well-known/acme-challenge/)`

const (
	siteTemplate         = "site.conf.tmpl"
	poolTemplate         = "pool.conf.tmpl"
	defaultSitesTemplate = "default-sites.conf.tmpl"
	logRotationTemplate  = "log-rotation.tmpl"
)

func render(templateName string, view any) ([]byte, error) {
	var content bytes.Buffer
	err := templates.ExecuteTemplate(&content, templateName, view)
	return content.Bytes(), err
}

// phpSocket is where the PHP pool of a domain listens and the domain's site sends its PHP files.
func phpSocket(domain string) string {
	return "/run/php/" + panelFilePrefix + domain + ".sock"
}

// siteView is what the site template is filled with.
type siteView struct {
	Username    string
	Domain      string
	Address     string
	IsSuspended bool
	HasCGI      bool
	// RunsCGIByExtension is true when a handler row makes scripts of files by their extension,
	// which needs ExecCGI; the cgi-bin folder runs scripts without it.
	RunsCGIByExtension bool
	PublicFolder       string
	LogsFolder         string
	PHPSocket          string
	// Hosts are the sites of the domain itself and of its subdomains, in the file's order.
	Hosts []hostView
	// RedirectingPointers are the pointers that send their visitors to the domain.
	RedirectingPointers []string
	Redirects           []redirectView
	Handlers            []handlerView
	MimeTypes           []mimeTypeView
	ErrorPageCodes      []int
	ProtectedFolders    []protectedFolderView
	Ports               []portView
}

// portView is a port every site of a file is written for.
type portView struct {
	Number int
	// Scheme is that of the address a pointer's site sends its visitors to, so they stay on the
	// port they came by.
	Scheme string
	// PairFile is the pair the sites on this port serve; it is empty for plain HTTP.
	PairFile string
}

// hostView is one site of the domain itself or of one of its subdomains, on one port.
type hostView struct {
	Port portView
	// Names are the names it answers on, the first of them as its ServerName.
	Names []string
	// Subdomain is the label of the subdomain it is for, and empty for the domain's own site.
	Subdomain string
	// HTTPSRedirectCode, when not 0, has it send every visitor to https in place of serving.
	HTTPSRedirectCode int
}

func (host hostView) ServerName() string {
	return host.Names[0]
}

func (host hostView) ServerAliases() string {
	return strings.Join(host.Names[1:], " ")
}

// httpsRedirect is what the sites on port 80 do about https: with Code 0 nothing, else they send
// the names covers says yes to there with that code.
type httpsRedirect struct {
	Code   int
	covers func(name string) bool
}

// split parts names into those the redirect sends to https and those it leaves on http.
func (redirect httpsRedirect) split(names []string) (covered, uncovered []string) {
	for _, name := range names {
		if redirect.Code != 0 && redirect.covers(name) {
			covered = append(covered, name)
		} else {
			uncovered = append(uncovered, name)
		}
	}
	return covered, uncovered
}

// hostsOf is one site on each port. With the redirect its site on port 80 is two: the first
// sends the covered names to https, the second serves the others whole. A name a certificate does
// not cover is never sent there, since it would land on a certificate for other names.
func hostsOf(names []string, subdomain string, ports []portView, toHTTPS httpsRedirect) []hostView {
	var hosts []hostView
	for _, port := range ports {
		isPlainHTTP := port.PairFile == ""
		if !isPlainHTTP || toHTTPS.Code == 0 {
			hosts = append(hosts, hostView{Port: port, Names: names, Subdomain: subdomain})
			continue
		}
		covered, uncovered := toHTTPS.split(names)
		if len(covered) > 0 {
			hosts = append(hosts, hostView{Port: port, Names: covered, Subdomain: subdomain, HTTPSRedirectCode: toHTTPS.Code})
		}
		if len(uncovered) > 0 {
			hosts = append(hosts, hostView{Port: port, Names: uncovered, Subdomain: subdomain})
		}
	}
	return hosts
}

// domainSiteNames are the names the domain's own site answers on: the domain, each alias pointer,
// and the "www." name of each.
func domainSiteNames(site rootapi.SiteFields) []string {
	names := []string{site.Domain, "www." + site.Domain}
	for _, pointer := range site.Pointers {
		if pointer.Alias {
			names = append(names, pointer.Name, "www."+pointer.Name)
		}
	}
	return names
}

func subdomainName(site rootapi.SiteFields, label string) string {
	return label + "." + site.Domain
}

// namesLeftOnHTTP are the names of the domain's own site and of its subdomains that the redirect
// to https leaves on http.
func namesLeftOnHTTP(site rootapi.SiteFields, toHTTPS httpsRedirect) []string {
	names := domainSiteNames(site)
	for _, label := range site.Subdomains {
		names = append(names, subdomainName(site, label))
	}
	_, uncovered := toHTTPS.split(names)
	return uncovered
}

// portsServing is port 80, and port 443 with the pair when there is one.
func portsServing(pairFile string) []portView {
	ports := []portView{{Number: 80, Scheme: "http"}}
	if pairFile != "" {
		ports = append(ports, portView{Number: 443, Scheme: "https", PairFile: pairFile})
	}
	return ports
}

type redirectView struct {
	Code        int
	Pattern     string
	Destination string
}

type handlerView struct {
	Handler string
	// Extensions are joined for a pattern: "cgi|pl".
	Extensions string
}

type mimeTypeView struct {
	Type string
	// Extensions are written as AddType takes them: ".one .two".
	Extensions string
}

type protectedFolderView struct {
	Folder       string
	Prompt       string
	PasswordFile string
}

// siteFileContent returns the site file of a request that passed checkSite. tlsPairFile is the
// pair its sites on port 443 serve, and empty when the domain is not served on 443; toHTTPS is
// what its sites on port 80 do about https.
func siteFileContent(site rootapi.SiteFields, tlsPairFile string, toHTTPS httpsRedirect) ([]byte, error) {
	publicFolder := homeFolders + site.Username + "/" + publicFolderOf(site.Domain)
	ports := portsServing(tlsPairFile)
	view := siteView{
		Username:       site.Username,
		Domain:         site.Domain,
		Address:        site.Address,
		IsSuspended:    site.Suspended,
		HasCGI:         site.CGI,
		PublicFolder:   publicFolder,
		LogsFolder:     siteLogsFolderOf(site.Domain),
		PHPSocket:      phpSocket(site.Domain),
		Hosts:          hostsOf(domainSiteNames(site), "", ports, toHTTPS),
		Redirects:      redirectViews(site.Redirects),
		ErrorPageCodes: siterules.ErrorPageCodes(),
		Ports:          ports,
	}
	for _, label := range site.Subdomains {
		view.Hosts = append(view.Hosts, hostsOf([]string{subdomainName(site, label)}, label, ports, toHTTPS)...)
	}
	for _, pointer := range site.Pointers {
		if !pointer.Alias {
			view.RedirectingPointers = append(view.RedirectingPointers, pointer.Name)
		}
	}
	for _, handler := range site.Handlers {
		view.RunsCGIByExtension = view.RunsCGIByExtension || handler.Handler == siterules.HandlerCGIScript
		view.Handlers = append(view.Handlers, handlerView{Handler: handler.Handler, Extensions: strings.Join(handler.Extensions, "|")})
	}
	for _, mimeType := range site.MimeTypes {
		view.MimeTypes = append(view.MimeTypes, mimeTypeView{Type: mimeType.Type, Extensions: "." + strings.Join(mimeType.Extensions, " .")})
	}
	for _, protected := range site.Protected {
		folder := publicFolder
		if protected.Path != "" {
			folder += "/" + protected.Path
		}
		view.ProtectedFolders = append(view.ProtectedFolders, protectedFolderView{
			Folder:       folder,
			Prompt:       protected.Prompt,
			PasswordFile: passwordFile(site.Domain, protected.Number),
		})
	}
	return render(siteTemplate, view)
}

func passwordFile(domain string, number int) string {
	return passwordsFolderOf(domain) + "/" + strconv.Itoa(number)
}

// The web server takes the first RedirectMatch whose pattern fits, so the patterns that fit the
// most addresses come last: plain paths, then star paths longest first, then "/".
const (
	plainRedirectRank = iota
	starRedirectRank
	wholeSiteRedirectRank
)

const wholeSitePath = "/"

func redirectRank(path string) int {
	if path == wholeSitePath {
		return wholeSiteRedirectRank
	}
	if _, hasStar := siterules.SplitRedirectPath(path); hasStar {
		return starRedirectRank
	}
	return plainRedirectRank
}

func redirectViews(redirects []rootapi.Redirect) []redirectView {
	ordered := slices.Clone(redirects)
	slices.SortStableFunc(ordered, func(one, other rootapi.Redirect) int {
		oneRank, otherRank := redirectRank(one.Path), redirectRank(other.Path)
		if oneRank != otherRank {
			return oneRank - otherRank
		}
		if oneRank == starRedirectRank {
			return len(other.Path) - len(one.Path)
		}
		return 0
	})
	views := make([]redirectView, 0, len(ordered))
	for _, redirect := range ordered {
		views = append(views, redirectView{Code: redirect.Code, Pattern: redirectPattern(redirect.Path), Destination: redirect.Destination})
	}
	return views
}

// redirectPattern makes the regular expression of a redirect's path. A path that passed its
// rule holds one character with a meaning in a pattern, the period.
func redirectPattern(path string) string {
	if path == wholeSitePath {
		return "^" + challengeLookAhead + "/"
	}
	plainPath, hasStar := siterules.SplitRedirectPath(path)
	pattern := "^" + challengeLookAhead + strings.ReplaceAll(plainPath, ".", `\.`)
	if hasStar {
		return pattern + "/(.*)$"
	}
	return pattern + "/?$"
}
