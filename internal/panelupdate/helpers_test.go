package panelupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/releaserules"
	"serverpanel/internal/releasesource"
	"serverpanel/internal/rootapi"
)

const testRepository = "owner/panel"

// running is the build of the panel-web every test runs as, unless it says otherwise.
var running = releaserules.Build{Version: "0.10.0", Built: 1000, Deploy: 1}

// testRelease is one release the stand-in for GitHub lists, with its three files.
type testRelease struct {
	tag     string
	isDraft bool
	files   map[string][]byte
	// sizes replaces the size the list gives for a file.
	sizes map[string]int64
}

var nextAssetID int64 = 100

// signedRelease builds a release of a version as build.sh does, signed with the key.
func signedRelease(t *testing.T, key ed25519.PrivateKey, version string, built int64, deploy int) testRelease {
	t.Helper()
	tarball := tarballOf(t, version)
	sum := sha256.Sum256(tarball)
	sums := releaserules.SumsText(sum[:], version, built, deploy)
	tag := "v" + version
	if strings.HasPrefix(version, "rolling-") {
		tag = releaserules.RollingTag
	}
	return testRelease{tag: tag, files: map[string][]byte{
		releaserules.SumsName:             sums,
		releaserules.SignatureName:        ed25519.Sign(key, sums),
		releaserules.TarballName(version): tarball,
	}}
}

func tarballOf(t *testing.T, version string) []byte {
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
		content := []byte(name + " " + version)
		if err := archive.WriteHeader(&tar.Header{Name: top + "/" + name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	return stream.Bytes()
}

// standIn is GitHub Releases as the tests have it: the list of releases over pages of at most
// perPage, each file by its asset number, and every request kept.
type standIn struct {
	server  *httptest.Server
	perPage int

	lock     sync.Mutex
	releases []testRelease
	assets   map[int64][]byte
	requests []*http.Request
	// answer, when set, answers a request in place of the stand-in.
	answer func(w http.ResponseWriter, r *http.Request) bool
}

func newStandIn(t *testing.T, releases ...testRelease) *standIn {
	t.Helper()
	stand := &standIn{perPage: 100, assets: map[int64][]byte{}}
	stand.server = httptest.NewTLSServer(http.HandlerFunc(stand.serve))
	t.Cleanup(stand.server.Close)
	stand.set(releases...)
	return stand
}

func (stand *standIn) set(releases ...testRelease) {
	stand.lock.Lock()
	defer stand.lock.Unlock()
	stand.releases = releases
}

func (stand *standIn) requestCount() int {
	stand.lock.Lock()
	defer stand.lock.Unlock()
	return len(stand.requests)
}

func (stand *standIn) serve(w http.ResponseWriter, r *http.Request) {
	stand.lock.Lock()
	stand.requests = append(stand.requests, r.Clone(context.Background()))
	answer := stand.answer
	stand.lock.Unlock()
	if answer != nil && answer(w, r) {
		return
	}
	listPath := "/repos/" + testRepository + "/releases"
	assetPath := listPath + "/assets/"
	switch {
	case r.URL.Path == listPath:
		stand.serveList(w, r)
	case strings.HasPrefix(r.URL.Path, assetPath):
		id, _ := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, assetPath), 10, 64)
		stand.lock.Lock()
		content, found := stand.assets[id]
		stand.lock.Unlock()
		if !found {
			http.NotFound(w, r)
			return
		}
		w.Write(content)
	default:
		http.NotFound(w, r)
	}
}

