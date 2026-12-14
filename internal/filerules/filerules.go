// Package filerules holds the rules on what the file manager and FTP are given: a file name, a
// path in a home folder, permission digits, an FTP account's local part, password and access, and
// the text the editor takes. The web part checks what a person typed with these functions, and
// the root service checks every field of a request with the same ones again before it touches the
// system. All of them are pure, and the package uses nothing else of the panel.
//
// A file name and a path travel as JSON strings to Go functions and never to a shell, a program's
// arguments or a configuration file, so their rules let in everything a file system takes but
// control characters. An FTP local part and password do reach a file and a program's input, and
// their rules are narrow. An error is a sentence to show at the field.
package filerules

const (
	// MaxTickedNames is the most rows of one folder a single request works on.
	MaxTickedNames = 100
	// MaxListedEntries is the most entries of one folder a listing holds.
	MaxListedEntries = 10000
	// MaxCopiedEntries is the most files and folders one copy makes.
	MaxCopiedEntries = 100000
	// MaxFTPAccountsPerDomain is the most FTP accounts one domain has, beside the package limit.
	MaxFTPAccountsPerDomain = 100
	// MaxAnonymousFTPDomains is the most domains with anonymous FTP on the server: one per address,
	// and the server has at most 256 addresses.
	MaxAnonymousFTPDomains = 256
)
