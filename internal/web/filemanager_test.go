package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"serverpanel/internal/files"
	"serverpanel/internal/rootapi"
)

// fakeHome stands in for the root service's home operations. It changes no folder: it lists the
// folders a test put there, and every home folder, which is empty until a test fills it, and
// writes down what it was asked to change.
type fakeHome struct {
	lock sync.Mutex
	// folders are the folders that are there, by "<username>:<path>", with what each holds.
	folders map[string][]rootapi.Entry
	// refusedFolders are folders whose listing is refused, by the same key, with the code.
	refusedFolders map[string]string
	// end is what every listing ends with.
	end rootapi.ListingEnd
	// refusal is the code every operation that changes something answers; empty: it is done.
	refusal string
	// notDone are the rows an operation on ticked rows does not do; the others are done.
	notDone []rootapi.NotDone
	// contents are the files that are there, by the same key, with what each holds.
	contents map[string]string
	// readCut is what a read ends in after the whole content; nil: the end.
	readCut error
	// readPause is how long a read waits before each byte it hands over, as a slow root service
	// does; it stops when the request's context ends, as the client's conversation does.
	readPause time.Duration
	asked     []string
}

func homeKey(username, path string) string {
	return username + ":" + path
}

func (home *fakeHome) put(username, path string, entries ...rootapi.Entry) {
	home.lock.Lock()
	defer home.lock.Unlock()
	home.folders[homeKey(username, path)] = entries
}

func (home *fakeHome) refuseFolder(username, path, code string) {
	home.lock.Lock()
	defer home.lock.Unlock()
	if home.refusedFolders == nil {
		home.refusedFolders = map[string]string{}
	}
	home.refusedFolders[homeKey(username, path)] = code
}

func (home *fakeHome) requests() string {
	home.lock.Lock()
	defer home.lock.Unlock()
	return strings.Join(home.asked, ", ")
}

func (home *fakeHome) ListFolder(ctx context.Context, fields rootapi.PathFields) (rootapi.Listing, error) {
	home.lock.Lock()
	defer home.lock.Unlock()
	key := homeKey(fields.Username, fields.Path)
	if code, isRefused := home.refusedFolders[key]; isRefused {
		return rootapi.Listing{}, &rootapi.RefusedError{Reason: code}
	}
	entries, isThere := home.folders[key]
	if !isThere && fields.Path != "" {
		return rootapi.Listing{}, &rootapi.RefusedError{Reason: rootapi.CodeMissing}
	}
	return rootapi.Listing{Entries: slices.Clone(entries), ListingEnd: home.end}, nil
}

// putFile puts a file with its content into a folder that is there.
func (home *fakeHome) putFile(username, path, content string) {
	home.lock.Lock()
	defer home.lock.Unlock()
	if home.contents == nil {
		home.contents = map[string]string{}
	}
	home.contents[homeKey(username, path)] = content
}

func (home *fakeHome) content(username, path string) (string, bool) {
	home.lock.Lock()
	defer home.lock.Unlock()
	content, isThere := home.contents[homeKey(username, path)]
	return content, isThere
}

func (home *fakeHome) ReadFile(ctx context.Context, fields rootapi.ReadFileFields) (rootapi.FileHeader, io.ReadCloser, error) {
	home.lock.Lock()
	defer home.lock.Unlock()
	home.asked = append(home.asked, fmt.Sprintf("read %s %q max=%d idle=%d", fields.Username, fields.Path, fields.MaxBytes, fields.IdleSeconds))
	key := homeKey(fields.Username, fields.Path)
	content, isFile := home.contents[key]
	if _, isFolder := home.folders[key]; isFolder {
		return rootapi.FileHeader{}, nil, &rootapi.RefusedError{Reason: rootapi.CodeNotFile}
	}
	if !isFile {
		return rootapi.FileHeader{}, nil, &rootapi.RefusedError{Reason: rootapi.CodeMissing}
	}
	if fields.MaxBytes > 0 && int64(len(content)) > fields.MaxBytes {
		return rootapi.FileHeader{}, nil, &rootapi.RefusedError{Reason: rootapi.CodeTooLarge}
	}
	var reader io.Reader = strings.NewReader(content)
	if home.readCut != nil {
		reader = io.MultiReader(reader, iotest.ErrReader(home.readCut))
	}
	if home.readPause > 0 {
		reader = &slowReader{ctx: ctx, reader: reader, pause: home.readPause}
	}
	return rootapi.FileHeader{Size: int64(len(content)), Mode: "644"}, io.NopCloser(reader), nil
}