// serveList answers one page of the list in GitHub's shape, with a Link header to the next page.
func (stand *standIn) serveList(w http.ResponseWriter, r *http.Request) {
	stand.lock.Lock()
	defer stand.lock.Unlock()
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	var listed []map[string]any
	for _, release := range stand.releases {
		var assets []map[string]any
		for name, content := range release.files {
			nextAssetID++
			stand.assets[nextAssetID] = content
			size, isGiven := release.sizes[name]
			if !isGiven {
				size = int64(len(content))
			}
			assets = append(assets, map[string]any{"id": nextAssetID, "name": name, "size": size, "browser_download_url": "x"})
		}
		listed = append(listed, map[string]any{"tag_name": release.tag, "draft": release.isDraft, "prerelease": true, "body": "notes", "assets": assets})
	}
	start, end := (page-1)*stand.perPage, page*stand.perPage
	if end < len(listed) {
		next := stand.server.URL + r.URL.Path + "?per_page=100&page=" + strconv.Itoa(page+1)
		w.Header().Set("Link", fmt.Sprintf(`<%s>; rel="next", <%s>; rel="last"`, next, next))
	}
	shown := []map[string]any{}
	if start < len(listed) {
		shown = listed[start:min(end, len(listed))]
	}
	answer, _ := json.Marshal(shown)
	w.Write(answer)
}

// clientFor is NewClient as cmd makes it, dialling the stand-in alone, and trusting its
// certificate.
func clientFor(t *testing.T, stand *standIn) *http.Client {
	t.Helper()
	address, err := netip.ParseAddrPort(strings.TrimPrefix(stand.server.URL, "https://"))
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(func(dialled netip.AddrPort) bool { return dialled == address })
	trusted := x509.NewCertPool()
	trusted.AddCert(stand.server.Certificate())
	client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: trusted}
	return client
}

// fakeRoot stands in for the root service's operations of Panel updates.
type fakeRoot struct {
	lock        sync.Mutex
	rootVersion string
	staged      []rootapi.StagePanelUpdateFields
	stageErr    error
	// updates are what read_panel_update answers, one after the other; the last one stays.
	updates []rootapi.PanelUpdate
	readErr error
	reads   int
	// afterStage gives read_panel_update its answers once a release is staged.
	afterStage func(fields rootapi.StagePanelUpdateFields) []rootapi.PanelUpdate
}

func (root *fakeRoot) ReadRootVersion(context.Context) (rootapi.RootVersion, error) {
	root.lock.Lock()
	defer root.lock.Unlock()
	return rootapi.RootVersion{Version: root.rootVersion}, nil
}

func (root *fakeRoot) StagePanelUpdate(_ context.Context, fields rootapi.StagePanelUpdateFields) ([]string, error) {
	root.lock.Lock()
	defer root.lock.Unlock()
	root.staged = append(root.staged, fields)
	if root.stageErr != nil {
		return []string{"refused"}, root.stageErr
	}
	if root.afterStage != nil {
		root.updates = root.afterStage(fields)
	}
	return []string{"staged"}, nil
}

func (root *fakeRoot) ReadPanelUpdate(context.Context, rootapi.ReadPanelUpdateFields) (rootapi.PanelUpdate, error) {
	root.lock.Lock()
	defer root.lock.Unlock()
	root.reads++
	if root.readErr != nil {
		return rootapi.PanelUpdate{}, root.readErr
	}
	if len(root.updates) == 0 {
		return rootapi.PanelUpdate{}, nil
	}
	update := root.updates[0]
	if len(root.updates) > 1 {
		root.updates = root.updates[1:]
	}
	return update, nil
}

func (root *fakeRoot) stagedCount() int {
	root.lock.Lock()
	defer root.lock.Unlock()
	return len(root.staged)
}

// told is a message to every admin.
type told struct {
	subject, text string
}

// testService is a service against the stand-in, the fake root service and a real Activity log.
type testService struct {
	*Service
	t         *testing.T
	stand     *standIn
	root      *fakeRoot
	log       *activity.Log
	database  *sql.DB
	key       ed25519.PrivateKey
	clock     *testClock
	channel   string
	automatic bool

	tellLock sync.Mutex
	told     []told
}

type testClock struct {
	lock sync.Mutex
	now  time.Time
}

func (clock *testClock) read() time.Time {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	return clock.now
}

func (clock *testClock) pass(length time.Duration) {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	clock.now = clock.now.Add(length)
}

func newTestKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return public, private
}

func newTestService(t *testing.T, releases ...testRelease) *testService {
	t.Helper()
	public, private := newTestKey(t)
	return newTestServiceWith(t, public, private, testRepository, releases...)
}

