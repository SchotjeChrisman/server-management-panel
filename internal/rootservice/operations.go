package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/rootapi"
)

const (
	useraddProgram = "/usr/sbin/useradd"
	userdelProgram = "/usr/sbin/userdel"
	noLoginShell   = "/usr/sbin/nologin"
	homeFolders    = "/home/"

	// userdelUserIsBusy is userdel's exit status for a user that still runs a process.
	userdelUserIsBusy = 8
	// maxUserdelRepeats is how often userdel is run again for such a user. A killed process is
	// not gone the instant the signal is sent.
	maxUserdelRepeats = 5
	userdelPause      = time.Second
)

var (
	errNotMadeByPanel = errors.New("that system user was not made by the panel")
	errUserHasDomains = errors.New("that system user still has a domain")
	// errUserHasFTPAccounts asks for remove_all_ftp first.
	errUserHasFTPAccounts = errors.New("that system user still has a line in the FTP account file")
)

// operation runs one operation on the raw fields of a request and returns the result of one
// that reads.
type operation func(job *job, fields jsontext.Value) (result jsontext.Value, err error)

// operations is every operation of the root service. Every check is done in them again, whatever
// the web part checked, because the web part is the program an attacker reaches first.
var operations = map[rootapi.Operation]operation{
	rootapi.CreateUser:            changing((*job).createUser),
	rootapi.DeleteUser:            changing((*job).deleteUser),
	rootapi.MakeSiteFolders:       changing((*job).makeSiteFolders),
	rootapi.RemoveSiteFolders:     changing((*job).removeSiteFolders),
	rootapi.MakeSubdomainFolder:   changing((*job).makeSubdomainFolder),
	rootapi.RemoveSubdomainFolder: changing((*job).removeSubdomainFolder),
	rootapi.WritePHPPool:          changing((*job).writePHPPool),
	rootapi.ReloadPHP:             changing((*job).reloadPHP),
	rootapi.WriteSite:             changing((*job).writeSite),
	rootapi.RemoveSite:            changing((*job).removeSite),
	rootapi.WriteDefaultSites:     changing((*job).writeDefaultSites),
	rootapi.ReloadWebServer:       changing((*job).reloadWebServer),
	rootapi.SetDirectoryUser:      changing((*job).setDirectoryUser),
	rootapi.RemoveDirectoryUsers:  changing((*job).removeDirectoryUsers),
	rootapi.ReadErrorPages:        reading((*job).readErrorPages),
	rootapi.ReadErrorPage:         reading((*job).readErrorPage),
	rootapi.WriteErrorPage:        changing((*job).writeErrorPage),
	rootapi.RemoveErrorPage:       changing((*job).removeErrorPage),
	rootapi.ListFolders:           reading((*job).listFolders),
	rootapi.WriteLogRotation:      changing((*job).writeLogRotation),
	rootapi.WriteZones:            changing((*job).writeZones),
	rootapi.RemoveZones:           changing((*job).removeZones),
	rootapi.ReloadNameServer:      changing((*job).reloadNameServer),
	rootapi.SetFTPAccount:         changing((*job).setFTPAccount),
	rootapi.RemoveFTPAccounts:     changing((*job).removeFTPAccounts),
	rootapi.RemoveAllFTP:          changing((*job).removeAllFTP),
	rootapi.LockFTP:               changing((*job).lockFTP),
	rootapi.EndAccountProcesses:   changing((*job).endAccountProcesses),
	rootapi.WriteFTPServer:        changing((*job).writeFTPServer),
	rootapi.CreateDatabase:        coded(changing((*job).createDatabase)),
	rootapi.CreateDatabaseUser:    coded(changing((*job).createDatabaseUser)),
	rootapi.SetDatabasePassword:   coded(changing((*job).setDatabasePassword)),
	rootapi.RemoveDatabaseUsers:   coded(changing((*job).removeDatabaseUsers)),
	rootapi.RemoveDatabase:        coded(changing((*job).removeDatabase)),
	rootapi.LockDatabaseUsers:     coded(changing((*job).lockDatabaseUsers)),
	rootapi.ReadDatabases:         coded(reading((*job).readDatabases)),
	// It changes nothing, and answers without a result as the operations that change do.
	rootapi.CheckDatabaseLeftovers: coded(changing((*job).checkDatabaseLeftovers)),
	rootapi.WriteMailServer:        coded(changing((*job).writeMailServer)),
	rootapi.WriteMailDomain:        coded(changing((*job).writeMailDomain)),
	rootapi.SetMailText:            coded(changing((*job).setMailText)),
	rootapi.SetMailPassword:        coded(changing((*job).setMailPassword)),
	rootapi.LockMainMailbox:        coded(changing((*job).lockMainMailbox)),
	rootapi.RemoveMailFolders:      coded(changing((*job).removeMailFolders)),
	rootapi.RemoveMailDomain:       coded(changing((*job).removeMailDomain)),
	rootapi.ReadMailUsage:          coded(reading((*job).readMailUsage)),
	rootapi.SendMail:               coded(changing((*job).sendMail)),
	// It changes the system and answers with what it kept.
	rootapi.KeepServerCertificate: coded(reading((*job).keepServerCertificate)),
	// They change the store and answer with what it holds then.
	rootapi.MakeSelfSignedCertificate: coded(reading((*job).makeSelfSignedCertificate)),
	rootapi.MakeCertificateRequest:    coded(reading((*job).makeCertificateRequest)),
	rootapi.StoreCertificate:          coded(reading((*job).storeCertificate)),
	rootapi.StoreCACertificates:       coded(reading((*job).storeCACertificates)),
	rootapi.RemoveCertificate:         coded(changing((*job).removeCertificate)),
	rootapi.ReadCertificate:           coded(reading((*job).readCertificate)),
	rootapi.WriteCrontab:              coded(changing((*job).writeCrontab)),
	rootapi.RemoveCrontab:             coded(changing((*job).removeCrontab)),
	rootapi.WriteGitHosts:             coded(changing((*job).writeGitHosts)),
	// It changes the account's home and answers with the public half of the key.
	rootapi.MakeDeployKey: coded(reading((*job).makeDeployKey)),
	// It changes the server's folder of keys and answers with the public half of the key.
	rootapi.MakeStorageKey:   coded(reading((*job).makeStorageKey)),
	rootapi.RemoveStorageKey: coded(changing((*job).removeStorageKey)),
	rootapi.RemoveRun:        coded(changing((*job).removeRun)),

	rootapi.CloseDatabaseDoors: coded(changing((*job).closeDatabaseDoors)),

	rootapi.ReadFTPSignInFailures: coded(reading((*job).readFTPSignInFailures)),
	rootapi.ReadUpdates:           coded(reading((*job).readUpdates)),
	rootapi.WriteAutomaticUpdates: coded(changing((*job).writeAutomaticUpdates)),
	rootapi.RestartServer:         coded(changing((*job).restartServer)),
	rootapi.ReadSSH:               coded(reading((*job).readSSH)),
	rootapi.WriteSSHServer:        coded(changing((*job).writeSSHServer)),
	rootapi.WriteRootKeys:         coded(changing((*job).writeRootKeys)),
	rootapi.WriteAccountSSH:       coded(changing((*job).writeAccountSSH)),
	rootapi.LockSystemUser:        coded(changing((*job).lockSystemUser)),
	rootapi.ReadServices:          coded(reading((*job).readServices)),
	rootapi.ControlService:        coded(changing((*job).controlService)),
	rootapi.ReadRootVersion:       coded(reading((*job).readRootVersion)),
	rootapi.ReadFileSystems:       coded(reading((*job).readFileSystems)),
	rootapi.ReadPanelUpdate:       coded(reading((*job).readPanelUpdate)),

	rootapi.StopProcess:       coded(changing((*job).stopProcess)),
	rootapi.StopDatabaseQuery: coded(changing((*job).stopDatabaseQuery)),
	rootapi.SendQueuedMail:    coded(changing((*job).sendQueuedMail)),
	rootapi.RemoveQueuedMail:  coded(changing((*job).removeQueuedMail)),
	rootapi.WriteMailHolds:    coded(changing((*job).writeMailHolds)),
}

