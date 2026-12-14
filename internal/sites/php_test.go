package sites

import (
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
	"serverpanel/internal/siterules"
)

// validPHPForm is a form of PHP settings that passes every rule, with other values than a new
// domain has.
func validPHPForm() PHPForm {
	return PHPForm{
		Version: PHPVersion, MemoryLimit: "512M", UploadLimit: "128M", RunSeconds: "120", ShowErrors: true,
		ExtraLines: "session.gc_maxlifetime = 7200\r\n\r\n  max_input_vars=3000  \r\nshort_open_tag = On",
	}
}

// poolOfValidPHPForm is how the stand-in root service notes the pool of validPHPForm.
const poolOfValidPHPForm = "512/128/120 opcache=false errors=true extra=session.gc_maxlifetime:7200+max_input_vars:3000+short_open_tag:On"

// poolOfNewDomain is the pool of a domain made on a fresh install.
const poolOfNewDomain = "256/64/60 opcache=true errors=false"

// phpOf is the PHP pool of a domain as it would be written from what is stored, in the words
// of settingsOfPool.
func (fixture *fixture) phpOf(domain string) string {
	fixture.t.Helper()
	named, err := domainsWhere(ctx, fixture.database, "name = ?", domain)
	if err != nil || len(named) != 1 {
		fixture.t.Fatalf("there is no domain %s: %v", domain, err)
	}
	extra, err := fixture.service.phpExtra(ctx, domain)
	if err != nil {
		fixture.t.Fatal(err)
	}
	return settingsOfPool(poolFields(named[0], extra))
}

func (fixture *fixture) wantPHPOf(domain, want string) {
	fixture.t.Helper()
	if got := fixture.phpOf(domain); got != want {
		fixture.t.Errorf("the PHP settings of %s are %q, want %q", domain, got, want)
	}
}

// savePHPDefaults saves the card "Defaults for new sites" of PHP versions as the page would.
func (fixture *fixture) savePHPDefaults(memory, upload, seconds string, hasOPcache bool) {
	fixture.t.Helper()
	card := map[settings.Key]string{settings.PHPMemoryLimit: memory, settings.PHPUploadLimit: upload, settings.PHPRunSeconds: seconds}
	if hasOPcache {
		card[settings.PHPOPcache] = "on"
	}
	if err := fixture.settings.Save(ctx, settings.CardPHP, card); err != nil {
		fixture.t.Fatal(err)
	}
}

// Rule: a change of the PHP settings goes the way every change of a finished domain goes: the
// rows are written, the domain's whole pool is sent to the root service and PHP is reloaded,
// as a job with those two steps. The extra lines are stored as name and value, in the order
// they were typed, and a later save replaces them.
func TestSavePHP(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	watcher := &follower{}

	if err := fixture.service.SavePHP(ctx, alice, domainOne, validPHPForm(), watcher); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("pool one.example.org of alice "+poolOfValidPHPForm, "reload-php")
	fixture.wantPHPOf(domainOne, poolOfValidPHPForm)
	fixture.wantPHPOf("two.example.org", poolOfNewDomain)
	watcher.want(t,
		"begin one.example.org: Write PHP configuration of one.example.org, Reload PHP",
		"step 0 ended, failed false: ", "step 1 ended, failed false: ",
		"end one.example.org, failed false",
	)

	one, err := fixture.service.Named(ctx, alice, []string{domainOne})
	if err != nil {
		t.Fatal(err)
	}
	shown, err := fixture.service.PHPForm(ctx, one[0])
	want := PHPForm{
		Version: "8.5", MemoryLimit: "512M", UploadLimit: "128M", RunSeconds: "120", ShowErrors: true,
		ExtraLines: "session.gc_maxlifetime = 7200\nmax_input_vars = 3000\nshort_open_tag = On",
	}
	if err != nil || shown != want {
		t.Errorf("the form shows %+v (%v), want %+v", shown, err, want)
	}

	fixture.forgetAsked()
	second := PHPForm{Version: PHPVersion, MemoryLimit: "16M", UploadLimit: "1M", RunSeconds: "300", OPcache: true, ExtraLines: "date.timezone = Europe/Amsterdam"}
	if err := fixture.service.SavePHP(ctx, alice, domainOne, second, nil); err != nil {
		t.Fatal(err)
	}
	const poolOfSecond = "16/1/300 opcache=true errors=false extra=date.timezone:Europe/Amsterdam"
	fixture.wantAsked("pool one.example.org of alice "+poolOfSecond, "reload-php")
	fixture.wantPHPOf(domainOne, poolOfSecond)
}

