package rootservice

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"syscall"
	"time"

	"serverpanel/internal/deployrules"
	"serverpanel/internal/rootapi"
)

// DeployWorkArgument, with a username behind it, makes panel-root the program of the deploy unit
// server-panel-deploy@<username>.service. That mode runs as the account and does nothing as root
// or for a task of another user. It runs the steps of a deployment with the programs' output on
// pipes and writes the kept output and the outcome to its standard output, which systemd opened
// as the unit's output file: the account's programs get no handle on that file.
const DeployWorkArgument = "deploy-work"

const (
	// deployResultMargin is the time deploy-work keeps for itself before the unit stops it, to
	// write how the deployment ended.
	deployResultMargin = 10 * time.Second
	// programPipesWait is how long a step still reads the pipes of a program that has ended: a
	// process the script left behind may hold them until the unit ends.
	programPipesWait = time.Second
	// maxProgramAnswerBytes bounds what is read of the one line rev-parse and log answer.
	maxProgramAnswerBytes = 4096
	scriptMode            = 0o600
	shellProgram          = "/bin/sh"
)

var (
	errDeployAsRoot     = errors.New("deploy-work does not run as root")
	errTaskOfAnother    = errors.New("the task is not for the user deploy-work runs as")
	errNoCommitOfBranch = errors.New("the branch did not name a commit")
	errDeployTimeIsUp   = errors.New("the deployment ran out of its time")
)

// RunDeployWork is the whole of the mode: it reads the task of the user it is named for, runs the
// deployment and writes its output and outcome.
func RunDeployWork(username string, output io.Writer) error {
	if err := keepOutOfOwnProcess(); err != nil {
		return err
	}
	account, err := user.Lookup(username)
	if err != nil {
		return err
	}
	if err := checkDeployWorkRunsAs(os.Getuid(), username, account.Uid); err != nil {
		return err
	}
	task, err := readDeployTask(deployTasksOf(username)+"/"+deployTaskFileName, username)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), deployrules.MaxDeployTime-deployResultMargin)
	defer cancel()
	work := deployment{task: task, home: homeFolders + username, runProgram: runDeployProgram}
	outcome := work.run(ctx)
	return writeDeployOutput(output, work.output.String(), outcome)
}

// keepOutOfOwnProcess makes this process not dumpable: the account's programs run as the same
// user and could otherwise read its memory and its handle on the output file through /proc.
func keepOutOfOwnProcess() error {
	const notDumpable = 0
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, notDumpable, 0); errno != 0 {
		return fmt.Errorf("prctl: %w", errno)
	}
	return nil
}

// checkDeployWorkRunsAs refuses to work as root, and as anyone but the user the unit's instance
// names.
func checkDeployWorkRunsAs(ownUid int, username, accountUid string) error {
	if ownUid == rootUid {
		return errDeployAsRoot
	}
	if strconv.Itoa(ownUid) != accountUid {
		return fmt.Errorf("deploy-work for %s does not run as uid %d", username, ownUid)
	}
	return nil
}

// readDeployTask reads the task the root service wrote and checks it again: every field by its
// rule, and the username the one the unit is for.
func readDeployTask(file, username string) (rootapi.DeployFields, error) {
	var task rootapi.DeployFields
	content, err := os.ReadFile(file)
	if err != nil {
		return task, err
	}
	if err := json.Unmarshal(content, &task, json.RejectUnknownMembers(true)); err != nil {
		return task, fmt.Errorf("the task is not valid: %w", err)
	}
	if task.Username != username {
		return task, errTaskOfAnother
	}
	_, err = checkDeployFields(task)
	return task, err
}

// writeDeployOutput writes the kept output and behind it the outcome as the last line.
func writeDeployOutput(output io.Writer, kept string, outcome deployOutcome) error {
	if kept != "" && !strings.HasSuffix(kept, "\n") {
		kept += "\n"
	}
	line, err := json.Marshal(outcome)
	if err != nil {
		return err
	}
	_, err = io.WriteString(output, kept+string(line)+"\n")
	return err
}

// deployProgram is one program of a step of a deployment, with its arguments and nothing else
// that changes.
type deployProgram struct {
	path        string
	arguments   []string
	environment []string
	folder      string
}

// programRunner runs a program to its end with its output on the two writers.
type programRunner func(ctx context.Context, program deployProgram, stdout, stderr io.Writer) error

// deployment is one deployment as deploy-work runs it.
type deployment struct {
	task       rootapi.DeployFields
	home       string
	runProgram programRunner
	output     deployrules.Output
}

// The paths of a deployment, in the account's home.
func (deployment *deployment) deployFolder() string {
	return deployment.home + "/" + deployFolder(deployment.task.Domain)
}

func (deployment *deployment) repository() string {
	return deployment.deployFolder() + "/" + deployRepositoryName
}

func (deployment *deployment) siteFolder() string {
	return deployment.home + "/domains/" + deployment.task.Domain + "/public_html"
}

func (deployment *deployment) scriptFile() string {
	return deployment.deployFolder() + "/" + deployScriptName
}

