package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

const cronJobsOfAlice = "/user/domains/alice.example.org/cron-jobs"

func cronJobFields(minute, command string) url.Values {
	return url.Values{"minute": {minute}, "hour": {"4"}, "day": {"*"}, "month": {"*"}, "weekday": {"0"}, "command": {command}}
}

// Cron jobs as drawn on 135: the sentence that names whose jobs they are, the five boxes and the
// command, the list and "Delete selected". An add writes the account's crontab with the job and
// a delete writes it without; the list is the account's one list under each of its domains, and
// a command is escaped like every text.
func TestCronJobsAreAddedAndDeleted(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")

	wantInOrder(t, alice.get(cronJobsOfAlice).Body.String(),
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<a class="pf-v6-c-breadcrumb__link pf-m-current" aria-current="page">Cron jobs</a>`,
		"An asterisk means every one, commas separate several values, and weekday 0 or 7 is Sunday. Jobs run as alice.",
		`<span class="pf-v6-c-form__label-text">Minute</span>`, `name="minute" value="0"`,
		`<span class="pf-v6-c-form__label-text">Hour</span>`, `name="hour" value="0"`,
		`<span class="pf-v6-c-form__label-text">Day</span>`, `name="day" value="*"`,
		`<span class="pf-v6-c-form__label-text">Month</span>`, `name="month" value="*"`,
		`<span class="pf-v6-c-form__label-text">Weekday</span>`, `name="weekday" value="*"`,
		`<span class="pf-v6-c-form__label-text">Command</span>`, `name="command" value="" placeholder="/home/alice/cgi-bin/updater.cgi"`,
		"Add",
		`scope="col">Minute</th>`, `scope="col">Hour</th>`, `scope="col">Day</th>`, `scope="col">Month</th>`, `scope="col">Weekday</th>`, `scope="col">Command</th>`,
		"Delete selected",
	)
	wantInOrder(t, alice.get(cronJobsOfAlice).Body.String(),
		`panel-row-form panel-columns-9"`, `name="weekday"`, `panel-span-3`, `name="command"`, `type="submit"`)
	wantAll(t, alice.get("/user?domain=alice.example.org").Body.String(), `<a href="`+cronJobsOfAlice+`">Cron jobs</a>`)

	asked := panel.rootService.requests()
	hostile := `echo "<script>alert(1)</script>" > /dev/null`
	wantRedirect(t, alice.post(cronJobsOfAlice+"/add", cronJobFields("*/5", hostile)), cronJobsOfAlice+"?notice=cron-job-added")
	if since := panel.askedSince(asked); since != "write crontab of alice: [*/5 4 * * 0 "+hostile+"]" {
		t.Errorf("the root service was asked %q, want the crontab with the job", since)
	}
	page := alice.get(cronJobsOfAlice + "?notice=cron-job-added").Body.String()
	wantAll(t, page, "Cron job added", rowOf("1"), cellOf("Minute", "*/5"), cellOf("Command", "echo &#34;&lt;script&gt;alert(1)&lt;/script&gt;&#34; &gt; /dev/null"))
	wantNone(t, page, "<script>alert(1)</script>")
	wantAll(t, alice.get("/user/domains/shop.example.org/cron-jobs").Body.String(), rowOf("1"))

	asked = panel.rootService.requests()
	wantRedirect(t, alice.post(cronJobsOfAlice+"/add", cronJobFields("30", "date")), cronJobsOfAlice+"?notice=cron-job-added")
	wantRedirect(t, alice.post(cronJobsOfAlice+"/delete", ticked("1")), cronJobsOfAlice+"?notice=cron-jobs-deleted")
	wantRedirect(t, alice.post(cronJobsOfAlice+"/delete", ticked("2")), cronJobsOfAlice+"?notice=cron-jobs-deleted")
	want := "write crontab of alice: [*/5 4 * * 0 " + hostile + "] [30 4 * * 0 date], write crontab of alice: [30 4 * * 0 date], remove crontab of alice"
	if since := panel.askedSince(asked); since != want {
		t.Errorf("the root service was asked %q, want %q", since, want)
	}
	if rows := panel.rowsOf("cron_jobs"); rows != "" {
		t.Errorf("after the deletes the table holds %q, want nothing", rows)
	}
}

// Rule: a job that breaks a rule comes back with the reason under its field and what was typed,
// escaped; the same job twice is refused above the form; the root service is not asked.
func TestCronJobsThatAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantRedirect(t, alice.post(cronJobsOfAlice+"/add", cronJobFields("0", "date")), cronJobsOfAlice+"?notice=cron-job-added")
	before, asked := panel.state(), panel.rootService.requests()

	wrongMinute := alice.post(cronJobsOfAlice+"/add", cronJobFields("61", `say "<b>"`))
	wantStatus(t, wrongMinute, statusRefusedForm)
	wantAll(t, wrongMinute.Body.String(), fieldErrorMark("minute"), "numbers from 0 to 59", `name="minute" value="61"`, `value="say &#34;&lt;b&gt;&#34;"`)
	wantAll(t, alice.post(cronJobsOfAlice+"/add", cronJobFields("0", `date +\%F`)).Body.String(), fieldErrorMark("command"), "Write % without a backslash in front of it.")
	again := alice.post(cronJobsOfAlice+"/add", cronJobFields("0", "date"))
	wantStatus(t, again, statusRefusedForm)
	wantAll(t, again.Body.String(), "This job is in the list already.")

	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused job changed what is stored or reached the root service: %q", panel.askedSince(asked))
	}
}

