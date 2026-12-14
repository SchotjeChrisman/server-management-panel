package mailserver

import (
	_ "embed"
	"strings"
)

// The two files are the plan's, as they were tried; Exim's names the hostname and nothing else
// that can change, Dovecot's nothing at all. Exim's own test passes a broken expansion, so the
// golden files and the container run are what hold them.
var (
	//go:embed templates/exim4.conf.tmpl
	eximTemplate string
	//go:embed templates/dovecot.conf
	dovecotConfiguration string
)

const hostnamePlaceholder = "<hostname>"

// EximConfiguration returns Exim's whole configuration for the server's hostname, which must have
// passed the hostname rule.
func EximConfiguration(hostname string) []byte {
	return []byte(strings.Replace(eximTemplate, hostnamePlaceholder, hostname, 1))
}

// DovecotConfiguration returns Dovecot's whole configuration.
func DovecotConfiguration() []byte {
	return []byte(dovecotConfiguration)
}
