package web

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/activity"
	"serverpanel/internal/panelupdate"
	"serverpanel/internal/releaserules"
	"serverpanel/internal/releasesource"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

// testPanelVersion is the version the test panel's programs are.
const testPanelVersion = "0.10.0"

const testReleaseRepository = "owner/panel"

// fakePanelRoot stands in for the root service's operations of Panel updates. An update it is
// handed waits for held to close, then fails as one whose new version did not keep running.
type fakePanelRoot struct {
	lock        sync.Mutex
	rootVersion string
	update      rootapi.PanelUpdate
	staged      []rootapi.StagePanelUpdateFields
	held        chan struct{}
}

func (fake *fakePanelRoot) ReadRootVersion(context.Context) (rootapi.RootVersion, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return rootapi.RootVersion{Version: fake.rootVersion}, nil
}

func (fake *fakePanelRoot) StagePanelUpdate(_ context.Context, fields rootapi.StagePanelUpdateFields) ([]string, error) {
	fake.lock.Lock()
	held := fake.held
	fake.lock.Unlock()
	if held != nil {
		<-held
	}
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.staged = append(fake.staged, fields)
	fake.update = rootapi.PanelUpdate{Result: &rootapi.UpdateResult{
		Entry: fields.Entry, From: testPanelVersion, To: fields.Version,
		State: rootapi.UpdateFailed, Reason: rootapi.UpdateReasonNotKeptAlive, Ended: 3000,
	}}
	return nil, nil
}

func (fake *fakePanelRoot) ReadPanelUpdate(context.Context, rootapi.ReadPanelUpdateFields) (rootapi.PanelUpdate, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.update, nil
}

func (fake *fakePanelRoot) set(change func(fake *fakePanelRoot)) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	change(fake)
}

// releaseStand is GitHub Releases with the releases of one test, signed with its key.
type releaseStand struct {
	server *httptest.Server
	key    ed25519.PrivateKey

	lock   sync.Mutex
	listed []map[string]any
	assets map[string][]byte
}

func newReleaseStand(t *testing.T) *releaseStand {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	stand := &releaseStand{key: key, assets: map[string][]byte{}}
	stand.server = httptest.NewTLSServer(http.HandlerFunc(stand.serve))
	t.Cleanup(stand.server.Close)
	return stand
}

// add puts up a release of the version as build.sh makes it.
func (stand *releaseStand) add(t *testing.T, version string, deploy int) {
	t.Helper()
	tarball := releaseTarball(t, version)
	sum := sha256.Sum256(tarball)
	sums := releaserules.SumsText(sum[:], version, 2000, deploy)
	files := map[string][]byte{
		releaserules.SumsName:             sums,
		releaserules.SignatureName:        ed25519.Sign(stand.key, sums),
		releaserules.TarballName(version): tarball,
	}
	stand.lock.Lock()
	defer stand.lock.Unlock()
	var assets []map[string]any
	for name, content := range files {
		id := strconv.Itoa(len(stand.assets) + 1)
		stand.assets[id] = content
		assets = append(assets, map[string]any{"id": len(stand.assets), "name": name, "size": len(content)})
	}
	stand.listed = append(stand.listed, map[string]any{"tag_name": "v" + version, "draft": false, "assets": assets})
}

func (stand *releaseStand) serve(w http.ResponseWriter, r *http.Request) {
	stand.lock.Lock()
	defer stand.lock.Unlock()
	listPath := "/repos/" + testReleaseRepository + "/releases"
	if r.URL.Path == listPath {
		answer, _ := json.Marshal(stand.listed)
		w.Write(answer)
		return
	}
	content, found := stand.assets[strings.TrimPrefix(r.URL.Path, listPath+"/assets/")]
	if !found {
		http.NotFound(w, r)
		return
	}
	w.Write(content)
}

// source is the stand as the panel's release source, with the repository given.
func (stand *releaseStand) source(repository string) releasesource.Source {
	return releasesource.Source{Address: stand.server.URL, Repository: repository, Key: stand.key.Public().(ed25519.PublicKey)}
}

// client dials the stand alone and trusts its certificate.
func (stand *releaseStand) client(t *testing.T) *http.Client {
	t.Helper()
	address := netip.MustParseAddrPort(strings.TrimPrefix(stand.server.URL, "https://"))
	client := panelupdate.NewClient(func(dialled netip.AddrPort) bool { return dialled == address })
	trusted := x509.NewCertPool()
	trusted.AddCert(stand.server.Certificate())
	client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: trusted}
	return client
}