// operate runs one request.
func operate(job *job, request rootapi.Request) (result jsontext.Value, err error) {
	run, isKnown := operations[request.Operation]
	if !isKnown {
		return nil, errors.New("unknown operation")
	}
	return run(job, request.Fields)
}

func changing[Fields any](run func(*job, Fields) error) operation {
	return func(job *job, rawFields jsontext.Value) (jsontext.Value, error) {
		fields, err := readFields[Fields](rawFields)
		if err != nil {
			return nil, err
		}
		return nil, run(job, fields)
	}
}

func reading[Fields any](run func(*job, Fields) (jsontext.Value, error)) operation {
	return func(job *job, rawFields jsontext.Value) (jsontext.Value, error) {
		fields, err := readFields[Fields](rawFields)
		if err != nil {
			return nil, err
		}
		return run(job, fields)
	}
}

// readFields reads the fields of a request into the struct of its one operation, so the fields
// of any other operation are unknown members here.
func readFields[Fields any](rawFields jsontext.Value) (Fields, error) {
	var fields Fields
	// A missing or null member would leave every field at its zero value, such as "rotate 0".
	if rawFields.Kind() != '{' {
		return fields, errors.New("request is not valid: its fields are not an object")
	}
	// json/v2 refuses what encoding/json lets through: a key given twice, a key in other
	// capitals, anything after the object. RejectUnknownMembers adds unknown keys to that.
	if err := json.Unmarshal(rawFields, &fields, json.RejectUnknownMembers(true)); err != nil {
		return fields, fmt.Errorf("request is not valid: %w", err)
	}
	return fields, checkEveryMemberIsGiven[Fields](rawFields)
}