// slowReader hands over one byte at a time, each after a pause.
type slowReader struct {
	ctx    context.Context
	reader io.Reader
	pause  time.Duration
}

func (slow *slowReader) Read(piece []byte) (int, error) {
	select {
	case <-slow.ctx.Done():
		return 0, slow.ctx.Err()
	case <-time.After(slow.pause):
	}
	return slow.reader.Read(piece[:min(len(piece), 1)])
}

// WriteFile stores what it is sent unless the refusal says otherwise, which it answers before it
// reads, as the root service does.
func (home *fakeHome) WriteFile(ctx context.Context, fields rootapi.WriteFileFields, content io.Reader) error {
	request := fmt.Sprintf("write %s %q %q max=%d idle=%d", fields.Username, fields.Folder, fields.Name, fields.MaxBytes, fields.IdleSeconds)
	if err := home.change(request); err != nil {
		return err
	}
	home.lock.Lock()
	_, isFolder := home.folders[homeKey(fields.Username, fields.Folder)]
	home.lock.Unlock()
	if !isFolder && fields.Folder != "" {
		return &rootapi.RefusedError{Reason: rootapi.CodeMissing}
	}
	written, err := io.ReadAll(io.LimitReader(content, fields.MaxBytes+1))
	if err != nil {
		return err
	}
	if int64(len(written)) > fields.MaxBytes {
		return &rootapi.RefusedError{Reason: rootapi.CodeTooLarge}
	}
	home.putFile(fields.Username, files.Join(fields.Folder, fields.Name), string(written))
	return nil
}

func (home *fakeHome) change(request string) error {
	home.lock.Lock()
	defer home.lock.Unlock()
	home.asked = append(home.asked, request)
	if home.refusal != "" {
		return &rootapi.RefusedError{Reason: home.refusal}
	}
	return nil
}

func (home *fakeHome) onRows(request string, names []string) (rootapi.Outcome, error) {
	if err := home.change(request); err != nil {
		return rootapi.Outcome{}, err
	}
	return rootapi.Outcome{Done: len(names) - len(home.notDone), NotDone: home.notDone}, nil
}

func (home *fakeHome) MakeFolder(ctx context.Context, fields rootapi.EntryFields) error {
	return home.change(fmt.Sprintf("folder %s %q %q", fields.Username, fields.Folder, fields.Name))
}

func (home *fakeHome) MakeFile(ctx context.Context, fields rootapi.MakeFileFields) error {
	return home.change(fmt.Sprintf("file %s %q %q template=%t", fields.Username, fields.Folder, fields.Name, fields.Template))
}

func (home *fakeHome) RenameEntry(ctx context.Context, fields rootapi.RenameFields) error {
	return home.change(fmt.Sprintf("rename %s %q %q to %q overwrite=%t", fields.Username, fields.Folder, fields.Name, fields.NewName, fields.Overwrite))
}

func (home *fakeHome) DuplicateFile(ctx context.Context, fields rootapi.EntryFields) error {
	return home.change(fmt.Sprintf("duplicate %s %q %q", fields.Username, fields.Folder, fields.Name))
}

func (home *fakeHome) CopyEntries(ctx context.Context, fields rootapi.TransferFields) (rootapi.Outcome, error) {
	return home.onRows(fmt.Sprintf("copy %s %q %q to %q", fields.Username, fields.Folder, fields.Names, fields.To), fields.Names)
}

func (home *fakeHome) MoveEntries(ctx context.Context, fields rootapi.TransferFields) (rootapi.Outcome, error) {
	return home.onRows(fmt.Sprintf("move %s %q %q to %q", fields.Username, fields.Folder, fields.Names, fields.To), fields.Names)
}

