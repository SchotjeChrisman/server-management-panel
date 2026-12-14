package rootservice

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

// Rule: deploy-work does nothing as root, nor as anyone but the user its unit is for.
func TestDeployWorkRunsAsTheAccountOnly(t *testing.T) {
	if err := checkDeployWorkRunsAs(0, "root", "0"); err == nil {
		t.Error("it ran as root")
	}
	if err := checkDeployWorkRunsAs(1002, alice, "1001"); err == nil {
		t.Error("it ran as another uid than the account's")
	}
	if err := checkDeployWorkRunsAs(1001, alice, "1001"); err != nil {
		t.Errorf("it refused the account's own uid: %v", err)
	}
}

// Rule: deploy-work checks its task again: a task of another user, a field that breaks its rule
// and a member that is no field are refused.
func TestDeployWorkChecksItsTask(t *testing.T) {
	folder := t.TempDir()
	write := func(content string) string {
		file := folder + "/task.json"
		writeFile(t, file, content)
		return file
	}
	if task, err := readDeployTask(write(`{"username":"alice1","domain":"example.org","repository":"git@github.com:a/b.git","branch":"main","commit":"","script":""}`), alice); err != nil || task.Branch != "main" {
		t.Errorf("a task in order: got %+v, %v", task, err)
	}
	refused := map[string]string{
		"another user's task": `{"username":"bob12","domain":"example.org","repository":"git@github.com:a/b.git","branch":"main","commit":"","script":""}`,
		"a broken branch":     `{"username":"alice1","domain":"example.org","repository":"git@github.com:a/b.git","branch":"-x","commit":"","script":""}`,
		"an address of ext":   `{"username":"alice1","domain":"example.org","repository":"ext::sh","branch":"main","commit":"","script":""}`,
		"one member more":     `{"username":"alice1","domain":"example.org","repository":"git@github.com:a/b.git","branch":"main","commit":"","script":"","shell":"x"}`,
	}
	for about, content := range refused {
		if _, err := readDeployTask(write(content), alice); err == nil {
			t.Errorf("%s: taken, want it refused", about)
		}
	}
}

// runnerOfStandIns stands in for the programs of a deployment: it notes each and answers it as
// answer says, by its arguments.
type runnerOfStandIns struct {
	programs []deployProgram
	answer   func(program deployProgram) (stdout string, err error)
}

func (runner *runnerOfStandIns) run(ctx context.Context, program deployProgram, stdout, stderr io.Writer) error {
	runner.programs = append(runner.programs, program)
	answer, err := "", error(nil)
	if runner.answer != nil {
		answer, err = runner.answer(program)
	}
	io.WriteString(stdout, answer)
	return err
}

func (runner *runnerOfStandIns) commandLines() []string {
	var lines []string
	for _, program := range runner.programs {
		lines = append(lines, strings.Join(append([]string{program.path}, program.arguments...), " "))
	}
	return lines
}

// answerGit answers rev-parse with the commit and log with the message.
func answerGit(program deployProgram) (string, error) {
	switch {
	case slices.Contains(program.arguments, "rev-parse"):
		return aliceCommit + "\n", nil
	case slices.Contains(program.arguments, "log"):
		return "Fix header spacing\n", nil
	}
	return "", nil
}

func newDeployment(t *testing.T, task rootapi.DeployFields, runner *runnerOfStandIns) *deployment {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(home+"/"+deployFolder(aliceDomain), 0o700); err != nil {
		t.Fatal(err)
	}
	return &deployment{task: task, home: home, runProgram: runner.run}
}

