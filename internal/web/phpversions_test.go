package web

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/settings"
)

const (
	phpVersionsPath = "/admin/php"
	phpDefaultsSave = "/admin/php/defaults"
)

// phpDefaultFields is the card "Defaults for new sites" with these values and OPcache off.
func phpDefaultFields(memory, upload, seconds string) url.Values {
	return url.Values{"php_memory_limit": {memory}, "php_upload_limit": {upload}, "php_run_seconds": {seconds}}
}

// PHP versions as drawn on 031, with what the plan changes: one row, PHP 8.5, "Default for new
// sites", "December 2029", with the number of domains; no "Install a version" and no row menu.
// On a fresh install the defaults are 256M, 64M, 60 and OPcache on.
func TestPHPVersionsPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDomains("alice.example.org", "shop.example.org")
	boss := panel.visitorAs("boss")

	page := boss.get(phpVersionsPath).Body.String()
	wantInOrder(t, page,
		`<a href="/admin" class="pf-v6-c-breadcrumb__link">Admin level</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">PHP versions</h1>`,
		`<h2 class="pf-v6-c-title pf-m-xl">Versions</h2>`,
		`scope="col">Version</th>`, `scope="col">Status</th>`, `scope="col">Sites using it</th>`, `scope="col">Supported until</th>`,
		cellOf("Version", "PHP 8.5"), statusLabel("pf-m-blue", "Default for new sites"), cellOf("Sites using it", "2"), cellOf("Supported until", "December 2029"),
		`<h2 class="pf-v6-c-card__title-text">Defaults for new sites</h2>`,
		`<form class="pf-v6-c-form" method="post" action="`+phpDefaultsSave+`">`,
		`<span class="pf-v6-c-form__label-text">Memory limit</span>`, `name="php_memory_limit" value="256M"`,
		`<span class="pf-v6-c-form__label-text">Largest upload</span>`, `name="php_upload_limit" value="64M"`,
		`<span class="pf-v6-c-form__label-text">Longest run time (seconds)</span>`, `name="php_run_seconds" value="60"`,
		`role="switch" id="field-php_opcache" name="php_opcache" checked aria-describedby="field-php_opcache-help">`, "OPcache",
		"Keeps compiled scripts in memory so pages load faster.",
		`<button class="pf-v6-c-button pf-m-primary" type="submit">`, "Save",
	)
	wantNone(t, page, "Install a version", "PHP 8.4", "Not installed", `class="pf-v6-c-menu-toggle pf-m-plain"`)
	if rows := strings.Count(page, `data-label="Version"`); rows != 1 {
		t.Errorf("the page lists %d versions, want the one the server has", rows)
	}

	wantInOrder(t, boss.get("/admin").Body.String(),
		`<h2 class="pf-v6-c-card__title-text">Server</h2>`, `<a href="/admin/ips">IP manager</a>`,
		`<h2 class="pf-v6-c-card__title-text">Server care</h2>`, `<a href="`+phpVersionsPath+`">PHP versions</a>`,
		`<h2 class="pf-v6-c-card__title-text">Activity and automation</h2>`,
	)
}