func (home *fakeHome) DeleteEntries(ctx context.Context, fields rootapi.EntriesFields) (rootapi.Outcome, error) {
	return home.onRows(fmt.Sprintf("delete %s %q %q", fields.Username, fields.Folder, fields.Names), fields.Names)
}

func (home *fakeHome) SetPermission(ctx context.Context, fields rootapi.PermissionFields) (rootapi.Outcome, error) {
	return home.onRows(fmt.Sprintf("permission %s %q %q %s", fields.Username, fields.Folder, fields.Names, fields.Mode), fields.Names)
}

// changedAt is when every entry of the tests last changed: "2 December 09:40" on the page.
var changedAt = time.Date(2026, 12, 2, 9, 40, 0, 0, time.Local).Unix()

func folderEntry(name string) rootapi.Entry {
	return rootapi.Entry{Name: name, Kind: rootapi.KindFolder, Size: 4096, Mode: "755", ModifiedUnix: changedAt}
}

func fileEntry(name string, size int64, mode string) rootapi.Entry {
	return rootapi.Entry{Name: name, Kind: rootapi.KindFile, Size: size, Mode: mode, ModifiedUnix: changedAt}
}

// The folder of alice's site, as 094 draws it.
const (
	alicesSite       = "domains/alice.example.org/public_html"
	alicesSitePage   = "/user/files?path=domains%2Falice.example.org%2Fpublic_html"
	alicesSiteRename = "/user/files/rename?path=domains%2Falice.example.org%2Fpublic_html%2F"
)

// aliceWithSiteFiles gives alice the domain alice.example.org and the files of 094 in its site.
func (panel *testPanel) aliceWithSiteFiles() *visitor {
	panel.t.Helper()
	alice := panel.aliceWithDomains("alice.example.org")
	panel.home.put("alice", "")
	panel.home.put("alice", alicesSite,
		fileEntry("wp-config.php", 3482, "600"), folderEntry("wp-content"), fileEntry("index.html", 405, "644"),
		folderEntry("beta"), fileEntry(".htaccess", 612, "644"),
		rootapi.Entry{Name: "current", Kind: rootapi.KindLink, Size: 23, Mode: "777", ModifiedUnix: changedAt},
	)
	return alice
}

