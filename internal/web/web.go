// Package web holds the pages of the panel: the embedded stylesheet, fonts
// and script, the templates every page is built from, and the routes with
// their handlers.
//
// Where what is:
//
//	routes.go    NewHandler: every route, and the guards around all of them
//	session.go   the session cookie, and "at", which lets a route be used at one level only
//	answer.go    how a handler answers: a page, a form with its error, a refusal, a failure
//	public.go    the pages without a level: first run, sign in, sign out
//	admin.go, reseller.go, user.go   the pages of each level, each with its routes
//	home.go      what the three home pages share
//	frame.go, parts.go   the data the templates take
//
// Admin level and Reseller level have the same kinds of page, so each kind is written once:
//
//	accountpages.go    what the pages about the accounts of one role are, and their routes
//	accountlist.go     the list with ticked rows, suspend and delete
//	createaccount.go   the create form and the page that says what was created
//	oneaccount.go      the page of one account
//	modifyaccount.go   its Modify page: give a package, or set the limits by hand
//	packages.go        the list of packages, Add package and delete
//	limits.go          the limit fields that Add package and Modify share
//	setpassword.go     setting the password of another account
//	tickedlist.go      what the two kinds of list share
package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed static
var staticFiles embed.FS

//go:embed templates
var templateFiles embed.FS

const (
	sharedTemplateFiles = "templates/*.html"
	pageTemplateFiles   = "templates/pages/*.html"
	pageFileSuffix      = ".html"
)

// shared holds the two frames and every part.
var shared = template.Must(template.ParseFS(templateFiles, sharedTemplateFiles))

// pages holds every page by name. A broken template stops the program when it
// starts, not at the first visitor.
var pages = mustParsePages()

// mustParsePages gives every page its own copy of the shared templates,
// because each page defines a "content" of its own.
func mustParsePages() map[string]*template.Template {
	files, err := fs.Glob(templateFiles, pageTemplateFiles)
	if err != nil {
		panic(err)
	}
	parsed := make(map[string]*template.Template)
	for _, file := range files {
		copyOfShared := template.Must(shared.Clone())
		withPage := template.Must(copyOfShared.ParseFS(templateFiles, file))
		fileName := path.Base(file)
		parsed[strings.TrimSuffix(fileName, pageFileSuffix)] = withPage.Lookup(fileName)
	}
	return parsed
}

// StaticFiles serves the embedded stylesheets, fonts and script. Register it
// for "GET /static/".
func StaticFiles() http.Handler {
	files := http.FileServerFS(staticFiles)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The file server answers a folder with a list of its files; a path that ends in "/" is
		// a folder, and a folder asked for without it is sent to that path first.
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
}

// Render writes the page with the given name: the name of its file in
// templates/pages without ".html". Nothing is written when rendering fails,
// so the caller can still answer with an error page.
func Render(w io.Writer, page string, data any) error {
	tmpl, found := pages[page]
	if !found {
		return fmt.Errorf("web: no page named %q", page)
	}
	var html bytes.Buffer
	if err := tmpl.Execute(&html, data); err != nil {
		return fmt.Errorf("web: render page %q: %w", page, err)
	}
	_, err := w.Write(html.Bytes())
	return err
}
