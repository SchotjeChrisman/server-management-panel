package rootservice

import (
	"bufio"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"

	"serverpanel/internal/rootapi"
)

// AccountWorkArgument is the one argument that makes panel-root the account-work copy: a second
// copy of the program that the root service starts as an account, for everything that happens
// inside that account's home folder. The copy reaches the home only through an os.Root, so a
// link the account made leads nowhere outside it, and the kernel refuses whatever the account
// itself could not do.
const AccountWorkArgument = "account-work"

// AccountTask is the one line of JSON the root service hands the copy: work it has checked.
type AccountTask struct {
	// Uid is the account the work is for. A copy that runs as anyone else does nothing.
	Uid  uint32 `json:"uid"`
	Home string `json:"home"`
	// Operation is the operation of the root service this work is the part of. For delete_user
	// and end_account_processes the work is to end every process of the account.
	Operation rootapi.Operation `json:"operation"`
	Domain    string            `json:"domain,omitempty"`
	Label     string            `json:"label,omitempty"`
	Path      string            `json:"path,omitempty"`
	Code      int               `json:"code,omitempty"`
	Text      string            `json:"text,omitempty"`
	// Paths are the folders of the mail operations, counted from the home.
	Paths []string `json:"paths,omitempty"`
	// Replace has make_deploy_key make a new key in place of the one there is.
	Replace bool `json:"replace,omitempty"`
	// ProcessID and ProcessStart name the process stop_process stops.
	ProcessID    int64 `json:"process_id,omitempty"`
	ProcessStart int64 `json:"process_start,omitempty"`
}

// accountAnswer is the one line of JSON the copy answers with.
type accountAnswer struct {
	Error  string         `json:"error,omitempty"`
	Result jsontext.Value `json:"result,omitempty"`
}

// RunAccountWork is the whole of the account-work copy: it reads one task, does it as the user it
// runs as and writes one answer.
func RunAccountWork(input io.Reader, output io.Writer) error {
	return runAccountWork(input, output, os.Getuid(), endOwnProcesses)
}

// runAccountWork takes the uid and the signal from its caller, so that no test has to be root or
// to kill the processes of whoever runs it.
func runAccountWork(input io.Reader, output io.Writer, ownUid int, endProcesses func() error) error {
	var answer accountAnswer
	result, err := readAndDoAccountTask(input, ownUid, endProcesses)
	if err != nil {
		answer.Error = strings.ToValidUTF8(err.Error(), "?")
	} else {
		answer.Result = result
	}
	line, err := json.Marshal(answer)
	if err != nil {
		return err
	}
	_, err = output.Write(append(line, '\n'))
	return err
}

func readAndDoAccountTask(input io.Reader, ownUid int, endProcesses func() error) (jsontext.Value, error) {
	line, err := bufio.NewReader(io.LimitReader(input, rootapi.MaxRequestBytes)).ReadBytes('\n')
	if err != nil {
		return nil, fmt.Errorf("no task: %w", err)
	}
	var task AccountTask
	if err := json.Unmarshal(line, &task, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("task is not valid: %w", err)
	}
	if err := checkCopyRunsAs(ownUid, task.Uid); err != nil {
		return nil, err
	}
	result, err := doAccountTask(task, endProcesses)
	if err != nil || result == nil {
		return nil, err
	}
	return json.Marshal(result)
}

// checkCopyRunsAs keeps the copy from working with rights the task is not about: root's, when
// something started it without the account's ids, or another account's.
func checkCopyRunsAs(ownUid int, taskUid uint32) error {
	if ownUid == rootUid {
		return errors.New("account work is not done as root")
	}
	if uint32(ownUid) != taskUid {
		return fmt.Errorf("account work for uid %d is not done as uid %d", taskUid, ownUid)
	}
	return nil
}

// doAccountTask returns the result of work that reads, and nil for work that changes.
func doAccountTask(task AccountTask, endProcesses func() error) (result any, err error) {
	if task.Operation == rootapi.DeleteUser || task.Operation == rootapi.EndAccountProcesses {
		return nil, endProcesses()
	}
	if task.Operation == rootapi.StopProcess {
		return stopOwnProcess(procFolder, task.ProcessID, task.ProcessStart, stopWait)
	}
	home, err := os.OpenRoot(task.Home)
	if err != nil {
		return nil, err
	}
	defer home.Close()
	switch task.Operation {
	case rootapi.MakeSiteFolders:
		return nil, makeSiteFolders(home, task.Domain)
	case rootapi.RemoveSiteFolders:
		return nil, removeSiteFolders(home, task.Domain)
	case rootapi.MakeSubdomainFolder:
		return nil, makeSubdomainFolder(home, task.Domain, task.Label)
	case rootapi.RemoveSubdomainFolder:
		return nil, removeTree(home, subdomainFolder(task.Domain, task.Label))
	case rootapi.ReadErrorPages:
		return readErrorPages(home, task.Domain)
	case rootapi.ReadErrorPage:
		return readErrorPage(home, task.Domain, task.Code)
	case rootapi.WriteErrorPage:
		return nil, writeErrorPage(home, task.Domain, task.Code, task.Text)
	case rootapi.RemoveErrorPage:
		return nil, removeErrorPage(home, task.Domain, task.Code)
	case rootapi.ListFolders:
		return listFolders(home, task.Domain, task.Path)
	case rootapi.SetFTPAccount:
		return nil, makeFTPFolder(home, task.Path)
	case rootapi.RemoveMailFolders:
		return nil, removeMailFolders(home, task.Paths)
	case rootapi.ReadMailUsage:
		return readMailUsage(home, task.Paths), nil
	case rootapi.MakeDeployKey:
		return makeDeployKeyInHome(home, task.Home, task.Domain, task.Replace)
	}
	return nil, errors.New("unknown account work")
}

// endOwnProcesses sends SIGKILL to process -1, which for a caller without rights is every process
// of its own uid and no other. Linux leaves the caller itself out, so the copy lives to answer.
func endOwnProcesses() error {
	const everyProcessTheCallerMaySignal = -1
	err := syscall.Kill(everyProcessTheCallerMaySignal, syscall.SIGKILL)
	// No process but the copy itself: nothing was left to end.
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
