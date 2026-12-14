package figures

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/processes"
	"serverpanel/internal/rootapi"
)

// addDomains stores finished domains of an account that exists.
func (fixture *fixture) addDomains(username string, names ...string) {
	fixture.t.Helper()
	for _, name := range names {
		const statement = "INSERT INTO domains VALUES (?, ?, 0, 0, 256, 64, 30, 1, 0)"
		if _, err := fixture.database.Exec(statement, name, username); err != nil {
			fixture.t.Fatal(err)
		}
	}
}

// siteLog is an access log of a test in its own folder.
type siteLog struct {
	t    *testing.T
	path string
}

// newSiteLog makes the log of a domain, or of a subdomain when its file name says so, and has the
// looks read it.
func (fixture *fixture) newSiteLog(domain, fileName string) siteLog {
	fixture.t.Helper()
	log := siteLog{t: fixture.t, path: filepath.Join(fixture.t.TempDir(), fileName)}
	log.write("")
	fixture.visitLogs = append(fixture.visitLogs, VisitLog{Domain: domain, Path: log.path})
	return log
}

func (log siteLog) write(content string) {
	log.t.Helper()
	if err := os.WriteFile(log.path, []byte(content), 0o640); err != nil {
		log.t.Fatal(err)
	}
}

func (log siteLog) add(lines ...string) {
	log.t.Helper()
	file, err := os.OpenFile(log.path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		log.t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(strings.Join(lines, "")); err != nil {
		log.t.Fatal(err)
	}
}

// rotate moves the log to its first rotated name and starts a new one, as logrotate does.
func (log siteLog) rotate() {
	log.t.Helper()
	if err := os.Rename(log.path, log.path+".1"); err != nil {
		log.t.Fatal(err)
	}
	log.write("")
}

// visitLine is a line of the panel's format, stamped with the moment in the server's zone; a
// negative time leaves the time out, as the combined format does.
func visitLine(moment time.Time, request string, status, bytes, microseconds int) string {
	line := fmt.Sprintf(`203.0.113.9 - - [%s] "%s" %d %d "-" "curl/8.18.0"`, moment.In(time.Local).Format("02/Jan/2006:15:04:05 -0700"), request, status, bytes)
	if microseconds >= 0 {
		line += fmt.Sprintf(" %d", microseconds)
	}
	return line + "\n"
}

var sometimeToday = time.Date(2026, 12, 11, 9, 58, 0, 0, time.Local)

func (fixture *fixture) siteDays() []string {
	fixture.t.Helper()
	return fixture.rowsOf("SELECT domain, day, requests, errors, bytes, answer_microseconds, requests_with_time, minutes_at_limit FROM site_days ORDER BY domain, day")
}

// Rule: a new log starts at its end; then each look adds to the domain's day what the logs gained:
// requests, errors (500 to 599), bytes, and the microseconds of the requests that had a time; a
// subdomain's log counts for its domain; the look's sums go into the server's row.
func TestTheLookCountsWhatTheSitesLogsGained(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("shopco")
	fixture.addDomains("shopco", "shop.example.org")
	own := fixture.newSiteLog("shop.example.org", "access.log")
	own.add(visitLine(sometimeToday, "GET /before HTTP/1.1", 200, 999, 1))
	api := fixture.newSiteLog("shop.example.org", "api.access.log")
	fixture.mustLookAt(tenOClock)
	want(t, "the days after the first look", fixture.siteDays(), []string(nil))
	want(t, "the requests of the first look", fixture.minute(tenOClock)[Requests], int64(0))

	own.add(visitLine(sometimeToday, "GET / HTTP/1.1", 200, 5000, 380000), visitLine(sometimeToday, "GET /old HTTP/1.1", 304, 0, -1))
	api.add(visitLine(sometimeToday, "POST /api HTTP/1.1", 502, 100, 2400000), "a line that is no visit\n")
	next := tenOClock.Add(time.Minute)
	fixture.mustLookAt(next)
	want(t, "the day", fixture.siteDays(), []string{"shop.example.org 2026-12-11 3 1 5100 2780000 2 0"})
	figures := fixture.minute(next)
	want(t, "the server's requests", []any{figures[Requests], figures[Errors], figures[AnswerMicroseconds], figures[RequestsWithTime]},
		[]any{int64(3), int64(1), int64(2780000), int64(2)})

	fixture.mustLookAt(next.Add(time.Minute))
	want(t, "the day after a look that read nothing", fixture.siteDays(), []string{"shop.example.org 2026-12-11 3 1 5100 2780000 2 0"})
}

// Rule (the critic's 10 and 11): a line counts for the day its own moment names, so a line
// stamped 23:59:59 that the look at 00:00 reads counts for the day before; a request or a browser
// name that holds quotes and numbers leaves the server's own status and bytes.
func TestTheLookReadsTheServersOwnFieldsAndDays(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("shopco")
	fixture.addDomains("shopco", "shop.example.org")
	log := fixture.newSiteLog("shop.example.org", "access.log")
	fixture.mustLookAt(tenOClock)
	lastSecond := time.Date(2026, 12, 11, 23, 59, 59, 0, time.Local)
	stamp := lastSecond.Format("02/Jan/2006:15:04:05 -0700")
	log.add(
		`203.0.113.9 - - [`+stamp+`] "GET /slow.php HTTP/1.1" 200 223 "-" "x\" 200 5 \"a\" \"b\" 999" 303605`+"\n",
		`203.0.113.9 - - [`+stamp+`] "GET /x\" 200" 400 524 "-" "-" 144`+"\n",
		`203.0.113.9 - - [`+stamp+`] "GET /q?a=\"%20200%205%20\" HTTP/1.1" 404 491 "-" "-" 79`+"\n",
		`203.0.113.9 - - [`+stamp+`] "GET /back\\" 503 7 "-" "-" 11`+"\n",
	)
	fixture.mustLookAt(time.Date(2026, 12, 12, 0, 0, 0, 0, time.Local))
	want(t, "the day", fixture.siteDays(), []string{"shop.example.org 2026-12-11 4 1 1245 303839 4 0"})
}

// Rule: when the log was rotated, the rest of the rotated file comes first if it is the file the
// position was stored for, then the new file from its start; a log that shrank is read from its
// start.
func TestALogIsReadOverARotation(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("shopco")
	fixture.addDomains("shopco", "shop.example.org")
	log := fixture.newSiteLog("shop.example.org", "access.log")
	fixture.mustLookAt(tenOClock)
	log.add(visitLine(sometimeToday, "GET /1 HTTP/1.1", 200, 1, 1))
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	log.add(visitLine(sometimeToday, "GET /2 HTTP/1.1", 200, 10, 1))
	log.rotate()
	log.add(visitLine(sometimeToday, "GET /3 HTTP/1.1", 200, 100, 1))
	fixture.mustLookAt(tenOClock.Add(2 * time.Minute))
	want(t, "the day over the rotation", fixture.siteDays(), []string{"shop.example.org 2026-12-11 3 0 111 3 3 0"})

	log.write(visitLine(sometimeToday, "GET / HTTP/1.1", 200, 1, 1))
	fixture.mustLookAt(tenOClock.Add(3 * time.Minute))
	want(t, "the day after the log shrank", fixture.siteDays(), []string{"shop.example.org 2026-12-11 4 0 112 4 4 0"})
}

// Rule: a line cut at the end of the log is left for the next look.
func TestALineCutAtTheEndIsReadByTheNextLook(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("shopco")
	fixture.addDomains("shopco", "shop.example.org")
	log := fixture.newSiteLog("shop.example.org", "access.log")
	fixture.mustLookAt(tenOClock)
	line := visitLine(sometimeToday, "GET / HTTP/1.1", 200, 42, 7)
	log.add(line[:30])
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	want(t, "the day with half a line", fixture.siteDays(), []string(nil))
	log.add(line[30:])
	fixture.mustLookAt(tenOClock.Add(2 * time.Minute))
	want(t, "the day with the whole line", fixture.siteDays(), []string{"shop.example.org 2026-12-11 1 0 42 7 1 0"})
}

// Rule: at most 16777216 bytes of one log in one look; the rest is skipped, and the next look
// reads from the end.
func TestALogOfMoreThan16MiBIsReadInPart(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("shopco")
	fixture.addDomains("shopco", "shop.example.org")
	log := fixture.newSiteLog("shop.example.org", "access.log")
	fixture.mustLookAt(tenOClock)
	line := visitLine(sometimeToday, "GET / HTTP/1.1", 200, 1, 1)
	lines := maxLogBytesPerLook/len(line) + 100
	log.add(strings.Repeat(line, lines))
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	want(t, "the requests read", fixture.minute(tenOClock.Add(time.Minute))[Requests], int64(maxLogBytesPerLook/len(line)))
	log.add(line)
	fixture.mustLookAt(tenOClock.Add(2 * time.Minute))
	want(t, "the requests of the next look", fixture.minute(tenOClock.Add(2 * time.Minute))[Requests], int64(1))
}

// Rule: without the list of logs the requests are empty and the look goes on; a log the web
// server has not written yet is no failure; a domain deleted since gets no row.
func TestTheLookWithoutTheLogs(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("shopco")
	fixture.visitLogs = []VisitLog{{Domain: "gone.example.org", Path: filepath.Join(t.TempDir(), "access.log")}}
	fixture.mustLookAt(tenOClock)
	gone := fixture.newSiteLog("gone.example.org", "access.log")
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	gone.add(visitLine(sometimeToday, "GET / HTTP/1.1", 200, 1, 1))
	fixture.mustLookAt(tenOClock.Add(2 * time.Minute))
	want(t, "the days of a domain that is gone", fixture.siteDays(), []string(nil))

	fixture.visitLogsErr = errors.New("the domains could not be read")
	later := tenOClock.Add(3 * time.Minute)
	if err := fixture.lookAt(later); err == nil {
		t.Error("the look said nothing of the logs it could not list")
	}
	if _, isThere := fixture.minute(later)[Requests]; isThere {
		t.Error("the requests were written without the logs")
	}
}

// Rule: a domain's minute at the limit is a look at which its pool had all 5 workers; a pool
// counts only for a domain of the account whose workers name it.
func TestMinutesAtTheLimitOfAPool(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("shopco", "bob")
	fixture.addDomains("shopco", "shop.example.org", "quiet.example.org")
	fixture.processes.Pools = map[processes.Pool]int{
		{Username: "shopco", Domain: "shop.example.org"}:  5,
		{Username: "shopco", Domain: "quiet.example.org"}: 4,
		{Username: "bob", Domain: "shop.example.org"}:     5,
	}
	fixture.mustLookAt(tenOClock)
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	want(t, "the days", fixture.siteDays(), []string{"shop.example.org 2026-12-11 0 0 0 0 0 2"})
}

// Rule: the database server's connections now, its queries per minute and its slow queries since
// the look before; after a restart (its uptime fell) the counters count from zero; without
// MariaDB the figures stay empty and that is no failure.
func TestTheDatabaseServersFigures(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.databaseErr = nil
	fixture.databaseServer = rootapi.DatabaseStatus{ThreadsConnected: 14, Questions: 1000, SlowQueries: 5, UptimeSeconds: 600, MaxConnections: 151}
	fixture.mustLookAt(tenOClock)
	figures := fixture.minute(tenOClock)
	want(t, "the first look", []any{figures[DatabaseConnections], figures[Queries], figures[SlowQueries]}, []any{int64(14), nil, nil})

	fixture.databaseServer = rootapi.DatabaseStatus{ThreadsConnected: 9, Questions: 1000 + 2*25200, SlowQueries: 7, UptimeSeconds: 720}
	later := tenOClock.Add(2 * time.Minute)
	fixture.mustLookAt(later)
	figures = fixture.minute(later)
	want(t, "two minutes later", []any{figures[DatabaseConnections], figures[Queries], figures[SlowQueries]}, []any{int64(9), int64(25200), int64(2)})

	fixture.databaseServer = rootapi.DatabaseStatus{ThreadsConnected: 1, Questions: 300000, SlowQueries: 1, UptimeSeconds: 30}
	restarted := later.Add(time.Minute)
	fixture.mustLookAt(restarted)
	figures = fixture.minute(restarted)
	want(t, "after a restart", []any{figures[Queries], figures[SlowQueries]}, []any{int64(300000), int64(1)})

	fixture.databaseErr = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	gone := restarted.Add(time.Minute)
	fixture.mustLookAt(gone)
	if _, isThere := fixture.minute(gone)[DatabaseConnections]; isThere {
		t.Error("connections were written without a database server")
	}
	fixture.databaseErr = &rootapi.RefusedError{Reason: rootapi.CodeBusy}
	if err := fixture.lookAt(gone.Add(time.Minute)); err == nil {
		t.Error("the look said nothing of a read that failed")
	}
}

// Rule: the web server's busy and idle workers from its status page; without an answer they stay
// empty and the look goes on.
func TestTheWebServersWorkers(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.webWorkers = logparse.WebWorkers{Busy: 22, Idle: 128}
	fixture.mustLookAt(tenOClock)
	figures := fixture.minute(tenOClock)
	want(t, "the workers", []any{figures[BusyWorkers], figures[IdleWorkers]}, []any{int64(22), int64(128)})
	fixture.webWorkersErr = errors.New("connection refused")
	next := tenOClock.Add(time.Minute)
	if err := fixture.lookAt(next); err == nil {
		t.Error("the look said nothing of the status page that did not answer")
	}
	if _, isThere := fixture.minute(next)[BusyWorkers]; isThere {
		t.Error("busy workers were written without an answer")
	}
}

// Rule: the limit of workers is the number of "MaxRequestWorkers" in mpm_event.conf; without the
// file it is not known.
func TestTheWebServersLimitOfWorkers(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	if _, isKnown := fixture.service.WebServerWorkerLimit(); isKnown {
		t.Error("a limit without the file")
	}
	fixture.files[webServerLimitFile] = &fstest.MapFile{Data: []byte("<IfModule mpm_event_module>\n\tMaxRequestWorkers\t  150\n</IfModule>\n")}
	if workers, isKnown := fixture.service.WebServerWorkerLimit(); !isKnown || workers != 150 {
		t.Errorf("the limit = %d, %v; want 150", workers, isKnown)
	}
}

// Rule: the pages read a day's rows the most requests first, with each domain's owner, and the
// slow queries of the last 60 minutes as a sum.
func TestTheReadsOfTheSitesAndTheSlowQueries(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("shopco", "example")
	fixture.addDomains("shopco", "shop.example.org")
	fixture.addDomains("example", "example.com")
	for _, statement := range []string{
		"INSERT INTO site_days VALUES ('example.com', '2026-12-11', 4912, 0, 600, 894000, 4912, 0)",
		"INSERT INTO site_days VALUES ('shop.example.org', '2026-12-11', 412300, 412, 4900, 1000, 10, 38)",
		"INSERT INTO site_days VALUES ('shop.example.org', '2026-12-10', 1, 0, 0, 0, 0, 0)",
	} {
		if _, err := fixture.database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	days, err := fixture.service.SitesOfDay(ctx, tenOClock)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the sites of the day", days, []SiteDay{
		{Domain: "shop.example.org", Username: "shopco", Requests: 412300, Errors: 412, Bytes: 4900, AnswerMicroseconds: 1000, RequestsWithTime: 10, MinutesAtLimit: 38},
		{Domain: "example.com", Username: "example", Requests: 4912, Bytes: 600, AnswerMicroseconds: 894000, RequestsWithTime: 4912},
	})

	fixture.clock.set(tenOClock)
	for moment, slow := range map[time.Time]int64{tenOClock.Add(-time.Hour): 30, tenOClock.Add(-59 * time.Minute): 2, tenOClock.Add(-time.Minute): 1} {
		if _, err := fixture.database.Exec("INSERT INTO server_minutes (moment, slow_queries) VALUES (?, ?)", moment.Unix(), slow); err != nil {
			t.Fatal(err)
		}
	}
	sum, err := fixture.service.SlowQueriesInLastHour(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the slow queries of the last hour", sum.Int64, int64(3))
}

// Rule: the count at 00:10 removes the sites' day rows older than 400 days.
func TestOldDaysOfTheSitesAreRemoved(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("shopco")
	fixture.addDomains("shopco", "shop.example.org")
	now := time.Date(2026, 12, 11, 0, 10, 0, 0, zone)
	fixture.clock.set(now)
	daysKept := now.AddDate(0, 0, -monitorrules.DayRowsKeptDays)
	for _, day := range []time.Time{daysKept.AddDate(0, 0, -1), daysKept} {
		if _, err := fixture.database.Exec("INSERT INTO site_days (domain, day) VALUES ('shop.example.org', ?)", dayKey(day)); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.service.RemoveOld(ctx); err != nil {
		t.Fatal(err)
	}
	want(t, "the day rows", fixture.rowsOf("SELECT day FROM site_days"), []string{dayKey(daysKept)})
}

// Rule: a look at which a site's pool has all its workers notes an event, and one at which a
// site's requests were answered with an error 10 times or more notes one with the count; notes of
// the same thing within 120 seconds are one event with a beginning and an end.
func TestPoolsAtTheLimitAndSitesWithErrorsAreEvents(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("shopco")
	fixture.addDomains("shopco", "shop.example.org", "quiet.example.org")
	shop := fixture.newSiteLog("shop.example.org", "access.log")
	quiet := fixture.newSiteLog("quiet.example.org", "access.log")
	fixture.processes.Pools = map[processes.Pool]int{{Username: "shopco", Domain: "shop.example.org"}: 5}
	fixture.mustLookAt(tenOClock)
	errorsOf := func(log siteLog, count int) {
		for range count {
			log.add(visitLine(sometimeToday, "GET / HTTP/1.1", 500, 0, 1))
		}
	}
	errorsOf(shop, 10)
	errorsOf(quiet, 9)
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	errorsOf(shop, 12)
	fixture.mustLookAt(tenOClock.Add(2 * time.Minute))
	fixture.processes.Pools = nil
	fixture.mustLookAt(tenOClock.Add(3 * time.Minute))
	later := tenOClock.Add(5 * time.Minute)
	fixture.processes.Pools = map[processes.Pool]int{{Username: "shopco", Domain: "shop.example.org"}: 5}
	fixture.mustLookAt(later)

	want(t, "the events", fixture.rowsOf("SELECT kind, subject, username, value, began, ended FROM events ORDER BY number"), []string{
		"pool_at_limit shop.example.org shopco 5 " + at(tenOClock) + " " + at(tenOClock.Add(2*time.Minute)),
		"site_errors shop.example.org - 22 " + at(tenOClock.Add(time.Minute)) + " " + at(tenOClock.Add(2*time.Minute)),
		"pool_at_limit shop.example.org shopco 5 " + at(later) + " " + at(later),
	})
	events, err := fixture.service.EventsBetween(ctx, later, later)
	if err != nil || len(events) != 1 || events[0].Kind != EventPoolAtLimit {
		t.Errorf("the events at the last look: %+v, %v", events, err)
	}
}
