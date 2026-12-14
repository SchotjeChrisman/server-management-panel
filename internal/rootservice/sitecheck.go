package rootservice

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// The rules of a write_site request beyond those of each single value. Their sentences reach the
// form, as the ones of package siterules do.
var (
	errTooManySubdomains = fmt.Errorf("A domain has at most %d subdomains.", siterules.MaxSubdomains)
	errTooManyPointers   = fmt.Errorf("A domain has at most %d pointers.", siterules.MaxPointers)
	errTooManyRedirects  = fmt.Errorf("A domain has at most %d redirects.", siterules.MaxRedirects)
	errTooManyMimeTypes  = fmt.Errorf("A domain has at most %d mime types.", siterules.MaxMimeTypes)
	errTooManyProtected  = fmt.Errorf("A domain has at most %d protected folders.", siterules.MaxProtectedFolders)
	errRedirectLoops     = errors.New("This redirect would send the whole site to itself and never end.")
	errNoFolderNumber    = errors.New("A protected folder has a number of its own, from 1 up.")
	errNameAnswered      = errors.New("Another site answers on this name already.")
	errNoSuchCertificate = fmt.Errorf("The certificate is %s or %s.", rootapi.CertificateServer, rootapi.CertificateOwn)
	errNoHTTPSRedirect   = errors.New("The redirect to https is 0, 301 or 302.")
	errHTTPSRedirectBare = errors.New("The redirect to https needs SSL and a certificate of the domain's own.")
)

// checkSite checks every field of a write_site request but the username, which is checked
// against the system.
func checkSite(site rootapi.SiteFields) error {
	if err := siterules.CheckDomain(site.Domain); err != nil {
		return err
	}
	if err := siterules.CheckAddress(site.Address); err != nil {
		return err
	}
	if err := checkSiteNames(site); err != nil {
		return err
	}
	if site.Certificate != rootapi.CertificateServer && site.Certificate != rootapi.CertificateOwn {
		return errNoSuchCertificate
	}
	if err := checkHTTPSRedirect(site); err != nil {
		return err
	}
	if err := checkRedirects(site); err != nil {
		return err
	}
	if err := checkMimeTypes(site.MimeTypes); err != nil {
		return err
	}
	if err := checkHandlers(site.Handlers, site.CGI); err != nil {
		return err
	}
	return checkProtectedFolders(site.Protected)
}

// checkHTTPSRedirect allows the redirect to https only for a domain served on port 443 with a
// pair of its own: the server's pair is for another name.
func checkHTTPSRedirect(site rootapi.SiteFields) error {
	if site.HTTPSRedirect == 0 {
		return nil
	}
	if siterules.CheckRedirectCode(site.HTTPSRedirect) != nil {
		return errNoHTTPSRedirect
	}
	if !site.SSL || site.Certificate != rootapi.CertificateOwn {
		return errHTTPSRedirectBare
	}
	return nil
}

func checkOnce(what string, values []string) error {
	if value, isRepeated := siterules.Repeated(values); isRepeated {
		return fmt.Errorf("The %s %s is given twice.", what, value)
	}
	return nil
}

func checkSiteNames(site rootapi.SiteFields) error {
	if len(site.Subdomains) > siterules.MaxSubdomains {
		return errTooManySubdomains
	}
	for _, label := range site.Subdomains {
		if err := siterules.CheckSubdomainLabel(label); err != nil {
			return err
		}
	}
	if len(site.Pointers) > siterules.MaxPointers {
		return errTooManyPointers
	}
	for _, pointer := range site.Pointers {
		if err := siterules.CheckDomain(pointer.Name); err != nil {
			return err
		}
	}
	return checkOnce("name", answeredNames(site))
}

// answeredNames returns every name the site file of the request answers on.
func answeredNames(site rootapi.SiteFields) []string {
	pointers := make([]string, 0, len(site.Pointers))
	for _, pointer := range site.Pointers {
		pointers = append(pointers, pointer.Name)
	}
	return siterules.AnsweredNames(site.Domain, pointers, site.Subdomains)
}

