package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"serverpanel/internal/deployrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// This file holds deploy: a deployment of a domain from its git repository. It runs in the deploy
// unit, a template whose instance is the username, as the account, by the mode deploy-work of
// this program (deploywork.go). The unit has the network the root service's unit lacks.
//
// A deployment takes a place in the deploy room first, one per account and two on the server.
// Inside it, it takes the one-operation lock twice, once to check and prepare and once to read
// the result, and gives it back while the unit runs, so the other operations are served
// meanwhile. Nothing takes a place in the room while it holds the one-operation lock.

const (
	maxDeploysPerAccount = 1
	maxDeploys           = 2
	// deployRunLimit is how long systemctl start may wait for the deploy unit, which stops a
	// deployment after deployrules.MaxDeployTime.
	deployRunLimit = 920 * time.Second

	deployUnitPrefix   = "server-panel-deploy@"
	deployUnitSuffix   = ".service"
	deployTaskFileName = "task.json"
	// unitOutputFileName is the file systemd writes a unit's output into, in the unit's folder.
	unitOutputFileName = "output"
	// The account reads its folder and its task through its group; the output is systemd's.
	deployTasksOfAccountMode = 0o750
	deployTaskMode           = 0o640
	// maxUnitOutputFileBytes is how much of a unit's output file is read: for a deployment the
	// kept output and the result line behind it.
	maxUnitOutputFileBytes = 131072
)

// unitRunningStates are what systemctl is-active says of a oneshot unit while its program runs
// and while it is being stopped.
var unitRunningStates = []string{"activating", "deactivating"}

var (
	errDeployRuns     = errors.New("a deployment of that account runs, or two run on the server")
	errNotPinned      = errors.New("the git server of that address is not in known_hosts")
	errNoDeployKey    = errors.New("the domain has no deploy key")
	errNoDeployResult = errors.New("the deploy unit ended without a result")
)

// deployOutcome is the last line deploy-work writes into the output: how the deployment ended.
type deployOutcome struct {
	EndedWell  bool   `json:"ended_well"`
	FailedStep string `json:"failed_step"`
	Commit     string `json:"commit"`
	Message    string `json:"message"`
}

// operateDeploy runs deploy as the lines at the top of this file say.
func (server *Server) operateDeploy(request rootapi.Request) rootapi.Answer {
	job := server.newJob()
	result, err := server.deploy(job, request)
	return server.answerOf(job, request, result, err)
}

func (server *Server) deploy(job *job, request rootapi.Request) (jsontext.Value, error) {
	fields, err := readFields[rootapi.DeployFields](request.Fields)
	if err != nil {
		return nil, withCode(rootapi.CodeInvalid, err)
	}
	if _, err := checkDeployFields(fields); err != nil {
		return nil, withCode(rootapi.CodeInvalid, err)
	}
	if !server.deployRoom.take(fields.Username) {
		return nil, withCode(rootapi.CodeBusy, errDeployRuns)
	}
	defer server.deployRoom.give(fields.Username)
	server.alone(func() { err = job.prepareDeploy(fields) })
	if err != nil {
		return nil, err
	}
	// What systemctl says of a failed run points at the server's journal; the output file is
	// what the answer gives.
	_, runErr := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{"start", deployUnit(fields.Username)}, Timeout: deployRunLimit})
	var result jsontext.Value
	server.alone(func() { result, err = job.takeDeployResult(fields, runErr) })
	return result, err
}

// checkDeployFields checks every field of a deployment by its rule and returns its address. The
// mode deploy-work checks its task with it again.
func checkDeployFields(fields rootapi.DeployFields) (deployrules.Address, error) {
	if err := rootapi.ValidUsername(fields.Username); err != nil {
		return deployrules.Address{}, err
	}
	if err := siterules.CheckDomain(fields.Domain); err != nil {
		return deployrules.Address{}, err
	}
	address, err := deployrules.ParseAddress(fields.Repository)
	if err != nil {
		return deployrules.Address{}, err
	}
	if err := deployrules.CheckBranch(fields.Branch); err != nil {
		return deployrules.Address{}, err
	}
	if fields.Commit != "" {
		if err := deployrules.CheckCommit(fields.Commit); err != nil {
			return deployrules.Address{}, err
		}
	}
	return address, deployrules.CheckScript(fields.Script)
}

func deployUnit(username string) string {
	return deployUnitPrefix + username + deployUnitSuffix
}

func deployTasksOf(username string) string {
	return deployTasksFolder + "/" + username
}

// prepareDeploy checks what the system must hold for the deployment and writes its task.
func (job *job) prepareDeploy(fields rootapi.DeployFields) error {
	account, err := job.deployAccount(fields.Username, fields.Domain)
	if err != nil {
		return invalidUnlessCoded(err)
	}
	if err := job.checkGitIsInstalled(); err != nil {
		return err
	}
	if err := job.checkDeployCanReach(account, fields); err != nil {
		return err
	}
	if err := job.checkUnitIsIdle(deployUnit(fields.Username), errDeployRuns); err != nil {
		return err
	}
	if err := job.writeDeployTask(fields); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	job.say("deploying %s", fields.Domain)
	return nil
}

