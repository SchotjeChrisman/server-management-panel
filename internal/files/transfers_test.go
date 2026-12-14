package files

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// Rule: the panel's transfers follow the Timeout setting up to 60 seconds and no further.
func TestIdleSecondsFollowTimeoutUpToAMinute(t *testing.T) {
	for timeout, want := range map[int]int{1: 1, 59: 59, 60: 60, 61: 60, 3600: 60} {
		if got := IdleSeconds(timeout); got != want {
			t.Errorf("IdleSeconds(%d) = %d, want %d", timeout, got, want)
		}
	}
}

// Rule: a download reads the file without a size limit and hands over its name and size; a path
// that breaks its rule, the home folder, a file that is not there and a folder are not found.
func TestDownload(t *testing.T) {
	root := &standIn{content: "hello"}
	manager := New(root)
	download, err := manager.Download(context.Background(), "alice", "site/index.html", 20)
	if err != nil {
		t.Fatal(err)
	}
	read, _ := io.ReadAll(download.Content)
	if download.Name != "index.html" || download.Size != 5 || string(read) != "hello" {
		t.Errorf("Download = %+v holding %q", download, read)
	}
	if want := `read alice "site/index.html" max=0 idle=20`; strings.Join(root.asked, ", ") != want {
		t.Errorf("asked %q, want %q", root.asked, want)
	}
	for _, path := range []string{"", "..", "/site", "a//b"} {
		_, err := manager.Download(context.Background(), "alice", path, 20)
		wantNotFound(t, path, err)
	}
	for _, code := range []string{rootapi.CodeMissing, rootapi.CodeNotFile} {
		root.refusal = code
		_, err := manager.Download(context.Background(), "alice", "site", 20)
		wantNotFound(t, code, err)
	}
	root.refusal = rootapi.CodeBusy
	if _, err := manager.Download(context.Background(), "alice", "site/a", 20); !errors.Is(err, ErrBusy) {
		t.Errorf("busy: %v", err)
	}
}

// Rule: an upload writes each file under its name with the setting as its cap; a name that breaks
// its rule asks nothing, and a file over the cap is named with the cap.
func TestUpload(t *testing.T) {
	root := &standIn{}
	manager := New(root)
	if err := manager.Upload(context.Background(), "alice", "site", "a b.txt", 10485760, 5, strings.NewReader("data")); err != nil {
		t.Fatal(err)
	}
	if want := `write alice "site" "a b.txt" max=10485760 idle=5`; strings.Join(root.asked, ", ") != want || root.written != "data" {
		t.Errorf("asked %q writing %q, want %q", root.asked, root.written, want)
	}
	root.asked = nil
	err := manager.Upload(context.Background(), "alice", "site", "a\nb", 10, 5, strings.NewReader("data"))
	wantRefused(t, "line feed", err, filerules.CheckFileName("a\nb").Error())
	if len(root.asked) != 0 {
		t.Errorf("asked %q for a name that breaks its rule", root.asked)
	}
	root.refusal = rootapi.CodeTooLarge
	err = manager.Upload(context.Background(), "alice", "site", "image2.jpg", 10485760, 5, strings.NewReader("data"))
	wantRefused(t, "too large", err, "image2.jpg is larger than 10 MB.")
	root.refusal = rootapi.CodeNotFile
	err = manager.Upload(context.Background(), "alice", "site", "beta", 10, 5, strings.NewReader(""))
	wantRefused(t, "folder", err, "beta is a folder or no regular file there and cannot be replaced.")
	root.refusal = rootapi.CodeMissing
	wantNotFound(t, "missing folder", manager.Upload(context.Background(), "alice", "gone", "a", 10, 5, strings.NewReader("")))
}

// Rule: the editor reads at most its size; a file that is larger, no regular file, or not such
// text cannot be edited.
func TestReadText(t *testing.T) {
	root := &standIn{content: "<p>hi</p>\n"}
	manager := New(root)
	text, err := manager.ReadText(context.Background(), "alice", "index.html", 7)
	if err != nil || text != "<p>hi</p>\n" {
		t.Errorf("ReadText = %q, %v", text, err)
	}
	if want := `read alice "index.html" max=1048576 idle=7`; root.asked[0] != want {
		t.Errorf("asked %q, want %q", root.asked[0], want)
	}
	for _, content := range []string{"a\x00b", "\xff\xfe"} {
		root.content = content
		if _, err := manager.ReadText(context.Background(), "alice", "index.html", 7); !errors.Is(err, ErrCannotEdit) {
			t.Errorf("text %q: %v, want it not editable", content, err)
		}
	}
	for _, code := range []string{rootapi.CodeTooLarge, rootapi.CodeNotFile} {
		root.refusal = code
		if _, err := manager.ReadText(context.Background(), "alice", "index.html", 7); !errors.Is(err, ErrCannotEdit) {
			t.Errorf("%s: %v, want it not editable", code, err)
		}
	}
	root.refusal = rootapi.CodeMissing
	_, err = manager.ReadText(context.Background(), "alice", "gone", 7)
	wantNotFound(t, "missing", err)
}

// Rule: a save stores CR LF as a line feed and measures the text after that; a text over the
// editor's size or not such text writes nothing.
func TestSaveText(t *testing.T) {
	root := &standIn{}
	manager := New(root)
	worstCase := strings.Repeat("\r\n", filerules.MaxEditorBytes)
	if err := manager.SaveText(context.Background(), "alice", "site/index.html", "index.html", worstCase, 7); err != nil {
		t.Fatal(err)
	}
	if len(root.written) != filerules.MaxEditorBytes || strings.Contains(root.written, "\r") {
		t.Errorf("wrote %d bytes, want %d line feeds", len(root.written), filerules.MaxEditorBytes)
	}
	wantAsked(t, root, `read alice "site/index.html" max=1048576 idle=7`, `write alice "site" "index.html" max=1048576 idle=7`)
	root.asked = nil
	err := manager.SaveText(context.Background(), "alice", "site/index.html", "index.html", worstCase+"x", 7)
	wantRefused(t, "one byte over", err, "The text is larger than 1 MB. Nothing was saved.")
	err = manager.SaveText(context.Background(), "alice", "site/index.html", "index.html", "a\x00", 7)
	wantRefused(t, "zero byte", err, "This is not text the editor can save.")
	if len(root.asked) != 0 {
		t.Errorf("asked %q for a text that is refused", root.asked)
	}
	root.refusal = rootapi.CodeNotFile
	err = manager.SaveText(context.Background(), "alice", "site/index.html", "beta", "", 7)
	wantRefused(t, "folder", err, "beta is a folder or no regular file. Nothing was saved.")
	wantNotFound(t, "home folder", manager.SaveText(context.Background(), "alice", "", "a", "", 7))
}

// Rule: Save as writes nothing when the file edited is one the editor's page answers 404 for:
// not there, or behind a link that leads out of the home (m5r1-shape).
func TestSaveTextBesideAFileThatIsNotFoundWritesNothing(t *testing.T) {
	for _, code := range []string{rootapi.CodeOutside, rootapi.CodeMissing} {
		root := &standIn{refusal: code}
		err := New(root).SaveText(context.Background(), "alice", "lsec", "f4", "Y", 7)
		wantNotFound(t, code, err)
		wantAsked(t, root, `read alice "lsec" max=1048576 idle=7`)
	}
}
