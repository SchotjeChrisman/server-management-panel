package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/activity"
	"serverpanel/internal/rootapi"
)

// The PHP settings of alice.example.org, and where "Reset to server defaults" posts.
const (
	phpPage      = "/user/domains/alice.example.org/php"
	phpResetPath = phpPage + "/reset"
)

// The PHP pool of a domain made on a fresh install, and the pool of phpFields, in the words
// of the stand-in root service.
const (
	poolOfNewDomain = "256/64/60 opcache=true errors=false"
	poolOfPHPFields = "512/128/120 opcache=false errors=true extra=max_input_vars:3000+session.gc_maxlifetime:7200"
)

// phpFields is a form of PHP settings that passes, with other values than a new domain has:
// OPcache off, errors shown and two extra lines.
func phpFields() url.Values {
	return url.Values{
		"php_version": {"8.5"}, "memory_limit": {"512M"}, "upload_limit": {"128M"}, "run_seconds": {"120"}, "show_errors": {"on"},
		"extra_lines": {"max_input_vars = 3000\r\nsession.gc_maxlifetime = 7200"},
	}
}

// PHP settings as drawn on 141, with what the plan changes: the version choice holds 8.5
// alone and says that saving reloads PHP, the run time is in seconds and holds digits, and the
// helper line of the extra lines lists the settings that are taken. Save writes the domain's
// pool and reloads PHP; "Reset to server defaults" gives the domain the defaults again without
// extra lines. Both are jobs with their steps in Activity.
func TestPHPSettingsPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
	asked := panel.rootService.requests()

	wantInOrder(t, alice.get(phpPage).Body.String(),
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">PHP settings</h1>`,
		`<form class="pf-v6-c-form pf-m-limit-width panel-form panel-columns-3" method="post" action="`+phpPage+`">`,
		`<span class="pf-v6-c-form__label-text">PHP version</span>`,
		`<select id="field-php_version" name="php_version" aria-describedby="field-php_version-help">`, `<option value="8.5" selected>8.5</option>`, `</select>`,
		"Saving reloads PHP.",
		`<span class="pf-v6-c-form__label-text">Memory limit</span>`, `name="memory_limit" value="256M"`,
		`<span class="pf-v6-c-form__label-text">Largest upload</span>`, `name="upload_limit" value="64M"`,
		`<span class="pf-v6-c-form__label-text">Longest run time (seconds)</span>`, `name="run_seconds" value="60" autocomplete="off" inputmode="numeric" required>`,
		`role="switch" id="field-opcache" name="opcache" checked aria-describedby="field-opcache-help">`, "OPcache",
		"Keeps compiled scripts in memory so pages load faster.",
		`role="switch" id="field-show_errors" name="show_errors" aria-describedby="field-show_errors-help">`, "Show errors on the page",
		"Leave off on a live site. Errors still go to the log.",
		`<span class="pf-v6-c-form__label-text">Extra php.ini lines</span>`,
		`<textarea id="field-extra_lines" name="extra_lines" rows="5" aria-describedby="field-extra_lines-help">`+"\n</textarea>",
		"One setting on each line, as name = value. Only these are taken: date.timezone, default_charset, default_socket_timeout, "+
			"error_reporting, max_file_uploads, max_input_time, max_input_vars, output_buffering, session.cookie_httponly, "+
			"session.cookie_lifetime, session.gc_maxlifetime, session.use_strict_mode, short_open_tag.",
		`<button class="pf-v6-c-button pf-m-primary" type="submit">`, "Save",
		`<button class="pf-v6-c-button pf-m-link" type="submit" formaction="`+phpResetPath+`" formnovalidate>`, "Reset to server defaults",
	)
	wantNone(t, alice.get(phpPage).Body.String(), `<option value="8.4"`, "Changing it restarts PHP for this site only.")

	wantRedirect(t, alice.post(phpPage, phpFields()), phpPage+"?notice=php-saved")
	if since := panel.askedSince(asked); since != "pool of alice.example.org, reload PHP" {
		t.Errorf("the root service was asked %q, want the pool of the one domain and PHP reloaded", since)
	}
	if pool := panel.rootService.poolOf("alice.example.org"); pool != poolOfPHPFields {
		t.Errorf("the pool was written as %q, want %q", pool, poolOfPHPFields)
	}
	saved := alice.get(phpPage + "?notice=php-saved").Body.String()
	wantAll(t, saved, "PHP settings saved")
	wantInOrder(t, saved,
		`name="memory_limit" value="512M"`, `name="upload_limit" value="128M"`, `name="run_seconds" value="120"`,
		`id="field-opcache" name="opcache" aria-describedby`, `id="field-show_errors" name="show_errors" checked aria-describedby`,
		`rows="5" aria-describedby="field-extra_lines-help">`+"\nmax_input_vars = 3000\nsession.gc_maxlifetime = 7200</textarea>",
	)
	wantAll(t, alice.get("/user/domains/shop.example.org/php").Body.String(), `name="memory_limit" value="256M"`, "\n</textarea>")
	wantInOrder(t, panel.visitorAs("boss").get(entryPath(panel.newestEntry())).Body.String(),
		`id="page-title">Save PHP settings of alice.example.org</h1>`,
		stepRow("Write PHP configuration of alice.example.org", "pf-m-green", "Done"), stepRow("Reload PHP", "pf-m-green", "Done"),
	)

	// The reset looks at nothing the form holds: a browser sends the fields along.
	asked = panel.rootService.requests()
	wantRedirect(t, alice.post(phpResetPath, url.Values{"memory_limit": {""}, "extra_lines": {"open_basedir = /"}}), phpPage+"?notice=php-reset")
	if since := panel.askedSince(asked); since != "pool of alice.example.org, reload PHP" {
		t.Errorf("the root service was asked %q, want the pool of the one domain and PHP reloaded", since)
	}
	if pool := panel.rootService.poolOf("alice.example.org"); pool != poolOfNewDomain {
		t.Errorf("after the reset the pool was written as %q, want %q", pool, poolOfNewDomain)
	}
	wantAll(t, alice.get(phpPage+"?notice=php-reset").Body.String(), "PHP settings reset", `name="memory_limit" value="256M"`, "\n</textarea>")
	wantLogged(t, panel, "saving and resetting the PHP settings",
		did("Save PHP settings of alice.example.org", "alice", "alice"), did("Reset PHP settings of alice.example.org", "alice", "alice"))

	wantInOrder(t, alice.get("/user").Body.String(),
		`<h2 class="pf-v6-c-card__title-text">Sites</h2>`,
		`<a href="/user/domains/alice.example.org/pointers">Domain pointers</a>`,
		`<h2 class="pf-v6-c-card__title-text">Developer</h2>`,
		`<a href="`+phpPage+`">PHP settings</a>`,
	)
}