// checkEveryMemberIsGiven refuses fields that leave out a member of the operation or give it as
// null. Unmarshal keeps the zero value for both, and a zero value is a request of its own: "locked"
// false unlocks, no "users" drops no named user. The members are those the operation's fields
// marshal to, so the client, which marshals the same struct, always sends them all.
func checkEveryMemberIsGiven[Fields any](rawFields jsontext.Value) error {
	var zero Fields
	defined, err := json.Marshal(zero)
	if err != nil {
		return err
	}
	var members, given map[string]jsontext.Value
	if err := json.Unmarshal(defined, &members); err != nil {
		return err
	}
	if err := json.Unmarshal(rawFields, &given); err != nil {
		return fmt.Errorf("request is not valid: %w", err)
	}
	for name := range members {
		if value, isGiven := given[name]; !isGiven || value.Kind() == 'n' {
			return fmt.Errorf("request is not valid: its fields lack %q", name)
		}
	}
	return nil
}

func (job *job) createUser(fields rootapi.UserFields) error {
	name := fields.Username
	if err := rootapi.ValidUsername(name); err != nil {
		return err
	}
	home := homeFolders + name
	if err := checkNameIsFree(job.system, name, home); err != nil {
		return err
	}
	return job.run(Command{Program: useraddProgram, Arguments: []string{
		"--create-home", "--home-dir", home,
		"--shell", noLoginShell,
		"--user-group", "--groups", rootapi.AccountsGroup,
		"--", name,
	}})
}