// A crontab that cron does not take is not stored, and the page says so in the panel's words.
func TestCronJobThatCronDoesNotTake(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.rootService.failCrontab = &rootapi.RefusedError{Reason: rootapi.CodeFailed}

	answer := alice.post(cronJobsOfAlice+"/add", cronJobFields("0", "date"))

	wantStatus(t, answer, http.StatusInternalServerError)
	wantAll(t, answer.Body.String(), "The server did not do this", "cron did not take the list of jobs")
	if rows := panel.rowsOf("cron_jobs"); rows != "" {
		t.Errorf("the table holds %q, want nothing", rows)
	}
}

// Rule: each ticked row must be a cron job of the session's account, or the whole request is
// refused with 403 and nothing changes.
func TestCronJobsOfAnotherAccountAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantRedirect(t, alice.post(cronJobsOfAlice+"/add", cronJobFields("0", "date")), cronJobsOfAlice+"?notice=cron-job-added")
	if _, err := panel.database.Exec(`INSERT INTO cron_jobs (username, minute, hour, day, month, weekday, command, added)
		VALUES ('bobby', '0', '0', '*', '*', '*', 'bobby''s', 0)`); err != nil {
		t.Fatal(err)
	}
	before, asked := panel.state(), panel.rootService.requests()

	for _, ticks := range [][]string{{"2"}, {"1", "2"}, {"01"}, {"999"}} {
		wantStatus(t, alice.post(cronJobsOfAlice+"/delete", ticked(ticks...)), http.StatusForbidden)
	}
	wantNone(t, alice.get(cronJobsOfAlice).Body.String(), "bobby&#39;s", rowOf("2"))
	wantStatus(t, panel.visitorAs("hostco").get(cronJobsOfAlice), http.StatusForbidden)
	wantStatus(t, panel.visitorAs("hostco").post(cronJobsOfAlice+"/delete", ticked("1")), http.StatusForbidden)

	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused request changed what is stored or reached the root service: %q", panel.askedSince(asked))
	}
}

// Rule: a suspension removes the crontab of the account before its processes are ended, and
// keeps its rows; unsuspending writes it again; a delete removes it before the system user goes.
func TestCronJobsFollowTheAccount(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantRedirect(t, alice.post(cronJobsOfAlice+"/add", cronJobFields("0", "date")), cronJobsOfAlice+"?notice=cron-job-added")
	hostco := panel.visitorAs("hostco")

	asked := panel.rootService.requests()
	wantRedirect(t, hostco.post("/reseller/users/suspend", ticked("alice")), "/reseller/users?notice=accounts-suspended")
	suspension := panel.askedSince(asked)
	removal, end := strings.Index(suspension, "remove crontab of alice"), strings.Index(suspension, "end processes of alice")
	if removal < 0 || end < removal {
		t.Errorf("a suspension asked the root service %q, want the crontab removed before the processes are ended", suspension)
	}

	asked = panel.rootService.requests()
	wantRedirect(t, hostco.post("/reseller/users/suspend", ticked("alice")), "/reseller/users?notice=accounts-suspended")
	if since := panel.askedSince(asked); !strings.Contains(since, "write crontab of alice: [0 4 * * 0 date]") {
		t.Errorf("unsuspending asked the root service %q, want the crontab written again", since)
	}

	asked = panel.rootService.requests()
	wantRedirect(t, hostco.post("/reseller/users/delete", confirmedDelete("alice")), "/reseller/users?notice=accounts-deleted")
	deletion := panel.askedSince(asked)
	removal, deleteUser := strings.Index(deletion, "remove crontab of alice"), strings.Index(deletion, "delete alice")
	if removal < 0 || deleteUser < removal {
		t.Errorf("a delete asked the root service %q, want the crontab removed before the user", deletion)
	}
	if rows := panel.rowsOf("cron_jobs"); rows != "" {
		t.Errorf("after the delete the table holds %q, want nothing", rows)
	}
}
