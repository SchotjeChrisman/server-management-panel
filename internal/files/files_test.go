package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

// standIn is a root service that answers every operation with what the test set and writes
// down what it was asked.
type standIn struct {
	listing rootapi.Listing
	// content is what every file read holds.
	content string
	// written is what the last file written got.
	written string
	outcome rootapi.Outcome
	// refusal is the code every operation is refused with; empty: none.
	refusal string
	asked   []string
}

func (root *standIn) answer(request string) error {
	root.asked = append(root.asked, request)
	if root.refusal != "" {
		return &rootapi.RefusedError{Reason: root.refusal}
	}
	return nil
}

func (root *standIn) ListFolder(ctx context.Context, fields rootapi.PathFields) (rootapi.Listing, error) {
	return root.listing, root.answer(fmt.Sprintf("list %s %q", fields.Username, fields.Path))
}

func (root *standIn) ReadFile(ctx context.Context, fields rootapi.ReadFileFields) (rootapi.FileHeader, io.ReadCloser, error) {
	if err := root.answer(fmt.Sprintf("read %s %q max=%d idle=%d", fields.Username, fields.Path, fields.MaxBytes, fields.IdleSeconds)); err != nil {
		return rootapi.FileHeader{}, nil, err
	}
	return rootapi.FileHeader{Size: int64(len(root.content)), Mode: "644"}, io.NopCloser(strings.NewReader(root.content)), nil
}

func (root *standIn) WriteFile(ctx context.Context, fields rootapi.WriteFileFields, content io.Reader) error {
	written, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	root.written = string(written)
	return root.answer(fmt.Sprintf("write %s %q %q max=%d idle=%d", fields.Username, fields.Folder, fields.Name, fields.MaxBytes, fields.IdleSeconds))
}

func (root *standIn) MakeFolder(ctx context.Context, fields rootapi.EntryFields) error {
	return root.answer(fmt.Sprintf("folder %s %q %q", fields.Username, fields.Folder, fields.Name))
}

func (root *standIn) MakeFile(ctx context.Context, fields rootapi.MakeFileFields) error {
	return root.answer(fmt.Sprintf("file %s %q %q %t", fields.Username, fields.Folder, fields.Name, fields.Template))
}

func (root *standIn) RenameEntry(ctx context.Context, fields rootapi.RenameFields) error {
	return root.answer(fmt.Sprintf("rename %s %q %q %q %t", fields.Username, fields.Folder, fields.Name, fields.NewName, fields.Overwrite))
}

func (root *standIn) DuplicateFile(ctx context.Context, fields rootapi.EntryFields) error {
	return root.answer(fmt.Sprintf("duplicate %s %q %q", fields.Username, fields.Folder, fields.Name))
}

func (root *standIn) CopyEntries(ctx context.Context, fields rootapi.TransferFields) (rootapi.Outcome, error) {
	return root.outcome, root.answer(fmt.Sprintf("copy %s %q %q %q", fields.Username, fields.Folder, fields.Names, fields.To))
}

func (root *standIn) MoveEntries(ctx context.Context, fields rootapi.TransferFields) (rootapi.Outcome, error) {
	return root.outcome, root.answer(fmt.Sprintf("move %s %q %q %q", fields.Username, fields.Folder, fields.Names, fields.To))
}

func (root *standIn) DeleteEntries(ctx context.Context, fields rootapi.EntriesFields) (rootapi.Outcome, error) {
	return root.outcome, root.answer(fmt.Sprintf("delete %s %q %q", fields.Username, fields.Folder, fields.Names))
}

func (root *standIn) SetPermission(ctx context.Context, fields rootapi.PermissionFields) (rootapi.Outcome, error) {
	return root.outcome, root.answer(fmt.Sprintf("permission %s %q %q %s", fields.Username, fields.Folder, fields.Names, fields.Mode))
}

func wantNotFound(t *testing.T, what string, err error) {
	t.Helper()
	var notFound *NotFoundError
	if !errors.As(err, &notFound) {
		t.Errorf("%s: %v, want it not found", what, err)
	}
}

func wantRefused(t *testing.T, what string, err error, sentence string) {
	t.Helper()
	var refused *RefusedError
	if !errors.As(err, &refused) || refused.Sentence != sentence {
		t.Errorf("%s: %v, want it refused with %q", what, err, sentence)
	}
}

