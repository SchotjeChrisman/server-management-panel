package siterules

import (
	"strings"
	"testing"
)

// hostileFragments are what no value that reaches a configuration file may hold, wherever in the
// value it stands: a quote or a backslash would end the value's quotes, a line break would start
// a line of its own, Apache puts a variable in place of "${...}", and "$2" is a capture no
// pattern has.
var hostileFragments = []string{
	`"`,
	`\`,
	"\n",
	"\r",
	"\r\n",
	"\x00",
	"${APACHE_RUN_USER}",
	"${",
	"%{file:/etc/passwd}",
	"$2",
}

// forbiddenInAFile is what the plan's rule names: a value that passed holds none of these.
var forbiddenInAFile = []string{`"`, `\`, "\n", "\r", "${"}

// withFragmentAtEveryPlace returns the value with the fragment put in before each of its bytes
// and after the last.
func withFragmentAtEveryPlace(value, fragment string) []string {
	var values []string
	for place := 0; place <= len(value); place++ {
		values = append(values, value[:place]+fragment+value[place:])
	}
	return values
}

func TestNoRuleOfAFileValueTakesAHostileFragment(t *testing.T) {
	extraValue := func(name string) func(string) error {
		return func(value string) error {
			return CheckExtraSettings([]ExtraSetting{{Name: name, Value: value}})
		}
	}
	rules := []struct {
		name  string
		check func(string) error
		// valid is a value the rule takes, with every kind of character the rule lets in.
		valid string
	}{
		{"CheckDomain", CheckDomain, "shop-1.example.com"},
		{"CheckSubdomainLabel", CheckSubdomainLabel, "shop-1"},
		{"CheckAddress", CheckAddress, "203.0.113.10"},
		{"CheckRedirectPath", CheckRedirectPath, "/Blog.old/a_b~c-1/*"},
		{
			"CheckRedirectDestination with a star path",
			func(destination string) error { return CheckRedirectDestination(destination, "/blog/*") },
			"https://example.com:8443/new/$1?a=b&c=%20+d:@,;#top",
		},
		{
			"CheckRedirectDestination with a plain path",
			func(destination string) error { return CheckRedirectDestination(destination, "/blog") },
			"http://example.com/new",
		},
		{"CheckMimeType", CheckMimeType, "application/vnd.ms-excel+x"},
		{"CheckExtensions", func(extension string) error { return CheckExtensions([]string{extension}) }, "html5"},
		{"CheckHandlerExtensions", func(extension string) error { return CheckHandlerExtensions([]string{extension}) }, "cgi"},
		{"CheckHandler", func(handler string) error { return CheckHandler(handler, true) }, HandlerCGIScript},
		{"CheckFolderPath", CheckFolderPath, "Members.area/staff_only-1"},
		{"CheckPrompt", CheckPrompt, "Member's area, staff only - (ask Jo_1)!?"},
		{"CheckDirectoryUser", CheckDirectoryUser, "Jo.Smith_1-x"},
		{
			"CheckExtraSettings, a name",
			func(name string) error { return CheckExtraSettings([]ExtraSetting{{Name: name, Value: "1"}}) },
			"session.gc_maxlifetime",
		},
		{"CheckExtraSettings, a whole number", extraValue("max_input_vars"), "3000"},
		{"CheckExtraSettings, a switch", extraValue("short_open_tag"), "On"},
		{"CheckExtraSettings, a time zone", extraValue("date.timezone"), "Etc/GMT+1_x-2"},
		{"CheckExtraSettings, a character set", extraValue("default_charset"), "ISO-8859_1"},
	}
	for _, rule := range rules {
		if err := rule.check(rule.valid); err != nil {
			t.Errorf("%s(%q) = %v, want it taken before anything is put into it", rule.name, rule.valid, err)
			continue
		}
		for _, fragment := range hostileFragments {
			for _, value := range withFragmentAtEveryPlace(rule.valid, fragment) {
				if err := rule.check(value); err == nil {
					t.Errorf("%s(%q) was taken, want it refused", rule.name, value)
				}
			}
		}
	}
}

// The two functions that read a form field into parts drop space, so a fragment at a line's end
// can vanish. What they hand back is what gets stored and written: it passes the strict rule and
// holds nothing forbidden.
func TestParsedFieldsHoldNothingForbidden(t *testing.T) {
	holdsForbidden := func(part string) bool {
		for _, forbidden := range forbiddenInAFile {
			if strings.Contains(part, forbidden) {
				return true
			}
		}
		return false
	}

	extraLines := "max_input_vars = 3000\ndate.timezone = Europe/Amsterdam\nshort_open_tag = On"
	extensions := "html htm shtml"
	for _, fragment := range hostileFragments {
		for _, typed := range withFragmentAtEveryPlace(extraLines, fragment) {
			settings, err := ParseExtraLines(typed)
			if err != nil {
				continue
			}
			if err := CheckExtraSettings(settings); err != nil {
				t.Errorf("ParseExtraLines(%q) = %v, which CheckExtraSettings refuses: %v", typed, settings, err)
			}
			for _, setting := range settings {
				if holdsForbidden(setting.Name) || holdsForbidden(setting.Value) {
					t.Errorf("ParseExtraLines(%q) kept %q = %q", typed, setting.Name, setting.Value)
				}
			}
		}
		for _, typed := range withFragmentAtEveryPlace(extensions, fragment) {
			if parsed, err := ParseExtensions(typed); err == nil {
				t.Errorf("ParseExtensions(%q) = %q, want it refused", typed, parsed)
			}
		}
	}
}