// Rule: memory limit is digits and M, 16M to 1024M; largest upload the same, 1M to 1024M;
// longest run time is digits, 1 to 300; the version is 8.5 alone; an extra line is one of the
// named settings with its kind of value, a name once, 20 at most. A form that breaks one is
// refused at that field before anything is stored or asked.
func TestSavePHPRefused(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	refused := []struct {
		name   string
		field  string
		change func(form *PHPForm)
	}{
		{"another version", FieldPHPVersion, func(form *PHPForm) { form.Version = "8.4" }},
		{"no version", FieldPHPVersion, func(form *PHPForm) { form.Version = "" }},
		{"memory under 16M", FieldMemoryLimit, func(form *PHPForm) { form.MemoryLimit = "15M" }},
		{"memory over 1024M", FieldMemoryLimit, func(form *PHPForm) { form.MemoryLimit = "1025M" }},
		{"memory without M", FieldMemoryLimit, func(form *PHPForm) { form.MemoryLimit = "256" }},
		{"memory without limit", FieldMemoryLimit, func(form *PHPForm) { form.MemoryLimit = "-1" }},
		{"memory with a second setting", FieldMemoryLimit, func(form *PHPForm) { form.MemoryLimit = "256M\nphp_admin_value[open_basedir] = /" }},
		{"upload of nothing", FieldUploadLimit, func(form *PHPForm) { form.UploadLimit = "0M" }},
		{"upload over 1024M", FieldUploadLimit, func(form *PHPForm) { form.UploadLimit = "1025M" }},
		{"upload in gigabytes", FieldUploadLimit, func(form *PHPForm) { form.UploadLimit = "1G" }},
		{"run time of nothing", FieldRunSeconds, func(form *PHPForm) { form.RunSeconds = "0" }},
		{"run time over 300", FieldRunSeconds, func(form *PHPForm) { form.RunSeconds = "301" }},
		{"run time with its unit", FieldRunSeconds, func(form *PHPForm) { form.RunSeconds = "60 seconds" }},
		{"open_basedir", FieldExtraLines, func(form *PHPForm) { form.ExtraLines = "open_basedir = /" }},
		{"auto_prepend_file", FieldExtraLines, func(form *PHPForm) { form.ExtraLines = "max_input_vars = 1\nauto_prepend_file = x" }},
		{"a setting the form has a field for", FieldExtraLines, func(form *PHPForm) { form.ExtraLines = "memory_limit = 4096M" }},
		{"a name twice", FieldExtraLines, func(form *PHPForm) { form.ExtraLines = "max_input_vars = 1\nmax_input_vars = 2" }},
		{"a value of another kind", FieldExtraLines, func(form *PHPForm) { form.ExtraLines = "short_open_tag = 1" }},
		{"a section", FieldExtraLines, func(form *PHPForm) { form.ExtraLines = "[www]" }},
		{"more lines than the cap", FieldExtraLines, func(form *PHPForm) {
			form.ExtraLines = strings.Repeat("max_input_vars = 1\n", siterules.MaxExtraSettings+1)
		}},
	}
	for _, test := range refused {
		form := validPHPForm()
		test.change(&form)
		err := fixture.service.SavePHP(ctx, alice, domainOne, form, nil)
		t.Run(test.name, func(t *testing.T) { wantRefusedAtField(t, err, test.field) })
	}
	fixture.wantAsked()
	fixture.wantPHPOf(domainOne, poolOfNewDomain)

	err := fixture.service.SavePHP(ctx, alice, domainOne, PHPForm{Version: PHPVersion, MemoryLimit: "256M", UploadLimit: "64M", RunSeconds: "60", ExtraLines: "x\nopen_basedir = /"}, nil)
	wantRefusedAt(t, err, FieldExtraLines, "Line 1: Write a setting as name = value.")
}

// Rule: when the root service refuses a field, the row change is undone and the page gets the
// root service's reason; when PHP's test fails it gets one fixed sentence, "PHP did not accept
// the change. Nothing was changed.", and the test's output, which can name files of another
// account, goes to the log alone; when no answer comes the row change is undone too.
func TestAPHPChangeTheServerDoesNotTakeIsUndone(t *testing.T) {
	failures := []struct {
		failing string
		failure error
		says    string
	}{
		{writePool, refusal, "The server refused: the root service says no. Nothing was changed."},
		{reloadPHP, refusal, "PHP did not accept the change. Nothing was changed."},
		{writePool, notAnswered, "The server gave no answer. Nothing was changed."},
		{reloadPHP, notAnswered, "The server gave no answer. Nothing was changed."},
	}
	changes := map[string]func(fixture *fixture) error{
		"save": func(fixture *fixture) error {
			form := PHPForm{Version: PHPVersion, MemoryLimit: "16M", UploadLimit: "1M", RunSeconds: "1", OPcache: true, ExtraLines: "short_open_tag = Off"}
			return fixture.service.SavePHP(ctx, fixture.account("alice"), domainOne, form, nil)
		},
		"reset": func(fixture *fixture) error {
			return fixture.service.ResetPHP(ctx, fixture.account("alice"), domainOne, nil)
		},
	}
	for name, change := range changes {
		for _, failure := range failures {
			fixture := rowsFixture(t)
			if err := fixture.service.SavePHP(ctx, fixture.account("alice"), domainOne, validPHPForm(), nil); err != nil {
				t.Fatal(err)
			}
			fixture.rootService.failures[failure.failing] = failure.failure
			fixture.rootService.output = []string{outputOfTest}

			err := change(fixture)
			wantFailed(t, err, failure.says)
			if err == nil || !strings.Contains(err.Error(), outputOfTest) {
				t.Errorf("%s: the error for the log is %q, want the root service's output in it", name, err)
			}
			fixture.wantPHPOf(domainOne, poolOfValidPHPForm)
		}
	}
}

