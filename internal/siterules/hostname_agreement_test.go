package siterules_test

import (
	"strings"
	"testing"

	"serverpanel/internal/settings"
	"serverpanel/internal/siterules"
)

// A hostname follows the rule of Administrator settings. The rule stands in this package a second
// time because the root service checks with this package and uses nothing else of the panel; this
// test fails when the two no longer agree.
func TestHostnameRuleIsTheOneOfAdministratorSettings(t *testing.T) {
	label63 := strings.Repeat("a", 63)
	name253 := strings.Repeat("a", 61) + "." + label63 + "." + label63 + "." + label63
	names := []string{
		"panel.example.com",
		"a.b",
		"web-01.example.net",
		"1.2.3.x4",
		"xn--bcher-kva.example",
		label63 + ".example",
		name253,
		"www.example.com",

		"",
		"localhost",
		"panel.example.com.",
		".example.com",
		"panel..example.com",
		"Panel.example.com",
		"panel.example.COM",
		"-panel.example.com",
		"panel-.example.com",
		"panel.-example.com",
		"pa_nel.example.com",
		"pa nel.example.com",
		"panel.example.com\n",
		"panel.example.com:2222",
		"panel.example.com/",
		"1.2.3.4",
		"example.123",
		"example.1-2",
		"a" + label63 + ".example",
		"a" + name253,
		"pänel.example.com",
		"panel.example.com\xff",
		"*.example.com",
	}
	for _, name := range names {
		here := siterules.IsHostname(name)
		there := settings.CheckHostname(name) == nil
		if here != there {
			t.Errorf("hostname %q: this package says %v, Administrator settings says %v", name, here, there)
		}
	}
}