// The file manager as drawn on 094: the folder as a trail, its rows with folders first, and the
// forms under them. A folder of a finished domain's site can be protected; every row can be
// renamed; a file can be copied beside itself.
func TestFileManagerPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()

	page := alice.get(alicesSitePage).Body.String()
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">File manager</h1>`,
		`<a href="/user/files" class="pf-v6-c-breadcrumb__link">/</a>`,
		`<a href="/user/files?path=domains" class="pf-v6-c-breadcrumb__link">domains</a>`,
		`<a href="/user/files?path=domains%2Falice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<span class="pf-v6-c-breadcrumb__link pf-m-current">public_html</span>`,
		`placeholder="Find a file"`, "6 items",
		"Name", "Size", "Perm.", "Date", "Action",
		`<td class="pf-v6-c-table__td pf-v6-c-table__check"></td>`,
		`<a href="/user/files?path=domains%2Falice.example.org">../ Up a level</a>`,
		rowOf("beta"), `<i class="fas fa-folder panel-cell-icon" aria-hidden="true"></i><a href="/user/files?path=domains%2Falice.example.org%2Fpublic_html%2Fbeta">beta</a>`,
		"755", "2 December 09:40",
		`<a href="/user/domains/alice.example.org/protected-directories/protect?path=beta">Protect</a>`,
		`<a href="`+alicesSiteRename+`beta">Rename</a>`,
		rowOf("wp-content"),
		rowOf(".htaccess"), `<i class="fas fa-file panel-cell-icon" aria-hidden="true"></i><a href="/user/files/download?path=domains%2Falice.example.org%2Fpublic_html%2F.htaccess">.htaccess</a>`, "612 B", "644",
		`<a href="`+alicesSiteRename+`.htaccess">Rename</a>`,
		`<form method="post" action="/user/files/duplicate"><input type="hidden" name="path" value="domains/alice.example.org/public_html"><input type="hidden" name="name" value=".htaccess"><button class="pf-v6-c-button pf-m-link pf-m-inline" type="submit">Copy</button></form>`,
		rowOf("current"), `<i class="fas fa-link panel-cell-icon" aria-hidden="true"></i>current`, `data-label="Size">-</td>`,
		`<a href="`+alicesSiteRename+`current">Rename</a></span>`,
		rowOf("index.html"), "405 B",
		rowOf("wp-config.php"), "3.4 KB", "600",
		`<input type="hidden" name="path" value="domains/alice.example.org/public_html" form="ticked-rows">`,
		`<input type="text" name="mode" value="644"`, `formaction="/user/files/permission"`, "Set permission",
		`<input type="text" name="to" value="" list="destinations"`,
		`<option value="/"></option><option value="/domains/alice.example.org"></option><option value="/domains/alice.example.org/public_html"></option><option value="/domains/alice.example.org/public_html/beta"></option>`,
		`formaction="/user/files/move"`, "Move to", `formaction="/user/files/copy"`, "Copy to",
		`<button class="pf-v6-c-button pf-m-danger pf-m-secondary panel-file-rows__delete" type="submit" form="ticked-rows" formaction="/user/files/delete">`,
		`action="/user/files/folder"`, `placeholder="Folder name"`, "Create folder",
		`action="/user/files/file"`, `placeholder="File name"`, "Create file", "HTML template",
	)
	wantNone(t, page, "<dialog", "Upa level")
	if protects := strings.Count(page, ">Protect</a>"); protects != 2 {
		t.Errorf("%d folders can be protected, want beta and wp-content", protects)
	}
	if copies := strings.Count(page, ">Copy</button>"); copies != 3 {
		t.Errorf("%d rows can be copied, want the 3 files", copies)
	}

	// The home folder has no way up, and its trail is "/" alone.
	home := alice.get("/user/files").Body.String()
	wantAll(t, home, `<span class="pf-v6-c-breadcrumb__link pf-m-current">/</span>`, "0 items")
	wantNone(t, home, "Up a level")
}

// Rule: "Protect" stands only beside a folder in the public_html of a finished domain of the
// account; the folders above it and those of a domain that is not finished have none.
func TestProtectStandsOnlyInAFinishedSite(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	panel.home.put("alice", "domains", folderEntry("alice.example.org"), folderEntry("gone.example.org"))
	panel.home.put("alice", "domains/alice.example.org", folderEntry("public_html"), folderEntry("logs"))
	wantNone(t, alice.get("/user/files?path=domains").Body.String(), ">Protect<")
	wantInOrder(t, alice.get("/user/files?path=domains%2Falice.example.org").Body.String(),
		rowOf("logs"), rowOf("public_html"), `<a href="/user/domains/alice.example.org/protected-directories/protect?path=">Protect</a>`)
	if _, err := panel.database.Exec("UPDATE domains SET not_finished = 1 WHERE name = 'alice.example.org'"); err != nil {
		t.Fatal(err)
	}
	wantNone(t, alice.get(alicesSitePage).Body.String(), ">Protect<")
}

// Rule: the folder is searched by name, sorted by the column clicked, and paged, and its address
// keeps the folder; a folder that holds more than one page gets milestone 2's paging.
func TestFileManagerListFollowsItsAddress(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	found := alice.get(alicesSitePage + "&q=wp").Body.String()
	wantAll(t, found, rowOf("wp-config.php"), rowOf("wp-content"), "2 items", `<input type="hidden" name="path" value="domains/alice.example.org/public_html">`)
	wantNone(t, found, rowOf("index.html"))
	wantInOrder(t, alice.get(alicesSitePage+"&sort=size&desc=1").Body.String(), rowOf("wp-config.php"), rowOf("index.html"))

	var many []rootapi.Entry
	for number := range 25 {
		many = append(many, fileEntry(fmt.Sprintf("file%02d", number), 1, "644"))
	}
	panel.home.put("alice", "many", many...)
	wantAll(t, alice.get("/user/files?path=many").Body.String(), "1 - 20 of 25", `href="/user/files?page=2&amp;path=many"`)
}