// checkDeployCanReach wants the address's git server in known_hosts as the root service wrote
// it, and the domain's deploy key a regular file of the account, looked at as root.
func (job *job) checkDeployCanReach(account Account, fields rootapi.DeployFields) error {
	address, err := deployrules.ParseAddress(fields.Repository)
	if err != nil {
		return withCode(rootapi.CodeInvalid, err)
	}
	isPinned, err := job.isPinned(address.Place)
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if !isPinned {
		return withCode(rootapi.CodeMissing, errNotPinned)
	}
	info, err := os.Lstat(job.path(account.Home + "/" + deployFolder(fields.Domain) + "/" + deployKeyName))
	if errors.Is(err, fs.ErrNotExist) {
		return withCode(rootapi.CodeMissing, errNoDeployKey)
	}
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Uid != account.Uid {
		return withCode(rootapi.CodeMissing, errNoDeployKey)
	}
	return nil
}

// checkUnitIsIdle refuses with busy while the unit still runs what a root service before a
// restart started: systemd lets that run go on to its end.
func (job *job) checkUnitIsIdle(unit string, busy error) error {
	// systemctl is-active exits with 3 for every state but active, so its exit says nothing here.
	state, _ := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{"is-active", unit}})
	if slices.Contains(unitRunningStates, strings.TrimSpace(string(state))) {
		return withCode(rootapi.CodeBusy, busy)
	}
	return nil
}

// writeDeployTask writes the checked fields where deploy-work reads them: the account's folder,
// root's with the account's group, and in it the task, which only root writes.
func (job *job) writeDeployTask(fields rootapi.DeployFields) error {
	folder := deployTasksOf(fields.Username)
	if err := job.makeFolderWhenMissing(folder, deployTasksOfAccountMode, fields.Username); err != nil {
		return err
	}
	task, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return job.replaceGroupFile(folder+"/"+deployTaskFileName, task, deployTaskMode, fields.Username)
}

// takeDeployResult reads the output of the unit. Its last line is how deploy-work says the
// deployment ended, taken only when the unit ended well and only in its form; the lines before
// it are the kept output, text from the account.
func (job *job) takeDeployResult(fields rootapi.DeployFields, runErr error) (jsontext.Value, error) {
	content, err := job.readUnitOutput(deployTasksOf(fields.Username))
	if err != nil {
		job.say("the output of the deployment was not read: %v", err)
	}
	if runErr != nil {
		job.say("the deploy unit failed: %v", runErr)
	}
	result, err := deployResultOf(content, runErr)
	if err != nil {
		job.say("%v", err)
		result.Output += err.Error() + "\n"
	}
	if result.EndedWell {
		job.say("deployed %s", fields.Domain)
	} else {
		job.say("the deployment of %s failed", fields.Domain)
	}
	return json.Marshal(result)
}

// deployResultOf reads the output file: the kept output, and behind it the outcome line.
func deployResultOf(content string, runErr error) (rootapi.DeployResult, error) {
	keptOutput, lastLine := cutLastLine(content)
	if runErr != nil {
		return rootapi.DeployResult{Output: deployrules.KeepOutput(content)}, errNoDeployResult
	}
	var outcome deployOutcome
	if err := json.Unmarshal([]byte(lastLine), &outcome, json.RejectUnknownMembers(true)); err != nil {
		return rootapi.DeployResult{Output: deployrules.KeepOutput(content)}, errNoDeployResult
	}
	if !isOutcomeInForm(outcome) {
		return rootapi.DeployResult{Output: deployrules.KeepOutput(keptOutput)}, errNoDeployResult
	}
	return rootapi.DeployResult{
		EndedWell: outcome.EndedWell, FailedStep: outcome.FailedStep, Commit: outcome.Commit,
		Message: deployrules.CutMessage(outcome.Message), Output: deployrules.KeepOutput(keptOutput),
	}, nil
}

// isOutcomeInForm says whether an outcome is one deploy-work writes: a deployment that ended
// well with its commit and no failed step, or one that failed at a step, with a commit only
// once it had one.
func isOutcomeInForm(outcome deployOutcome) bool {
	hasCommit := deployrules.CheckCommit(outcome.Commit) == nil
	if outcome.EndedWell {
		return hasCommit && outcome.FailedStep == ""
	}
	return deployrules.IsStep(outcome.FailedStep) && (hasCommit || outcome.Commit == "")
}

// cutLastLine returns the lines of a text before its last one, and the last one, without its
// line feed.
func cutLastLine(text string) (before, last string) {
	text = strings.TrimSuffix(text, "\n")
	end := strings.LastIndexByte(text, '\n')
	return text[:end+1], text[end+1:]
}

// readUnitOutput reads at most maxUnitOutputFileBytes of the output file a unit's systemd wrote
// into the folder, which must be a regular file. It is opened through a root of the folder
// without waiting, so neither a link nor a named pipe there leads anywhere.
func (job *job) readUnitOutput(folderPath string) (string, error) {
	folder, err := os.OpenRoot(job.path(folderPath))
	if err != nil {
		return "", err
	}
	defer folder.Close()
	file, err := folder.OpenFile(unitOutputFileName, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errNotRegularFile
	}
	content, err := io.ReadAll(io.LimitReader(file, maxUnitOutputFileBytes))
	if err != nil {
		return "", fmt.Errorf("read the output: %w", err)
	}
	return string(content), nil
}

// removeDeployTasksOf removes the account's folder of deployment tasks, for its delete. One that
// is not there is fine.
func (job *job) removeDeployTasksOf(username string) error {
	return os.RemoveAll(job.path(deployTasksOf(username)))
}