func wantAsked(t *testing.T, root *standIn, want ...string) {
	t.Helper()
	if strings.Join(root.asked, "\n") != strings.Join(want, "\n") {
		t.Errorf("the root service was asked\n%s\nwant\n%s", strings.Join(root.asked, "\n"), strings.Join(want, "\n"))
	}
}

// Rule: a path that breaks its rule is not found and the root service is not asked; a folder
// that is not there, or is no folder, is not found either.
func TestAPathThatIsNoFolderIsNotFound(t *testing.T) {
	ctx := context.Background()
	for _, path := range []string{"/domains", "domains/../etc", "a//b", strings.Repeat("a/", 1024) + "a", "a\nb"} {
		root := &standIn{}
		_, err := New(root).List(ctx, "alice", path)
		wantNotFound(t, fmt.Sprintf("listing %q", path), err)
		wantAsked(t, root)
	}
	for _, code := range []string{rootapi.CodeMissing, rootapi.CodeNotFolder} {
		_, err := New(&standIn{refusal: code}).List(ctx, "alice", "domains")
		wantNotFound(t, "listing a folder answered "+code, err)
	}
	_, err := New(&standIn{refusal: rootapi.CodeOutside}).List(ctx, "alice", "current/public")
	var notFound *NotFoundError
	if !errors.As(err, &notFound) || notFound.Sentence != throughLink {
		t.Errorf("a path through a link with an absolute target: %v, want %q", err, throughLink)
	}
}

func TestListReadsTheFolderOfTheAccount(t *testing.T) {
	root := &standIn{listing: rootapi.Listing{
		Entries:    []rootapi.Entry{{Name: "index.html", Kind: KindFile, Size: 405, Mode: "644"}},
		ListingEnd: rootapi.ListingEnd{More: true, Unshown: 2},
	}}
	folder, err := New(root).List(context.Background(), "alice", "domains/example.com/public_html")
	if err != nil {
		t.Fatal(err)
	}
	if len(folder.Entries) != 1 || !folder.IsCut || folder.Unshown != 2 {
		t.Errorf("listed %+v", folder)
	}
	wantAsked(t, root, `list alice "domains/example.com/public_html"`)
}

func TestEntryIsFoundInTheFolderItLiesIn(t *testing.T) {
	ctx := context.Background()
	root := &standIn{listing: rootapi.Listing{Entries: []rootapi.Entry{{Name: "beta", Kind: KindFolder}}}}
	entry, err := New(root).Entry(ctx, "alice", "domains/beta")
	if err != nil || entry.Kind != KindFolder {
		t.Errorf("Entry = %+v, %v, want the folder beta", entry, err)
	}
	wantAsked(t, root, `list alice "domains"`)
	_, err = New(root).Entry(ctx, "alice", "domains/gamma")
	wantNotFound(t, "an entry that is not listed", err)
	_, err = New(root).Entry(ctx, "alice", "")
	wantNotFound(t, "the home folder", err)
}

// Rule: "Create folder" and "Create file" check the typed name and refuse a name that exists.
func TestMakingAFolderOrFile(t *testing.T) {
	ctx := context.Background()
	root := &standIn{}
	manager := New(root)
	if err := manager.MakeFolder(ctx, "alice", "domains", "new folder"); err != nil {
		t.Fatal(err)
	}
	if err := manager.MakeFile(ctx, "alice", "", "-index.html", true); err != nil {
		t.Fatal(err)
	}
	wantAsked(t, root, `folder alice "domains" "new folder"`, `file alice "" "-index.html" true`)

	for _, name := range []string{"", ".", "..", "a/b", "a\x00b", "line\nfeed", strings.Repeat("a", 256), "\xff"} {
		root := &standIn{}
		var refused *RefusedError
		if err := New(root).MakeFolder(ctx, "alice", "", name); !errors.As(err, &refused) {
			t.Errorf("making a folder named %q: %v, want it refused", name, err)
		}
		wantAsked(t, root)
	}
	wantNotFound(t, "making a folder in a path that breaks its rule", New(&standIn{}).MakeFile(ctx, "alice", "../x", "a", false))
	wantRefused(t, "a name that exists", New(&standIn{refusal: rootapi.CodeExists}).MakeFolder(ctx, "alice", "", "beta"), "beta is already there.")
	wantNotFound(t, "a folder that is not there", New(&standIn{refusal: rootapi.CodeMissing}).MakeFile(ctx, "alice", "gone", "a", false))
}