// Rule: a path that breaks its rule, and a folder that is not there, answer 404 with a link to
// the home folder; a path through a link the file manager does not follow says so.
func TestFilePathsThatAreNoPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	long := strings.Repeat("a", 2049)
	for _, path := range []string{"..", "domains/..", "/domains", "domains//x", long, "missing"} {
		answer := alice.get("/user/files?path=" + url.QueryEscape(path))
		wantStatus(t, answer, http.StatusNotFound)
		wantAll(t, answer.Body.String(), `<a class="pf-v6-c-button pf-m-primary" href="/user/files">`, "Open the home folder")
		wantStatus(t, alice.get("/user/files/rename?path="+url.QueryEscape(path)), http.StatusNotFound)
	}
	for _, path := range []string{"..", "/domains", long} {
		wantStatus(t, alice.post(makeFolderPath, url.Values{"path": {path}, "name": {"new"}}), http.StatusNotFound)
	}
	if asked := panel.home.requests(); asked != "" {
		t.Errorf("the root service was asked %q about paths that break their rule", asked)
	}

	panel.home.refuseFolder("alice", "current", rootapi.CodeOutside)
	answer := alice.get("/user/files?path=current")
	wantStatus(t, answer, http.StatusNotFound)
	wantAll(t, answer.Body.String(), "This path goes through a link that the file manager does not follow. Open the folder it points to instead.")
}

// Rule: every route of the file manager needs a session at User level.
func TestFileRoutesNeedASession(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	stranger := panel.newVisitor()
	wantRedirect(t, stranger.get("/user/files"), "/sign-in")
	wantRedirect(t, stranger.get("/user/files/rename?path=a"), "/sign-in")
	for _, path := range []string{"/user/files/download?path=a", "/user/files/edit?path=a", "/user/files/upload?path="} {
		wantRedirect(t, stranger.get(path), "/sign-in")
	}
	wantRedirect(t, stranger.send(uploadRequest(uploadPath, url.Values{"path": {""}}, map[string]string{"a": "data"})), "/sign-in")
	for _, path := range []string{makeFolderPath, makeFilePath, duplicatePath, permissionPath, movePath, copyPath, deleteFilesPath, renamePath, editPath} {
		wantRedirect(t, stranger.post(path, url.Values{"path": {""}, "name": {"a"}}), "/sign-in")
	}
	if asked := panel.home.requests(); asked != "" {
		t.Errorf("the root service was asked %q without a session", asked)
	}
}

