// Package sitelogs reads the logs the web server writes for the sites: the end of a log that is
// being written, narrowed to a time and a text, and the rotated logs logrotate left beside it.
// It only reads, as the program it runs in, and it uses nothing else of the panel.
//
// A log line holds what visitors sent. Nothing here makes it safe for a page: whoever shows a
// line escapes it.
package sitelogs

import (
	"path/filepath"
	"time"
)

// Folder is where the logs of all sites are, one folder per domain.
type Folder struct {
	Path string
	// Zone is the time zone the web server writes the moments of its error log in, which
	// carry no offset of their own: the server's.
	Zone *time.Location
}

// Kind is one of the two logs a site has.
type Kind int

const (
	// Visits is the access log, in the panel's format: Apache's combined with the microseconds
	// the answer took at its end.
	Visits Kind = iota
	// Errors is the error log.
	Errors
)

// Log names one log of a domain.
type Log struct {
	Domain string
	// Subdomain is the label of the subdomain whose site wrote the log; empty: the domain's own.
	Subdomain string
	Kind      Kind
}

// The two files of a site, as the root service's site file names them. A subdomain's have its
// label in front.
const (
	visitsFile = "access.log"
	errorsFile = "error.log"
)

func (log Log) fileName() string {
	name := visitsFile
	if log.Kind == Errors {
		name = errorsFile
	}
	if log.Subdomain != "" {
		return log.Subdomain + "." + name
	}
	return name
}

// PathOf is the path of a log.
func (folder Folder) PathOf(log Log) string {
	return filepath.Join(folder.of(log.Domain), log.fileName())
}

func (folder Folder) of(domain string) string {
	return filepath.Join(folder.Path, domain)
}