// Rule: memory limit and largest upload are digits and M within their ends, the run time is
// digits from 1 to 300, the version is 8.5, and an extra line is one of the named settings. A
// form that breaks one is refused at that field with nothing stored and the root service not
// asked, and it comes back with what was typed, escaped.
func TestPHPSettingsThatAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	before, asked := panel.state(), panel.rootService.requests()

	const markup = `"><b>markup</b>`
	for _, test := range []struct{ field, typed string }{
		{"php_version", "8.4"},
		{"php_version", markup},
		{"memory_limit", "15M"},
		{"memory_limit", "1025M"},
		{"memory_limit", "256"},
		{"memory_limit", markup},
		{"upload_limit", "0M"},
		{"upload_limit", "1025M"},
		{"upload_limit", markup},
		{"run_seconds", "0"},
		{"run_seconds", "301"},
		{"run_seconds", "60 seconds"},
		{"run_seconds", markup},
		{"extra_lines", "open_basedir = /"},
		{"extra_lines", "max_input_vars = 1\r\nauto_prepend_file = /home/alan/x.php"},
		{"extra_lines", "max_input_vars = 1\r\nmax_input_vars = 2"},
		{"extra_lines", "memory_limit = 4096M"},
		{"extra_lines", "short_open_tag = " + markup},
		{"extra_lines", strings.Repeat("max_input_vars = 1\r\n", 21)},
	} {
		refused := alice.post(phpPage, with(phpFields(), test.field, test.typed))
		if refused.Code != statusRefusedForm || !strings.Contains(refused.Body.String(), fieldErrorMark(test.field)) {
			t.Errorf("%s = %q was answered %d, want it refused at its field", test.field, test.typed, refused.Code)
		}
		wantNone(t, refused.Body.String(), "<b>markup</b>")
		// What was typed in the other fields is shown again.
		if test.field != "memory_limit" {
			wantAll(t, refused.Body.String(), `name="memory_limit" value="512M"`)
		}
	}
	wantAll(t, alice.post(phpPage, with(phpFields(), "extra_lines", "x = "+markup)).Body.String(),
		"Line 1: The panel does not take this setting.", "x = &#34;&gt;&lt;b&gt;markup&lt;/b&gt;</textarea>")
	wantStatus(t, alice.post(phpPage, nil), statusRefusedForm)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused form changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}
}