// Rule: each form does its one operation in the home of the session's account, whatever the
// form says of a username, and leads back to the folder with its notice.
func TestFileOperations(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	panel.home.put("alice", "site", fileEntry("index.html", 405, "644"))
	logged := len(panel.logged())
	steps := []struct {
		path   string
		fields url.Values
		goesTo string
		asked  string
	}{
		{makeFolderPath, url.Values{"path": {"domains"}, "name": {"new folder"}}, "/user/files?path=domains&notice=folder-created", `folder alice "domains" "new folder"`},
		{makeFilePath, url.Values{"path": {""}, "name": {"-index.html"}, "template": {"on"}}, "/user/files/edit?path=-index.html&notice=file-saved", `file alice "" "-index.html" template=true`},
		{makeFilePath, url.Values{"path": {"site"}, "name": {"empty.txt"}}, "/user/files/edit?path=site%2Fempty.txt&notice=file-saved", `file alice "site" "empty.txt" template=false`},
		{duplicatePath, url.Values{"path": {"site"}, "name": {"index.html"}}, "/user/files?path=site&notice=file-copied", `duplicate alice "site" "index.html"`},
		{permissionPath, url.Values{"path": {"site"}, "ticked": {"a", "b"}, "mode": {"700"}}, "/user/files?path=site&notice=permission-set", `permission alice "site" ["a" "b"] 700`},
		{movePath, url.Values{"path": {"site"}, "ticked": {"a"}, "to": {"/domains/x"}}, "/user/files?path=site&notice=files-moved", `move alice "site" ["a"] to "domains/x"`},
		{copyPath, url.Values{"path": {"site"}, "ticked": {"a"}, "to": {"domains/x"}}, "/user/files?path=site&notice=files-copied", `copy alice "site" ["a"] to "domains/x"`},
		{copyPath, url.Values{"path": {"site"}, "ticked": {"a"}, "to": {"/"}}, "/user/files?path=site&notice=files-copied", `copy alice "site" ["a"] to ""`},
		{copyPath, url.Values{"path": {"site"}, "ticked": {"a"}, "to": {""}}, "/user/files?path=site&notice=files-copied", `copy alice "site" ["a"] to ""`},
		{renamePath, url.Values{"path": {"site/index.html"}, "new_name": {"main.html"}}, "/user/files?path=site&notice=renamed", `rename alice "site" "index.html" to "main.html" overwrite=false`},
		{renamePath, url.Values{"path": {"site/index.html"}, "new_name": {"main.html"}, "overwrite": {"on"}}, "/user/files?path=site&notice=renamed", `rename alice "site" "index.html" to "main.html" overwrite=true`},
		{deleteFilesPath, url.Values{"path": {"site"}, "ticked": {"a"}, "confirmation": {"a"}}, "/user/files?path=site&notice=files-deleted", `delete alice "site" ["a"]`},
	}
	for _, step := range steps {
		before := panel.home.requests()
		step.fields.Set("username", "bobby")
		wantRedirect(t, alice.post(step.path, step.fields), step.goesTo)
		if asked := strings.TrimPrefix(strings.TrimPrefix(panel.home.requests(), before), ", "); asked != step.asked {
			t.Errorf("%s asked %q, want %q", step.path, asked, step.asked)
		}
	}
	wantAll(t, alice.get("/user/files?path=site&notice=files-deleted").Body.String(), "Files deleted")
	wantLoggedNext(t, panel, logged, "the file manager in the account's own session")
}

// Rule: a ticked name that breaks its rule refuses the whole request, as does a destination that
// breaks the path rule or lies in a ticked folder; nothing is asked and the folder is shown again
// with the reason and what was ticked and typed.
func TestFileRequestsRefusedAsAWhole(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	refusals := []struct {
		path   string
		fields url.Values
		reason string
	}{
		{movePath, url.Values{"path": {alicesSite}, "ticked": {"index.html", "a/b"}, "to": {"/domains"}}, "A name has 1 to 255 bytes"},
		{permissionPath, url.Values{"path": {alicesSite}, "ticked": {"index.html", "index.html"}, "mode": {"644"}}, "A row is named twice."},
		{permissionPath, url.Values{"path": {alicesSite}, "ticked": {"index.html"}, "mode": {"0644"}}, "Give three digits from 0 to 7, such as 755."},
		{copyPath, url.Values{"path": {alicesSite}, "ticked": {"index.html"}, "to": {"//x"}}, "Type a folder from the home folder down"},
		{copyPath, url.Values{"path": {alicesSite}, "ticked": {"beta"}, "to": {"/" + alicesSite + "/beta/deeper"}}, "The destination is a ticked folder or lies inside one."},
		{deleteFilesPath, url.Values{"path": {alicesSite}}, "Tick at least one row."},
		{makeFolderPath, url.Values{"path": {alicesSite}, "name": {".."}}, "A name has 1 to 255 bytes"},
	}
	for _, refusal := range refusals {
		answer := alice.post(refusal.path, refusal.fields)
		wantStatus(t, answer, http.StatusUnprocessableEntity)
		wantAll(t, answer.Body.String(), refusal.reason)
	}
	if asked := panel.home.requests(); asked != "" {
		t.Errorf("the root service was asked %q", asked)
	}
	page := alice.post(copyPath, url.Values{"path": {alicesSite}, "ticked": {"beta"}, "to": {"/" + alicesSite + "/beta"}, "mode": {"700"}}).Body.String()
	wantAll(t, page, tickedRow("beta"), `name="mode" value="700"`, `name="to" value="/domains/alice.example.org/public_html/beta"`)
	page = alice.post(makeFolderPath, url.Values{"path": {alicesSite}, "name": {"a/b"}}).Body.String()
	wantAll(t, page, `name="name" value="a/b" placeholder="Folder name"`, `name="name" value="" placeholder="File name"`)
}