func checkRedirects(site rootapi.SiteFields) error {
	if len(site.Redirects) > siterules.MaxRedirects {
		return errTooManyRedirects
	}
	names := answeredNames(site)
	paths := make([]string, 0, len(site.Redirects))
	for _, redirect := range site.Redirects {
		if err := siterules.CheckRedirectPath(redirect.Path); err != nil {
			return err
		}
		if err := siterules.CheckRedirectDestination(redirect.Destination, redirect.Path); err != nil {
			return err
		}
		if err := siterules.CheckRedirectCode(redirect.Code); err != nil {
			return err
		}
		if siterules.RedirectLoops(redirect.Path, redirect.Destination, names) {
			return errRedirectLoops
		}
		paths = append(paths, redirect.Path)
	}
	return checkOnce("redirect path", paths)
}

func checkMimeTypes(mimeTypes []rootapi.MimeType) error {
	if len(mimeTypes) > siterules.MaxMimeTypes {
		return errTooManyMimeTypes
	}
	var types, extensions []string
	for _, mimeType := range mimeTypes {
		if err := siterules.CheckMimeType(mimeType.Type); err != nil {
			return err
		}
		if err := siterules.CheckExtensions(mimeType.Extensions); err != nil {
			return err
		}
		types = append(types, mimeType.Type)
		extensions = append(extensions, mimeType.Extensions...)
	}
	if err := checkOnce("mime type", types); err != nil {
		return err
	}
	return checkOnce("extension", extensions)
}

// checkHandlers needs no cap: a handler occurs once and there are two handlers.
func checkHandlers(handlers []rootapi.Handler, accountHasCGI bool) error {
	var names, extensions []string
	for _, handler := range handlers {
		if err := siterules.CheckHandler(handler.Handler, accountHasCGI); err != nil {
			return err
		}
		if err := siterules.CheckHandlerExtensions(handler.Extensions); err != nil {
			return err
		}
		names = append(names, handler.Handler)
		extensions = append(extensions, handler.Extensions...)
	}
	if err := checkOnce("handler", names); err != nil {
		return err
	}
	return checkOnce("extension", extensions)
}

func checkProtectedFolders(folders []rootapi.ProtectedFolder) error {
	if len(folders) > siterules.MaxProtectedFolders {
		return errTooManyProtected
	}
	var numbers, paths []string
	for _, folder := range folders {
		if folder.Number < 1 {
			return errNoFolderNumber
		}
		if err := siterules.CheckFolderPath(folder.Path); err != nil {
			return err
		}
		if err := siterules.CheckPrompt(folder.Prompt); err != nil {
			return err
		}
		numbers = append(numbers, strconv.Itoa(folder.Number))
		paths = append(paths, "/"+folder.Path)
	}
	if err := checkOnce("folder number", numbers); err != nil {
		return err
	}
	return checkOnce("protected folder", paths)
}

// checkNamesAreFree refuses a name that the site file of another domain answers on, whichever
// account that one belongs to. It reads the files as they are at this moment; the root service
// wrote each from its own template, so a name stands on a ServerName or ServerAlias line and
// nowhere else. The web part checks the same across its database; this check holds whatever the
// web part sends.
func (job *job) checkNamesAreFree(domain string, names []string) error {
	siteFiles, err := os.ReadDir(job.path(sitesAvailableFolder))
	if err != nil {
		return err
	}
	for _, siteFile := range siteFiles {
		otherDomain, isOfDomain := domainOfPanelFile(siteFile.Name())
		if !isOfDomain || otherDomain == domain {
			continue
		}
		content, err := os.ReadFile(filepath.Join(job.path(sitesAvailableFolder), siteFile.Name()))
		if err != nil {
			return err
		}
		if slices.ContainsFunc(namesOfSiteFile(string(content)), func(name string) bool { return slices.Contains(names, name) }) {
			return errNameAnswered
		}
	}
	return nil
}

func namesOfSiteFile(content string) []string {
	var names []string
	for line := range strings.Lines(content) {
		words := strings.Fields(line)
		if len(words) > 1 && (words[0] == "ServerName" || words[0] == "ServerAlias") {
			names = append(names, words[1:]...)
		}
	}
	return names
}