// Rule: any admin saves the four defaults. Saving touches no site and asks the root service
// nothing: a new domain starts with a copy of them, show errors off and no extra lines, and
// "Reset to server defaults" gives a domain that copy again. The save is written to Activity
// as a settings save is.
func TestSavePHPDefaults(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantRedirect(t, alice.post(phpPage, phpFields()), phpPage+"?notice=php-saved")
	domainsBefore, asked := panel.rowsOf("domains")+panel.rowsOf("php_extra"), panel.rootService.requests()

	second := panel.visitorAs("second")
	wantRedirect(t, second.post(phpDefaultsSave, phpDefaultFields("512M", "128M", "120")), phpVersionsPath+"?notice=php-defaults-saved")
	if got := settingsOf(panel, settings.PHPMemoryLimit, settings.PHPUploadLimit, settings.PHPRunSeconds, settings.PHPOPcache); got != "512M 128M 120 off" {
		t.Errorf("after the save the defaults are %q", got)
	}
	if panel.rowsOf("domains")+panel.rowsOf("php_extra") != domainsBefore || panel.askedSince(asked) != "" {
		t.Errorf("saving the defaults changed a domain or reached the root service: %s", panel.askedSince(asked))
	}
	entries := panel.logged()
	if last := entries[len(entries)-1]; last != did("Save the PHP defaults for new sites", "Server", "second") {
		t.Errorf("the last Activity entry is %+v, want the save of the defaults", last)
	}
	afterSave := panel.visitorAs("boss").get(phpVersionsPath + "?notice=php-defaults-saved").Body.String()
	wantAll(t, afterSave, "Defaults saved", "A new site starts with them. The sites that exist keep their settings.")
	wantInOrder(t, afterSave,
		`name="php_memory_limit" value="512M"`, `name="php_upload_limit" value="128M"`, `name="php_run_seconds" value="120"`,
		`id="field-php_opcache" name="php_opcache" aria-describedby`,
	)

	if err := panel.sites.Add(context.Background(), panel.account("alice"), "later.example.org", nil); err != nil {
		t.Fatal(err)
	}
	const poolOfDefaults = "512/128/120 opcache=false errors=false"
	if pool := panel.rootService.poolOf("later.example.org"); pool != poolOfDefaults {
		t.Errorf("the pool of a new domain was written as %q, want the saved defaults %q", pool, poolOfDefaults)
	}
	wantRedirect(t, alice.post(phpResetPath, nil), phpPage+"?notice=php-reset")
	if pool := panel.rootService.poolOf("alice.example.org"); pool != poolOfDefaults {
		t.Errorf("after the reset the pool was written as %q, want the saved defaults %q", pool, poolOfDefaults)
	}
}

// Rule: a default follows the rule of the domain's own setting: 16M to 1024M, 1M to 1024M and
// 1 to 300. A card with one value outside its rule is refused at that field with nothing
// stored, and comes back as it was typed, escaped.
func TestPHPDefaultsThatAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	before := panel.state()

	const markup = `"><b>markup</b>`
	for _, test := range []struct{ field, typed string }{
		{"php_memory_limit", "15M"},
		{"php_memory_limit", "1025M"},
		{"php_memory_limit", "256"},
		{"php_memory_limit", markup},
		{"php_upload_limit", "0M"},
		{"php_upload_limit", "1025M"},
		{"php_upload_limit", markup},
		{"php_run_seconds", "0"},
		{"php_run_seconds", "301"},
		{"php_run_seconds", "60 seconds"},
		{"php_run_seconds", markup},
	} {
		refused := boss.post(phpDefaultsSave, with(with(phpDefaultFields("512M", "128M", "120"), "php_opcache", "on"), test.field, test.typed))
		if refused.Code != statusRefusedForm || !strings.Contains(refused.Body.String(), fieldErrorMark(test.field)) {
			t.Errorf("%s = %q was answered %d, want it refused at its field", test.field, test.typed, refused.Code)
		}
		wantNone(t, refused.Body.String(), "<b>markup</b>")
		wantAll(t, refused.Body.String(), `id="page-title">PHP versions</h1>`, cellOf("Version", "PHP 8.5"), `name="php_opcache" checked`)
		if test.field != "php_memory_limit" {
			wantAll(t, refused.Body.String(), `name="php_memory_limit" value="512M"`)
		}
	}
	wantAll(t, boss.post(phpDefaultsSave, with(phpDefaultFields("512M", "128M", "120"), "php_memory_limit", markup)).Body.String(),
		`value="&#34;&gt;&lt;b&gt;markup&lt;/b&gt;"`, "Give a size from 16M to 1024M, in digits and an M.")
	if panel.state() != before {
		t.Error("a refused card of defaults changed what is stored")
	}
}
