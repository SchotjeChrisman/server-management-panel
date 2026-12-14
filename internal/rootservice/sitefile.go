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

var templates = template.Must(template.ParseFS(templateFiles, "templates/*.tmpl"))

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
	// AliasPointers are the pointers the domain's own site answers on, RedirectingPointers the
	// ones that send their visitors to the domain.
	AliasPointers       []string
	RedirectingPointers []string
	Subdomains          []string
	Redirects           []redirectView
	Handlers            []handlerView
	MimeTypes           []mimeTypeView
	ErrorPageCodes      []int
	ProtectedFolders    []protectedFolderView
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

// siteFileContent returns the site file of a request that passed checkSite.
func siteFileContent(site rootapi.SiteFields) ([]byte, error) {
	publicFolder := homeFolders + site.Username + "/" + publicFolderOf(site.Domain)
	view := siteView{
		Username:       site.Username,
		Domain:         site.Domain,
		Address:        site.Address,
		IsSuspended:    site.Suspended,
		HasCGI:         site.CGI,
		PublicFolder:   publicFolder,
		LogsFolder:     siteLogsFolderOf(site.Domain),
		PHPSocket:      phpSocket(site.Domain),
		Subdomains:     site.Subdomains,
		Redirects:      redirectViews(site.Redirects),
		ErrorPageCodes: siterules.ErrorPageCodes(),
	}
	for _, pointer := range site.Pointers {
		if pointer.Alias {
			view.AliasPointers = append(view.AliasPointers, pointer.Name)
		} else {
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
		return "^/"
	}
	plainPath, hasStar := siterules.SplitRedirectPath(path)
	pattern := "^" + strings.ReplaceAll(plainPath, ".", `\.`)
	if hasStar {
		return pattern + "/(.*)$"
	}
	return pattern + "/?$"
}