// Rule: what the root service answers is shown with the file manager's own sentence for its
// code: a name that is there, rows that were not done, a code nobody knows, an operation that was
// stopped, and no room for one more operation.
func TestFileAnswersOfTheRootService(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	newFolder := url.Values{"path": {alicesSite}, "name": {"beta"}}

	panel.home.refusal = rootapi.CodeExists
	wantAll(t, alice.post(makeFolderPath, newFolder).Body.String(), "beta is already there.")
	answer := alice.post(duplicatePath, url.Values{"path": {alicesSite}, "name": {"index.html"}})
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	wantAll(t, answer.Body.String(), "copy-of-index.html is already there. Rename it first.")

	panel.home.refusal = "made-up"
	answer = alice.post(makeFolderPath, newFolder)
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	wantAll(t, answer.Body.String(), "beta could not be made.")

	panel.home.refusal = rootapi.CodeStopped
	answer = alice.post(copyPath, url.Values{"path": {alicesSite}, "ticked": {"beta"}, "to": {"/"}})
	wantStatus(t, answer, http.StatusInternalServerError)
	wantAll(t, answer.Body.String(), "This took too long and was stopped. Part of it may be done.")

	panel.home.refusal = rootapi.CodeBusy
	answer = alice.post(makeFolderPath, newFolder)
	wantStatus(t, answer, http.StatusServiceUnavailable)
	if answer.Header().Get("Retry-After") != "10" {
		t.Errorf("Retry-After: %q, want 10", answer.Header().Get("Retry-After"))
	}
	wantAll(t, answer.Body.String(), "Too many file operations are running. Try again in a moment.")

	panel.home.refusal = ""
	panel.home.notDone = []rootapi.NotDone{{Name: "index.html", Code: rootapi.CodeExists}}
	answer = alice.post(copyPath, url.Values{"path": {alicesSite}, "ticked": {"beta", "wp-content", "wp-config.php", "index.html"}, "to": {"/"}})
	wantStatus(t, answer, http.StatusOK)
	wantAll(t, answer.Body.String(), "Not everything was done", "3 copied. Not copied: index.html is already there.")
}

// Rule: Delete asks for the typed word first, 148: the name of one row, "delete" for several.
// The wrong word deletes nothing.
func TestDeleteFilesAsksForTheTypedWord(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()

	asked := alice.post(deleteFilesPath, url.Values{"path": {alicesSite}, "ticked": {"index.html"}})
	wantStatus(t, asked, http.StatusOK)
	wantInOrder(t, asked.Body.String(),
		tickedRow("index.html"),
		typedConfirmDialog, `<a class="pf-v6-c-button pf-m-plain" href="`+alicesSitePage+`" aria-label="Close">`,
		"Delete index.html?",
		`<form class="pf-v6-c-form" id="confirm-typed-form" method="post" action="/user/files/delete">`,
		`<input type="hidden" name="ticked" value="index.html">`,
		`<input type="hidden" name="path" value="domains/alice.example.org/public_html">`,
		"Folders go with everything in them. This cannot be undone.",
		"Type index.html to confirm",
	)
	wrong := url.Values{"path": {alicesSite}, "ticked": {"index.html"}, "confirmation": {"delete"}}
	answer := alice.post(deleteFilesPath, wrong)
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	wantAll(t, answer.Body.String(), "That is not index.html.")

	several := url.Values{"path": {alicesSite}, "ticked": {"index.html", "beta", "current"}}
	wantAll(t, alice.post(deleteFilesPath, several).Body.String(), "Delete 3 files and folders?", "Type delete to confirm")
	several.Set("confirmation", "index.html")
	wantStatus(t, alice.post(deleteFilesPath, several), http.StatusUnprocessableEntity)
	if asked := panel.home.requests(); asked != "" {
		t.Errorf("the root service was asked %q before the right word", asked)
	}
	several.Set("confirmation", "delete")
	wantRedirect(t, alice.post(deleteFilesPath, several), alicesSitePage+"&notice=files-deleted")
	if asked := panel.home.requests(); asked != `delete alice "domains/alice.example.org/public_html" ["index.html" "beta" "current"]` {
		t.Errorf("the root service was asked %q", asked)
	}
}