func checkNameIsFree(system System, name, home string) error {
	userExists, err := system.UserExists(name)
	if err != nil {
		return err
	}
	if userExists {
		return errors.New("the system already has a user of that name")
	}
	groupExists, err := system.GroupExists(name)
	if err != nil {
		return err
	}
	if groupExists {
		return errors.New("the system already has a group of that name")
	}
	homeExists, err := system.PathExists(home)
	if err != nil {
		return err
	}
	if homeExists {
		return errors.New("the home folder of that name already exists")
	}
	return nil
}

func (job *job) deleteUser(fields rootapi.UserFields) error {
	name := fields.Username
	if err := rootapi.ValidUsername(name); err != nil {
		return err
	}
	// The sites of a user name its home folder and run as it; they are removed first.
	hasDomains, err := job.hasRecords(name)
	if err != nil {
		return err
	}
	if hasDomains {
		return errUserHasDomains
	}
	// A username is given again after a delete, and an old line would open the new account's
	// home with the old password.
	hasFTPAccounts, err := job.hasFTPAccounts(name)
	if err != nil {
		return err
	}
	if hasFTPAccounts {
		return errUserHasFTPAccounts
	}
	if err := job.checkDatabaseServerHoldsNothingOf(name); err != nil {
		return err
	}
	if err := job.checkMailServerHasNoDomainOf(name); err != nil {
		return err
	}
	userExists, err := job.system.UserExists(name)
	if err != nil {
		return err
	}
	// Nothing left to do counts as done, so a delete that stopped half-way can be asked for again.
	if !userExists {
		if err := job.removeMainMailboxOf(name); err != nil {
			return err
		}
		if err := job.removeCrontabOf(name); err != nil {
			return err
		}
		if err := job.removeDeployTasksOf(name); err != nil {
			return err
		}
		return job.removeKeyFile(accountKeyFile(name))
	}
	// Only create_user puts users into this group, so a user outside it was not made by the panel.
	isPanelAccount, err := job.system.UserInGroup(name, rootapi.AccountsGroup)
	if err != nil {
		return err
	}
	if !isPanelAccount {
		return errNotMadeByPanel
	}
	if err := job.removeMainMailboxOf(name); err != nil {
		return err
	}
	// userdel --remove leaves the crontab behind, owned by a uid that is given again.
	if err := job.removeCrontabOf(name); err != nil {
		return err
	}
	if err := job.removeDeployTasksOf(name); err != nil {
		return err
	}
	// A username is given again after a delete, and the old key file would let the new
	// account's shell in with the old keys.
	if err := job.removeKeyFile(accountKeyFile(name)); err != nil {
		return err
	}
	if err := job.endProcessesOf(name); err != nil {
		return err
	}
	return job.runUserdel(name)
}

// endProcessesOf ends what the account still runs: userdel refuses a user with a process, and a
// program the account's PHP started does not end by itself when its site is gone. Only a full
// account of the panel is handed to the account-work copy.
func (job *job) endProcessesOf(name string) error {
	account, err := job.panelAccount(name)
	if errors.Is(err, errNotMadeByPanel) {
		return nil
	}
	if err != nil {
		return err
	}
	return job.endProcesses(name, account, rootapi.DeleteUser)
}

// endProcesses has the account-work copy of the operation end every process of the account.
func (job *job) endProcesses(name string, account Account, operation rootapi.Operation) error {
	if _, err := job.accountWork(account, AccountTask{Operation: operation}); err != nil {
		return fmt.Errorf("end the processes of the account: %w", err)
	}
	job.say("ended the processes of %s", name)
	return nil
}

func (job *job) runUserdel(name string) error {
	userdel := Command{Program: userdelProgram, Arguments: []string{"--remove", "--", name}}
	err := job.run(userdel)
	for repeat := 0; repeat < maxUserdelRepeats && isUserBusy(err); repeat++ {
		time.Sleep(job.userdelPause)
		err = job.run(userdel)
	}
	return err
}

func isUserBusy(userdelErr error) bool {
	status, hasEnded := exitStatus(userdelErr)
	return hasEnded && status == userdelUserIsBusy
}
