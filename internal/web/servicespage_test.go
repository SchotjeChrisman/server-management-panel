package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"serverpanel/internal/activity"
	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
)

// testMachine is what the machine of every test panel says of itself: up 41 days and 6 hours,
// 3.1 GB of 8 GB memory in use, on testProcessors.
var testMachine = fstest.MapFS{
	"proc/uptime":    {Data: []byte("3564000.00 100.00\n")},
	"proc/loadavg":   {Data: []byte("1.31 1.28 1.22 2/310 4711\n")},
	"proc/meminfo":   {Data: []byte("MemTotal:        8388608 kB\nMemAvailable:    5138022 kB\n")},
	"etc/os-release": {Data: []byte("NAME=\"Ubuntu\"\nPRETTY_NAME=\"Ubuntu 26.04 LTS\"\n")},
}

const testProcessors = 4

// fakeServicesRoot stands in for the root service's service operations. Every unit of the list
// runs at first, but named, which the server does not have; a control sets the unit's state, or
// answers failControl.
type fakeServicesRoot struct {
	lock        sync.Mutex
	states      map[string]rootapi.UnitState
	controls    []rootapi.ServiceFields
	failControl error
}

// unitsRunSince is when every running unit of a test panel started.
var unitsRunSince = time.Now().Add(-41 * 24 * time.Hour)

func newFakeServicesRoot() *fakeServicesRoot {
	fake := &fakeServicesRoot{states: map[string]rootapi.UnitState{}}
	for _, listed := range carerules.Services {
		state := rootapi.UnitState{
			Unit: listed.Unit, LoadState: "loaded", ActiveState: "active", UnitFileState: "enabled",
			MemoryBytes: 222298112, ActiveSinceUnix: unitsRunSince.Unix(), Version: "1:2.4.66-2ubuntu2.10",
		}
		if listed.Unit == "named.service" {
			state = rootapi.UnitState{Unit: listed.Unit, LoadState: "not-found"}
		}
		fake.states[listed.Unit] = state
	}
	return fake
}

func (fake *fakeServicesRoot) ReadServices(context.Context) (rootapi.Services, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	var read rootapi.Services
	for _, listed := range carerules.Services {
		read.Units = append(read.Units, fake.states[listed.Unit])
	}
	return read, nil
}

func (fake *fakeServicesRoot) ControlService(_ context.Context, fields rootapi.ServiceFields) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.controls = append(fake.controls, fields)
	if fake.failControl != nil {
		return []string{"proftpd.service: Failed with result 'exit-code'."}, fake.failControl
	}
	state := fake.states[fields.Unit]
	state.ActiveState = "active"
	if fields.Action == carerules.ActionStop {
		state.ActiveState = "inactive"
	}
	fake.states[fields.Unit] = state
	return nil, nil
}

func (fake *fakeServicesRoot) setStopped(unit string) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	state := fake.states[unit]
	state.ActiveState = "inactive"
	fake.states[unit] = state
}

func (fake *fakeServicesRoot) controlsAsked() int {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return len(fake.controls)
}

func controlFields(unit, action string) url.Values {
	return url.Values{"unit": {unit}, "action": {action}}
}

func confirmedStop(unit string) url.Values {
	fields := controlFields(unit, carerules.ActionStop)
	fields.Set("confirmed", "yes")
	return fields
}

const (
	stopProftpdItem    = `<input type="hidden" name="unit" value="proftpd.service"><input type="hidden" name="action" value="stop">`
	restartProftpdItem = `<input type="hidden" name="unit" value="proftpd.service"><input type="hidden" name="action" value="restart">`
	startProftpdItem   = `<input type="hidden" name="unit" value="proftpd.service"><input type="hidden" name="action" value="start">`
)

// Rule: 021 shows the machine's figures and a row for each unit systemd has loaded, with the
// package's version as the pages show it, and memory and running time only while it runs.
// Stop and Restart are in the menu of a running unit, Start in that of one that does not run.
func TestTheAdminsServicesPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.servicesRoot.setStopped("proftpd.service")
	answer := panel.visitorAs("boss").get("/admin/services")
	wantStatus(t, answer, http.StatusOK)
	page := answer.Body.String()
	wantAll(t, page,
		"41 days, 6 hours", "1.31, 1.28, 1.22", "3.1 GB of 8 GB in use", "4 cores", "Ubuntu 26.04 LTS",
		"Start, stop or restart a service from the menu at the end of its row.",
		`data-label="Service">apache2</td>`, `data-label="Does">Web server</td>`, `data-label="Version">2.4.66</td>`,
		`data-label="Memory">212 MB</td>`, `data-label="Running since">41 days</td>`,
		`data-label="Service">proftpd</td>`, statusLabel("pf-m-yellow", "Stopped"),
		startProftpdItem, `name="unit" value="apache2.service"><input type="hidden" name="action" value="stop">`,
		`name="unit" value="apache2.service"><input type="hidden" name="action" value="restart">`,
	)
	wantNone(t, page, `data-label="Service">named</td>`, stopProftpdItem, restartProftpdItem,
		`name="unit" value="apache2.service"><input type="hidden" name="action" value="start">`)
	if strings.Count(page, `data-label="Memory">-</td>`) != 1 || strings.Count(page, `data-label="Running since">-</td>`) != 1 {
		t.Error("the stopped unit shows a memory figure or a running time")
	}
}