// Rule: when the root service refuses a field the form is shown again with its reason, and
// when PHP's test fails with one fixed sentence; either way the row change is undone. The
// test's output, which names files of other accounts, goes to Activity and the server's log
// alone.
func TestPHPSettingsTheServerDoesNotTake(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantRedirect(t, alice.post(phpPage, with(phpFields(), "memory_limit", "64M")), phpPage+"?notice=php-saved")
	before := panel.stateBesideActivity()

	panel.rootService.failPHPReload = &rootapi.RefusedError{Reason: "PHP did not accept its configuration; every file was put back"}
	notSaved := alice.post(phpPage, phpFields())
	wantStatus(t, notSaved, http.StatusInternalServerError)
	wantAll(t, notSaved.Body.String(), failureMessageMark, "The server did not do this", "PHP did not accept the change. Nothing was changed.",
		`name="memory_limit" value="512M"`, "max_input_vars = 3000\r\nsession.gc_maxlifetime = 7200</textarea>")
	wantNone(t, notSaved.Body.String(), "panel-secret", "unknown entry", "every file was put back")
	if entries := panel.logged(); entries[len(entries)-1] != (logged{What: "Save PHP settings of alice.example.org", For: "alice", StartedBy: "alice", Result: activity.Failed}) {
		t.Errorf("the last Activity entry is %+v, want the failed save", entries[len(entries)-1])
	}
	wantAll(t, panel.visitorAs("boss").get(entryPath(panel.newestEntry())).Body.String(),
		"[/etc/php/8.5/fpm/pool.d/panel-secret.example.conf:12] unknown entry", stepRow("Reload PHP", "pf-m-red", "Failed"))

	notReset := alice.post(phpResetPath, nil)
	wantStatus(t, notReset, http.StatusInternalServerError)
	wantAll(t, notReset.Body.String(), failureMessageMark, "PHP did not accept the change. Nothing was changed.", `name="memory_limit" value="64M"`)

	panel.rootService.failPHPReload = nil
	panel.rootService.failPool = &rootapi.RefusedError{Reason: "the domain is not the account's"}
	refusedByRoot := alice.post(phpPage, phpFields())
	wantStatus(t, refusedByRoot, http.StatusInternalServerError)
	wantAll(t, refusedByRoot.Body.String(), failureMessageMark, "The server refused: the domain is not the account&#39;s. Nothing was changed.")

	if panel.stateBesideActivity() != before {
		t.Error("a change of the PHP settings that the server did not take left its rows behind")
	}
	wantAll(t, alice.get(phpPage).Body.String(), `name="memory_limit" value="64M"`, "\nmax_input_vars = 3000\nsession.gc_maxlifetime = 7200</textarea>")
}

// Rule: {domain} must be a domain of the session's account: every route of PHP settings
// refuses another account's domain, and one nobody has, and asks the root service nothing.
func TestPHPSettingsOfAnotherAccountsDomainAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDomains("alice.example.org")
	before, asked := panel.state(), panel.rootService.requests()

	hostco := panel.visitorAs("hostco")
	signedOut := panel.newVisitor()
	for _, domain := range []string{"alice.example.org", "nobody.example.org", "%3Cb%3Emarkup%3C%2Fb%3E"} {
		page := "/user/domains/" + domain + "/php"
		wantStatus(t, hostco.get(page), http.StatusForbidden)
		wantStatus(t, hostco.post(page, phpFields()), http.StatusForbidden)
		wantStatus(t, hostco.post(page+"/reset", nil), http.StatusForbidden)
	}
	wantRedirect(t, signedOut.get(phpPage), "/sign-in")
	wantRedirect(t, signedOut.post(phpPage, phpFields()), "/sign-in")
	wantRedirect(t, signedOut.post(phpResetPath, nil), "/sign-in")
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused request changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}
}