// Rule: "Deploy now" makes the bare repository when it is missing, fetches the branch, takes the
// commit it names, checks it out into public_html, reads its message and runs the script with
// /bin/sh in public_html, each with exactly these arguments.
func TestDeploymentRunsItsSteps(t *testing.T) {
	runner := &runnerOfStandIns{answer: answerGit}
	work := newDeployment(t, aliceDeployment(), runner)

	outcome := work.run(context.Background())

	want := deployOutcome{EndedWell: true, Commit: aliceCommit, Message: "Fix header spacing"}
	if outcome != want {
		t.Errorf("ended %+v, want %+v", outcome, want)
	}
	repo := work.home + "/domains/example.org/deploy/repo"
	wantLines := []string{
		"/usr/bin/git init -q --bare " + repo,
		"/usr/bin/git --git-dir=" + repo + " fetch --quiet --no-tags --force -- git@github.com:example/site.git +refs/heads/main:refs/heads/main",
		"/usr/bin/git --git-dir=" + repo + " rev-parse --verify --quiet refs/heads/main^{commit}",
		"/usr/bin/git --git-dir=" + repo + " --work-tree=" + work.home + "/domains/example.org/public_html checkout --quiet --force --detach " + aliceCommit,
		"/usr/bin/git --git-dir=" + repo + " log -1 --format=%s " + aliceCommit,
		"/bin/sh " + work.home + "/domains/example.org/deploy/script",
	}
	if got := runner.commandLines(); !slices.Equal(got, wantLines) {
		t.Errorf("ran\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(wantLines, "\n"))
	}
	wantGit := []string{
		"HOME=" + work.home, "PATH=/usr/bin:/bin", "LANG=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=ssh",
		"GIT_SSH_COMMAND=/usr/bin/ssh -F /etc/server-panel/git/ssh_config -i " + work.home + "/domains/example.org/deploy/key",
	}
	if !slices.Equal(runner.programs[1].environment, wantGit) {
		t.Errorf("git's environment is %q, want %q", runner.programs[1].environment, wantGit)
	}
	script := runner.programs[5]
	if script.folder != work.home+"/domains/example.org/public_html" || !slices.Equal(script.environment, []string{"HOME=" + work.home, "LANG=C", "PATH=/usr/local/bin:/usr/bin:/bin"}) {
		t.Errorf("the script ran in %q with %q", script.folder, script.environment)
	}
	if content := readFile(t, work.home+"/domains/example.org/deploy/script"); content != "npm ci\n" {
		t.Errorf("the script file holds %q", content)
	}
}

// Rule: "Deploy this commit again" fetches nothing and checks out the commit of the row; a
// repository that is there is used, and an empty script is not run.
func TestDeploymentAgainFetchesNothing(t *testing.T) {
	runner := &runnerOfStandIns{answer: answerGit}
	task := aliceDeployment()
	task.Commit, task.Script = aliceCommit, ""
	work := newDeployment(t, task, runner)
	if err := os.Mkdir(work.repository(), 0o700); err != nil {
		t.Fatal(err)
	}

	outcome := work.run(context.Background())

	if !outcome.EndedWell || outcome.Commit != aliceCommit {
		t.Errorf("ended %+v", outcome)
	}
	lines := runner.commandLines()
	if len(lines) != 2 || !strings.Contains(lines[0], "checkout --quiet --force --detach "+aliceCommit) || !strings.Contains(lines[1], " log ") {
		t.Errorf("ran %q, want the checkout and the log alone", lines)
	}
}

// Rule: the first step that fails ends the deployment and is named; the outcome holds the commit
// and message only as far as it came.
func TestDeploymentEndsAtTheStepThatFails(t *testing.T) {
	failAt := func(argument string) func(program deployProgram) (string, error) {
		return func(program deployProgram) (string, error) {
			if slices.Contains(program.arguments, argument) || program.path == argument {
				return "", errors.New("exit status 128")
			}
			return answerGit(program)
		}
	}
	tests := []struct {
		failing string
		want    deployOutcome
	}{
		{"init", deployOutcome{FailedStep: "prepare"}},
		{"fetch", deployOutcome{FailedStep: "fetch"}},
		{"rev-parse", deployOutcome{FailedStep: "fetch"}},
		{"checkout", deployOutcome{FailedStep: "checkout", Commit: aliceCommit}},
		{"log", deployOutcome{FailedStep: "message", Commit: aliceCommit}},
		{shellProgram, deployOutcome{FailedStep: "script", Commit: aliceCommit, Message: "Fix header spacing"}},
	}
	for _, test := range tests {
		t.Run(test.failing, func(t *testing.T) {
			runner := &runnerOfStandIns{answer: failAt(test.failing)}
			work := newDeployment(t, aliceDeployment(), runner)

			outcome := work.run(context.Background())

			if outcome != test.want {
				t.Errorf("ended %+v, want %+v", outcome, test.want)
			}
			if !strings.Contains(work.output.String(), "The step "+test.want.FailedStep+" failed: ") {
				t.Errorf("the output does not name the failed step:\n%s", work.output.String())
			}
		})
	}
}

// Rule: a branch that names no commit fails the fetch, and nothing is checked out.
func TestDeploymentTakesOnlyACommit(t *testing.T) {
	runner := &runnerOfStandIns{answer: func(program deployProgram) (string, error) {
		if slices.Contains(program.arguments, "rev-parse") {
			return "--work-tree=/etc\n", nil
		}
		return "", nil
	}}
	work := newDeployment(t, aliceDeployment(), runner)

	if outcome := work.run(context.Background()); outcome.FailedStep != "fetch" || outcome.Commit != "" {
		t.Errorf("ended %+v, want the fetch failed", outcome)
	}
	if len(runner.programs) != 3 {
		t.Errorf("ran %q, want nothing after rev-parse", runner.commandLines())
	}
}

// Rule: a step that runs out of the deployment's time says so.
func TestDeploymentThatRunsOutOfTime(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	runner := &runnerOfStandIns{answer: func(program deployProgram) (string, error) {
		if program.path == shellProgram {
			cancel()
			return "", context.Canceled
		}
		return answerGit(program)
	}}
	work := newDeployment(t, aliceDeployment(), runner)

	if outcome := work.run(ctx); outcome.FailedStep != "script" {
		t.Errorf("ended %+v, want the script failed", outcome)
	}
	if !strings.Contains(work.output.String(), "The step script failed: the deployment ran out of its time") {
		t.Errorf("the output does not say the time was up:\n%s", work.output.String())
	}
}

// Rule: what deploy-work writes is what the root service reads back: the kept output and the
// outcome as the last line.
func TestDeployOutputIsReadBack(t *testing.T) {
	var written strings.Builder
	outcome := deployOutcome{EndedWell: true, Commit: aliceCommit, Message: "Fix header spacing"}
	if err := writeDeployOutput(&written, "== fetch\nno line feed at the end", outcome); err != nil {
		t.Fatal(err)
	}

	result, err := deployResultOf(written.String(), nil)

	want := rootapi.DeployResult{EndedWell: true, Commit: aliceCommit, Message: "Fix header spacing", Output: "== fetch\nno line feed at the end\n"}
	if err != nil || result != want {
		t.Errorf("read back %+v, %v; want %+v", result, err, want)
	}
}

// Rule: a step stops reading the pipes of a program shortly after it ended, also when a process
// it left behind still holds them, and a program that ended well counts as such.
func TestDeployProgramDoesNotWaitForWhatItLeftBehind(t *testing.T) {
	var output strings.Builder
	started := time.Now()

	err := runDeployProgram(context.Background(), deployProgram{path: shellProgram, arguments: []string{"-c", "sleep 30 & echo started"}}, &output, &output)

	if took := time.Since(started); took > 10*time.Second {
		t.Errorf("took %s, want about %s", took, programPipesWait)
	}
	if err != nil {
		t.Errorf("got %v, want the program to count as ended well", err)
	}
	if !strings.Contains(output.String(), "started") {
		t.Errorf("the output is %q", output.String())
	}
}
