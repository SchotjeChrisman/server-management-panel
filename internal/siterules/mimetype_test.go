package siterules

import (
	"slices"
	"strings"
	"testing"
)

const fastCGIProxyHandler = "proxy:unix:/run/php/x.sock|fcgi://localhost"

func TestCheckMimeType(t *testing.T) {
	taken := []string{
		"application/pdf",
		"application/vnd.ms-excel",
		"application/1d-interleaved-parityfec",
		"application/x-custom",
		"application/x-http",
		"application/x-type",
		"text/x-serverparsed",
		"audio/mpeg",
		"font/woff2",
		"image/svg+xml",
		"message/rfc822",
		"model/gltf+json",
		"multipart/mixed",
		"text/plain",
		"video/mp4",
		"text/" + strings.Repeat("a", 64),
	}
	refused := []string{
		"",
		"application",
		"application/",
		"/pdf",
		"pdf",
		"application/x-httpd-cgi",
		"application/x-httpd-php",
		"application/x-httpd-status",
		"application/x-httpd",
		"application/x-type-map",
		"text/x-server-parsed-html",
		"image/x-httpd-cgi",
		"httpd/send-as-is",
		"httpd/unix-directory",
		"chemical/x-pdb",
		"x-world/x-vrml",
		fastCGIProxyHandler,
		"application/" + fastCGIProxyHandler,
		"Application/pdf",
		"application/PDF",
		"application/pdf/x",
		"application/.pdf",
		"application/-pdf",
		"application/+pdf",
		" application/pdf",
		"application/pdf ",
		"application/p df",
		"application/pdf .php",
		"application/pdf;charset=utf-8",
		"application/*",
		"application/pdf\n",
		"application/pdf\r\nSetHandler cgi-script",
		"application/pdf\x00",
		`application/pd"f`,
		`application/pd\f`,
		"application/${APACHE_RUN_USER}",
		"application/%{file:/etc/passwd}",
		"application/$2",
		"application/pdé",
		"text/" + strings.Repeat("a", 65),
	}
	checkEach(t, "CheckMimeType", CheckMimeType, taken, refused)
}

func TestCheckExtensions(t *testing.T) {
	oneExtension := func(extension string) error {
		return CheckExtensions([]string{extension})
	}
	taken := []string{"html", "a", "7z", "mp4", "php", strings.Repeat("a", 16)}
	refused := []string{
		"",
		".html",
		"HTML",
		"tar.gz",
		"a b",
		"a-b",
		"a_b",
		"a|b",
		"a)",
		"a$",
		"*",
		strings.Repeat("a", 17),
		"a\n",
		"a\x00",
		`a"`,
		`a\`,
		"${APACHE_RUN_USER}",
		"%{file:/etc/passwd}",
		"$2",
		"é",
	}
	checkEach(t, "CheckExtensions of one", oneExtension, taken, refused)

	ten := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	lists := []struct {
		name       string
		extensions []string
		taken      bool
	}{
		{"two", []string{"html", "htm"}, true},
		{"ten", ten, true},
		{"none", nil, false},
		{"an empty list", []string{}, false},
		{"eleven", append(slices.Clone(ten), "k"), false},
		{"one twice", []string{"html", "htm", "html"}, false},
		{"an empty one among others", []string{"html", ""}, false},
	}
	for _, test := range lists {
		err := CheckExtensions(test.extensions)
		if taken := err == nil; taken != test.taken {
			t.Errorf("%s: CheckExtensions(%q) = %v, want taken %v", test.name, test.extensions, err, test.taken)
		}
	}
}

func TestParseExtensions(t *testing.T) {
	taken := []struct {
		typed string
		want  []string
	}{
		{"html", []string{"html"}},
		{"html htm", []string{"html", "htm"}},
		{"a b c d e f g h i j", []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}},
	}
	for _, test := range taken {
		extensions, err := ParseExtensions(test.typed)
		if err != nil || !slices.Equal(extensions, test.want) {
			t.Errorf("ParseExtensions(%q) = %q, %v; want %q", test.typed, extensions, err, test.want)
		}
	}

	refused := []string{
		"",
		" ",
		" html",
		"html ",
		"html  htm",
		"html,htm",
		"html, htm",
		"html\thtm",
		"html\nhtm",
		"html\r\nhtm",
		".html .htm",
		"html html",
		"a b c d e f g h i j k",
	}
	for _, typed := range refused {
		if extensions, err := ParseExtensions(typed); err == nil {
			t.Errorf("ParseExtensions(%q) = %q, want it refused", typed, extensions)
		}
	}
}