// releaseTarball is a tarball with the two programs under the release's top folder.
func releaseTarball(t *testing.T, version string) []byte {
	t.Helper()
	top := releaserules.TopFolder(version)
	var stream bytes.Buffer
	zipped := gzip.NewWriter(&stream)
	archive := tar.NewWriter(zipped)
	for _, name := range []string{top + "/", top + "/build/"} {
		if err := archive.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"build/panel-web", "build/panel-root"} {
		content := []byte(name)
		if err := archive.WriteHeader(&tar.Header{Name: top + "/" + name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		archive.Write(content)
	}
	archive.Close()
	zipped.Close()
	return stream.Bytes()
}

// newPanelWithReleases starts a populated panel that takes its releases from the stand.
func newPanelWithReleases(t *testing.T, stand *releaseStand, repository string) *testPanel {
	t.Helper()
	return newPanelWithReleasesAt(t, stand, repository, newTestClock())
}

func newPanelWithReleasesAt(t *testing.T, stand *releaseStand, repository string, clock *testClock) *testPanel {
	t.Helper()
	return startTestPanelWithReleases(t, populatedFolder(t), panelHostname, clock.Now, stand.source(repository), stand.client(t))
}

const (
	updateQuestion = "Update the panel to 0.11.0?"
	updateButton   = `<span class="pf-v6-c-button__text">Update panel</span>`
)

// Rule: 024 shows both programs' versions, what built them, the channel with the way to change it,
// that no usage data is collected and the licences; the admin home leads to it. Without a release
// key it says so in place of the outcome, offers no update, and Check now is refused.
func TestThePanelUpdatesPageWithoutAKey(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	answer := boss.get("/admin/panel")
	wantStatus(t, answer, http.StatusOK)
	page := answer.Body.String()
	wantAll(t, page, "This panel", "Version", testPanelVersion, "Root service", "Built with", runtime.Version(),
		"Stable", `<a href="/admin/settings">Change</a>`, panelupdate.ErrNoKey.Error(), `action="/admin/panel/check"`, "Check now",
		"None is collected or sent anywhere", `<a href="/admin/panel/licences">Show licences of the software it uses</a>`)
	wantNone(t, page, updateButton, "Last update", "differs from the web part", "Not checked yet")

	refused := boss.post("/admin/panel/check", url.Values{})
	wantStatus(t, refused, http.StatusUnprocessableEntity)
	wantAll(t, refused.Body.String(), panelupdate.ErrNoKey.Error())
	wantStatus(t, boss.post("/admin/panel/update", url.Values{"version": {"0.11.0"}}), http.StatusUnprocessableEntity)
	if len(panel.panelRoot.staged) != 0 {
		t.Error("an update was staged without a key")
	}

	wantAll(t, boss.get("/admin").Body.String(), sidebarLink("/admin/panel", "Panel updates"))
}

// Rule: a panel built without the name of its repository says so in place of the outcome.
func TestThePanelUpdatesPageWithoutARepository(t *testing.T) {
	t.Parallel()
	panel := newPanelWithReleases(t, newReleaseStand(t), "")
	boss := panel.visitorAs("boss")
	wantAll(t, boss.get("/admin/panel").Body.String(), panelupdate.ErrNoRepository.Error())
	wantStatus(t, boss.post("/admin/panel/check", url.Values{}), http.StatusUnprocessableEntity)
}

// Rule: when the root service is of another version than panel-web, the row says an update is
// half done.
func TestTheRootServiceOfAnotherVersion(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.panelRoot.set(func(fake *fakePanelRoot) { fake.rootVersion = "0.11.0" })
	wantAll(t, panel.visitorAs("boss").get("/admin/panel").Body.String(), "0.11.0, differs from the web part: an update is half done")
}

// Rule: Check now shows the outcome with when and by whom; Update panel is there only while the
// outcome offers a release, and asks first. The update answers at once, runs in the background,
// and while it runs the page says so and loads again every 5 seconds, and both buttons are refused.
func TestCheckNowAndUpdatePanel(t *testing.T) {
	t.Parallel()
	stand := newReleaseStand(t)
	clock := newTestClock()
	panel := newPanelWithReleasesAt(t, stand, testReleaseRepository, clock)
	boss := panel.visitorAs("boss")

	wantAll(t, boss.get("/admin/panel").Body.String(), "Not checked yet")
	wantRedirect(t, boss.post("/admin/panel/check", url.Values{}), "/admin/panel?notice=panel-checked")
	upToDate := boss.get("/admin/panel?notice=panel-checked").Body.String()
	wantAll(t, upToDate, "Checked for a newer version", "The Stable channel has no release yet.", "by boss")
	wantNone(t, upToDate, updateButton)

	stand.add(t, "0.11.0", 1)
	// A check within a minute of the last one answers that one's outcome.
	clock.advance(time.Minute)
	boss.post("/admin/panel/check", url.Values{})
	offered := boss.get("/admin/panel").Body.String()
	wantAll(t, offered, `pf-m-blue"><span class="pf-v6-c-label__content"><span class="pf-v6-c-label__text">0.11.0 is available`,
		updateButton, updateQuestion, "The panel restarts and is away for up to two minutes. If the new version does not start, the one running now is put back.",
		`<form id="update-panel" method="post" action="/admin/panel/update"><input type="hidden" name="version" value="0.11.0"></form>`)

	held := make(chan struct{})
	letStageEnd := sync.OnceFunc(func() { close(held) })
	// Registered after the panel's own, so it runs before the panel waits for its update.
	t.Cleanup(letStageEnd)
	panel.panelRoot.set(func(fake *fakePanelRoot) { fake.held = held })
	wantStatus(t, boss.post("/admin/panel/update", url.Values{"version": {"0.10.5"}}), http.StatusUnprocessableEntity)
	wantRedirect(t, boss.post("/admin/panel/update", url.Values{"version": {"0.11.0"}}), "/admin/panel?notice=panel-update-started")
	answer := boss.get("/admin/panel")
	wantAll(t, answer.Body.String(), "The panel is being updated to 0.11.0. It restarts and is away for up to two minutes.")
	if refresh := answer.Header().Get("Refresh"); refresh != "5" {
		t.Errorf("024 loads itself again after %q seconds, want 5", refresh)
	}
	for _, path := range []string{"/admin/panel/check", "/admin/panel/update"} {
		busy := boss.post(path, url.Values{"version": {"0.11.0"}})
		wantStatus(t, busy, http.StatusServiceUnavailable)
		if busy.Header().Get("Retry-After") != "10" {
			t.Errorf("%s answered busy without Retry-After: 10", path)
		}
	}
	entry := panel.newestEntry()
	if entry.What != "Update the panel to 0.11.0" || entry.StartedBy != "boss" {
		t.Errorf("the newest entry is %q by %q", entry.What, entry.StartedBy)
	}
	letStageEnd()
	panel.panelUpdates.Wait()
	panel.panelRoot.set(func(fake *fakePanelRoot) {
		if len(fake.staged) != 1 || fake.staged[0].Version != "0.11.0" {
			t.Errorf("staged: %+v", fake.staged)
		}
	})
	if result := panel.newestEntry().Result; result != activity.Failed {
		t.Errorf("the entry ended %s", result)
	}
}

// Rule: a release whose deploy number is higher needs its install steps run by hand: the row says
// so with the address of the release, and offers no update.
func TestAReleaseThatNeedsInstallSteps(t *testing.T) {
	t.Parallel()
	stand := newReleaseStand(t)
	stand.add(t, "0.11.0", 2)
	panel := newPanelWithReleases(t, stand, testReleaseRepository)
	boss := panel.visitorAs("boss")
	boss.post("/admin/panel/check", url.Values{})
	page := boss.get("/admin/panel").Body.String()
	wantAll(t, page, "0.11.0 needs its install steps run by hand: read its README.",
		`href="https://github.com/owner/panel/releases/tag/v0.11.0"`)
	wantNone(t, page, updateButton)
}

// Rule: the card "Last update" says how the last update went, with the way to its entry.
func TestTheLastUpdateCard(t *testing.T) {
	t.Parallel()
	tests := []struct {
		state, reason, previous string
		want                    []string
	}{
		{rootapi.UpdateDone, "", "0.9.0", []string{"Updated from 0.9.0 to 0.10.0 on", "The update replaced panel-web and panel-root and nothing else.",
			"The programs from before the last update are kept in /var/lib/server-panel-update/previous"}},
		{rootapi.UpdateFailed, rootapi.UpdateReasonNotKeptAlive, "", []string{"Updating to 0.10.0 failed on", "the new version did not start, so 0.9.0 was put back."}},
		{rootapi.UpdateFailed, "Too little room: 10 MB are free.", "", []string{"failed on", ": too little room: 10 MB are free."}},
		{rootapi.UpdateFailed, rootapi.UpdateReasonCutOff, "", []string{"The update to 0.10.0 was cut off before it ended."}},
		{rootapi.UpdateNotPutBack, "Putting the previous version back failed.", "0.9.0", []string{"and 0.9.0 could not be put back: putting the previous version back failed.",
			"put them back by hand as deploy/README.md says"}},
	}
	for _, each := range tests {
		panel := newPopulatedPanel(t)
		panel.panelRoot.set(func(fake *fakePanelRoot) {
			fake.update = rootapi.PanelUpdate{
				Result:          &rootapi.UpdateResult{Entry: 7, From: "0.9.0", To: "0.10.0", State: each.state, Reason: each.reason, Ended: 3000},
				PreviousVersion: each.previous,
			}
		})
		page := panel.visitorAs("boss").get("/admin/panel").Body.String()
		wantAll(t, page, append([]string{"Last update", `href="` + activityEntryPath(addressNumber(7)) + `">Show details</a>`}, each.want...)...)
		if each.state != rootapi.UpdateDone {
			wantNone(t, page, "and nothing else.")
		}
	}
}

// Rule: 023 has the release channel of three values with its helper line, saves it, refuses a
// fourth value; the tick of updating automatically says what it does, or that it does nothing
// while the panel holds no release key.
func TestTheReleaseChannelChoice(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	page := boss.get("/admin/settings").Body.String()
	wantAll(t, page, "Release channel", `name="release_channel"`, `value="stable" selected`, `value="testing"`, `value="rolling"`,
		releaseChannelHelp, noReleaseKeyHelp)
	wantNone(t, page, automaticPanelUpdatesHelp)

	wantStatus(t, boss.post("/admin/settings/administrator", with(administratorCardFields(), "release_channel", "nightly")), statusRefusedForm)
	wantRedirect(t, boss.post("/admin/settings/administrator", with(administratorCardFields(), "release_channel", "rolling")), "/admin/settings?notice=settings-saved")
	if channel := panel.settings.Current().Text(settings.ReleaseChannel); channel != releaserules.Rolling {
		t.Errorf("the channel is %q", channel)
	}
	wantAll(t, boss.get("/admin/panel").Body.String(), "Rolling")

	withKey := newPanelWithReleases(t, newReleaseStand(t), testReleaseRepository)
	wantAll(t, withKey.visitorAs("boss").get("/admin/settings").Body.String(), automaticPanelUpdatesHelp)
}

// Rule: a change of channel forgets the outcome of the last check, which was of the other channel.
func TestAChangeOfChannelForgetsTheCheck(t *testing.T) {
	t.Parallel()
	stand := newReleaseStand(t)
	stand.add(t, "0.11.0", 1)
	panel := newPanelWithReleases(t, stand, testReleaseRepository)
	boss := panel.visitorAs("boss")
	boss.post("/admin/panel/check", url.Values{})
	wantAll(t, boss.get("/admin/panel").Body.String(), updateButton)
	boss.post("/admin/settings/administrator", with(administratorCardFields(), "release_channel", "testing"))
	page := boss.get("/admin/panel").Body.String()
	wantAll(t, page, "Not checked yet", "Testing")
	wantNone(t, page, updateButton)
}

// Rule: the licences page shows the licence of Go, of every module of the build, of PatternFly and
// of its fonts.
func TestTheLicencesPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	answer := panel.visitorAs("boss").get("/admin/panel/licences")
	wantStatus(t, answer, http.StatusOK)
	page := answer.Body.String()
	wantAll(t, page, ">Go<", "The Go Authors", ">modernc.org/sqlite<", ">PatternFly<", "MIT License", ">The fonts of PatternFly<", "SIL OPEN FONT LICENSE Version 1.1")
	modules := LicencedModules()
	if !slices.Contains(modules, "modernc.org/sqlite") || !slices.Contains(modules, "golang.org/x/sys") {
		t.Errorf("modules: %v", modules)
	}
	for _, module := range modules {
		wantAll(t, page, ">"+module+"<")
	}
}