// Rule: the pages of Reseller and User level show the same without the menu and with the drawn
// sentence, and take no POST; the control is for admins only.
func TestTheReadOnlyServicesPages(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	for session, path := range map[string]string{"hostco": "/reseller/services", "boss": "/reseller/services", "alice": "/user/services"} {
		visitor := panel.visitorAs(session)
		answer := visitor.get(path)
		wantStatus(t, answer, http.StatusOK)
		page := answer.Body.String()
		wantAll(t, page, "A service that is not running is probably down.", `data-label="Service">proftpd</td>`, "Ubuntu 26.04 LTS")
		wantNone(t, page, `name="action"`, "Actions for proftpd")
		if answer := visitor.post(path, controlFields("proftpd.service", carerules.ActionRestart)); answer.Code < http.StatusBadRequest {
			t.Errorf("POST %s as %s: status %d, want a refusal", path, session, answer.Code)
		}
	}
	for _, session := range []string{"hostco", "alice"} {
		wantStatus(t, panel.visitorAs(session).post("/admin/services/control", controlFields("proftpd.service", carerules.ActionRestart)), statusOfLevelGuard)
	}
	if asked := panel.servicesRoot.controlsAsked(); asked != 0 {
		t.Errorf("the root service was asked %d controls", asked)
	}
}

// Rule: Stop asks first, naming what starts the unit again, and nothing is stopped until the
// question is answered. Then the stop is an Activity entry of one step.
func TestStopAsksFirst(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	answer := boss.post("/admin/services/control", controlFields("proftpd.service", carerules.ActionStop))
	wantStatus(t, answer, http.StatusOK)
	wantAll(t, answer.Body.String(), `id="stop-question" open data-modal`, "Stop proftpd?",
		"proftpd stays stopped until something starts it again: Start on this page, a restart of the server or of the panel, or a change that reloads it.",
		stopProftpdItem+`<input type="hidden" name="confirmed" value="yes">`)
	if asked := panel.servicesRoot.controlsAsked(); asked != 0 {
		t.Fatalf("the question stopped the unit: %d controls", asked)
	}
	wantLogged(t, panel, "the question")

	wantRedirect(t, boss.post("/admin/services/control", confirmedStop("proftpd.service")), "/admin/services?notice=service-stopped")
	wantLogged(t, panel, "a stop", did("Stop proftpd", activity.ForServer, "boss"))
	page := boss.get("/admin/services?notice=service-stopped").Body.String()
	wantAll(t, page, "Service stopped", startProftpdItem)
}

func TestStartAndRestart(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.servicesRoot.setStopped("proftpd.service")
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/services/control", controlFields("proftpd.service", carerules.ActionStart)), "/admin/services?notice=service-started")
	wantRedirect(t, boss.post("/admin/services/control", controlFields("proftpd.service", carerules.ActionRestart)), "/admin/services?notice=service-restarted")
	wantLogged(t, panel, "a start and a restart",
		did("Start proftpd", activity.ForServer, "boss"), did("Restart proftpd", activity.ForServer, "boss"))
}

// Rule: a unit that is not in the state asked for shows 151 with "Show details" leading to the
// failed Activity entry, which has the unit's journal lines.
func TestAControlThatFailsShowsTheWayToItsEntry(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.servicesRoot.setStopped("proftpd.service")
	panel.servicesRoot.failControl = &rootapi.RefusedError{Reason: "proftpd.service is failed after start"}

	answer := panel.visitorAs("boss").post("/admin/services/control", controlFields("proftpd.service", carerules.ActionStart))
	wantStatus(t, answer, http.StatusInternalServerError)
	entry := panel.newestEntry()
	if entry.What != "Start proftpd" || entry.Result != activity.Failed {
		t.Fatalf("the newest entry is %q, %s; want Start proftpd, failed", entry.What, entry.Result)
	}
	wantAll(t, answer.Body.String(), "Could not start proftpd", `href="`+entryPath(entry)+`"`, "Show details")
	wantAll(t, panel.visitorAs("boss").get(entryPath(entry)).Body.String(), "Failed with result")
}

// Rule: a unit and an action reach the root service only from the fixed lists.
func TestAControlOutsideTheListsIsRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	for _, fields := range []url.Values{
		controlFields("panel-web.service", carerules.ActionStop),
		controlFields("proftpd.service; reboot", carerules.ActionStart),
		controlFields("proftpd.service", "reload"),
		{"unit": {"proftpd.service"}},
	} {
		wantStatus(t, boss.post("/admin/services/control", fields), statusRefusedForm)
	}
	if asked := panel.servicesRoot.controlsAsked(); asked != 0 {
		t.Errorf("the root service was asked %d controls", asked)
	}
	wantLogged(t, panel, "controls outside the lists")
}

// Rule: the admin home shows the load on the processors and the memory with their bars, and the
// three homes lead to their level's page.
func TestTheHomesShowTheMachineAndLeadToTheServices(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	home := panel.visitorAs("boss").get("/admin").Body.String()
	wantAll(t, home,
		"1.31 on 4 cores", `<progress class="panel-figure-bar" max="100" value="32" aria-label="Load">`,
		"3.1 GB of 8 GB", `<progress class="panel-figure-bar" max="100" value="38" aria-label="Memory">`,
		`<a href="/admin/services">System / services info</a>`)
	wantAll(t, panel.visitorAs("hostco").get("/reseller").Body.String(), `<a href="/reseller/services">System / services info</a>`)
	wantAll(t, panel.visitorAs("alice").get("/user").Body.String(), `<a href="/user/services">System / services info</a>`)
}