// newTestServiceWith builds a service with this key and repository; the releases are made by
// the caller with private.
func newTestServiceWith(t *testing.T, public ed25519.PublicKey, private ed25519.PrivateKey, repository string, releases ...testRelease) *testService {
	t.Helper()
	ctx := context.Background()
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	for _, schema := range []string{activity.Schema, activity.StepsSchema, Schema} {
		if _, err := database.ExecContext(ctx, schema); err != nil {
			t.Fatal(err)
		}
	}
	clock := &testClock{now: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)}
	test := &testService{t: t, root: &fakeRoot{rootVersion: running.Version}, log: activity.New(database, clock.read), database: database, key: private, clock: clock, channel: releaserules.Stable}
	test.stand = newStandIn(t, releases...)
	reach := Reach{
		Source:      releasesource.Source{Address: test.stand.server.URL, Repository: repository, Key: public},
		Client:      clientFor(t, test.stand),
		Own:         running,
		Folder:      filepath.Join(t.TempDir(), "update"),
		Channel:     func() string { return test.channel },
		IsAutomatic: func() bool { return test.automatic },
		TellAdmins:  test.tell,
	}
	test.Service = New(database, test.root, test.log, reach, clock.read)
	test.pollPause = time.Millisecond
	t.Cleanup(test.Wait)
	return test
}

func (test *testService) tell(_ context.Context, subject, text string) error {
	test.tellLock.Lock()
	defer test.tellLock.Unlock()
	test.told = append(test.told, told{subject, text})
	return nil
}

func (test *testService) messages() []told {
	test.tellLock.Lock()
	defer test.tellLock.Unlock()
	return append([]told{}, test.told...)
}

func (test *testService) release(version string, built int64, deploy int) testRelease {
	return signedRelease(test.t, test.key, version, built, deploy)
}

// watcher is the watcher of an update an admin starts.
func (test *testService) watcher(what string) Watcher {
	return test.log.Watch(func(string) activity.Entry {
		return activity.Entry{What: what, For: activity.ForServer, StartedBy: "chris"}
	})
}

func (test *testService) check() Outcome {
	test.t.Helper()
	outcome, err := test.Check(context.Background(), "chris")
	if err != nil {
		test.t.Fatal(err)
	}
	return outcome
}

// entryAndSteps reads an entry's result and the states of its steps.
func (test *testService) entryAndSteps(number int64) (activity.Result, []activity.StepState) {
	test.t.Helper()
	entry, found, err := test.log.Entry(context.Background(), number)
	if err != nil || !found {
		test.t.Fatalf("entry %d: %v, %v", number, found, err)
	}
	read, err := test.log.Steps(context.Background(), number)
	if err != nil {
		test.t.Fatal(err)
	}
	var states []activity.StepState
	for _, step := range read {
		states = append(states, step.State)
	}
	return entry.Result, states
}

func (test *testService) outputOf(number int64) string {
	test.t.Helper()
	lines, err := test.log.Output(context.Background(), number)
	if err != nil {
		test.t.Fatal(err)
	}
	var texts []string
	for _, line := range lines {
		texts = append(texts, line.Text)
	}
	return strings.Join(texts, "\n")
}

func (test *testService) folderEntries() []string {
	test.t.Helper()
	entries, err := os.ReadDir(test.reach.Folder)
	if err != nil {
		test.t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// endedResult is a read_panel_update answer whose result has ended in this state.
func endedResult(entry int64, state, reason string) rootapi.PanelUpdate {
	return rootapi.PanelUpdate{Result: &rootapi.UpdateResult{State: state, Entry: entry, From: "0.10.0", To: "0.11.0", Started: 1, Ended: 2, Reason: reason}}
}

func runningResult(entry int64) rootapi.PanelUpdate {
	return rootapi.PanelUpdate{UnitRuns: true, Result: &rootapi.UpdateResult{State: rootapi.UpdateRunning, Entry: entry, From: "0.10.0", To: "0.11.0", Started: 1}}
}
