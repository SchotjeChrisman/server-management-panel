package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"testing"
	"testing/fstest"

	"serverpanel/internal/activity"
	"serverpanel/internal/rootapi"
)

// fakeUpdatesRoot stands in for the root service's update operations: it reports updates, keeps
// the names of the operations it was asked for, and answers each one that changes something
// with failWith. While held is open, Check now and Install all do not answer.
type fakeUpdatesRoot struct {
	lock      sync.Mutex
	updates   rootapi.Updates
	readError error
	failWith  error
	asked     []string
	automatic rootapi.AutomaticUpdatesFields
	held      chan struct{}
}

func newFakeUpdatesRoot() *fakeUpdatesRoot {
	return &fakeUpdatesRoot{updates: rootapi.Updates{
		Waiting: []rootapi.WaitingUpdate{
			{Package: "openssl", Installed: "3.5.1-1ubuntu2", Available: "3.5.1-1ubuntu3", IsSecurity: true},
			{Package: "linux-image-generic", Available: "6.17.0-14", IsSecurity: true},
			{Package: "apache2", Installed: "2.4.66-1", Available: "2.4.66-2"},
		},
		AutomaticInstall: true,
	}}
}

func (fake *fakeUpdatesRoot) ReadUpdates(context.Context) (rootapi.Updates, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.updates, fake.readError
}

func (fake *fakeUpdatesRoot) change(operation string) ([]string, error) {
	fake.lock.Lock()
	held := fake.held
	fake.asked = append(fake.asked, operation)
	failWith := fake.failWith
	fake.lock.Unlock()
	if held != nil {
		<-held
	}
	return []string{operation + " said this"}, failWith
}

func (fake *fakeUpdatesRoot) RefreshUpdates(context.Context) ([]string, error) {
	return fake.change("refresh_updates")
}

func (fake *fakeUpdatesRoot) InstallUpdates(context.Context) ([]string, error) {
	output, err := fake.change("install_updates")
	if err == nil {
		fake.lock.Lock()
		fake.updates.Waiting = nil
		fake.lock.Unlock()
	}
	return output, err
}

func (fake *fakeUpdatesRoot) WriteAutomaticUpdates(_ context.Context, fields rootapi.AutomaticUpdatesFields) ([]string, error) {
	fake.lock.Lock()
	fake.automatic = fields
	fake.lock.Unlock()
	return fake.change("write_automatic_updates")
}

func (fake *fakeUpdatesRoot) RestartServer(context.Context) ([]string, error) {
	return fake.change("restart_server")
}

func (fake *fakeUpdatesRoot) set(change func(fake *fakeUpdatesRoot)) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	change(fake)
}

func (fake *fakeUpdatesRoot) changes() []string {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return slices.Clone(fake.asked)
}

const restartQuestionOpen = `id="confirm-typed" open data-modal`

// Rule: 029 names the packages that ask for a restart, lists what waits with its kind, and shows
// the switches as apt has them; the admin home leads to it, says what waits and has Reboot.
func TestTheUpdatesPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.runFiles["reboot-required"] = &fstest.MapFile{}
	panel.runFiles["reboot-required.pkgs"] = &fstest.MapFile{Data: []byte("linux-image-6.17.0-14-generic\nlibc6\nlibc6\nbad;name\n")}
	boss := panel.visitorAs("boss")

	answer := boss.get("/admin/updates")
	wantStatus(t, answer, http.StatusOK)
	page := answer.Body.String()
	wantAll(t, page,
		"A restart is needed", "The updates of linux-image-6.17.0-14-generic and libc6 take effect after a restart.",
		`<form method="post" action="/admin/restart">`, "Restart now",
		"All kinds", "Install all 3", `commandfor="confirm-install"`, `action="/admin/updates/check"`, "Check now", "1 - 3 of 3",
		`data-label="Package">openssl</td>`, `data-label="Installed">3.5.1-1ubuntu2</td>`, `data-label="Available">3.5.1-1ubuntu3</td>`,
		`data-label="Installed">-</td>`, `data-label="Package">apache2</td>`,
		statusLabel("pf-m-red", "Security"), statusLabel(greyLabel, "Regular"),
		"Install security updates automatically", `name="install" checked`, "Ubuntu installs them once a day, between 06:00 and 07:00.",
		"Restart the server when an update needs it", "The server restarts at 04:00 when an update needs it. If off, this page says when a restart is needed.",
		`<form id="install-updates" method="post" action="/admin/updates/install"></form>`, "Install all waiting updates?",
	)
	wantNone(t, page, "bad;name", `name="restart" checked`, restartQuestionOpen, "Updates are being installed.")
	if answer.Header().Get("Refresh") != "" {
		t.Error("029 loads itself again while nothing runs")
	}

	home := boss.get("/admin").Body.String()
	wantAll(t, home, sidebarLink("/admin/updates", "Operating system updates"), "3 waiting, 2 for security",
		`<form class="pf-v6-c-action-list__item" method="post" action="/admin/restart">`, "Reboot")
}

