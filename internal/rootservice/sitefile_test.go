package rootservice

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

var updateGolden = flag.Bool("update", false, "write the golden files anew from what the templates make now")

// checkGolden compares content with the golden file of that name. The golden files were read
// line by line against the plan when they were made; run the tests with -update only after
// doing the same with a change.
func checkGolden(t *testing.T, name string, content []byte) {
	t.Helper()
	golden := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.WriteFile(golden, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != string(want) {
		t.Errorf("%s is not what the template makes now:\n%s", golden, content)
	}
}

// fullSite has everything a site can have.
func fullSite() rootapi.SiteFields {
	return rootapi.SiteFields{
		Username:   alice,
		Domain:     aliceDomain,
		Address:    address,
		CGI:        true,
		Subdomains: []string{"blog", "shop"},
		Pointers: []rootapi.Pointer{
			{Name: "example.net", Alias: true},
			{Name: "example.com", Alias: false},
			{Name: "alias.example", Alias: true},
		},
		Redirects: []rootapi.Redirect{
			{Path: "/", Destination: "https://elsewhere.example/", Code: 302},
			{Path: "/blog/*", Destination: "https://blog.elsewhere.example/$1", Code: 301},
			{Path: "/old.page", Destination: "http://elsewhere.example/new?from=old&x=%20", Code: 301},
			{Path: "/blog/2026/*", Destination: "https://archive.example:8443/2026/$1", Code: 302},
			{Path: "/shop", Destination: "https://shop.elsewhere.example", Code: 301},
		},
		MimeTypes: []rootapi.MimeType{
			{Type: "application/x-foo+bar.baz", Extensions: []string{"foo", "bar"}},
			{Type: "text/plain", Extensions: []string{"log"}},
		},
		Handlers: []rootapi.Handler{
			{Handler: "cgi-script", Extensions: []string{"cgi", "pl"}},
			{Handler: "server-parsed", Extensions: []string{"html"}},
		},
		Protected: []rootapi.ProtectedFolder{
			{Number: 7, Path: "members/area", Prompt: "Member's area (beta)!"},
			{Number: 12, Path: "", Prompt: "Whole site"},
		},
	}
}

func TestSiteFileAgainstGoldenFiles(t *testing.T) {
	suspended := fullSite()
	suspended.Suspended = true
	withoutCGI := fullSite()
	withoutCGI.CGI = false
	withoutCGI.Handlers = withoutCGI.Handlers[1:]
	tests := []struct {
		golden string
		site   rootapi.SiteFields
	}{
		{"site-full.conf", fullSite()},
		{"site-suspended.conf", suspended},
		{"site-without-cgi.conf", withoutCGI},
		{"site-plain.conf", aliceSite()},
	}
	for _, test := range tests {
		t.Run(test.golden, func(t *testing.T) {
			if err := checkSite(test.site); err != nil {
				t.Fatalf("the request is refused: %v", err)
			}
			content, err := siteFileContent(test.site)
			if err != nil {
				t.Fatal(err)
			}
			checkGolden(t, test.golden, content)
		})
	}
}

func TestPoolFileAgainstGoldenFile(t *testing.T) {
	pool := alicePool()
	pool.ShowErrors = true
	pool.Extra = []rootapi.ExtraSetting{
		{Name: "max_input_vars", Value: "5000"},
		{Name: "short_open_tag", Value: "On"},
		{Name: "date.timezone", Value: "Europe/Amsterdam"},
	}
	if err := checkPool(pool); err != nil {
		t.Fatalf("the request is refused: %v", err)
	}
	content, err := poolFileContent(pool)
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "pool.conf", content)

	plain, err := poolFileContent(alicePool())
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "pool-plain.conf", plain)
}

func TestDefaultSitesAndLogRotationAgainstGoldenFiles(t *testing.T) {
	job := newJob(t, &fakeSystem{})
	ask(t, job, rootapi.WriteDefaultSites, rootapi.DefaultSitesFields{Addresses: []string{address, "198.51.100.7"}})
	checkGolden(t, "default-sites.conf", []byte(readFile(t, job.path(sitesAvailableFolder+"/"+defaultSitesFileName))))

	ask(t, job, rootapi.WriteLogRotation, rootapi.LogRotationFields{Keep: 3})
	checkGolden(t, "log-rotation", []byte(readFile(t, job.path(logRotationFile))))
}

