package accountwork

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"serverpanel/internal/rootapi"
)

// The work is done here for real, as whoever runs the tests, in a temporary folder that stands in
// for the account's home. The copy is driven through serve as the root service drives it: the
// task line, the lines after it, and the input held open until the copy answered.

// copyArgument makes the test program run as the copy, for the test of its first step.
const copyArgument = "run-as-the-copy"

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == copyArgument {
		if err := Run(os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	if os.Getuid() == rootUid {
		// The copy does no work as root, so its tests cannot run as root either.
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func newHome(t *testing.T) string {
	t.Helper()
	// The modes must not hang on the umask the tests happen to run with.
	previousUmask := syscall.Umask(0o077)
	t.Cleanup(func() { syscall.Umask(previousUmask) })
	home := filepath.Join(t.TempDir(), "home")
	if err := os.Mkdir(home, 0o750); err != nil {
		t.Fatal(err)
	}
	return home
}

func taskFor(t *testing.T, home string, operation rootapi.Operation, fields any) rootapi.HomeTask {
	t.Helper()
	encoded, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return rootapi.HomeTask{Uid: uint32(os.Getuid()), Home: home, Operation: operation, Fields: encoded}
}

// run gives the copy one task, with these lines after it, and returns the lines it answered. The
// input stays open until the copy is done, as the root service holds it.
func run(t *testing.T, home string, operation rootapi.Operation, fields any, after ...any) []rootapi.Line {
	t.Helper()
	return runTask(t, os.Getuid(), taskFor(t, home, operation, fields), false, after...)
}

// runAndClose closes the copy's input after the lines, as the root service does to stop it.
func runAndClose(t *testing.T, home string, operation rootapi.Operation, fields any, after ...any) []rootapi.Line {
	t.Helper()
	return runTask(t, os.Getuid(), taskFor(t, home, operation, fields), true, after...)
}

func runTask(t *testing.T, ownUid int, task rootapi.HomeTask, closeAfter bool, after ...any) []rootapi.Line {
	t.Helper()
	input, feed := io.Pipe()
	go func() {
		lines := rootapi.NewLines(nil, feed)
		for _, line := range append([]any{task}, after...) {
			if lines.Write(line) != nil {
				return
			}
		}
		if closeAfter {
			feed.Close()
		}
	}()
	var output bytes.Buffer
	serve(input, &output, ownUid)
	feed.Close()
	return answered(t, &output)
}

func answered(t *testing.T, output io.Reader) []rootapi.Line {
	t.Helper()
	lines := rootapi.NewLines(output, nil)
	var all []rootapi.Line
	for {
		var line rootapi.Line
		err := lines.Read(&line)
		if errors.Is(err, io.EOF) {
			return all
		}
		if err != nil {
			t.Fatalf("the copy answered what is no line: %v", err)
		}
		all = append(all, line)
	}
}

// lastAnswer is the copy's last line, which must be an answer.
func lastAnswer(t *testing.T, lines []rootapi.Line) rootapi.Line {
	t.Helper()
	if len(lines) == 0 || !lines[len(lines)-1].IsAnswer() {
		t.Fatalf("the copy answered %+v, want an answer last", lines)
	}
	return lines[len(lines)-1]
}

func mustBeDone(t *testing.T, lines []rootapi.Line) rootapi.Line {
	t.Helper()
	last := lastAnswer(t, lines)
	if !last.OK {
		t.Fatalf("the copy refused with %q, want it done", last.Error)
	}
	return last
}

func mustBeRefused(t *testing.T, lines []rootapi.Line, code string) {
	t.Helper()
	if last := lastAnswer(t, lines); last.OK || last.Error != code {
		t.Errorf("the copy answered %+v, want the code %q", last, code)
	}
}

func outcomeOf(t *testing.T, lines []rootapi.Line) rootapi.Outcome {
	t.Helper()
	var outcome rootapi.Outcome
	if err := json.Unmarshal(mustBeDone(t, lines).Result, &outcome); err != nil {
		t.Fatal(err)
	}
	return outcome
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func contentOf(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func modeOf(t *testing.T, path string) fs.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode()
}

func isThere(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// treeOf names everything under a folder, without following links.
func treeOf(t *testing.T, folder string) []string {
	t.Helper()
	var names []string
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		names = append(names, strings.TrimPrefix(path, folder))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func temporaryFilesIn(t *testing.T, home string) []string {
	t.Helper()
	var found []string
	for _, name := range treeOf(t, home) {
		if strings.HasPrefix(filepath.Base(name), temporaryPrefix) {
			found = append(found, name)
		}
	}
	return found
}

func TestTheCopysFirstStepKeepsTheAccountsOtherProcessesOut(t *testing.T) {
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := newHome(t)
	process := exec.Command(program, copyArgument)
	input, err := process.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := process.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	defer process.Wait()
	defer input.Close()
	lines := rootapi.NewLines(output, input)
	lines.Write(taskFor(t, home, rootapi.WriteFile, rootapi.WriteFileFields{Name: "x", MaxBytes: 1, IdleSeconds: 1}))
	var ready rootapi.Line
	if err := lines.Read(&ready); err != nil || !ready.OK {
		t.Fatalf("the copy answered %+v, %v; want it ready", ready, err)
	}

	// The copy runs as the same user as the test, which could read this file of any other process
	// of its own.
	_, err = os.ReadFile(filepath.Join("/proc", strconv.Itoa(process.Process.Pid), "environ"))
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("reading the copy's environment: got error %v, want permission denied", err)
	}
}

func TestTheCopyRefusesATaskForAnotherUidOrAsRoot(t *testing.T) {
	home := newHome(t)
	task := taskFor(t, home, rootapi.MakeFolder, rootapi.EntryFields{Name: "x"})
	for _, test := range []struct {
		about  string
		ownUid int
		task   rootapi.HomeTask
	}{
		{"another uid", os.Getuid(), rootapi.HomeTask{Uid: task.Uid + 1, Home: home, Operation: task.Operation, Fields: task.Fields}},
		{"as root", rootUid, rootapi.HomeTask{Uid: rootUid, Home: home, Operation: task.Operation, Fields: task.Fields}},
	} {
		mustBeRefused(t, runTask(t, test.ownUid, test.task, false), rootapi.CodeDenied)
	}
	if isThere(filepath.Join(home, "x")) {
		t.Error("the copy did the work of a task that is not its own")
	}
}

func TestTheCopyRefusesATaskItCannotRead(t *testing.T) {
	home := newHome(t)
	tests := []rootapi.HomeTask{
		{Uid: uint32(os.Getuid()), Home: home, Operation: "make_user", Fields: []byte(`{}`)},
		{Uid: uint32(os.Getuid()), Home: home, Operation: rootapi.MakeFolder, Fields: []byte(`{"name":"x","shell":"/bin/sh"}`)},
		{Uid: uint32(os.Getuid()), Home: home + "/missing", Operation: rootapi.MakeFolder, Fields: []byte(`{"name":"x"}`)},
	}
	for _, task := range tests {
		if last := lastAnswer(t, runTask(t, os.Getuid(), task, false)); last.OK {
			t.Errorf("%+v: the copy answered ok", task)
		}
	}
	if tree := treeOf(t, home); len(tree) != 1 {
		t.Errorf("the home holds %q, want it empty", tree)
	}
}

func TestCodes(t *testing.T) {
	home := newHome(t)
	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	os.Symlink("..", filepath.Join(home, "up"))
	_, escapeErr := root.Lstat("up/x")
	_, missingErr := root.Lstat("missing")
	tests := []struct {
		err  error
		code string
	}{
		{escapeErr, rootapi.CodeOutside},
		{missingErr, rootapi.CodeMissing},
		{&fs.PathError{Op: "mkdir", Path: "x", Err: syscall.EEXIST}, rootapi.CodeExists},
		{&os.LinkError{Op: "rename", Old: "a", New: "b", Err: syscall.ENOTEMPTY}, rootapi.CodeNotEmpty},
		{&fs.PathError{Op: "open", Path: "x", Err: syscall.EACCES}, rootapi.CodeDenied},
		{&fs.PathError{Op: "open", Path: "x", Err: syscall.ENOTDIR}, rootapi.CodeNotFolder},
		{&fs.PathError{Op: "open", Path: "x", Err: syscall.EISDIR}, rootapi.CodeNotFile},
		{&fs.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}, rootapi.CodeDiskFull},
		{&fs.PathError{Op: "write", Path: "x", Err: syscall.EDQUOT}, rootapi.CodeDiskFull},
		{&os.LinkError{Op: "rename", Old: "a", New: "b", Err: syscall.EXDEV}, rootapi.CodeFailed},
		{codeError(rootapi.CodeTooMany), rootapi.CodeTooMany},
		{errors.New("something else"), rootapi.CodeFailed},
	}
	for _, test := range tests {
		if code := codeOf(test.err); code != test.code {
			t.Errorf("codeOf(%v) = %q, want %q", test.err, code, test.code)
		}
		if !rootapi.IsCopyCode(test.code) {
			t.Errorf("%q is no code the copy may answer with", test.code)
		}
	}
}

func TestListFolder(t *testing.T) {
	home := newHome(t)
	put(t, home+"/site/index.html", "hello")
	os.Mkdir(home+"/site/images", 0o700)
	os.Symlink("index.html", home+"/site/start")
	syscall.Mkfifo(home+"/site/pipe", 0o600)
	os.Chmod(home+"/site/index.html", fs.ModeSetuid|0o755)
	put(t, home+"/site/bad\nname", "")
	put(t, home+"/site/bad\xffname", "")

	lines := run(t, home, rootapi.ListFolder, rootapi.PathFields{Path: "site"})
	if len(lines) != 3 || !lines[0].OK || !lines[1].IsEntries() {
		t.Fatalf("the copy answered %+v, want ok, one line of entries and the end", lines)
	}
	entries := lines[1].Entries
	slices.SortFunc(entries, func(one, other rootapi.Entry) int { return strings.Compare(one.Name, other.Name) })
	want := []rootapi.Entry{
		{Name: "images", Kind: rootapi.KindFolder, Mode: "700"},
		{Name: "index.html", Kind: rootapi.KindFile, Size: 5, Mode: "4755"},
		{Name: "pipe", Kind: rootapi.KindSpecial, Mode: "600"},
		{Name: "start", Kind: rootapi.KindLink, Size: int64(len("index.html")), Mode: "777"},
	}
	for index := range entries {
		if entries[index].ModifiedUnix == 0 {
			t.Errorf("%s has no moment of change", entries[index].Name)
		}
		entries[index].ModifiedUnix = 0
		if entries[index].Kind == rootapi.KindFolder {
			entries[index].Size = 0
		}
	}
	if !slices.Equal(entries, want) {
		t.Errorf("listed %+v, want %+v", entries, want)
	}
	var end rootapi.ListingEnd
	json.Unmarshal(lines[2].Result, &end)
	if !lines[2].End || end.More || end.Unshown != 2 {
		t.Errorf("ended with %+v, %+v; want the end with the two names that cannot be shown counted", lines[2], end)
	}

	mustBeRefused(t, run(t, home, rootapi.ListFolder, rootapi.PathFields{Path: "missing"}), rootapi.CodeMissing)
	mustBeRefused(t, run(t, home, rootapi.ListFolder, rootapi.PathFields{Path: "site/index.html"}), rootapi.CodeNotFolder)
	mustBeRefused(t, run(t, home, rootapi.ListFolder, rootapi.PathFields{Path: "site/pipe"}), rootapi.CodeNotFolder)
	if home := lastAnswer(t, run(t, home, rootapi.ListFolder, rootapi.PathFields{Path: ""})); !home.OK || !home.End {
		t.Errorf("listing the home: answered %+v", home)
	}
}

func TestListFolderListsAtMostTenThousandEntriesInLinesWithinTheCap(t *testing.T) {
	home := newHome(t)
	os.Mkdir(home+"/many", 0o755)
	for number := range 10001 {
		name := strings.Repeat("n", 200) + strconv.Itoa(number)
		if err := os.WriteFile(filepath.Join(home, "many", name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var output bytes.Buffer
	input, feed := io.Pipe()
	go rootapi.NewLines(nil, feed).Write(taskFor(t, home, rootapi.ListFolder, rootapi.PathFields{Path: "many"}))
	serve(input, &output, os.Getuid())
	feed.Close()

	for line := range strings.Lines(output.String()) {
		if len(line) > rootapi.MaxLineBytes {
			t.Fatalf("a line of %d bytes, want at most %d", len(line), rootapi.MaxLineBytes)
		}
	}
	lines := answered(t, &output)
	listed := 0
	for _, line := range lines[1 : len(lines)-1] {
		listed += len(line.Entries)
	}
	var end rootapi.ListingEnd
	json.Unmarshal(lines[len(lines)-1].Result, &end)
	if listed != 10000 || !end.More || len(lines) < 4 {
		t.Errorf("listed %d in %d lines with %+v, want 10000 in several lines and more", listed, len(lines)-2, end)
	}
}

func TestReadFile(t *testing.T) {
	home := newHome(t)
	content := strings.Repeat("0123456789", 20000)
	put(t, home+"/big.txt", content)
	os.Chmod(home+"/big.txt", 0o640)
	put(t, home+"/empty", "")

	lines := run(t, home, rootapi.ReadFile, rootapi.ReadFileFields{Path: "big.txt", MaxBytes: 200000, IdleSeconds: 1})
	var header rootapi.FileHeader
	json.Unmarshal(lines[0].Result, &header)
	if !lines[0].OK || header.Size != 200000 || header.Mode != "640" {
		t.Errorf("the header is %+v %+v, want the size and mode", lines[0], header)
	}
	var read []byte
	for _, line := range lines[1 : len(lines)-1] {
		if !line.IsPiece() || len(line.Data) > rootapi.MaxPieceBytes {
			t.Fatalf("a line that is no piece within the cap: %d bytes", len(line.Data))
		}
		read = append(read, line.Data...)
	}
	if string(read) != content || !mustBeDone(t, lines).End {
		t.Errorf("read %d bytes and %+v, want the content and the end", len(read), lastAnswer(t, lines))
	}

	if lines := run(t, home, rootapi.ReadFile, rootapi.ReadFileFields{Path: "empty", IdleSeconds: 1}); len(lines) != 2 || !mustBeDone(t, lines).End {
		t.Errorf("an empty file: answered %+v, want the header and the end", lines)
	}
	mustBeRefused(t, run(t, home, rootapi.ReadFile, rootapi.ReadFileFields{Path: "big.txt", MaxBytes: 199999, IdleSeconds: 1}), rootapi.CodeTooLarge)
	mustBeRefused(t, run(t, home, rootapi.ReadFile, rootapi.ReadFileFields{Path: "missing", IdleSeconds: 1}), rootapi.CodeMissing)
	mustBeRefused(t, run(t, home, rootapi.ReadFile, rootapi.ReadFileFields{Path: "", IdleSeconds: 1}), rootapi.CodeNotFile)
}

// A FIFO would hold a copy that waits for a writer; the copy opens without waiting.
func TestAFIFOWhereAFileIsAskedFor(t *testing.T) {
	home := newHome(t)
	if err := syscall.Mkfifo(home+"/pipe", 0o600); err != nil {
		t.Fatal(err)
	}
	mustBeRefused(t, run(t, home, rootapi.ReadFile, rootapi.ReadFileFields{Path: "pipe", IdleSeconds: 1}), rootapi.CodeNotFile)
	mustBeRefused(t, run(t, home, rootapi.DuplicateFile, rootapi.EntryFields{Name: "pipe"}), rootapi.CodeNotFile)
	mustBeRefused(t, run(t, home, rootapi.WriteFile, rootapi.WriteFileFields{Name: "pipe", MaxBytes: 10, IdleSeconds: 1}), rootapi.CodeNotFile)
	if isThere(home + "/copy-of-pipe") {
		t.Error("a copy of the FIFO was made")
	}
}

func piece(text string) rootapi.Line {
	return rootapi.Line{Data: []byte(text)}
}

var end = rootapi.Line{End: true}

func TestWriteFile(t *testing.T) {
	home := newHome(t)
	put(t, home+"/site/kept.html", "old")
	os.Chmod(home+"/site/kept.html", 0o600)

	lines := run(t, home, rootapi.WriteFile, rootapi.WriteFileFields{Folder: "site", Name: "new.html", MaxBytes: 10, IdleSeconds: 1}, piece("hello "), piece("ther"), end)
	if len(lines) != 2 || !lines[0].OK || !mustBeDone(t, lines).OK {
		t.Errorf("answered %+v, want ready and done", lines)
	}
	if content := contentOf(t, home+"/site/new.html"); content != "hello ther" {
		t.Errorf("the file holds %q", content)
	}
	if mode := modeOf(t, home+"/site/new.html"); mode != 0o644 {
		t.Errorf("a new file has mode %v, want 0644", mode)
	}

	mustBeDone(t, run(t, home, rootapi.WriteFile, rootapi.WriteFileFields{Folder: "site", Name: "kept.html", MaxBytes: 10, IdleSeconds: 1}, piece("new"), end))
	if content, mode := contentOf(t, home+"/site/kept.html"), modeOf(t, home+"/site/kept.html"); content != "new" || mode != 0o600 {
		t.Errorf("the replaced file holds %q with mode %v, want the new text with the old mode 0600", content, mode)
	}

	os.Mkdir(home+"/site/folder", 0o755)
	mustBeRefused(t, run(t, home, rootapi.WriteFile, rootapi.WriteFileFields{Folder: "site", Name: "folder", MaxBytes: 10, IdleSeconds: 1}), rootapi.CodeNotFile)
	mustBeRefused(t, run(t, home, rootapi.WriteFile, rootapi.WriteFileFields{Folder: "missing", Name: "x", MaxBytes: 10, IdleSeconds: 1}), rootapi.CodeMissing)
	mustBeRefused(t, run(t, home, rootapi.WriteFile, rootapi.WriteFileFields{Folder: "site/kept.html", Name: "x", MaxBytes: 10, IdleSeconds: 1}), rootapi.CodeNotFolder)
	if left := temporaryFilesIn(t, home); len(left) != 0 {
		t.Errorf("left %q", left)
	}
}

func TestAWriteThatDoesNotEndWellLeavesTheNameAsItWas(t *testing.T) {
	tests := []struct {
		about    string
		maxBytes int64
		after    []any
		closes   bool
		code     string // the copy's last answer, or "" when it is cut off without one
	}{
		{"too large", 5, []any{piece("abc"), piece("def"), end}, false, rootapi.CodeTooLarge},
		{"a line that is no piece", 50, []any{piece("abc"), rootapi.Answer{OK: true}}, false, rootapi.CodeFailed},
		{"an empty piece", 50, []any{piece("abc"), rootapi.Line{Data: []byte{}}}, false, rootapi.CodeFailed},
		{"its input lost", 50, []any{piece("abc")}, true, rootapi.CodeFailed},
		{"its input lost before any piece", 50, nil, true, rootapi.CodeFailed},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			home := newHome(t)
			put(t, home+"/page.html", "as it was")
			fields := rootapi.WriteFileFields{Name: "page.html", MaxBytes: test.maxBytes, IdleSeconds: 1}
			var lines []rootapi.Line
			if test.closes {
				lines = runAndClose(t, home, rootapi.WriteFile, fields, test.after...)
			} else {
				lines = run(t, home, rootapi.WriteFile, fields, test.after...)
			}
			mustBeRefused(t, lines, test.code)
			if content := contentOf(t, home+"/page.html"); content != "as it was" {
				t.Errorf("the file holds %q", content)
			}
			if left := temporaryFilesIn(t, home); len(left) != 0 {
				t.Errorf("left %q", left)
			}
		})
	}
}

func TestTwoWritesOfOneNameLeaveTheLaterTextWhole(t *testing.T) {
	home := newHome(t)
	earlier, feedEarlier := io.Pipe()
	earlierDone := make(chan []rootapi.Line)
	go func() {
		var output bytes.Buffer
		serve(earlier, &output, os.Getuid())
		earlierDone <- answered(t, &output)
	}()
	earlierLines := rootapi.NewLines(nil, feedEarlier)
	earlierLines.Write(taskFor(t, home, rootapi.WriteFile, rootapi.WriteFileFields{Name: "page.html", MaxBytes: 100, IdleSeconds: 1}))
	earlierLines.Write(piece("earlier, first half "))

	mustBeDone(t, run(t, home, rootapi.WriteFile, rootapi.WriteFileFields{Name: "page.html", MaxBytes: 100, IdleSeconds: 1}, piece("the later text"), end))
	earlierLines.Write(piece("and second half"))
	earlierLines.Write(end)
	mustBeDone(t, <-earlierDone)
	feedEarlier.Close()

	if content := contentOf(t, home+"/page.html"); content != "earlier, first half and second half" {
		t.Errorf("the file holds %q, want the text that ended last whole", content)
	}
	if left := temporaryFilesIn(t, home); len(left) != 0 {
		t.Errorf("left %q", left)
	}
}

func TestMakeFolderAndMakeFile(t *testing.T) {
	home := newHome(t)
	mustBeDone(t, run(t, home, rootapi.MakeFolder, rootapi.EntryFields{Name: "images"}))
	mustBeDone(t, run(t, home, rootapi.MakeFile, rootapi.MakeFileFields{Folder: "images", Name: "empty.txt"}))
	mustBeDone(t, run(t, home, rootapi.MakeFile, rootapi.MakeFileFields{Folder: "images", Name: "index.html", Template: true}))

	if mode := modeOf(t, home+"/images"); mode != fs.ModeDir|0o755 {
		t.Errorf("the folder has mode %v, want 0755 whatever the umask", mode)
	}
	if mode, content := modeOf(t, home+"/images/empty.txt"), contentOf(t, home+"/images/empty.txt"); mode != 0o644 || content != "" {
		t.Errorf("the empty file has mode %v and holds %q", mode, content)
	}
	wantTemplate := "<!doctype html>\n<html lang=\"en\">\n<head>\n  <meta charset=\"utf-8\">\n  <title></title>\n</head>\n<body>\n</body>\n</html>\n"
	if content := contentOf(t, home+"/images/index.html"); content != wantTemplate {
		t.Errorf("the template file holds %q, want the nine lines", content)
	}
	os.Symlink("nowhere", home+"/dangling")
	for _, name := range []string{"images", "dangling"} {
		mustBeRefused(t, run(t, home, rootapi.MakeFolder, rootapi.EntryFields{Name: name}), rootapi.CodeExists)
		mustBeRefused(t, run(t, home, rootapi.MakeFile, rootapi.MakeFileFields{Name: name}), rootapi.CodeExists)
	}
	mustBeRefused(t, run(t, home, rootapi.MakeFolder, rootapi.EntryFields{Folder: "missing", Name: "x"}), rootapi.CodeMissing)
	if isThere(home + "/nowhere") {
		t.Error("a dangling link was followed")
	}
}

func TestRenameEntry(t *testing.T) {
	tests := []struct {
		about     string
		source    string // file, folder or emptyFolder
		target    string // none, file, folder or emptyFolder
		overwrite bool
		code      string // "" when it is renamed
	}{
		{"a file to a free name", "file", "none", false, ""},
		{"a file over a file without the tick", "file", "file", false, rootapi.CodeExists},
		{"a file over a file with the tick", "file", "file", true, ""},
		{"a file over a folder", "file", "emptyFolder", true, rootapi.CodeNotFile},
		{"a folder over a file", "folder", "file", true, rootapi.CodeNotFolder},
		{"a folder over a folder that is not empty", "folder", "folder", true, rootapi.CodeNotEmpty},
		{"a folder over an empty folder without the tick", "folder", "emptyFolder", false, rootapi.CodeExists},
		{"a folder over an empty folder with the tick", "folder", "emptyFolder", true, ""},
		{"a folder to its own name with the tick", "folder", "same", true, ""},
	}
	create := func(t *testing.T, path, kind string) {
		switch kind {
		case "file":
			put(t, path, "the "+filepath.Base(path))
		case "folder":
			put(t, path+"/inside", "the "+filepath.Base(path))
		case "emptyFolder":
			os.Mkdir(path, 0o755)
		}
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			home := newHome(t)
			create(t, home+"/site/source", test.source)
			create(t, home+"/site/target", test.target)
			before := treeOf(t, home)
			newName := "target"
			if test.target == "same" {
				newName = "source"
			}

			lines := run(t, home, rootapi.RenameEntry, rootapi.RenameFields{Folder: "site", Name: "source", NewName: newName, Overwrite: test.overwrite})
			if test.code != "" {
				mustBeRefused(t, lines, test.code)
				if after := treeOf(t, home); !slices.Equal(after, before) {
					t.Errorf("the home changed from %q to %q", before, after)
				}
				return
			}
			mustBeDone(t, lines)
			if newName == "source" {
				if after := treeOf(t, home); !slices.Equal(after, before) {
					t.Errorf("the home changed from %q to %q", before, after)
				}
				return
			}
			if isThere(home+"/site/source") || !isThere(home+"/site/target") {
				t.Errorf("the home holds %q, want the source under the new name", treeOf(t, home))
			}
		})
	}
	home := newHome(t)
	mustBeRefused(t, run(t, home, rootapi.RenameEntry, rootapi.RenameFields{Name: "missing", NewName: "x"}), rootapi.CodeMissing)
}

func TestDuplicateFile(t *testing.T) {
	home := newHome(t)
	put(t, home+"/site/index.html", "hello")
	os.Chmod(home+"/site/index.html", 0o640)

	mustBeDone(t, run(t, home, rootapi.DuplicateFile, rootapi.EntryFields{Folder: "site", Name: "index.html"}))
	if content, mode := contentOf(t, home+"/site/copy-of-index.html"), modeOf(t, home+"/site/copy-of-index.html"); content != "hello" || mode != 0o640 {
		t.Errorf("the copy holds %q with mode %v, want the text and mode 0640", content, mode)
	}
	put(t, home+"/site/copy-of-index.html", "mine")
	mustBeRefused(t, run(t, home, rootapi.DuplicateFile, rootapi.EntryFields{Folder: "site", Name: "index.html"}), rootapi.CodeExists)
	os.Mkdir(home+"/site/images", 0o755)
	mustBeRefused(t, run(t, home, rootapi.DuplicateFile, rootapi.EntryFields{Folder: "site", Name: "images"}), rootapi.CodeNotFile)
	mustBeRefused(t, run(t, home, rootapi.DuplicateFile, rootapi.EntryFields{Folder: "site", Name: "missing"}), rootapi.CodeMissing)
	if content := contentOf(t, home+"/site/copy-of-index.html"); content != "mine" {
		t.Errorf("the name that was there holds %q, want it as it was", content)
	}
	if left := temporaryFilesIn(t, home); len(left) != 0 {
		t.Errorf("left %q", left)
	}
}

// The name can appear after the duplicate looked; the copy is then given the name by a link,
// which never replaces.
func TestACopyIsNeverGivenANameThatAppearedWhileItWasCopied(t *testing.T) {
	home := newHome(t)
	put(t, home+"/index.html", "hello")
	put(t, home+"/copy-of-index.html", "appeared meanwhile")
	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	err = copyFile(t.Context(), root, "index.html", "copy-of-index.html")
	if codeOf(err) != rootapi.CodeExists {
		t.Errorf("got error %v, want the code exists", err)
	}
	if content := contentOf(t, home+"/copy-of-index.html"); content != "appeared meanwhile" {
		t.Errorf("the name holds %q, want it as it was", content)
	}
	if left := temporaryFilesIn(t, home); len(left) != 0 {
		t.Errorf("left %q", left)
	}
}

// A copy whose input closes midway leaves whole files under their names and no temporary file.
func TestACopyThatIsStoppedLeavesNoPartOfAFile(t *testing.T) {
	big := strings.Repeat("x", 30<<20)
	tests := []struct {
		about     string
		operation rootapi.Operation
		fields    any
		copies    []string
	}{
		{"a duplicate", rootapi.DuplicateFile, rootapi.EntryFields{Folder: "site", Name: "big"}, []string{"/site/copy-of-big"}},
		{"a copy of a folder", rootapi.CopyEntries, rootapi.TransferFields{Folder: "", Names: []string{"site"}, To: "copies"}, []string{"/copies/site/big", "/copies/site/also"}},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			home := newHome(t)
			put(t, home+"/site/big", big)
			put(t, home+"/site/also", big)
			os.Mkdir(home+"/copies", 0o755)

			// The input is closed at once: the copy sees it while it copies, or before.
			runAndClose(t, home, test.operation, test.fields)
			for _, copied := range test.copies {
				if info, err := os.Lstat(home + copied); err == nil && info.Size() != int64(len(big)) {
					t.Errorf("%s stands with %d bytes, want it whole or not at all", copied, info.Size())
				}
			}
			if left := temporaryFilesIn(t, home); len(left) != 0 {
				t.Errorf("left %q", left)
			}
		})
	}
}

func TestCopyEntries(t *testing.T) {
	home := newHome(t)
	put(t, home+"/site/index.html", "hello")
	put(t, home+"/site/images/logo.png", "png")
	os.Chmod(home+"/site/images", 0o500)
	t.Cleanup(func() { os.Chmod(home+"/site/images", 0o755) })
	os.Symlink("index.html", home+"/site/start")
	os.Symlink("../index.html", home+"/site/images/../start-too")
	syscall.Mkfifo(home+"/site/pipe", 0o600)
	os.Mkdir(home+"/copies", 0o755)
	put(t, home+"/copies/there.txt", "mine")
	put(t, home+"/site/there.txt", "theirs")

	outcome := outcomeOf(t, run(t, home, rootapi.CopyEntries, rootapi.TransferFields{
		Folder: "", Names: []string{"site"}, To: "copies",
	}))
	t.Cleanup(func() { os.Chmod(home+"/copies/site/images", 0o755) })
	if outcome.Done != 1 || len(outcome.NotDone) != 0 || outcome.Skipped != 3 {
		t.Errorf("outcome %+v, want one done and the two links and the FIFO skipped", outcome)
	}
	if content := contentOf(t, home+"/copies/site/images/logo.png"); content != "png" {
		t.Errorf("the copied file holds %q", content)
	}
	if mode := modeOf(t, home+"/copies/site/images"); mode != fs.ModeDir|0o500 {
		t.Errorf("the copied folder has mode %v, want the mode of the folder, 0500", mode)
	}
	if isThere(home+"/copies/site/start") || isThere(home+"/copies/site/pipe") {
		t.Error("a link or a FIFO was copied")
	}

	outcome = outcomeOf(t, run(t, home, rootapi.CopyEntries, rootapi.TransferFields{
		Folder: "site", Names: []string{"index.html", "there.txt", "missing", "start"}, To: "copies",
	}))
	wantNotDone := []rootapi.NotDone{{Name: "there.txt", Code: rootapi.CodeExists}, {Name: "missing", Code: rootapi.CodeMissing}}
	if outcome.Done != 1 || !slices.Equal(outcome.NotDone, wantNotDone) || outcome.Skipped != 1 {
		t.Errorf("outcome %+v, want index.html done, %+v, and the link skipped", outcome, wantNotDone)
	}
	if content := contentOf(t, home+"/copies/there.txt"); content != "mine" {
		t.Errorf("the name that was there holds %q, want it as it was", content)
	}
	mustBeRefused(t, run(t, home, rootapi.CopyEntries, rootapi.TransferFields{Names: []string{"site"}, To: "copies/there.txt"}), rootapi.CodeNotFolder)
	mustBeRefused(t, run(t, home, rootapi.CopyEntries, rootapi.TransferFields{Names: []string{"site"}, To: "missing"}), rootapi.CodeMissing)
}

func TestACopyIntoItselfEnds(t *testing.T) {
	for _, test := range []struct {
		about string
		to    string
	}{
		{"plainly", "site/inner"},
		{"through a link", "back/inner"},
	} {
		t.Run(test.about, func(t *testing.T) {
			home := newHome(t)
			put(t, home+"/site/inner/file", "x")
			os.Symlink("site", home+"/back")

			outcome := outcomeOf(t, run(t, home, rootapi.CopyEntries, rootapi.TransferFields{Names: []string{"site"}, To: test.to}))
			if outcome.Done != 1 || !isThere(home+"/site/inner/site/inner/file") || isThere(home+"/site/inner/site/inner/site") {
				t.Errorf("outcome %+v and %q, want one copy of what was there before", outcome, treeOf(t, home))
			}
		})
	}
}

func TestACopyOfMoreThanItsCapIsRefusedBeforeItWritesAnything(t *testing.T) {
	home := newHome(t)
	os.MkdirAll(home+"/many", 0o755)
	for number := range 100000 {
		if err := os.WriteFile(filepath.Join(home, "many", strconv.Itoa(number)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.Mkdir(home+"/copies", 0o755)
	mustBeRefused(t, run(t, home, rootapi.CopyEntries, rootapi.TransferFields{Names: []string{"many"}, To: "copies"}), rootapi.CodeTooMany)
	if isThere(home + "/copies/many") {
		t.Error("the copy wrote before it refused")
	}
}

func TestMoveEntries(t *testing.T) {
	home := newHome(t)
	put(t, home+"/site/a.html", "a")
	put(t, home+"/site/b.html", "b")
	put(t, home+"/site/images/logo.png", "png")
	put(t, home+"/archive/b.html", "mine")

	outcome := outcomeOf(t, run(t, home, rootapi.MoveEntries, rootapi.TransferFields{
		Folder: "site", Names: []string{"a.html", "b.html", "images", "missing"}, To: "archive",
	}))
	wantNotDone := []rootapi.NotDone{{Name: "b.html", Code: rootapi.CodeExists}, {Name: "missing", Code: rootapi.CodeMissing}}
	if outcome.Done != 2 || !slices.Equal(outcome.NotDone, wantNotDone) {
		t.Errorf("outcome %+v, want two done and %+v", outcome, wantNotDone)
	}
	if contentOf(t, home+"/archive/b.html") != "mine" || contentOf(t, home+"/site/b.html") != "b" || !isThere(home+"/archive/images/logo.png") {
		t.Errorf("the home holds %q", treeOf(t, home))
	}
	mustBeRefused(t, run(t, home, rootapi.MoveEntries, rootapi.TransferFields{Folder: "site", Names: []string{"b.html"}, To: "archive/b.html"}), rootapi.CodeNotFolder)
}

func TestDeleteEntries(t *testing.T) {
	home := newHome(t)
	put(t, home+"/site/a.html", "a")
	put(t, home+"/site/tree/deeper/file", "x")
	put(t, home+"/site/tree/odd\x01name\xff/file", "x")
	put(t, home+"/site/tree/\xfe\xfe", "x")
	os.Chmod(home+"/site/tree/deeper", 0o500)
	os.Chmod(home+"/site/tree", 0o500)
	os.Symlink("../outside", home+"/site/link")

	outcome := outcomeOf(t, run(t, home, rootapi.DeleteEntries, rootapi.EntriesFields{
		Folder: "site", Names: []string{"a.html", "tree", "link", "missing"},
	}))
	if outcome.Done != 3 || !slices.Equal(outcome.NotDone, []rootapi.NotDone{{Name: "missing", Code: rootapi.CodeMissing}}) {
		t.Errorf("outcome %+v, want three done and missing named", outcome)
	}
	if tree := treeOf(t, home); !slices.Equal(tree, []string{"", "/site"}) {
		t.Errorf("the home holds %q, want site empty", tree)
	}
}

func TestSetPermission(t *testing.T) {
	home := newHome(t)
	put(t, home+"/site/a.html", "a")
	put(t, home+"/site/images/logo.png", "png")
	os.Symlink("a.html", home+"/site/start")
	syscall.Mkfifo(home+"/site/pipe", 0o600)
	logoMode, pipeMode := modeOf(t, home+"/site/images/logo.png"), modeOf(t, home+"/site/pipe")

	outcome := outcomeOf(t, run(t, home, rootapi.SetPermission, rootapi.PermissionFields{
		Folder: "site", Names: []string{"a.html", "images", "start", "pipe", "missing"}, Mode: "700",
	}))
	wantNotDone := []rootapi.NotDone{{Name: "start", Code: rootapi.CodeNotFile}, {Name: "pipe", Code: rootapi.CodeNotFile}, {Name: "missing", Code: rootapi.CodeMissing}}
	if outcome.Done != 2 || !slices.Equal(outcome.NotDone, wantNotDone) {
		t.Errorf("outcome %+v, want two done and %+v", outcome, wantNotDone)
	}
	if modeOf(t, home+"/site/a.html") != 0o700 || modeOf(t, home+"/site/images") != fs.ModeDir|0o700 {
		t.Error("the modes were not set")
	}
	if modeOf(t, home+"/site/images/logo.png") != logoMode || modeOf(t, home+"/site/pipe") != pipeMode {
		t.Error("what a folder holds, or a FIFO, got the mode too")
	}
	mustBeRefused(t, run(t, home, rootapi.SetPermission, rootapi.PermissionFields{Folder: "site", Names: []string{"a.html"}, Mode: "4755"}), rootapi.CodeFailed)
}

func TestRemoveEmptyFolder(t *testing.T) {
	home := newHome(t)
	os.MkdirAll(home+"/site/empty", 0o755)
	put(t, home+"/site/full/file", "x")
	put(t, home+"/site/file", "x")

	for _, path := range []string{"site/empty", "site/full", "site/missing"} {
		mustBeDone(t, run(t, home, rootapi.RemoveEmptyFolder, rootapi.PathFields{Path: path}))
	}
	mustBeRefused(t, run(t, home, rootapi.RemoveEmptyFolder, rootapi.PathFields{Path: "site/file"}), rootapi.CodeNotFolder)
	if tree := treeOf(t, home); !slices.Equal(tree, []string{"", "/site", "/site/file", "/site/full", "/site/full/file"}) {
		t.Errorf("the home holds %q, want only the empty folder gone", tree)
	}
}

func TestMakeAnonymousFolders(t *testing.T) {
	home := newHome(t)
	os.MkdirAll(home+"/domains/example.org", 0o755)

	mustBeDone(t, run(t, home, rootapi.MakeAnonymousFolders, rootapi.AnonymousFoldersFields{Domain: "example.org"}))
	if !isThere(home+"/domains/example.org/public_ftp") || isThere(home+"/domains/example.org/public_ftp/incoming") {
		t.Errorf("the home holds %q, want public_ftp without incoming", treeOf(t, home))
	}
	mustBeDone(t, run(t, home, rootapi.MakeAnonymousFolders, rootapi.AnonymousFoldersFields{Domain: "example.org", Upload: true}))
	if mode := modeOf(t, home+"/domains/example.org/public_ftp/incoming"); mode != fs.ModeDir|0o755 {
		t.Errorf("incoming has mode %v, want a folder of 0755", mode)
	}
	mustBeDone(t, run(t, home, rootapi.MakeAnonymousFolders, rootapi.AnonymousFoldersFields{Domain: "example.org", Upload: true}))

	os.MkdirAll(home+"/domains/example.net", 0o755)
	put(t, home+"/domains/example.net/public_ftp", "a file")
	mustBeRefused(t, run(t, home, rootapi.MakeAnonymousFolders, rootapi.AnonymousFoldersFields{Domain: "example.net"}), rootapi.CodeNotFolder)
	mustBeRefused(t, run(t, home, rootapi.MakeAnonymousFolders, rootapi.AnonymousFoldersFields{Domain: "missing.example"}), rootapi.CodeMissing)
}

func TestTemporaryFileIsMade0600EvenWithAnOpenUmask(t *testing.T) {
	oldUmask := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(oldUmask) })
	home, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer home.Close()

	file, name, err := createTemporary(home, ".")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	info, err := home.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("the temporary file has mode %o, want 600", mode)
	}
}