// Rename as drawn on 097: the folder as a trail, the entry's kind and name in the label, the
// tick, and a refusal shown under the box with what was typed.
func TestRenamePage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	page := alice.get(alicesSiteRename + "index.html").Body.String()
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="`+alicesSitePage+`" class="pf-v6-c-breadcrumb__link">File manager</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Rename</h1>`,
		`<a href="/user/files" class="pf-v6-c-breadcrumb__link">/</a>`,
		`<span class="pf-v6-c-breadcrumb__link pf-m-current">public_html</span>`,
		`action="/user/files/rename"`,
		`<input type="hidden" name="path" value="domains/alice.example.org/public_html/index.html">`,
		"Rename the file index.html to", `name="new_name" value="index.html"`,
		"Overwrite if a file with that name exists",
		">Rename<", `<a class="pf-v6-c-button pf-m-link" href="`+alicesSitePage+`">`, "Cancel",
	)
	wantAll(t, alice.get(alicesSiteRename+"beta").Body.String(), "Rename the folder beta to")

	panel.home.refusal = rootapi.CodeExists
	answer := alice.post(renamePath, url.Values{"path": {alicesSite + "/index.html"}, "new_name": {"main.html"}})
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	wantAll(t, answer.Body.String(), "main.html is already there.", `name="new_name" value="main.html"`)
	panel.home.refusal = rootapi.CodeNotEmpty
	answer = alice.post(renamePath, url.Values{"path": {alicesSite + "/beta"}, "new_name": {"gamma"}, "overwrite": {"on"}})
	wantAll(t, answer.Body.String(), "gamma cannot be replaced.", `name="overwrite" checked`)
	wantStatus(t, alice.post(renamePath, url.Values{"path": {alicesSite + "/gone"}, "new_name": {"x"}}), http.StatusNotFound)
}

// Rule: names and paths are text someone typed: they are shown escaped on 094 and 097.
func TestFileNamesAreShownEscaped(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	const name = `<script>alert("x").html`
	panel.home.put("alice", "site", fileEntry(name, 1, "644"), folderEntry(`"><img src=x>`))
	page := alice.get("/user/files?path=site").Body.String()
	wantAll(t, page, "&lt;script&gt;alert(&#34;x&#34;).html", "&#34;&gt;&lt;img src=x&gt;")
	wantNone(t, page, "<script>alert", "<img src=x>")
	rename := alice.get("/user/files/rename?path=" + url.QueryEscape("site/"+name)).Body.String()
	wantAll(t, rename, "Rename the file &lt;script&gt;alert(&#34;x&#34;).html to")
	wantNone(t, rename, "<script>alert")
}

// Rule: the home page leads to the file manager: the chosen domain's site, or the home folder of
// an account without a domain. Find a directory leads to Rename for each folder.
func TestLinksToTheFileManager(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	wantAll(t, panel.visitorAs("bobby").get("/user").Body.String(), sidebarLink("/user/files", "File manager"))
	alice := panel.aliceWithSiteFiles()
	wantAll(t, alice.get("/user").Body.String(), sidebarLink(alicesSitePage, "File manager"))
	panel.rootService.foldersIn = map[string]rootapi.FolderList{"alice.example.org/": {Exists: true, Folders: []rootapi.Folder{{Name: "beta", Mode: 0o755}}}}
	wantAll(t, alice.get(findDirectory).Body.String(), `<a href="`+alicesSiteRename+`beta">Rename</a>`)
}

func TestNameCellOfASpecialFileHasNoDownloadLink(t *testing.T) {
	view := folderView{path: alicesSite}
	for _, name := range []string{"regular.txt", "socket"} {
		kind := rootapi.KindFile
		if name == "socket" {
			kind = rootapi.KindSpecial
		}
		cell := view.nameCell(rootapi.Entry{Name: name, Kind: kind})
		if hasLink := cell.Path != ""; hasLink != (kind == rootapi.KindFile) {
			t.Errorf("a %s entry has the link %q", kind, cell.Path)
		}
	}
}
