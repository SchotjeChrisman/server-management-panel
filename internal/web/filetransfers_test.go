package web

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

// uploadRequest is a POST of the upload form: its fields first, then the files, by name, each in
// the field "files".
func uploadRequest(path string, fields url.Values, uploaded map[string]string) *http.Request {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		for _, value := range fields[name] {
			form.WriteField(name, value)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(uploaded)) {
		part, _ := form.CreateFormFile(fieldFiles, name)
		io.WriteString(part, uploaded[name])
	}
	form.Close()
	request := httptest.NewRequest(http.MethodPost, path, &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	return request
}

func (visitor *visitor) upload(path string, fields url.Values, uploaded map[string]string) *httptest.ResponseRecorder {
	return visitor.send(uploadRequest(path, fields, uploaded))
}

func wantAsked(t *testing.T, home *fakeHome, want ...string) {
	t.Helper()
	asked := home.requests()
	for _, request := range want {
		if !strings.Contains(asked, request) {
			t.Errorf("the root service was asked %q, want %q among it", asked, request)
		}
	}
}

// Rule: on 094 a file's name downloads it, "Edit" stands beside a file up to the editor's size,
// and the toolbar leads to Upload files for the folder shown.
func TestFileManagerLeadsToEditUploadAndDownload(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	panel.home.put("alice", "big", fileEntry("huge.log", filerules.MaxEditorBytes+1, "644"), fileEntry("full.txt", filerules.MaxEditorBytes, "644"))

	page := alice.get(alicesSitePage).Body.String()
	wantInOrder(t, page,
		`<a class="pf-v6-c-button pf-m-primary" href="/user/files/upload?path=domains%2Falice.example.org%2Fpublic_html">`,
		"Upload files to current directory",
		rowOf("index.html"),
		`<a href="/user/files/download?path=domains%2Falice.example.org%2Fpublic_html%2Findex.html">index.html</a>`,
		`<a href="/user/files/edit?path=domains%2Falice.example.org%2Fpublic_html%2Findex.html">Edit</a>`,
		`<a href="`+alicesSiteRename+`index.html">Rename</a>`,
	)
	if edits := strings.Count(page, ">Edit</a>"); edits != 3 {
		t.Errorf("%d rows can be edited, want the 3 files", edits)
	}
	big := alice.get("/user/files?path=big").Body.String()
	wantAll(t, big, `<a href="/user/files/edit?path=big%2Ffull.txt">Edit</a>`)
	wantNone(t, big, `<a href="/user/files/edit?path=big%2Fhuge.log">`)
	wantAll(t, alice.get("/user/files").Body.String(), `href="/user/files/upload">`)
}

// Rule: a download is an attachment with the file's name, whatever the name holds, and its
// length; a name that breaks the rule, a file that is not there and a folder answer 404.
func TestDownloadFile(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	panel.home.put("alice", "site")
	names := map[string]string{
		`say "hi".txt`: `attachment; filename="say \"hi\".txt"`,
		"été.txt":      `attachment; filename*=utf-8''%C3%A9t%C3%A9.txt`,
	}
	for name, disposition := range names {
		panel.home.putFile("alice", "site/"+name, "hello")
		answer := alice.get(downloadFilePath("site/" + name))
		wantStatus(t, answer, http.StatusOK)
		headers := answer.Header()
		if headers.Get("Content-Type") != "application/octet-stream" || headers.Get("Content-Length") != "5" || headers.Get("Content-Disposition") != disposition {
			t.Errorf("%s: headers %v, want an attachment of 5 bytes with %s", name, headers, disposition)
		}
		if answer.Body.String() != "hello" {
			t.Errorf("%s: body %q", name, answer.Body)
		}
	}

	before := panel.home.requests()
	wantStatus(t, alice.get(downloadFilePath("site/a\nb")), http.StatusNotFound)
	if panel.home.requests() != before {
		t.Error("the root service was asked about a name with a line feed")
	}
	for _, path := range []string{"site/gone.txt", "site", "", "../x"} {
		answer := alice.get(downloadFilePath(path))
		wantStatus(t, answer, http.StatusNotFound)
		wantAll(t, answer.Body.String(), "Open the home folder")
	}
}

// Rule: a download that ends early cuts the connection, so the browser reports it as failed.
func TestADownloadThatEndsEarlyIsCut(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	panel.home.put("alice", "site")
	panel.home.putFile("alice", "site/a.bin", "hello")
	panel.home.readCut = &rootapi.RefusedError{Reason: rootapi.CodeChanged}
	defer func() {
		if cause := recover(); cause != http.ErrAbortHandler {
			t.Errorf("the handler ended with %v, want it to abort the answer", cause)
		}
	}()
	alice.get(downloadFilePath("site/a.bin"))
}

// Rule: the panel's transfers stand still for the Timeout setting at most, and never for more
// than 60 seconds.
func TestTransfersFollowTheTimeoutUpToAMinute(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	panel.home.put("alice", "site")
	panel.home.putFile("alice", "site/a.txt", "hello")
	for timeout, idle := range map[string]string{"1": "idle=1", "61": "idle=60", "3600": "idle=60"} {
		panel.setServerSettings(map[settings.Key]string{settings.TimeoutSeconds: timeout})
		before := panel.home.requests()
		alice.get(downloadFilePath("site/a.txt"))
		alice.get(editFormPath("site/a.txt"))
		alice.post(editPath, url.Values{"path": {"site/a.txt"}, "name": {"a.txt"}, "text": {"x"}})
		alice.upload(uploadPath, url.Values{"path": {"site"}}, map[string]string{"b.txt": "y"})
		asked := strings.TrimPrefix(strings.TrimPrefix(panel.home.requests(), before), ", ")
		want := fmt.Sprintf(`read alice "site/a.txt" max=0 %[1]s, read alice "site/a.txt" max=1048576 %[1]s, read alice "site/a.txt" max=1048576 %[1]s, write alice "site" "a.txt" max=1048576 %[1]s, write alice "site" "b.txt" max=10485760 %[1]s`, idle)
		if asked != want {
			t.Errorf("Timeout %s: asked %q, want %q", timeout, asked, want)
		}
	}
}

// Edit a file as drawn on 095: the file as a trail, its text escaped in the box, Save as with the
// name, Preview HTML for a file of a site, and Cancel back to the folder.
func TestEditFilePage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	panel.home.putFile("alice", alicesSite+"/index.html", "<script>alert(1)</script>\n")
	page := alice.get(editFormPath(alicesSite + "/index.html")).Body.String()
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="`+alicesSitePage+`" class="pf-v6-c-breadcrumb__link">File manager</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Edit a file</h1>`,
		`<a href="/user/files" class="pf-v6-c-breadcrumb__link">/</a>`,
		`<a href="`+alicesSitePage+`" class="pf-v6-c-breadcrumb__link">public_html</a>`,
		`<span class="pf-v6-c-breadcrumb__link pf-m-current">index.html</span>`,
		`action="/user/files/edit"`,
		`<input type="hidden" name="path" value="domains/alice.example.org/public_html/index.html">`,
		`name="text"`, "&lt;script&gt;alert(1)&lt;/script&gt;",
		"Line ends are saved as line feeds, so a file with CR LF line ends loses the CR at its first save.",
		">Save as<", `name="name" value="index.html"`,
		`<a class="pf-v6-c-button pf-m-secondary" href="http://alice.example.org/index.html" target="_blank" rel="noopener noreferrer">`, "Preview HTML",
		`<a class="pf-v6-c-button pf-m-link" href="`+alicesSitePage+`">`, "Cancel",
	)
	wantNone(t, page, "<script>alert")

	panel.home.put("alice", "site")
	panel.home.putFile("alice", "site/notes.txt", "notes")
	wantNone(t, alice.get(editFormPath("site/notes.txt")).Body.String(), "Preview HTML")
	if _, err := panel.database.Exec("UPDATE domains SET not_finished = 1 WHERE name = 'alice.example.org'"); err != nil {
		t.Fatal(err)
	}
	wantNone(t, alice.get(editFormPath(alicesSite+"/index.html")).Body.String(), "Preview HTML")
}

// Rule: a file that is larger than the editor takes, is no regular file or is not such text
// shows that it cannot be edited and no form; a file that is not there answers 404.
func TestFilesTheEditorDoesNotTake(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	panel.home.put("alice", "site", folderEntry("folder"))
	panel.home.put("alice", "site/folder")
	panel.home.putFile("alice", "site/big.txt", strings.Repeat("a", filerules.MaxEditorBytes+1))
	panel.home.putFile("alice", "site/full.txt", strings.Repeat("a", filerules.MaxEditorBytes))
	panel.home.putFile("alice", "site/image.png", "\x89PNG\x00")
	for _, path := range []string{"site/big.txt", "site/image.png", "site/folder"} {
		answer := alice.get(editFormPath(path))
		wantStatus(t, answer, http.StatusOK)
		wantAll(t, answer.Body.String(), "This file cannot be edited here. Download it instead.", `href="`+downloadFilePath(path)+`"`)
		wantNone(t, answer.Body.String(), "<textarea")
	}
	wantAll(t, alice.get(editFormPath("site/full.txt")).Body.String(), "<textarea")
	wantStatus(t, alice.get(editFormPath("site/gone.txt")), http.StatusNotFound)
	wantStatus(t, alice.get(editFormPath("")), http.StatusNotFound)
}

// Rule: Save as writes the text in the same folder under the name typed, as the session's
// account, with CR LF stored as a line feed, and leads to that file with "file-saved".
func TestSaveAFile(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	panel.home.putFile("alice", alicesSite+"/index.html", "<p>hi</p>")
	fields := url.Values{"path": {alicesSite + "/index.html"}, "name": {"main.html"}, "text": {"a\r\nb"}, "username": {"bobby"}}
	wantRedirect(t, alice.post(editPath, fields), "/user/files/edit?path=domains%2Falice.example.org%2Fpublic_html%2Fmain.html&notice=file-saved")
	if saved, _ := panel.home.content("alice", alicesSite+"/main.html"); saved != "a\nb" {
		t.Errorf("saved %q, want a line feed for CR LF", saved)
	}
	wantAll(t, alice.get("/user/files/edit?path=domains%2Falice.example.org%2Fpublic_html%2Fmain.html&notice=file-saved").Body.String(), "File saved")

	// The most a browser can send for the editor's size: every byte a line break.
	fields.Set("text", strings.Repeat("\r\n", filerules.MaxEditorBytes))
	wantRedirect(t, alice.post(editPath, fields), "/user/files/edit?path=domains%2Falice.example.org%2Fpublic_html%2Fmain.html&notice=file-saved")
	if saved, _ := panel.home.content("alice", alicesSite+"/main.html"); saved != strings.Repeat("\n", filerules.MaxEditorBytes) {
		t.Errorf("saved %d bytes, want %d line feeds", len(saved), filerules.MaxEditorBytes)
	}
}

// Rule: a text that is larger than the editor's size after its line ends are turned, or is not
// such text, is refused with 422 and writes nothing, and the form comes back holding it; a body
// over the route's own cap answers 413.
func TestSavesThatAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	path := alicesSite + "/index.html"
	panel.home.putFile("alice", path, "<p>hi</p>")

	oneOver := url.Values{"path": {path}, "name": {"index.html"}, "text": {strings.Repeat("\r\n", filerules.MaxEditorBytes) + "x"}}
	answer := alice.post(editPath, oneOver)
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	wantAll(t, answer.Body.String(), "The text is larger than 1 MB. Nothing was saved.", `name="name" value="index.html"`)
	if lines := strings.Count(answer.Body.String(), "\n"); lines < filerules.MaxEditorBytes {
		t.Errorf("the form holds %d line breaks, want the text that was typed", lines)
	}
	answer = alice.post(editPath, url.Values{"path": {path}, "name": {"index.html"}, "text": {"a\x00b"}})
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	wantAll(t, answer.Body.String(), "This is not text the editor can save.")
	answer = alice.post(editPath, url.Values{"path": {path}, "name": {"a/b"}, "text": {"a"}})
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	wantAll(t, answer.Body.String(), `name="name" value="a/b"`)
	if asked := panel.home.requests(); asked != "" {
		t.Errorf("the root service was asked %q", asked)
	}

	for size, status := range map[int]int{editBodyBytes: http.StatusUnprocessableEntity, editBodyBytes + 1: http.StatusRequestEntityTooLarge} {
		start := "path=" + url.QueryEscape(path) + "&name=a&text="
		request := httptest.NewRequest(http.MethodPost, editPath, strings.NewReader(start+strings.Repeat("x", size-len(start))))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		wantStatus(t, alice.send(request), status)
	}

	panel.home.refusal = rootapi.CodeNotFile
	answer = alice.post(editPath, url.Values{"path": {path}, "name": {"beta"}, "text": {"a"}})
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	wantAll(t, answer.Body.String(), "beta is a folder or no regular file. Nothing was saved.")
	wantStatus(t, alice.post(editPath, url.Values{"path": {""}, "name": {"a"}, "text": {"a"}}), http.StatusNotFound)
}

// Upload files as drawn on 096: the setting's real value in the description, the folder as a
// trail, the browser's file field in the box, and the buttons.
func TestUploadFilesPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	page := alice.get(uploadFormPath(alicesSite)).Body.String()
	wantInOrder(t, page,
		`<a href="`+alicesSitePage+`" class="pf-v6-c-breadcrumb__link">File manager</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Upload files</h1>`,
		"A file may be at most 10 MB. The admin sets that limit.",
		`<span class="pf-v6-c-breadcrumb__link pf-m-current">public_html</span>`,
		`action="/user/files/upload" enctype="multipart/form-data"`,
		`<input type="hidden" name="path" value="domains/alice.example.org/public_html">`,
		"Drop files here",
		`<input type="file" id="field-files" name="files" multiple required data-chosen-files="chosen-files" data-max-bytes="10485760" data-max-text="10 MB">`,
		`<ul class="panel-chosen-files" id="chosen-files"`,
		">Upload files<", `<a class="pf-v6-c-button pf-m-link" href="`+alicesSitePage+`">`,
	)
	panel.setServerSettings(map[settings.Key]string{settings.MaxUploadBytes: "3482"})
	wantAll(t, alice.get(uploadFormPath(alicesSite)).Body.String(), "A file may be at most 3.4 KB.")
	wantStatus(t, alice.get(uploadFormPath("gone")), http.StatusNotFound)
	wantStatus(t, alice.get(uploadFormPath("..")), http.StatusNotFound)
}

// Rule: each file goes into the folder shown under its own name, a folder part of the name
// dropped and a quote the browser sent as %22 a quote again, in the session account's home, and
// the browser goes back to the folder.
func TestUploadStoresEachFile(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	uploaded := map[string]string{"index.html": "<p>hi</p>", "images/logo.png": "\x89PNG", "it's here.txt": "", "say %22hi%22.txt": "hi"}
	answer := alice.upload(uploadPath, url.Values{"path": {alicesSite}, "username": {"bobby"}}, uploaded)
	wantRedirect(t, answer, alicesSitePage+"&notice=files-uploaded")
	for name, content := range map[string]string{"index.html": "<p>hi</p>", "logo.png": "\x89PNG", "it's here.txt": "", `say "hi".txt`: "hi"} {
		if stored, isThere := panel.home.content("alice", alicesSite+"/"+name); !isThere || stored != content {
			t.Errorf("%s holds %q, want %q", name, stored, content)
		}
	}
	wantAsked(t, panel.home, `write alice "domains/alice.example.org/public_html" "logo.png" max=10485760 idle=20`)
	wantAll(t, alice.get(alicesSitePage+"&notice=files-uploaded").Body.String(), "Files uploaded")
}

// Rule: at the first file that fails nothing more is stored, and the page says which were and
// why that one was not, with 422: a file over the setting, the 51st file.
func TestUploadStopsAtTheFirstFileThatFails(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	panel.setServerSettings(map[settings.Key]string{settings.MaxUploadBytes: "10"})
	answer := alice.upload(uploadPath, url.Values{"path": {alicesSite}}, map[string]string{"a.txt": "0123456789", "b.txt": "0123456789x", "c.txt": "c"})
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	wantAll(t, answer.Body.String(), "b.txt is larger than 10 B.", "Stored: a.txt.", "Upload files")
	for _, name := range []string{"b.txt", "c.txt"} {
		if _, isThere := panel.home.content("alice", alicesSite+"/"+name); isThere {
			t.Errorf("%s was stored", name)
		}
	}

	panel.setServerSettings(nil)
	many := map[string]string{}
	for number := 1; number <= files51; number++ {
		many[fmt.Sprintf("file%02d", number)] = "x"
	}
	panel.home.put("alice", "many")
	answer = alice.upload(uploadPath, url.Values{"path": {"many"}}, many)
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	wantAll(t, answer.Body.String(), "At most 50 files go up at one time. file51 and the files after it were not stored.")
	if _, isThere := panel.home.content("alice", "many/file51"); isThere {
		t.Error("the 51st file was stored")
	}
	if _, isThere := panel.home.content("alice", "many/file50"); !isThere {
		t.Error("the 50th file was not stored")
	}

	for _, name := range []string{".", "line%0Afeed.txt", "carriage%0Dreturn.txt"} {
		answer = alice.upload(uploadPath, url.Values{"path": {alicesSite}}, map[string]string{name: "x"})
		wantStatus(t, answer, http.StatusUnprocessableEntity)
	}
	answer = alice.upload(uploadPath, url.Values{"path": {alicesSite}}, nil)
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	wantAll(t, answer.Body.String(), "Choose at least one file.")
}

// files51 is one file more than an upload holds.
const files51 = 51

// Rule: an upload that is no upload of the form is refused before anything is stored: a field
// that is no file over 4096 bytes (413), no folder before the files, the folder twice or a
// query in the address (400), a folder that is not there (404), and no room (503).
func TestUploadsRefusedAsAWhole(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	file := map[string]string{"a.txt": "a"}
	wantRedirect(t, alice.upload(uploadPath, url.Values{"path": {alicesSite}, "comment": {strings.Repeat("x", formFieldBytes)}}, file), alicesSitePage+"&notice=files-uploaded")
	before := panel.home.requests()
	wantStatus(t, alice.upload(uploadPath, url.Values{"path": {alicesSite}, "comment": {strings.Repeat("x", formFieldBytes+1)}}, file), http.StatusRequestEntityTooLarge)
	wantStatus(t, alice.upload(uploadPath, nil, file), http.StatusBadRequest)
	wantStatus(t, alice.upload(uploadPath, url.Values{"path": {alicesSite, "site"}}, file), http.StatusBadRequest)
	wantStatus(t, alice.upload(uploadPath+"?path=site", url.Values{"path": {alicesSite}}, file), http.StatusBadRequest)
	wantStatus(t, alice.upload(uploadPath, url.Values{"path": {".."}}, file), http.StatusNotFound)
	wantStatus(t, alice.post(uploadPath, url.Values{"path": {alicesSite}}), http.StatusBadRequest)
	if asked := strings.TrimPrefix(panel.home.requests(), before); asked != "" {
		t.Errorf("the root service was asked %q", asked)
	}
	wantStatus(t, alice.upload(uploadPath, url.Values{"path": {"gone"}}, file), http.StatusNotFound)

	panel.home.refusal = rootapi.CodeBusy
	answer := alice.upload(uploadPath, url.Values{"path": {alicesSite}}, file)
	wantStatus(t, answer, http.StatusServiceUnavailable)
	if answer.Header().Get("Retry-After") != "10" {
		t.Errorf("Retry-After: %q, want 10", answer.Header().Get("Retry-After"))
	}
}

// The deadline of a transfer is moved on only where a connection has one.
func TestDeadlinesOfAWriterWithoutAConnection(t *testing.T) {
	deadline := readDeadline(httptest.NewRecorder(), 1)
	if err := deadline.moveOn(); err != nil {
		t.Errorf("moveOn = %v, want nothing to move", err)
	}
	if _, err := (movingBody{ReadCloser: io.NopCloser(strings.NewReader("")), deadline: deadline}).Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("the end of a body reads as %v, want io.EOF itself", err)
	}
}

// Rule: over a real connection a transfer outlasts the server's time for a request while its
// pieces move, and is cut when nothing moves for the idle time.
func TestTransfersOverAConnectionMoveTheirDeadlinesOn(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	panel.setServerSettings(map[settings.Key]string{settings.TimeoutSeconds: "1"})
	panel.home.put("alice", "site")
	server := httptest.NewUnstartedServer(panel.handler)
	// In place of readTimeout of cmd/panel-web, which the transfers outlast.
	server.Config.ReadTimeout = time.Second
	server.Start()
	t.Cleanup(server.Close)
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	send := func(request *http.Request) (*http.Response, error) {
		request.AddCookie(alice.cookie)
		request.Header.Set("Origin", "https://"+request.Host)
		return client.Do(request)
	}

	const content = "0123456789"
	panel.home.putFile("alice", "site/slow.txt", content)
	panel.home.readPause = 250 * time.Millisecond
	request, _ := http.NewRequest(http.MethodGet, server.URL+downloadFilePath("site/slow.txt"), nil)
	answer, err := send(request)
	if err != nil {
		t.Fatal(err)
	}
	downloaded, err := io.ReadAll(answer.Body)
	answer.Body.Close()
	if err != nil || string(downloaded) != content {
		t.Errorf("downloaded %q, %v in 2.5 seconds; want the whole file", downloaded, err)
	}

	upload := func(name string, pause time.Duration) (*http.Response, error) {
		body, writer := io.Pipe()
		form := multipart.NewWriter(writer)
		go func() {
			form.WriteField(fieldPath, "site")
			part, _ := form.CreateFormFile(fieldFiles, name)
			for _, piece := range content {
				time.Sleep(pause)
				if _, err := part.Write([]byte(string(piece))); err != nil {
					writer.CloseWithError(err)
					return
				}
			}
			writer.CloseWithError(form.Close())
		}()
		request, _ := http.NewRequest(http.MethodPost, server.URL+uploadPath, body)
		request.Header.Set("Content-Type", form.FormDataContentType())
		return send(request)
	}
	moving, err := upload("moving.txt", 250*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	moving.Body.Close()
	if stored, _ := panel.home.content("alice", "site/moving.txt"); moving.StatusCode != http.StatusSeeOther || stored != content {
		t.Errorf("an upload that moves for 2.5 seconds: status %d, stored %q; want it whole", moving.StatusCode, stored)
	}
	stalled, err := upload("stalled.txt", 1500*time.Millisecond)
	if err == nil {
		stalled.Body.Close()
	}
	if _, isThere := panel.home.content("alice", "site/stalled.txt"); isThere || (err == nil && stalled.StatusCode == http.StatusSeeOther) {
		t.Errorf("an upload that stands still for longer than the idle time was stored")
	}
}