// siteFileLines is every form a line of a site file can have. A value sits where its rule's
// characters are allowed and nowhere else: one that got out of its quotes, onto a second line or
// into a place of another kind makes a line that has none of these forms.
var siteFileLines = []*regexp.Regexp{
	regexp.MustCompile(`^# Written by the server panel for account [a-z][a-z0-9]{3,7}\. A change made by hand is overwritten\.$`),
	regexp.MustCompile(`^<VirtualHost [0-9]{1,3}(\.[0-9]{1,3}){3}:80>$`),
	regexp.MustCompile(`^</VirtualHost>$`),
	regexp.MustCompile(`^    ServerName [a-z0-9.-]+$`),
	regexp.MustCompile(`^    ServerAlias www\.[a-z0-9.-]+( [a-z0-9.-]+ www\.[a-z0-9.-]+)*$`),
	regexp.MustCompile(`^    DocumentRoot "/home/[a-z0-9]+/domains/[a-z0-9.-]+/public_html(/[a-z0-9-]+)?"$`),
	regexp.MustCompile(`^    ErrorLog /var/log/server-panel/sites/[a-z0-9.-]+/([a-z0-9-]+\.)?error\.log$`),
	regexp.MustCompile(`^    CustomLog /var/log/server-panel/sites/[a-z0-9.-]+/([a-z0-9-]+\.)?access\.log combined$`),
	regexp.MustCompile(`^    SuexecUserGroup [a-z0-9]+ [a-z0-9]+$`),
	regexp.MustCompile(`^    ScriptAlias /cgi-bin/ "/home/[a-z0-9]+/domains/[a-z0-9.-]+/public_html/cgi-bin/"$`),
	regexp.MustCompile(`^    RedirectMatch 30[12] "\^[A-Za-z0-9/_~.\\-]*(/\?\$|/\(\.\*\)\$)?" "https?://[A-Za-z0-9._~/?&=+:@,;%#$-]*"$`),
	regexp.MustCompile(`^    Redirect 503 /$`),
	regexp.MustCompile(`^    Redirect 301 / http://[a-z0-9.-]+/$`),
	regexp.MustCompile(`^    <Directory "/home/[a-z0-9]+/domains/[a-z0-9.-]+/public_html(/[A-Za-z0-9._-]+)*">$`),
	regexp.MustCompile(`^    </Directory>$`),
	regexp.MustCompile(`^        Options IncludesNOEXEC( ExecCGI)?$`),
	regexp.MustCompile(`^        AllowOverride None$`),
	regexp.MustCompile(`^        AllowOverrideList <IfModule <Files <FilesMatch DirectoryIndex FallbackResource Redirect RedirectMatch RedirectPermanent RedirectTemp ErrorDocument Order Allow Deny$`),
	regexp.MustCompile(`^        Require all granted$`),
	regexp.MustCompile(`^        DirectoryIndex index\.html index\.shtml index\.php$`),
	regexp.MustCompile(`^        <FilesMatch "\\\.php\$">$`),
	regexp.MustCompile(`^            <If "-f %\{REQUEST_FILENAME\}">$`),
	regexp.MustCompile(`^                SetHandler "proxy:unix:/run/php/panel-[a-z0-9.-]+\.sock\|fcgi://localhost"$`),
	regexp.MustCompile(`^            </If>$`),
	regexp.MustCompile(`^        </FilesMatch>$`),
	regexp.MustCompile(`^        <FilesMatch "\\\.\([a-z0-9]+(\|[a-z0-9]+)*\)\$">$`),
	regexp.MustCompile(`^            SetHandler (cgi-script|server-parsed)$`),
	regexp.MustCompile(`^        AddType [a-z]+/[a-z0-9.+-]+( \.[a-z0-9]+)+$`),
	regexp.MustCompile(`^        <If "-f '%\{DOCUMENT_ROOT\}/(401|403|404|500)\.shtml'">$`),
	regexp.MustCompile(`^            ErrorDocument (401|403|404|500) /(401|403|404|500)\.shtml$`),
	regexp.MustCompile(`^        </If>$`),
	regexp.MustCompile(`^        AuthType Basic$`),
	regexp.MustCompile(`^        AuthName "[A-Za-z0-9 .,'_!?()-]+"$`),
	regexp.MustCompile(`^        AuthUserFile "/etc/server-panel/htpasswd/[a-z0-9.-]+/[0-9]+"$`),
	regexp.MustCompile(`^        Require valid-user$`),
}

