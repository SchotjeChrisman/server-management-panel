package rootservice

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"serverpanel/internal/rootapi"
)

const (
	// The answer's output is bounded so that an answer always fits its one line.
	maxOutputLines     = 40
	maxOutputLineBytes = 400
	maxErrorBytes      = 2000

	// minAccountUid is the first uid useradd gives to a user that is no system service.
	minAccountUid = 1000
)

// job is one operation as it runs: what it works on, and what it tells about its work.
type job struct {
	system System
	// fileRoot stands in front of every path the root service reads or writes itself. It is
	// empty on the real machine; a test puts a temporary folder there.
	fileRoot string
	// userdelPause is the wait before userdel is run again for a user that still has a process.
	userdelPause time.Duration
	// panelMail counts the messages send_mail handed to Exim; it is the server's, shared by its jobs.
	panelMail *panelMailCount
	// siteCertbotStarts and hostnameCertbotStarts count the runs of certbot for sites and for the
	// hostname; the server's too.
	siteCertbotStarts     *startCount
	hostnameCertbotStarts *startCount
	// ownPid is the root service's own process: its children are its work for the accounts, which
	// read_processes leaves out and stop_process refuses.
	ownPid int64
	// output goes into the answer: one line per thing done, and the last lines of a failed program.
	output []string
}

// path returns where a file of the machine is for this job.
func (job *job) path(name string) string {
	return job.fileRoot + name
}

// say adds a line to the output. When there are too many, the oldest go: a failure comes last.
func (job *job) say(format string, arguments ...any) {
	job.output = append(job.output, outputLine(fmt.Sprintf(format, arguments...)))
	if len(job.output) > maxOutputLines {
		job.output = job.output[len(job.output)-maxOutputLines:]
	}
}

func (job *job) sayOutputOf(programOutput []byte) {
	for line := range strings.Lines(string(programOutput)) {
		if strings.TrimSpace(line) != "" {
			job.say("%s", strings.TrimRight(line, "\r\n"))
		}
	}
}

// outputLine makes one bounded line of text a program or a caller had a hand in.
func outputLine(text string) string {
	text = strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return ' '
		}
		return character
	}, strings.ToValidUTF8(text, "?"))
	return cutAfter(text, maxOutputLineBytes)
}

// cutAfter cuts valid UTF-8 after at most maxBytes without leaving half a character.
func cutAfter(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	return strings.ToValidUTF8(text[:maxBytes], "")
}

// run runs a program. When it fails, what it wrote goes to the output and into the error.
func (job *job) run(command Command) error {
	output, err := job.system.Run(command)
	if err == nil {
		return nil
	}
	job.sayOutputOf(output)
	if written := bytes.TrimSpace(output); len(written) > 0 {
		return fmt.Errorf("%w: %s", err, written)
	}
	return err
}

// panelAccount returns the system user of an account of the panel: the name follows the username
// rule, the system has that user, it is a member of the group only create_user puts users into,
// its uid is no system service's and its home is where create_user made it.
func (job *job) panelAccount(username string) (Account, error) {
	if err := rootapi.ValidUsername(username); err != nil {
		return Account{}, err
	}
	userExists, err := job.system.UserExists(username)
	if err != nil {
		return Account{}, err
	}
	if !userExists {
		return Account{}, errors.New("the system has no user of that name")
	}
	isMember, err := job.system.UserInGroup(username, rootapi.AccountsGroup)
	if err != nil {
		return Account{}, err
	}
	if !isMember {
		return Account{}, errNotMadeByPanel
	}
	account, err := job.system.Account(username)
	if err != nil {
		return Account{}, err
	}
	if account.Uid < minAccountUid || account.Home != homeFolders+username {
		return Account{}, errNotMadeByPanel
	}
	return account, nil
}

// accountWork has the account-work copy do the task in the account's home folder.
func (job *job) accountWork(account Account, task AccountTask) (jsontext.Value, error) {
	task.Uid = account.Uid
	task.Home = job.path(account.Home)
	return job.system.AccountWork(account, task)
}
