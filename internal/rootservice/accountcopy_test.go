package rootservice

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accountwork"
	"serverpanel/internal/rootapi"
)

// TestMain makes the test program stand in for panel-root's account-work copy when it is
// started with that one argument, so the tests can start a real copy. This copy never ends the
// processes of its user, which is whoever runs the tests. Started with HomeWorkArgument it is the
// real copy of a home operation.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == AccountWorkArgument {
		if err := runAccountWork(os.Stdin, os.Stdout, os.Getuid(), neverEndProcesses); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) == 2 && os.Args[1] == HomeWorkArgument {
		if err := accountwork.Run(os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestTheCopyIsStartedAsTheAccountWithNothingOfTheRootService(t *testing.T) {
	t.Setenv("PANEL_SECRET", "must-not-leak")
	account := Account{Uid: 1001, Gid: 1002, Home: "/home/" + alice}
	task := AccountTask{Uid: 1001, Home: account.Home, Operation: rootapi.MakeSiteFolders, Domain: aliceDomain}

	process, err := accountCopy(context.Background(), "/usr/local/bin/panel-root", account, task)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/usr/local/bin/panel-root", "account-work"}; !slices.Equal(process.Args, want) {
		t.Errorf("starts %q, want %q", process.Args, want)
	}
	if process.Env == nil || len(process.Env) != 0 {
		t.Errorf("the environment is %q, want an empty one that is not the root service's own", process.Env)
	}
	if process.Dir != "/" {
		t.Errorf("the working folder is %q, want /", process.Dir)
	}
	credential := process.SysProcAttr.Credential
	if credential.Uid != 1001 || credential.Gid != 1002 || credential.Groups == nil || len(credential.Groups) != 0 || credential.NoSetGroups {
		t.Errorf("runs as %+v, want uid 1001, gid 1002 and no other group", credential)
	}
}

// startCopy prepares a real copy as the root service does, but for the ids: only root can
// start a program as someone else, so this copy runs as whoever runs the tests.
func startCopy(t *testing.T, task AccountTask) *exec.Cmd {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	task.Uid = uint32(os.Getuid())
	process, err := accountCopy(context.Background(), program, Account{}, task)
	if err != nil {
		t.Fatal(err)
	}
	process.SysProcAttr = nil
	return process
}

func TestARealCopyDoesTheTaskAndAnswers(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("the copy does no account work as root")
	}
	home := t.TempDir()

	result, err := answerOfCopy(startCopy(t, AccountTask{Home: home, Operation: rootapi.MakeSiteFolders, Domain: aliceDomain}))
	if err != nil || result != nil {
		t.Errorf("make_site_folders: answered %s, %v; want no result and no error", result, err)
	}
	if _, err := os.Lstat(filepath.Join(home, "domains/example.org/public_html/cgi-bin")); err != nil {
		t.Errorf("the folders were not made: %v", err)
	}

	result, err = answerOfCopy(startCopy(t, AccountTask{Home: home, Operation: rootapi.ListFolders, Domain: aliceDomain}))
	if err != nil || !strings.Contains(string(result), `"name":"cgi-bin"`) {
		t.Errorf("list_folders: answered %s, %v; want the folder cgi-bin", result, err)
	}

	_, err = answerOfCopy(startCopy(t, AccountTask{Home: home, Operation: rootapi.MakeSubdomainFolder, Domain: "missing.example", Label: "blog"}))
	if err == nil || !strings.Contains(err.Error(), "no such file or directory") {
		t.Errorf("work that fails: got error %v, want the copy's own", err)
	}

	otherUid := startCopy(t, AccountTask{Home: home, Operation: rootapi.MakeSiteFolders, Domain: "second.example"})
	otherUid.Stdin = taskLine(t, AccountTask{Uid: uint32(os.Getuid()) + 1, Home: home, Operation: rootapi.MakeSiteFolders, Domain: "second.example"})
	if _, err = answerOfCopy(otherUid); err == nil || !strings.Contains(err.Error(), "is not done as uid") {
		t.Errorf("a task for another uid: got error %v, want the copy's refusal", err)
	}
	if _, err := os.Lstat(filepath.Join(home, "domains/second.example")); err == nil {
		t.Error("the copy worked on a task for another uid")
	}
}

// The copy runs as the account, so the root service takes nothing from it on trust.
func TestTheAnswerOfACopyIsReadStrictly(t *testing.T) {
	shell := func(script string) *exec.Cmd {
		return exec.Command("/bin/sh", "-c", script)
	}
	tests := []struct {
		about   string
		process *exec.Cmd
	}{
		{"words that are no answer", shell("echo done")},
		{"an answer with a member that is not an answer's", shell(`echo '{"result":{},"ok":true}'`)},
		{"an answer and a failed exit", shell(`echo '{}'; exit 3`)},
		{"no answer", shell("exit 0")},
		{"more than an answer can have", shell("head -c 200000 /dev/zero | tr '\\0' ' '; echo '{}'")},
		{"a program that cannot be started", exec.Command(filepath.Join(t.TempDir(), "missing"))},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			if result, err := answerOfCopy(test.process); err == nil {
				t.Errorf("answered %s without an error", result)
			}
		})
	}
}

func TestACopyThatHangsIsStopped(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	process := exec.CommandContext(ctx, "/bin/sh", "-c", "sleep 60 & sleep 60")
	process.WaitDelay = pipesWait
	started := time.Now()

	if result, err := answerOfCopy(process); err == nil {
		t.Errorf("answered %s without an error", result)
	}
	if waited := time.Since(started); waited > 10*time.Second {
		t.Errorf("returned after %s, want it soon after the timeout", waited)
	}
}