// run runs the steps: the bare repository when it is missing; for "Deploy now" the fetch of the
// branch and its newest commit, for "again" the task's commit; the checkout into public_html;
// the commit's message; and the deploy script when there is one. The first that fails ends it.
func (deployment *deployment) run(ctx context.Context) deployOutcome {
	var outcome deployOutcome
	fail := func(step string, err error) deployOutcome {
		if ctx.Err() != nil {
			err = errDeployTimeIsUp
		}
		deployment.output.Line("The step " + step + " failed: " + err.Error())
		outcome.FailedStep = step
		return outcome
	}
	if err := deployment.prepare(ctx); err != nil {
		return fail(deployrules.StepPrepare, err)
	}
	outcome.Commit = deployment.task.Commit
	if outcome.Commit == "" {
		commit, err := deployment.fetch(ctx)
		if err != nil {
			return fail(deployrules.StepFetch, err)
		}
		outcome.Commit = commit
	}
	if err := deployment.git(ctx, deployrules.StepCheckout, "--work-tree="+deployment.siteFolder(), "checkout", "--quiet", "--force", "--detach", outcome.Commit); err != nil {
		return fail(deployrules.StepCheckout, err)
	}
	message, err := deployment.gitAnswer(ctx, "log", "-1", "--format=%s", outcome.Commit)
	if err != nil {
		return fail(deployrules.StepMessage, err)
	}
	outcome.Message = deployrules.CutMessage(message)
	if deployment.task.Script != "" {
		if err := deployment.runScript(ctx); err != nil {
			return fail(deployrules.StepScript, err)
		}
	}
	outcome.EndedWell = true
	deployment.output.Line("Deployed " + outcome.Commit + ".")
	return outcome
}

// prepare makes the bare repository when it is missing. It lies outside public_html, so no .git
// folder is ever served.
func (deployment *deployment) prepare(ctx context.Context) error {
	_, err := os.Lstat(deployment.repository())
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return deployment.runStep(ctx, deployrules.StepPrepare, deployProgram{
		path: gitProgram, arguments: []string{"init", "-q", "--bare", deployment.repository()}, environment: deployment.gitEnvironment(),
	})
}

// fetch fetches the branch into the repository and returns the commit it names now.
func (deployment *deployment) fetch(ctx context.Context) (string, error) {
	branch := "refs/heads/" + deployment.task.Branch
	err := deployment.git(ctx, deployrules.StepFetch, "fetch", "--quiet", "--no-tags", "--force", "--", deployment.task.Repository, "+"+branch+":"+branch)
	if err != nil {
		return "", err
	}
	commit, err := deployment.gitAnswer(ctx, "rev-parse", "--verify", "--quiet", branch+"^{commit}")
	if err != nil {
		return "", err
	}
	if deployrules.CheckCommit(commit) != nil {
		return "", errNoCommitOfBranch
	}
	return commit, nil
}

// git runs git on the repository with its output in the deployment's output.
func (deployment *deployment) git(ctx context.Context, step string, arguments ...string) error {
	return deployment.runStep(ctx, step, deployment.gitProgram(arguments))
}

// gitAnswer runs git on the repository and returns the one line it answers; what it says beside
// goes to the deployment's output.
func (deployment *deployment) gitAnswer(ctx context.Context, arguments ...string) (string, error) {
	answer := &boundedBuffer{maxBytes: maxProgramAnswerBytes}
	if err := deployment.runProgram(ctx, deployment.gitProgram(arguments), answer, &deployment.output); err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(answer.content.String(), "\n")
	return line, nil
}

func (deployment *deployment) gitProgram(arguments []string) deployProgram {
	return deployProgram{
		path:        gitProgram,
		arguments:   append([]string{"--git-dir=" + deployment.repository()}, arguments...),
		environment: deployment.gitEnvironment(),
	}
}

// gitEnvironment is git's whole environment. GIT_SSH_COMMAND is read by a shell; the only parts
// of it that change are the username and the domain, whose rules allow nothing a shell reads
// specially.
func (deployment *deployment) gitEnvironment() []string {
	key := deployment.deployFolder() + "/" + deployKeyName
	return []string{
		"HOME=" + deployment.home, "PATH=/usr/bin:/bin", "LANG=C",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=ssh",
		"GIT_SSH_COMMAND=/usr/bin/ssh -F " + gitSSHConfigFile + " -i " + key,
	}
}

// runScript writes the deploy script into the deploy folder and runs it with /bin/sh in
// public_html.
func (deployment *deployment) runScript(ctx context.Context) error {
	if err := os.WriteFile(deployment.scriptFile(), []byte(deployment.task.Script), scriptMode); err != nil {
		return err
	}
	return deployment.runStep(ctx, deployrules.StepScript, deployProgram{
		path: shellProgram, arguments: []string{deployment.scriptFile()}, folder: deployment.siteFolder(),
		environment: []string{"HOME=" + deployment.home, "LANG=C", "PATH=/usr/local/bin:/usr/bin:/bin"},
	})
}

// runStep runs one program of a step with all it writes in the deployment's output, under a line
// that names the step.
func (deployment *deployment) runStep(ctx context.Context, step string, program deployProgram) error {
	deployment.output.Line("== " + step)
	return deployment.runProgram(ctx, program, &deployment.output, &deployment.output)
}

// runDeployProgram runs a program as deploy-work runs as. It stops reading the pipes shortly
// after the program ended, whatever a process it left behind still holds; a program that ended
// well did so also then. What it left behind ends with the unit.
func runDeployProgram(ctx context.Context, program deployProgram, stdout, stderr io.Writer) error {
	process := exec.CommandContext(ctx, program.path, program.arguments...)
	process.Env = program.environment
	process.Dir = program.folder
	process.Stdout = stdout
	process.Stderr = stderr
	process.WaitDelay = programPipesWait
	if err := process.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return fmt.Errorf("%s: %w", program.path, err)
	}
	return nil
}