// Rule: without the tick a name that exists is refused; with it the kinds that cannot replace
// each other are refused as "cannot be replaced".
func TestRename(t *testing.T) {
	ctx := context.Background()
	root := &standIn{}
	if err := New(root).Rename(ctx, "alice", "domains/example.com/public_html/index.html", "main.html", true); err != nil {
		t.Fatal(err)
	}
	wantAsked(t, root, `rename alice "domains/example.com/public_html" "index.html" "main.html" true`)

	wantRefused(t, "a name that exists", New(&standIn{refusal: rootapi.CodeExists}).Rename(ctx, "alice", "a", "b", false), "b is already there.")
	for _, code := range []string{rootapi.CodeNotFolder, rootapi.CodeNotFile, rootapi.CodeNotEmpty} {
		wantRefused(t, code, New(&standIn{refusal: code}).Rename(ctx, "alice", "a", "b", true), "b cannot be replaced.")
	}
	wantNotFound(t, "renaming what is not there", New(&standIn{refusal: rootapi.CodeMissing}).Rename(ctx, "alice", "a", "b", false))
	wantNotFound(t, "renaming the home folder", New(&standIn{}).Rename(ctx, "alice", "", "b", false))
	var refused *RefusedError
	if err := New(&standIn{}).Rename(ctx, "alice", "a", "b/c", false); !errors.As(err, &refused) {
		t.Errorf("a new name with /: %v, want it refused", err)
	}
}

// Rule: the row's "Copy" makes copy-of-<name>; that name existing is refused with its sentence.
func TestDuplicate(t *testing.T) {
	ctx := context.Background()
	root := &standIn{}
	if err := New(root).Duplicate(ctx, "alice", "site", "index.html"); err != nil {
		t.Fatal(err)
	}
	wantAsked(t, root, `duplicate alice "site" "index.html"`)
	wantRefused(t, "a copy that is there", New(&standIn{refusal: rootapi.CodeExists}).Duplicate(ctx, "alice", "site", "index.html"),
		"copy-of-index.html is already there. Rename it first.")
	long := strings.Repeat("a", 250)
	wantRefused(t, "a copy whose name is too long", New(&standIn{}).Duplicate(ctx, "alice", "", long),
		"copy-of-"+long+" would be too long a name. Rename "+long+" first.")
}

// Rule: one "/" in front of the destination is taken off and nothing else is changed.
func TestDestination(t *testing.T) {
	taken := map[string]string{"/domains/x": "domains/x", "domains/x": "domains/x", "/": "", "": ""}
	for typed, want := range taken {
		if got, err := Destination(typed); err != nil || got != want {
			t.Errorf("Destination(%q) = %q, %v, want %q", typed, got, err, want)
		}
	}
	for _, typed := range []string{"//x", "/domains/", "/a/../b", "x//y"} {
		if _, err := Destination(typed); err == nil {
			t.Errorf("Destination(%q) was taken, want it refused", typed)
		}
	}
}

// Rule: a destination that is a ticked folder or lies inside one is refused before the root
// service is asked; so is a ticked name that breaks its rule.
func TestCopyAndMoveChecks(t *testing.T) {
	ctx := context.Background()
	inside := "The destination is a ticked folder or lies inside one."
	for _, destination := range []string{"/site/beta", "site/beta/deeper"} {
		root := &standIn{}
		_, err := New(root).Copy(ctx, "alice", "site", []string{"index.html", "beta"}, destination)
		wantRefused(t, "copy into "+destination, err, inside)
		_, err = New(root).Move(ctx, "alice", "site", []string{"beta"}, destination)
		wantRefused(t, "move into "+destination, err, inside)
		wantAsked(t, root)
	}
	root := &standIn{outcome: rootapi.Outcome{Done: 1}}
	if _, err := New(root).Copy(ctx, "alice", "site", []string{"beta"}, "/site/betamax"); err != nil {
		t.Errorf("a folder whose name begins with a ticked one: %v", err)
	}
	wantAsked(t, root, `copy alice "site" ["beta"] "site/betamax"`)

	for _, names := range [][]string{{}, {"a/b"}, {"a", "a"}, {"ok", ".."}} {
		root := &standIn{}
		var refused *RefusedError
		if _, err := New(root).Move(ctx, "alice", "", names, "/x"); !errors.As(err, &refused) {
			t.Errorf("ticked %q: %v, want the request refused", names, err)
		}
		wantAsked(t, root)
	}
	_, err := New(&standIn{refusal: rootapi.CodeMissing}).Copy(ctx, "alice", "", []string{"a"}, "/gone")
	wantRefused(t, "a destination that is not there", err, "The destination /gone is not a folder that is there.")
}