// Rule: without a list of packages the warning names none, and without the file there is none.
func TestTheRestartWarning(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantNone(t, boss.get("/admin/updates").Body.String(), "A restart is needed")
	panel.runFiles["reboot-required"] = &fstest.MapFile{}
	wantAll(t, boss.get("/admin/updates").Body.String(), "A restart is needed", "An update takes effect after a restart.")
}

// Rule: the filter narrows the list to security or regular updates and keeps its choice.
func TestTheKindFilter(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	security := boss.get("/admin/updates?kind=security").Body.String()
	wantAll(t, security, `data-label="Package">openssl</td>`, `data-label="Package">linux-image-generic</td>`, "1 - 2 of 2",
		`href="/admin/updates?kind=regular"`, "Install all 3")
	wantNone(t, security, `data-label="Package">apache2</td>`)

	regular := boss.get("/admin/updates?kind=regular").Body.String()
	wantAll(t, regular, `data-label="Package">apache2</td>`, "1 - 1 of 1")
	wantNone(t, regular, `data-label="Package">openssl</td>`)
}

// Rule: Install all answers at once and runs in the background; while it runs the page says so
// and loads again every 5 seconds, and Check now, Install all and a restart are refused. Its
// entry has the two steps and apt's output.
func TestInstallAllRunsInTheBackground(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	held := make(chan struct{})
	panel.updatesRoot.set(func(fake *fakeUpdatesRoot) { fake.held = held })
	boss := panel.visitorAs("boss")

	wantRedirect(t, boss.post("/admin/updates/install", url.Values{}), "/admin/updates?notice=updates-install-started")
	answer := boss.get("/admin/updates?notice=updates-install-started")
	entry := panel.newestEntry()
	wantAll(t, answer.Body.String(), "Installing the updates", "Updates are being installed.", `href="`+entryPath(entry)+`">Show details</a>`)
	if refresh := answer.Header().Get("Refresh"); refresh != "5" {
		t.Errorf("029 loads itself again after %q seconds, want 5", refresh)
	}
	if entry.What != "Install operating system updates" || entry.Result != activity.Running {
		t.Errorf("the newest entry is %q, %s", entry.What, entry.Result)
	}
	for path, fields := range map[string]url.Values{
		"/admin/updates/check":   {},
		"/admin/updates/install": {},
		"/admin/restart":         {"confirmation": {"restart"}},
	} {
		busy := boss.post(path, fields)
		wantStatus(t, busy, http.StatusServiceUnavailable)
		if busy.Header().Get("Retry-After") != "10" {
			t.Errorf("%s answered busy without Retry-After: 10", path)
		}
	}

	close(held)
	panel.osUpdates.Wait()
	if changes := panel.updatesRoot.changes(); !slices.Equal(changes, []string{"install_updates"}) {
		t.Errorf("the root service was asked for %q", changes)
	}
	entryPage := boss.get(entryPath(entry)).Body.String()
	wantAll(t, entryPage, stepRow("Install the updates", "pf-m-green", "Done"), stepRow("Read what waits now", "pf-m-green", "Done"),
		"install_updates said this", "Nothing waits now.")
	page := boss.get("/admin/updates").Body.String()
	wantNone(t, page, "Updates are being installed.", "Install all")
	wantLogged(t, panel, "the install", did("Install operating system updates", activity.ForServer, "boss"))
}

// Rule: Check now runs apt-get update in the background as its own entry.
func TestCheckNow(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/updates/check", url.Values{}), "/admin/updates?notice=updates-check-started")
	panel.osUpdates.Wait()
	if changes := panel.updatesRoot.changes(); !slices.Equal(changes, []string{"refresh_updates"}) {
		t.Errorf("the root service was asked for %q", changes)
	}
	wantLogged(t, panel, "the check", did("Check for operating system updates", activity.ForServer, "boss"))
}