// Rule: Stop works between steps: a change of the PHP settings that is stopped before PHP was
// reloaded is undone like one that failed.
func TestAPHPChangeStoppedBetweenStepsIsUndone(t *testing.T) {
	fixture := rowsFixture(t)
	watcher := &follower{stopBefore: "one.example.org 1"}

	err := fixture.service.SavePHP(ctx, fixture.account("alice"), domainOne, validPHPForm(), watcher)
	wantFailed(t, err, stoppedSays+" Nothing was changed.")
	fixture.wantPHPOf(domainOne, poolOfNewDomain)
	fixture.wantAsked("pool one.example.org of alice " + poolOfValidPHPForm)
	watcher.want(t,
		"begin one.example.org: Write PHP configuration of one.example.org, Reload PHP",
		"step 0 ended, failed false: ",
		"end one.example.org, failed true",
	)
}

// Rule: a new domain starts with a copy of the defaults of PHP versions, show errors off and no
// extra lines; on a fresh install 256M, 64M, 60 and OPcache on. A later change of the defaults
// leaves the domains that exist as they are.
func TestANewDomainStartsWithTheDefaults(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "fresh.example.org")
	fixture.wantPHPOf("fresh.example.org", poolOfNewDomain)

	fixture.savePHPDefaults("512M", "128M", "120", false)
	if err := fixture.service.Add(ctx, fixture.account("alice"), "later.example.org", nil); err != nil {
		t.Fatal(err)
	}
	const poolOfLater = "512/128/120 opcache=false errors=false"
	if asked := fixture.asked(); !strings.Contains(asked, "pool later.example.org of alice "+poolOfLater+",") {
		t.Errorf("the root service was asked %q, want the pool of the new domain with the saved defaults", asked)
	}
	fixture.wantPHPOf("later.example.org", poolOfLater)
	fixture.wantPHPOf("fresh.example.org", poolOfNewDomain)
}

// Rule: "Reset to server defaults" sets the copy of the defaults again, show errors off, and
// removes the extra lines.
func TestResetPHP(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	if err := fixture.service.SavePHP(ctx, alice, domainOne, validPHPForm(), nil); err != nil {
		t.Fatal(err)
	}
	fixture.savePHPDefaults("1024M", "1M", "300", true)
	fixture.forgetAsked()
	watcher := &follower{}

	if err := fixture.service.ResetPHP(ctx, alice, domainOne, watcher); err != nil {
		t.Fatal(err)
	}
	const poolOfDefaults = "1024/1/300 opcache=true errors=false"
	fixture.wantAsked("pool one.example.org of alice "+poolOfDefaults, "reload-php")
	fixture.wantPHPOf(domainOne, poolOfDefaults)
	watcher.want(t,
		"begin one.example.org: Write PHP configuration of one.example.org, Reload PHP",
		"step 0 ended, failed false: ", "step 1 ended, failed false: ",
		"end one.example.org, failed false",
	)
}

// Rule: {domain} must be a domain of the session's account: the PHP settings of another
// account's domain, or of one nobody has, are not changed. A domain that is not finished can
// only be deleted.
func TestPHPOfAnotherAccountsDomainIsNotAllowed(t *testing.T) {
	fixture := rowsFixture(t)
	alan := fixture.account("alan")
	for _, domain := range []string{domainOne, "nobody.example.org"} {
		if err := fixture.service.SavePHP(ctx, alan, domain, validPHPForm(), nil); err != accounts.ErrNotAllowed {
			t.Errorf("alan saves the PHP settings of %s: %v, want not allowed", domain, err)
		}
		if err := fixture.service.ResetPHP(ctx, alan, domain, nil); err != accounts.ErrNotAllowed {
			t.Errorf("alan resets the PHP settings of %s: %v, want not allowed", domain, err)
		}
	}
	fixture.exec("UPDATE domains SET not_finished = 1 WHERE name = 'alan.example.org'")
	const notFinished = "alan.example.org is not finished: it can only be deleted."
	wantRefusedAt(t, fixture.service.SavePHP(ctx, alan, "alan.example.org", validPHPForm(), nil), "", notFinished)
	wantRefusedAt(t, fixture.service.ResetPHP(ctx, alan, "alan.example.org", nil), "", notFinished)
	fixture.wantAsked()
	fixture.wantPHPOf(domainOne, poolOfNewDomain)
	fixture.wantPHPOf("alan.example.org", poolOfNewDomain)
}

// Rule: everything that hangs on a domain goes with its row: a deleted domain leaves no extra
// php.ini line behind.
func TestDeletingADomainRemovesItsExtraLines(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	if err := fixture.service.SavePHP(ctx, alice, domainOne, validPHPForm(), nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Delete(ctx, alice, []string{domainOne}, nil); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := fixture.database.QueryRow("SELECT count(*) FROM php_extra").Scan(&left); err != nil || left != 0 {
		t.Errorf("the deleted domain left %d extra lines (%v)", left, err)
	}
}