// Rule: the outcome names what was not done with a sentence for its code, and counts what a copy
// left out; a code the copy invents gets the sentence of failed.
func TestReports(t *testing.T) {
	ctx := context.Background()
	root := &standIn{outcome: rootapi.Outcome{Done: 3, NotDone: []rootapi.NotDone{{Name: "index.html", Code: rootapi.CodeExists}}}}
	report, err := New(root).Copy(ctx, "alice", "", []string{"a", "b", "c", "index.html"}, "/x")
	want := Report{Text: "3 copied. Not copied: index.html is already there."}
	if err != nil || report != want {
		t.Errorf("Copy = %+v, %v, want %+v", report, err, want)
	}

	root = &standIn{outcome: rootapi.Outcome{Done: 1, Skipped: 2}}
	report, _ = New(root).Copy(ctx, "alice", "", []string{"a"}, "/x")
	if want := "1 copied. 2 links and special files were left out."; report.Text != want || report.IsWhole {
		t.Errorf("Copy = %+v, want %q", report, want)
	}

	root = &standIn{outcome: rootapi.Outcome{Done: 2}}
	report, _ = New(root).Delete(ctx, "alice", "", []string{"a", "b"})
	if want := (Report{IsWhole: true, Text: "2 deleted."}); report != want {
		t.Errorf("Delete = %+v, want %+v", report, want)
	}

	root = &standIn{outcome: rootapi.Outcome{Done: 1, NotDone: []rootapi.NotDone{{Name: "current", Code: rootapi.CodeNotFile}, {Name: "x", Code: "made-up"}}}}
	report, _ = New(root).SetPermission(ctx, "alice", "", []string{"a", "current", "x"}, "755")
	if want := "1 set. Not set: current is a link or a special file. x could not be changed."; report.Text != want {
		t.Errorf("SetPermission = %q, want %q", report.Text, want)
	}
	wantAsked(t, root, `permission alice "" ["a" "current" "x"] 755`)

	for _, digits := range []string{"0644", "64", "888", "4755", ""} {
		root := &standIn{}
		if _, err := New(root).SetPermission(ctx, "alice", "", []string{"a"}, digits); err == nil {
			t.Errorf("permission %q was taken", digits)
		}
		wantAsked(t, root)
	}
}

// Rule: busy, stopped and a sentence of the root service's own checks each have their answer.
func TestWholeRefusals(t *testing.T) {
	ctx := context.Background()
	if _, err := New(&standIn{refusal: rootapi.CodeBusy}).Delete(ctx, "alice", "", []string{"a"}); !errors.Is(err, ErrBusy) {
		t.Errorf("busy: %v", err)
	}
	if _, err := New(&standIn{refusal: rootapi.CodeStopped}).Copy(ctx, "alice", "", []string{"a"}, "/x"); !errors.Is(err, ErrStopped) {
		t.Errorf("stopped: %v", err)
	}
	err := New(&standIn{refusal: "the destination is a ticked folder or lies inside one"}).MakeFolder(ctx, "alice", "", "a")
	wantRefused(t, "a sentence of the root service", err, "a could not be made.")
	noAnswer := errors.New("talk to the root service: broken pipe")
	if err := answerOf(noAnswer, "a", "made"); err != noAnswer {
		t.Errorf("no answer: %v", err)
	}
}

func TestSizeText(t *testing.T) {
	sizes := map[int64]string{
		0: "0 B", 405: "405 B", 1023: "1023 B", 1024: "1 KB", 3482: "3.4 KB", 10239: "10 KB",
		217088: "212 KB", 1048575: "1 MB", 10 << 20: "10 MB", 3 << 30: "3 GB", 5000 << 30: "5000 GB", 1536: "1.5 KB",
	}
	for bytes, want := range sizes {
		if got := SizeText(bytes); got != want {
			t.Errorf("SizeText(%d) = %q, want %q", bytes, got, want)
		}
	}
}

func TestTrail(t *testing.T) {
	trail := Trail("domains/example.com")
	want := []Step{{Name: "/"}, {Name: "domains", Path: "domains"}, {Name: "example.com", Path: "domains/example.com"}}
	if fmt.Sprint(trail) != fmt.Sprint(want) {
		t.Errorf("Trail = %v, want %v", trail, want)
	}
	if folder, name := Split("a/b/c"); folder != "a/b" || name != "c" {
		t.Errorf("Split = %q %q", folder, name)
	}
}