// Rule: an install the root service did not do ends its entry as failed, and the next job may run.
func TestAnInstallThatFails(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.updatesRoot.set(func(fake *fakeUpdatesRoot) { fake.failWith = &rootapi.RefusedError{Reason: rootapi.CodeFailed} })
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/updates/install", url.Values{}), "/admin/updates?notice=updates-install-started")
	panel.osUpdates.Wait()
	entry := panel.newestEntry()
	if entry.What != "Install operating system updates" || entry.Result != activity.Failed {
		t.Errorf("the newest entry is %q, %s", entry.What, entry.Result)
	}
	wantAll(t, boss.get(entryPath(entry)).Body.String(), "install_updates said this")
	wantRedirect(t, boss.post("/admin/updates/check", url.Values{}), "/admin/updates?notice=updates-check-started")
}

// Rule: a restart asks for the word restart, from 029 and from the admin home alike, and only
// the word sends restart_server.
func TestARestartAsksForTheWord(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	answer := boss.post("/admin/restart", url.Values{})
	wantStatus(t, answer, http.StatusOK)
	wantAll(t, answer.Body.String(), restartQuestionOpen, "Restart the server?", "Type restart to confirm", `action="/admin/restart"`)

	answer = boss.post("/admin/restart", url.Values{"confirmation": {"RESTART"}})
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), restartQuestionOpen, "That is not restart.")
	if changes := panel.updatesRoot.changes(); len(changes) != 0 {
		t.Fatalf("a restart without the word asked the root service for %q", changes)
	}

	wantRedirect(t, boss.post("/admin/restart", url.Values{"confirmation": {"restart"}}), "/admin/updates?notice=restart-started")
	if changes := panel.updatesRoot.changes(); !slices.Equal(changes, []string{"restart_server"}) {
		t.Errorf("the restart asked the root service for %q", changes)
	}
	wantLogged(t, panel, "the restart", did("Restart the server", activity.ForServer, "boss"))
}

// Rule: a restart the root service did not do shows the way to its entry.
func TestARestartThatFails(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.updatesRoot.set(func(fake *fakeUpdatesRoot) { fake.failWith = &rootapi.RefusedError{Reason: rootapi.CodeFailed} })
	answer := panel.visitorAs("boss").post("/admin/restart", url.Values{"confirmation": {"restart"}})
	wantStatus(t, answer, http.StatusInternalServerError)
	wantAll(t, answer.Body.String(), "The server did not restart", `href="`+entryPath(panel.newestEntry())+`"`, "Show details")
}

// Rule: saving Automatic updates sends both switches; a file apt does not take changes nothing
// and says so.
func TestSaveAutomaticUpdates(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	wantRedirect(t, boss.post("/admin/updates/automatic", url.Values{"restart": {"on"}}), "/admin/updates?notice=automatic-updates-saved")
	panel.updatesRoot.set(func(fake *fakeUpdatesRoot) {
		if fake.automatic != (rootapi.AutomaticUpdatesFields{Install: false, Restart: true}) {
			t.Errorf("the root service was sent %+v", fake.automatic)
		}
		fake.failWith = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	})
	answer := boss.post("/admin/updates/automatic", url.Values{"install": {"on"}})
	wantStatus(t, answer, http.StatusInternalServerError)
	wantAll(t, answer.Body.String(), "apt did not take the change. Nothing was changed.")
	entry := panel.newestEntry()
	if entry.What != "Save the automatic updates" || entry.Result != activity.Failed {
		t.Errorf("the newest entry is %q, %s", entry.What, entry.Result)
	}
}

// Rule: without the panel's apt units 029 says so and has no list and no form, and the admin home
// has no Updates line.
func TestUpdatesNotInstalled(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.updatesRoot.set(func(fake *fakeUpdatesRoot) { fake.readError = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable} })
	boss := panel.visitorAs("boss")
	page := boss.get("/admin/updates").Body.String()
	wantAll(t, page, "The panel's units for operating system updates are not installed on this server.")
	wantNone(t, page, `action="/admin/updates/check"`, `action="/admin/updates/automatic"`)
	wantNone(t, boss.get("/admin").Body.String(), "for security", "None waiting")
}

// Rule: only an admin checks, installs, sets automatic updates and restarts.
func TestOnlyAdminsTouchUpdates(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	for _, session := range []string{"hostco", "alice"} {
		visitor := panel.visitorAs(session)
		for path, fields := range map[string]url.Values{
			"/admin/updates/check":     {},
			"/admin/updates/install":   {},
			"/admin/updates/automatic": {"install": {"on"}},
			"/admin/restart":           {"confirmation": {"restart"}},
		} {
			wantStatus(t, visitor.post(path, fields), statusOfLevelGuard)
		}
	}
	panel.osUpdates.Wait()
	if changes := panel.updatesRoot.changes(); len(changes) != 0 {
		t.Errorf("the root service was asked for %q", changes)
	}
}