// nastySites are requests the rules accept whose values go as far as the rules let them.
func nastySites() map[string]rootapi.SiteFields {
	everySign := fullSite()
	everySign.Domain = "xn--bcher-kva.example-1.org"
	everySign.Subdomains = []string{"a", "0-0", strings.Repeat("x", 63)}
	everySign.Pointers = []rootapi.Pointer{{Name: "serveralias.example", Alias: true}, {Name: "virtualhost.example"}}
	everySign.Redirects = []rootapi.Redirect{
		{Path: "/~user/a.b_c-d/*", Destination: "https://elsewhere.example:65535/?a=$1&b=%22%0A#x;y,z@w+v:u", Code: 302},
		{Path: "/Redirect", Destination: "http://elsewhere.example/ServerName/%7B%7D", Code: 301},
		{Path: "/*", Destination: "https://elsewhere.example/$1", Code: 301},
	}
	everySign.MimeTypes = []rootapi.MimeType{{Type: "application/9.+-", Extensions: []string{"0", strings.Repeat("z", 16)}}}
	everySign.Protected = []rootapi.ProtectedFolder{
		{Number: 9007199254740993, Path: "-rf/..a/a..b/_/Directory", Prompt: ".,'-_!?() Require all granted"},
		{Number: 1, Path: strings.Repeat("d", 64), Prompt: "'"},
	}

	suspended := everySign
	suspended.Suspended = true

	withoutCGI := everySign
	withoutCGI.CGI = false
	withoutCGI.Handlers = []rootapi.Handler{{Handler: "server-parsed", Extensions: []string{"cgi"}}}

	return map[string]rootapi.SiteFields{
		"every sign the rules allow": everySign,
		"the same, suspended":        suspended,
		"the same, without CGI":      withoutCGI,
		"nothing but the domain":     aliceSite(),
	}
}

func TestSiteFileKeepsEveryValueInItsPlace(t *testing.T) {
	for about, site := range nastySites() {
		t.Run(about, func(t *testing.T) {
			if err := checkSite(site); err != nil {
				t.Fatalf("the request is refused, so it tests nothing: %v", err)
			}
			content, err := siteFileContent(site)
			if err != nil {
				t.Fatal(err)
			}
			text, endsWithNewline := strings.CutSuffix(string(content), "\n")
			if !endsWithNewline {
				t.Error("the file does not end with a line feed")
			}
			for number, line := range strings.Split(text, "\n") {
				hasForm := false
				for _, form := range siteFileLines {
					hasForm = hasForm || form.MatchString(line)
				}
				if !hasForm {
					t.Errorf("line %d has no form a site file's line can have: %q", number+1, line)
				}
			}
			redirectingPointers := 0
			for _, pointer := range site.Pointers {
				if !pointer.Alias {
					redirectingPointers++
				}
			}
			wantSites := 1 + len(site.Subdomains) + redirectingPointers
			if sites := strings.Count(string(content), "<VirtualHost "); sites != wantSites {
				t.Errorf("the file has %d sites, want %d", sites, wantSites)
			}
			if closed := strings.Count(string(content), "</VirtualHost>"); closed != wantSites {
				t.Errorf("the file closes %d sites, want %d", closed, wantSites)
			}
		})
	}
}

func TestRedirectPatternsAndTheirOrder(t *testing.T) {
	redirects := []rootapi.Redirect{
		{Path: "/"}, {Path: "/*"}, {Path: "/blog/*"}, {Path: "/a.b"}, {Path: "/blog/2026/*"}, {Path: "/shop"},
	}
	var patterns []string
	for _, view := range redirectViews(redirects) {
		patterns = append(patterns, view.Pattern)
	}
	want := []string{`^/a\.b/?$`, `^/shop/?$`, `^/blog/2026/(.*)$`, `^/blog/(.*)$`, `^/(.*)$`, `^/`}
	if strings.Join(patterns, " ") != strings.Join(want, " ") {
		t.Errorf("patterns in the file's order: %q, want %q", patterns, want)
	}
}
