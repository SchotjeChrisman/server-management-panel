package siterules

import "testing"

func TestCheckHandler(t *testing.T) {
	withCGI := func(handler string) error {
		return CheckHandler(handler, true)
	}
	withoutCGI := func(handler string) error {
		return CheckHandler(handler, false)
	}
	neverTaken := []string{
		"",
		"php",
		"CGI-SCRIPT",
		"cgi-script ",
		" cgi-script",
		"cgi-script\n",
		`"cgi-script"`,
		"cgi-script server-parsed",
		fastCGIProxyHandler,
		"application/x-httpd-cgi",
		"application/x-httpd-php",
		"send-as-is",
		"server-status",
		"server-info",
		"type-map",
		"imap-file",
		"default-handler",
		"none",
		"${APACHE_RUN_USER}",
		"%{file:/etc/passwd}",
		`cgi-script\`,
	}
	checkEach(t, "CheckHandler with CGI", withCGI, []string{HandlerCGIScript, HandlerServerParsed}, neverTaken)
	checkEach(t, "CheckHandler without CGI", withoutCGI, []string{HandlerServerParsed}, append(neverTaken, HandlerCGIScript))
}

// The two names are what Apache knows the handlers by, and they are written into the site file.
func TestHandlerNames(t *testing.T) {
	if HandlerCGIScript != "cgi-script" || HandlerServerParsed != "server-parsed" {
		t.Errorf("handlers are %q and %q, want cgi-script and server-parsed", HandlerCGIScript, HandlerServerParsed)
	}
}

func TestCheckHandlerExtensions(t *testing.T) {
	tests := []struct {
		name       string
		extensions []string
		taken      bool
	}{
		{"two", []string{"cgi", "pl"}, true},
		{"one that only begins with php", []string{"php5"}, true},
		{"php", []string{"php"}, false},
		{"php among others", []string{"cgi", "php", "pl"}, false},
		{"none", nil, false},
		{"one twice", []string{"cgi", "cgi"}, false},
		{"one with a period", []string{".cgi"}, false},
		{"one that closes the pattern", []string{"cgi)$"}, false},
		{"eleven", []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"}, false},
	}
	for _, test := range tests {
		err := CheckHandlerExtensions(test.extensions)
		if taken := err == nil; taken != test.taken {
			t.Errorf("%s: CheckHandlerExtensions(%q) = %v, want taken %v", test.name, test.extensions, err, test.taken)
		}
	}
}
