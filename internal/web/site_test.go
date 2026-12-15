package web

import (
	"context"
	"crypto/rand"
	"crypto/x509/pkix"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/alerts"
	"serverpanel/internal/api"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/backups"
	"serverpanel/internal/certificates"
	"serverpanel/internal/certrules"
	"serverpanel/internal/checks"
	"serverpanel/internal/cronjobs"
	"serverpanel/internal/databases"
	"serverpanel/internal/deployments"
	"serverpanel/internal/dns"
	"serverpanel/internal/figures"
	"serverpanel/internal/files"
	"serverpanel/internal/firewall"
	"serverpanel/internal/ftp"
	"serverpanel/internal/gitservers"
	"serverpanel/internal/ips"
	"serverpanel/internal/logparse"
	"serverpanel/internal/lostpassword"
	"serverpanel/internal/mail"
	"serverpanel/internal/mailqueue"
	"serverpanel/internal/messages"
	"serverpanel/internal/notify"
	"serverpanel/internal/osupdates"
	"serverpanel/internal/panelupdate"
	"serverpanel/internal/perlmodules"
	"serverpanel/internal/processes"
	"serverpanel/internal/releaserules"
	"serverpanel/internal/releasesource"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/serverbackups"
	"serverpanel/internal/serverlogs"
	"serverpanel/internal/services"
	"serverpanel/internal/settings"
	"serverpanel/internal/signin"
	"serverpanel/internal/sitelogs"
	"serverpanel/internal/siterules"
	"serverpanel/internal/sites"
	"serverpanel/internal/sshkeys"
	"serverpanel/internal/usage"
	"serverpanel/internal/welcome"
)

// fakeRootService stands in for the root service: it makes no system users and writes no
// files, it refuses the one name the system is said to have already, and it writes down what it
// was asked.
type fakeRootService struct {
	nameTheSystemHas string
	// failReload is what reload_web_server answers; nil: done.
	failReload error
	// failWriteSite is what write_site answers; nil: done.
	failWriteSite error
	// whileFoldersAreMade runs while make_site_folders is answered, and so while a job is at
	// its first step, and whileUserIsCreated while create_user is; nil: nothing.
	whileFoldersAreMade func()
	whileUserIsCreated  func()
	// failDirectoryUsers is what set_directory_user and remove_directory_users answer, and
	// failErrorPage what write_error_page and remove_error_page do; nil: done.
	failDirectoryUsers error
	failErrorPage      error
	// foldersIn is what list_folders answers for a folder, by "<domain>/<path>"; a folder that
	// is not in it is there and empty.
	foldersIn map[string]rootapi.FolderList
	// errorPages are the files of the accounts' own error pages, by "<domain>/<code>".
	errorPages map[string]string
	// failPool is what write_php_pool answers and failPHPReload what reload_php does; nil: done.
	failPool      error
	failPHPReload error
	// failLogRotation is what write_log_rotation answers; nil: done.
	failLogRotation error
	// failNameServerReload is what reload_name_server answers; nil: done.
	failNameServerReload error
	// failFTP is what set_ftp_account and remove_ftp_accounts answer, and failFTPServer what
	// write_ftp_server does; nil: done.
	failFTP       error
	failFTPServer error
	// failCrontab is what write_crontab answers; nil: done.
	failCrontab error
	// failCreateDatabase is what create_database answers, failRemoveDatabase what
	// remove_database does and failReadDatabases what read_databases does; nil: done.
	failCreateDatabase error
	failRemoveDatabase error
	failReadDatabases  error
	// failLockDatabaseUsers is what lock_database_users answers; nil: done.
	failLockDatabaseUsers error
	// failCreateDatabaseUser, failSetDatabasePassword and failRemoveDatabaseUsers are what
	// create_database_user, set_database_password and remove_database_users answer; nil: done.
	failCreateDatabaseUser  error
	failSetDatabasePassword error
	failRemoveDatabaseUsers error
	// failCheckDatabaseLeftovers is what check_database_leftovers answers; nil: nothing is left.
	// That operation changes nothing and is not written down, so the requests of a delete read
	// as they did before it was asked.
	failCheckDatabaseLeftovers error
	// leftoversOutput is the output check_database_leftovers gives with its answer; its last
	// line is the reason a refusal names.
	leftoversOutput []string
	// databaseSizes are what read_databases answers for the databases it is asked about, by
	// name; one that is not in it MariaDB does not have.
	databaseSizes map[string]rootapi.DatabaseSize
	// databaseStatus is what read_database_status answers, its queries without sizes and its
	// sizes with them, or failDatabaseStatus; failStopQuery is what stop_database_query answers.
	databaseStatus     rootapi.DatabaseStatus
	failDatabaseStatus error
	failStopQuery      error
	// pools are the PHP pools as they were last written, by domain: "256/64/60 opcache=true
	// errors=false", and behind it " extra=name:value+name:value" for a pool with extra lines.
	pools map[string]string
	// failWriteMail is what write_mail_domain answers, failMailPassword what set_mail_password
	// does, failMailFolders what remove_mail_folders does and failMailUsage what read_mail_usage
	// does; nil: done.
	failWriteMail    error
	failMailPassword error
	failMailFolders  error
	failMailUsage    error
	// failMailText is what set_mail_text answers, failMailServer what write_mail_server does;
	// nil: done.
	failMailText   error
	failMailServer error
	// failServerCertificate is what keep_server_certificate answers, and failStoreCertificate
	// what store_certificate does; nil: done.
	failServerCertificate error
	failStoreCertificate  error
	// failRequestCertificate is what request_certificate answers, with certbot's lines; nil:
	// issued for the names asked. failServerRequest is the same for request_server_certificate.
	failRequestCertificate error
	failServerRequest      error
	// mailUsage is what read_mail_usage answers, by mailbox name. That operation changes nothing
	// and is not written down.
	mailUsage map[string]int64
	// lastMail is the description write_mail_domain was last sent.
	lastMail rootapi.MailDomainFields
	// failSendMail is what send_mail answers, and whileMailIsSent runs while it is answered;
	// nil: taken at once. sentMail holds what it took, as "to|subject|text". It is not written
	// down with the other requests: what the panel mails comes beside them, some of it later.
	failSendMail    error
	whileMailIsSent func()
	sentMail        []string
	// deployResult is what deploy answers, and whileDeploying runs while it is answered; both
	// are read under lock.
	deployResult   rootapi.DeployResult
	whileDeploying func()
	// failCheckStorage is what check_storage answers, with checkStorageOutput; nil: reachable.
	failCheckStorage   error
	checkStorageOutput []string

	lock  sync.Mutex
	asked []string // "create alice", "delete alice", in the order they came
}

func (fake *fakeRootService) CreateUser(ctx context.Context, username string) error {
	fake.noteDown("create " + username)
	if fake.whileUserIsCreated != nil {
		fake.whileUserIsCreated()
	}
	if username == fake.nameTheSystemHas {
		return &rootapi.RefusedError{Reason: "the system already has a user of that name"}
	}
	return nil
}

func (fake *fakeRootService) DeleteUser(ctx context.Context, username string) error {
	fake.noteDown("delete " + username)
	return nil
}

func (fake *fakeRootService) WriteDefaultSites(ctx context.Context, fields rootapi.DefaultSitesFields) ([]string, error) {
	fake.noteDown("default sites " + strings.Join(fields.Addresses, " "))
	return nil, nil
}

func (fake *fakeRootService) ReloadWebServer(ctx context.Context) ([]string, error) {
	fake.noteDown("reload the web server")
	if fake.failReload != nil {
		return []string{"AH00526: Syntax error on line 3 of /etc/apache2/sites-enabled/panel-secret.example.conf"}, fake.failReload
	}
	return nil, nil
}

func (fake *fakeRootService) MakeSiteFolders(ctx context.Context, fields rootapi.DomainFields) ([]string, error) {
	fake.noteDown("folders of " + fields.Domain + " for " + fields.Username)
	if fake.whileFoldersAreMade != nil {
		fake.whileFoldersAreMade()
	}
	return []string{"made /home/" + fields.Username + "/domains/" + fields.Domain + "/public_html"}, nil
}

func (fake *fakeRootService) RemoveSiteFolders(ctx context.Context, fields rootapi.DomainFields) ([]string, error) {
	fake.noteDown("remove the folders of " + fields.Domain + " for " + fields.Username)
	return nil, nil
}

func (fake *fakeRootService) WritePHPPool(ctx context.Context, fields rootapi.PHPPoolFields) ([]string, error) {
	fake.noteDown("pool of " + fields.Domain)
	if fake.failPool != nil {
		return nil, fake.failPool
	}
	pool := fmt.Sprintf("%d/%d/%d opcache=%t errors=%t", fields.MemoryMB, fields.UploadMB, fields.RunSeconds, fields.OPcache, fields.ShowErrors)
	var extra []string
	for _, setting := range fields.Extra {
		extra = append(extra, setting.Name+":"+setting.Value)
	}
	if len(extra) > 0 {
		pool += " extra=" + strings.Join(extra, "+")
	}
	fake.lock.Lock()
	defer fake.lock.Unlock()
	if fake.pools == nil {
		fake.pools = map[string]string{}
	}
	fake.pools[fields.Domain] = pool
	return nil, nil
}

// poolOf returns the PHP pool of a domain as it was last written.
func (fake *fakeRootService) poolOf(domain string) string {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.pools[domain]
}

func (fake *fakeRootService) ReloadPHP(ctx context.Context) ([]string, error) {
	fake.noteDown("reload PHP")
	if fake.failPHPReload != nil {
		return []string{"ERROR: [/etc/php/8.5/fpm/pool.d/panel-secret.example.conf:12] unknown entry"}, fake.failPHPReload
	}
	return nil, nil
}

// WriteSite notes the site as "site of shop.example.org on 203.0.113.10", with "suspended"
// and "with CGI" behind it where the request says so.
func (fake *fakeRootService) WriteSite(ctx context.Context, fields rootapi.SiteFields) ([]string, error) {
	request := "site of " + fields.Domain + " on " + fields.Address
	if fields.Suspended {
		request += " suspended"
	}
	if fields.CGI {
		request += " with CGI"
	}
	fake.noteDown(request + rowsOfSite(fields))
	return nil, fake.failWriteSite
}

// rowsOfSite names what hangs on the domain of a write_site request, each kind that has rows
// as " with" and its rows: " with subdomains blog shop", " with pointers alias.example.net
// (alias) other.example.net", " with redirects /old to https://example.net/ (301)", " with
// mime types text/x-one for abc xyz", " with handlers server-parsed for shtml", " with
// protected 1 /members (Members only)".
func rowsOfSite(fields rootapi.SiteFields) string {
	var pointers, redirects, mimeTypes, handlers []string
	for _, pointer := range fields.Pointers {
		if pointer.Alias {
			pointer.Name += " (alias)"
		}
		pointers = append(pointers, pointer.Name)
	}
	for _, redirect := range fields.Redirects {
		redirects = append(redirects, fmt.Sprintf("%s to %s (%d)", redirect.Path, redirect.Destination, redirect.Code))
	}
	for _, mimeType := range fields.MimeTypes {
		mimeTypes = append(mimeTypes, mimeType.Type+" for "+strings.Join(mimeType.Extensions, " "))
	}
	for _, handler := range fields.Handlers {
		handlers = append(handlers, handler.Handler+" for "+strings.Join(handler.Extensions, " "))
	}
	var protected []string
	for _, folder := range fields.Protected {
		protected = append(protected, fmt.Sprintf("%d /%s (%s)", folder.Number, folder.Path, folder.Prompt))
	}
	text := ""
	for _, kind := range []struct {
		name string
		rows []string
	}{{"subdomains", fields.Subdomains}, {"pointers", pointers}, {"redirects", redirects}, {"mime types", mimeTypes}, {"handlers", handlers}, {"protected", protected}} {
		if len(kind.rows) > 0 {
			text += " with " + kind.name + " " + strings.Join(kind.rows, " ")
		}
	}
	return text
}

func (fake *fakeRootService) MakeSubdomainFolder(ctx context.Context, fields rootapi.SubdomainFields) ([]string, error) {
	fake.noteDown("folder of " + fields.Label + "." + fields.Domain + " for " + fields.Username)
	return nil, nil
}

func (fake *fakeRootService) RemoveSubdomainFolder(ctx context.Context, fields rootapi.SubdomainFields) ([]string, error) {
	fake.noteDown("remove the folder of " + fields.Label + "." + fields.Domain + " for " + fields.Username)
	return nil, nil
}

func (fake *fakeRootService) RemoveSite(ctx context.Context, fields rootapi.DomainFields) ([]string, error) {
	fake.noteDown("remove the site of " + fields.Domain + " for " + fields.Username)
	return nil, nil
}

func (fake *fakeRootService) WriteLogRotation(ctx context.Context, fields rootapi.LogRotationFields) ([]string, error) {
	fake.noteDown("log rotation keeping " + strconv.Itoa(fields.Keep))
	return nil, fake.failLogRotation
}

func (fake *fakeRootService) ListFolders(ctx context.Context, fields rootapi.FolderFields) (rootapi.FolderList, error) {
	fake.noteDown("folders in /" + fields.Path + " of " + fields.Domain + " for " + fields.Username)
	if list, isSet := fake.foldersIn[fields.Domain+"/"+fields.Path]; isSet {
		return list, nil
	}
	return rootapi.FolderList{Exists: true, Folders: []rootapi.Folder{}}, nil
}

// SetDirectoryUser notes the user without the password, as the root service's log does.
func (fake *fakeRootService) SetDirectoryUser(ctx context.Context, fields rootapi.DirectoryUserFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("password of %s in %d of %s", fields.Name, fields.Number, fields.Domain))
	return nil, fake.failDirectoryUsers
}

func (fake *fakeRootService) RemoveDirectoryUsers(ctx context.Context, fields rootapi.DirectoryUsersFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("remove %s from %d of %s", strings.Join(fields.Names, " "), fields.Number, fields.Domain))
	return nil, fake.failDirectoryUsers
}

func errorPageKey(domain string, code int) string {
	return fmt.Sprintf("%s/%d", domain, code)
}

func (fake *fakeRootService) ReadErrorPages(ctx context.Context, fields rootapi.DomainFields) (rootapi.ErrorPages, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	pages := rootapi.ErrorPages{Codes: []int{}}
	for _, code := range siterules.ErrorPageCodes() {
		if _, isThere := fake.errorPages[errorPageKey(fields.Domain, code)]; isThere {
			pages.Codes = append(pages.Codes, code)
		}
	}
	return pages, nil
}

// ReadErrorPage answers as the root service does: a file whose text the page would not take
// is there and cannot be edited.
func (fake *fakeRootService) ReadErrorPage(ctx context.Context, fields rootapi.ErrorPageFields) (rootapi.ErrorPage, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	text, isThere := fake.errorPages[errorPageKey(fields.Domain, fields.Code)]
	if !isThere {
		return rootapi.ErrorPage{}, nil
	}
	if siterules.CheckErrorPageText(text) != nil {
		return rootapi.ErrorPage{Exists: true}, nil
	}
	return rootapi.ErrorPage{Exists: true, IsEditable: true, Text: text}, nil
}

func (fake *fakeRootService) WriteErrorPage(ctx context.Context, fields rootapi.ErrorPageTextFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("error page %d of %s for %s", fields.Code, fields.Domain, fields.Username))
	if fake.failErrorPage != nil {
		return []string{"open /home/secret/domains/panel-secret.example/public_html: permission denied"}, fake.failErrorPage
	}
	fake.lock.Lock()
	defer fake.lock.Unlock()
	if fake.errorPages == nil {
		fake.errorPages = map[string]string{}
	}
	fake.errorPages[errorPageKey(fields.Domain, fields.Code)] = fields.Text
	return []string{"wrote the page"}, nil
}

func (fake *fakeRootService) RemoveErrorPage(ctx context.Context, fields rootapi.ErrorPageFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("remove error page %d of %s for %s", fields.Code, fields.Domain, fields.Username))
	if fake.failErrorPage != nil {
		return nil, fake.failErrorPage
	}
	fake.lock.Lock()
	defer fake.lock.Unlock()
	delete(fake.errorPages, errorPageKey(fields.Domain, fields.Code))
	return nil, nil
}

// The three operations of the zones are not noted down: the zone pages show what the rows hold,
// and package dns checks what is sent.
func (fake *fakeRootService) WriteZones(ctx context.Context, fields rootapi.ZonesFields) ([]string, error) {
	return nil, nil
}

func (fake *fakeRootService) RemoveZones(ctx context.Context, fields rootapi.DomainFields) ([]string, error) {
	return nil, nil
}

func (fake *fakeRootService) ReloadNameServer(ctx context.Context) ([]string, error) {
	return nil, fake.failNameServerReload
}

func (fake *fakeRootService) SetFTPAccount(ctx context.Context, fields rootapi.FTPAccountFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("ftp account %s %s@%s of %s locked=%t", fields.Access, fields.Local, fields.Domain, fields.Username, fields.Locked))
	return nil, fake.failFTP
}

func (fake *fakeRootService) RemoveFTPAccounts(ctx context.Context, fields rootapi.FTPAccountsFields) ([]string, error) {
	fake.noteDown("remove ftp accounts " + strings.Join(fields.Locals, " ") + " of " + fields.Domain)
	return nil, fake.failFTP
}

func (fake *fakeRootService) RemoveEmptyFolder(ctx context.Context, fields rootapi.PathFields) error {
	fake.noteDown("remove empty folder " + fields.Path + " of " + fields.Username)
	return nil
}

func (fake *fakeRootService) MakeAnonymousFolders(ctx context.Context, fields rootapi.AnonymousFoldersFields) error {
	fake.noteDown(fmt.Sprintf("anonymous folders of %s of %s upload=%t", fields.Domain, fields.Username, fields.Upload))
	return nil
}

func (fake *fakeRootService) WriteFTPServer(ctx context.Context, fields rootapi.FTPServerFields) ([]string, error) {
	request := fmt.Sprintf("ftp server stall=%d upload=%d", fields.StallSeconds, fields.AnonymousUploadBytes)
	for _, anonymous := range fields.Anonymous {
		request += fmt.Sprintf(" %s@%s of %s upload=%t", anonymous.Domain, anonymous.Address, anonymous.Username, anonymous.Upload)
	}
	fake.noteDown(request)
	return []string{"the test said: line 3 of another account"}, fake.failFTPServer
}

func (fake *fakeRootService) RemoveAllFTP(ctx context.Context, fields rootapi.DomainFields) ([]string, error) {
	fake.noteDown(strings.TrimSpace("remove all ftp of " + fields.Username + " " + fields.Domain))
	return nil, fake.failFTP
}

func (fake *fakeRootService) LockFTP(ctx context.Context, fields rootapi.LockFTPFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("lock ftp of %s locked=%t", fields.Username, fields.Locked))
	return nil, fake.failFTP
}

func (fake *fakeRootService) EndAccountProcesses(ctx context.Context, fields rootapi.UserFields) ([]string, error) {
	fake.noteDown("end processes of " + fields.Username)
	return nil, nil
}

func (fake *fakeRootService) WriteCrontab(ctx context.Context, fields rootapi.CrontabFields) ([]string, error) {
	request := "write crontab of " + fields.Username + ":"
	for _, job := range fields.Jobs {
		request += fmt.Sprintf(" [%s %s %s %s %s %s]", job.Minute, job.Hour, job.Day, job.Month, job.Weekday, job.Command)
	}
	fake.noteDown(request)
	return nil, fake.failCrontab
}

func (fake *fakeRootService) RemoveCrontab(ctx context.Context, fields rootapi.UserFields) ([]string, error) {
	fake.noteDown("remove crontab of " + fields.Username)
	return nil, nil
}

func (fake *fakeRootService) WriteGitHosts(ctx context.Context, fields rootapi.GitHostsFields) ([]string, error) {
	request := "write git hosts:"
	for _, host := range fields.Hosts {
		request += fmt.Sprintf(" %s:%d with %d keys", host.Host, host.Port, len(host.Keys))
	}
	fake.noteDown(request)
	return nil, nil
}

// testDeployKey is the public half of every deploy key the stand-in makes.
const testDeployKey = "AAAAC3NzaC1lZDI1NTE5AAAAIDGb/4+0Phn+F+29BtteVvl4hveALr6VEBYeKloQyaC1"

func (fake *fakeRootService) MakeDeployKey(ctx context.Context, fields rootapi.DeployKeyFields) (rootapi.DeployKey, []string, error) {
	fake.noteDown(fmt.Sprintf("make deploy key of %s of %s replace=%t", fields.Domain, fields.Username, fields.Replace))
	return rootapi.DeployKey{PublicKey: testDeployKey}, nil, nil
}

func (fake *fakeRootService) Deploy(ctx context.Context, fields rootapi.DeployFields) (rootapi.DeployResult, []string, error) {
	fake.noteDown(fmt.Sprintf("deploy %s of %s from %s %s commit=%q", fields.Domain, fields.Username, fields.Repository, fields.Branch, fields.Commit))
	fake.lock.Lock()
	result, whileDeploying := fake.deployResult, fake.whileDeploying
	fake.lock.Unlock()
	if whileDeploying != nil {
		whileDeploying()
	}
	return result, nil, nil
}

func (fake *fakeRootService) MakeStorageKey(ctx context.Context, fields rootapi.StorageKeyFields) (rootapi.DeployKey, []string, error) {
	fake.noteDown(fmt.Sprintf("make storage key %d replace=%t", fields.Storage, fields.Replace))
	return rootapi.DeployKey{PublicKey: testDeployKey}, nil, nil
}

func (fake *fakeRootService) RemoveStorageKey(ctx context.Context, fields rootapi.StorageNumberFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("remove storage key %d", fields.Storage))
	return nil, nil
}

func (fake *fakeRootService) CheckStorage(ctx context.Context, fields rootapi.StorageFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("check storage %d at %s@%s:%d/%s", fields.Storage, fields.User, fields.Host, fields.Port, fields.Folder))
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.checkStorageOutput, fake.failCheckStorage
}

func (fake *fakeRootService) SendBackup(ctx context.Context, fields rootapi.SendBackupFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("send %s of %s to storage %d", fields.Run, fields.Username, fields.Storage))
	return nil, nil
}

func (fake *fakeRootService) RemoveStored(ctx context.Context, fields rootapi.RemoveStoredFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("remove %d stored files at storage %d", len(fields.Files), fields.Storage))
	return nil, nil
}

func (fake *fakeRootService) RemoveRun(ctx context.Context, fields rootapi.RunFields) ([]string, error) {
	fake.noteDown("remove run " + fields.Run)
	return nil, nil
}

func (fake *fakeRootService) CreateDatabase(ctx context.Context, fields rootapi.DatabaseUserFields) ([]string, error) {
	fake.noteDown("create database " + fields.Database + " with " + fields.User + " of " + fields.Username)
	return nil, fake.failCreateDatabase
}

func (fake *fakeRootService) CreateDatabaseUser(ctx context.Context, fields rootapi.DatabaseUserFields) ([]string, error) {
	fake.noteDown("create database user " + fields.User + " on " + fields.Database + " of " + fields.Username)
	return nil, fake.failCreateDatabaseUser
}

func (fake *fakeRootService) SetDatabasePassword(ctx context.Context, fields rootapi.DatabasePasswordFields) ([]string, error) {
	fake.noteDown("set the password of database user " + fields.User + " of " + fields.Username)
	return nil, fake.failSetDatabasePassword
}

func (fake *fakeRootService) RemoveDatabaseUsers(ctx context.Context, fields rootapi.DatabaseUsersFields) ([]string, error) {
	fake.noteDown("remove database users " + strings.Join(fields.Users, "+") + " of " + fields.Username)
	return nil, fake.failRemoveDatabaseUsers
}

func (fake *fakeRootService) RemoveDatabase(ctx context.Context, fields rootapi.RemoveDatabaseFields) ([]string, error) {
	fake.noteDown("remove database " + fields.Database + " with " + strings.Join(fields.Users, "+") + " of " + fields.Username)
	return nil, fake.failRemoveDatabase
}

func (fake *fakeRootService) LockDatabaseUsers(ctx context.Context, fields rootapi.LockDatabaseUsersFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("lock database users of %s locked=%t", fields.Username, fields.Locked))
	return nil, fake.failLockDatabaseUsers
}

func (fake *fakeRootService) CheckDatabaseLeftovers(ctx context.Context, fields rootapi.DatabaseLeftoversFields) ([]string, error) {
	return fake.leftoversOutput, fake.failCheckDatabaseLeftovers
}

func (fake *fakeRootService) CloseDatabaseDoors(ctx context.Context, fields rootapi.UserFields) ([]string, error) {
	fake.noteDown("close database doors of " + fields.Username)
	return nil, nil
}

// ReadDatabaseStatus is not written down: 054 reads it for every showing, as a page may.
func (fake *fakeRootService) ReadDatabaseStatus(ctx context.Context, fields rootapi.DatabaseStatusFields) (rootapi.DatabaseStatus, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	status := fake.databaseStatus
	if fields.Sizes {
		status.Queries, status.QueriesRunning = nil, 0
	} else {
		status.Sizes = nil
	}
	return status, fake.failDatabaseStatus
}

func (fake *fakeRootService) StopDatabaseQuery(ctx context.Context, fields rootapi.StopDatabaseQueryFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("stop database query %d", fields.ID))
	return []string{"KILL QUERY " + fmt.Sprint(fields.ID)}, fake.failStopQuery
}

func (fake *fakeRootService) ReadDatabases(ctx context.Context, fields rootapi.DatabasesFields) (rootapi.DatabaseSizes, error) {
	fake.noteDown("read databases " + strings.Join(fields.Databases, "+") + " of " + fields.Username)
	if fake.failReadDatabases != nil {
		return rootapi.DatabaseSizes{}, fake.failReadDatabases
	}
	fake.lock.Lock()
	defer fake.lock.Unlock()
	answer := rootapi.DatabaseSizes{Version: "11.8.6"}
	for _, name := range fields.Databases {
		if size, isThere := fake.databaseSizes[name]; isThere {
			answer.Databases = append(answer.Databases, size)
		}
	}
	return answer, nil
}

// WriteMailDomain writes down the domain with its mailboxes as "name:size".
func (fake *fakeRootService) WriteMailDomain(ctx context.Context, fields rootapi.MailDomainFields) ([]string, error) {
	var mailboxes []string
	for _, mailbox := range fields.Mailboxes {
		mailboxes = append(mailboxes, fmt.Sprintf("%s:%d", mailbox.Name, mailbox.SizeMB))
	}
	fake.noteDown("write mail of " + fields.Domain + " [" + strings.Join(mailboxes, " ") + "]")
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.lastMail = fields
	return nil, fake.failWriteMail
}

func (fake *fakeRootService) WriteMailServer(ctx context.Context, fields rootapi.MailServerFields) ([]string, error) {
	fake.noteDown("mail server " + fields.Hostname)
	return nil, fake.failMailServer
}

func (fake *fakeRootService) KeepServerCertificate(ctx context.Context, fields rootapi.ServerCertificateFields) (rootapi.ServerCertificates, []string, error) {
	fake.noteDown("server certificate " + fields.Hostname)
	return rootapi.ServerCertificates{}, nil, fake.failServerCertificate
}

func (fake *fakeRootService) MakeSelfSignedCertificate(ctx context.Context, fields rootapi.SubjectFields) (rootapi.CertificateFacts, []string, error) {
	fake.noteDown("make self-signed certificate for " + fields.CommonName + " of " + fields.Domain)
	return rootapi.CertificateFacts{
		Fingerprint: "self-signed", IssuedBy: fields.Company, Names: []string{fields.Domain, "www." + fields.Domain},
		ValidUntilUnix: time.Now().Add(365 * 24 * time.Hour).Unix(), IsSelfSigned: true,
	}, nil, nil
}

func (fake *fakeRootService) MakeCertificateRequest(ctx context.Context, fields rootapi.SubjectFields) (rootapi.CertificateRequest, []string, error) {
	fake.noteDown("make certificate request for " + fields.CommonName + " of " + fields.Domain)
	key, err := certrules.NewKey(rand.Reader)
	if err != nil {
		return rootapi.CertificateRequest{}, nil, err
	}
	request, err := certrules.NewRequest(key, pkix.Name{}, []string{fields.CommonName}, rand.Reader)
	return rootapi.CertificateRequest{Text: string(request)}, nil, err
}

// StoreCertificate refuses with failStoreCertificate, saying its reason as the root service
// does: as the last line of the output.
func (fake *fakeRootService) StoreCertificate(ctx context.Context, fields rootapi.CertificateTextFields) (rootapi.StoredCertificate, []string, error) {
	fake.noteDown("store certificate of " + fields.Domain)
	if fake.failStoreCertificate != nil {
		return rootapi.StoredCertificate{}, []string{"The key does not belong to the certificate."}, fake.failStoreCertificate
	}
	return rootapi.StoredCertificate{Facts: rootapi.CertificateFacts{
		Fingerprint: "pasted", IssuedBy: "Some Authority", Names: []string{fields.Domain}, ValidUntilUnix: time.Now().Add(90 * 24 * time.Hour).Unix(),
	}}, nil, nil
}

func (fake *fakeRootService) RequestCertificate(ctx context.Context, fields rootapi.RequestCertificateFields) (rootapi.CertificateFacts, []string, error) {
	fake.noteDown("request certificate for " + strings.Join(fields.Names, ", "))
	if fake.failRequestCertificate != nil {
		return rootapi.CertificateFacts{}, []string{"Challenge failed for www.example.org", "bad byte \x01 here"}, fake.failRequestCertificate
	}
	return rootapi.CertificateFacts{
		Fingerprint: "issued", IssuedBy: "R11", Names: fields.Names, ValidUntilUnix: time.Now().Add(90 * 24 * time.Hour).Unix(), AuthorityCount: 1,
	}, nil, nil
}

func (fake *fakeRootService) RequestServerCertificate(ctx context.Context, fields rootapi.RequestServerCertificateFields) (rootapi.CertificateFacts, []string, error) {
	fake.noteDown("request certificate for " + fields.Hostname + " as the " + fields.Pair + "'s pair")
	if fake.failServerRequest != nil {
		return rootapi.CertificateFacts{}, []string{"Challenge failed for " + fields.Hostname}, fake.failServerRequest
	}
	return rootapi.CertificateFacts{
		Fingerprint: "issued " + fields.Pair, IssuedBy: "R11", Names: []string{fields.Hostname}, ValidUntilUnix: time.Now().Add(90 * 24 * time.Hour).Unix(), AuthorityCount: 1,
	}, nil, nil
}

// StoreCACertificates refuses a text with a key in it as the root service does, with its reason
// as the last line of the output.
func (fake *fakeRootService) StoreCACertificates(ctx context.Context, fields rootapi.CertificateTextFields) (rootapi.CertificateFacts, []string, error) {
	fake.noteDown("store CA certificates of " + fields.Domain)
	if strings.Contains(fields.Text, "PRIVATE KEY") {
		return rootapi.CertificateFacts{}, []string{"Paste only CERTIFICATE blocks."}, &rootapi.RefusedError{Reason: rootapi.CodeInvalid}
	}
	return rootapi.CertificateFacts{Fingerprint: "pasted", Names: []string{fields.Domain}, AuthorityCount: strings.Count(fields.Text, "BEGIN CERTIFICATE")}, nil, nil
}

func (fake *fakeRootService) RemoveCertificate(ctx context.Context, fields rootapi.RemoveCertificateFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("remove certificate of %s with request %t", fields.Domain, fields.WithRequest))
	return nil, nil
}

func (fake *fakeRootService) ReadCertificate(ctx context.Context, fields rootapi.DomainFields) (rootapi.SiteCertificate, error) {
	return rootapi.SiteCertificate{HasPair: true, Authorities: "CA TEXT"}, nil
}

func (fake *fakeRootService) RemoveMailDomain(ctx context.Context, fields rootapi.DomainFields) ([]string, error) {
	fake.noteDown("remove mail of " + fields.Domain + " of " + fields.Username)
	return nil, nil
}

func (fake *fakeRootService) LockMainMailbox(ctx context.Context, fields rootapi.LockMainMailboxFields) ([]string, error) {
	fake.noteDown(fmt.Sprintf("lock mailbox of %s locked=%t", fields.Username, fields.Locked))
	return nil, nil
}

func (fake *fakeRootService) SetMailText(ctx context.Context, fields rootapi.MailTextFields) ([]string, error) {
	fake.noteDown("write the " + fields.Kind + " text of " + fields.Name + " of " + fields.Domain)
	return nil, fake.failMailText
}

func (fake *fakeRootService) SendMail(ctx context.Context, fields rootapi.MailMessageFields) ([]string, error) {
	fake.lock.Lock()
	whileSent, refusal := fake.whileMailIsSent, fake.failSendMail
	fake.lock.Unlock()
	if whileSent != nil {
		whileSent()
	}
	if refusal != nil {
		return nil, refusal
	}
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.sentMail = append(fake.sentMail, fields.To+"|"+fields.Subject+"|"+fields.Text)
	return nil, nil
}

// mailSent returns what send_mail took so far.
func (fake *fakeRootService) mailSent() []string {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return append([]string(nil), fake.sentMail...)
}

// lastMailWritten is the description write_mail_domain was last sent.
func (fake *fakeRootService) lastMailWritten() rootapi.MailDomainFields {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.lastMail
}

func (fake *fakeRootService) SetMailPassword(ctx context.Context, fields rootapi.MailPasswordFields) ([]string, error) {
	fake.noteDown("set the mail password of " + fields.Mailbox + " of " + fields.Username)
	return nil, fake.failMailPassword
}

func (fake *fakeRootService) RemoveMailFolders(ctx context.Context, fields rootapi.MailFoldersFields) ([]string, error) {
	fake.noteDown("remove mail folders " + strings.Join(fields.Names, "+") + " of " + fields.Domain)
	return nil, fake.failMailFolders
}

func (fake *fakeRootService) ReadMailUsage(ctx context.Context, fields rootapi.DomainFields) (rootapi.MailUsage, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return rootapi.MailUsage{Bytes: fake.mailUsage}, fake.failMailUsage
}

// ftpRootService is the root service as the FTP accounts reach it: milestone 3's operations of
// the stand-in, and the home folders for the welcome message.
type ftpRootService struct {
	*fakeRootService
	*fakeHome
}

func (fake *fakeRootService) noteDown(request string) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, request)
}

// forgetRequests forgets what the root service was asked, for a test that looks at what it is
// asked after its setup only.
func (fake *fakeRootService) forgetRequests() {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = nil
}

// requests returns what the root service was asked since the panel started, as one text.
func (fake *fakeRootService) requests() string {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return strings.Join(fake.asked, ", ")
}

// addressesInTestDNS stands in for DNS: it knows a few names and has no address for any other.
// alice.example.org points at alice's address, its www. name does not; web-01.example.net points
// at the server's first address.
func addressesInTestDNS(ctx context.Context, name string) ([]netip.Addr, error) {
	known := map[string]string{"here.example.net": fourthIP, "elsewhere.example.net": "192.0.2.8", "alice.example.org": fourthIP, "web-01.example.net": serverIP}
	address, isKnown := known[name]
	if !isKnown {
		return nil, errors.New("no such host")
	}
	return []netip.Addr{netip.MustParseAddr(address)}, nil
}

// testPanel is the whole panel on a database file of its own, as panel-web wires it.
type testPanel struct {
	t             *testing.T
	database      *sql.DB
	handler       http.Handler
	store         *accounts.Store
	service       *accounts.Service
	messages      *messages.Service
	sessions      *signin.Sessions
	settings      *settings.Store
	activity      *activity.Log
	tokens        *apitokens.Service
	notifications *notify.Service
	ips           *ips.Service
	sites         *sites.Service
	// webhooks is where the panel's webhooks go: nowhere, until a test gives it a receiver.
	webhooks     *testWebhooks
	certificates *fakeCertificates
	rootService  *fakeRootService
	deployments  *deployments.Service
	backups      *backups.Service
	// backupRoot stands in for the root service's long jobs.
	backupRoot *fakeBackupRoot
	// backupDiskBytes is the disk space the last count found for every account.
	backupDiskBytes *atomic.Int64
	serverBackups   *serverbackups.Service
	// home stands in for the root service's home operations, which the file manager asks.
	home          *fakeHome
	setupCodePath string
	// siteLogs is where the panel reads the logs of the sites, and perlFolder the one library
	// folder its Perl has; a test puts into them what it wants shown.
	siteLogs   sitelogs.Folder
	perlFolder string
	// servicesRoot stands in for the root service's service operations.
	servicesRoot *fakeServicesRoot
	firewall     *firewall.Service
	// firewallRoot stands in for the root service's firewall operations.
	firewallRoot *fakeFirewallRoot
	// sshRoot stands in for the root service's SSH operations.
	sshRoot *fakeSSHRoot
	// updatesRoot stands in for the root service's update operations, and runFiles for /run.
	updatesRoot *fakeUpdatesRoot
	runFiles    fstest.MapFS
	osUpdates   *osupdates.Service
	// logRoot stands in for the root service's read of the server's logs.
	logRoot *fakeLogRoot
	// usageRoot stands in for the root service's usage operations.
	usageRoot *fakeUsageRoot
	// panelRoot stands in for the root service's operations of Panel updates.
	panelRoot    *fakePanelRoot
	panelUpdates *panelupdate.Service
	// processesRoot stands in for the root service's read and stop of processes.
	processesRoot *fakeProcessesRoot
	// mailQueueRoot stands in for the root service's queue of mail and its two actions.
	mailQueueRoot *fakeMailQueueRoot
	// monitoredMachine is the machine's files the monitoring reads; a test puts into it what it
	// wants read.
	monitoredMachine fstest.MapFS
	checks           *checks.Service
	alerts           *alerts.Service
	// serverCertificates keeps the certificates' rows and runs their jobs.
	serverCertificates *certificates.Service
}

func newTestPanel(t *testing.T) *testPanel {
	t.Helper()
	return newTestPanelIn(t, t.TempDir())
}

const databaseFile = "panel.db"

// panelHostname is the hostname of every test panel: the name httptest.NewRequest asks for.
const panelHostname = "example.com"

// newTestPanelIn starts a panel in a folder, on the database file that is there or on a new one.
func newTestPanelIn(t *testing.T, folder string) *testPanel {
	t.Helper()
	return newTestPanelNamed(t, folder, panelHostname)
}

// newTestPanelNamed starts a panel whose hostname was set on the server, or one without a
// hostname when the name is empty.
func newTestPanelNamed(t *testing.T, folder, hostname string) *testPanel {
	t.Helper()
	return startTestPanel(t, folder, hostname, time.Now)
}

// startTestPanel starts a panel that reads the time from the clock given. It holds no release key.
func startTestPanel(t *testing.T, folder, hostname string, now func() time.Time) *testPanel {
	t.Helper()
	return startTestPanelWithReleases(t, folder, hostname, now, releasesource.Source{Address: "https://127.0.0.1:1"}, nil)
}

// startTestPanelWithReleases starts a panel that takes its releases from the source, through the
// client.
func startTestPanelWithReleases(t *testing.T, folder, hostname string, now func() time.Time, source releasesource.Source, client *http.Client) *testPanel {
	t.Helper()
	ctx := context.Background()
	database, err := accounts.OpenDatabase(filepath.Join(folder, databaseFile))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store, err := accounts.NewStore(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	rootService := &fakeRootService{databaseSizes: map[string]rootapi.DatabaseSize{}}
	service := accounts.NewService(store, rootService, rootapi.ValidUsername, now)
	tableStatements := []string{
		accounts.Schema, signin.Schema, settings.Schema, messages.Schema, welcome.Schema,
		activity.Schema, apitokens.Schema, notify.Schema,
	}
	if err := accounts.UpgradeSchema(ctx, database, tableStatements...); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, ips.Schema, sites.Schema, activity.StepsSchema, dns.Schema, ftp.Schema, databases.Schema, mail.Schema, lostpassword.Schema, sites.CertificateSchema, certificates.Schema, cronjobs.Schema, gitservers.Schema, deployments.Schema, apitokens.DeploySchema, backups.Schema, backups.DatabaseBackupsSchema, serverbackups.Schema, services.Schema, firewall.Schema, sshkeys.Schema, usage.Schema, panelupdate.Schema, figures.Schema, services.UptimeSchema, settings.MonitoringSinceStep, firewall.MonitoringSchema, mail.SignInSchema, checks.Schema, alerts.Schema, alerts.SeedStatement(testProcessors)); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	hasDomains := func(ctx context.Context) (bool, error) { return sites.AnyExists(ctx, database) }
	nameServers := func(ctx context.Context) (map[string]string, error) { return dns.NamesByAddress(ctx, database) }
	addresses := ips.New(database, store, rootService, carriedByTheServer, hasDomains, nameServers)
	domains := sites.New(database, store, addresses, settingsStore, rootService, addressesInTestDNS, now)
	zones := dns.New(database, store, addresses, settingsStore, domains, rootService, now)
	domains.UseZones(zones)
	home := &fakeHome{folders: map[string][]rootapi.Entry{}}
	ftpAccounts := ftp.New(database, store, domains, addresses, settingsStore, ftpRootService{rootService, home})
	domains.UseFTP(ftpAccounts)
	databaseService := databases.New(database, store, domains, rootService, now)
	mailService := mail.New(database, store, domains, addresses, zones, settingsStore, rootService, now)
	domains.UseMail(mailService)
	zones.CallToFollowRecords(mailService.RecordsChanged)
	cronJobs := cronjobs.New(database, store, rootService, now)
	sshRoot := newFakeSSHRoot()
	sshKeys := sshkeys.New(database, store, sshRoot, settingsStore, now)
	gitServers := gitservers.New(database, rootService, now)
	deploymentService := deployments.New(database, store, rootService, gitServers, now)
	t.Cleanup(deploymentService.Wait)
	backupRoot := &fakeBackupRoot{}
	backupService := backups.New(database, store, settingsStore, backupRoot, noBackupRows{databases: databaseService}, now)
	t.Cleanup(backupService.Wait)
	backupDiskBytes := new(atomic.Int64)
	backupService.CallToReadDiskSpace(func(context.Context, string) (int64, error) { return backupDiskBytes.Load(), nil })
	serverBackups := serverbackups.New(database, store, settingsStore, rootService, backupService, now)
	t.Cleanup(serverBackups.Wait)
	service.CallToCheckDelete(databaseService.CheckRemovable)
	service.CallBeforeDelete(func(ctx context.Context, username string) error {
		if err := cronJobs.RemoveCrontabOf(ctx, username); err != nil {
			return err
		}
		if err := ftpAccounts.RemoveAllOf(ctx, username); err != nil {
			return err
		}
		if err := domains.RemoveSitesOf(ctx, username); err != nil {
			return err
		}
		if err := addresses.Release(ctx, username); err != nil {
			return err
		}
		if err := databaseService.RemoveAllOf(ctx, username); err != nil {
			return err
		}
		return sshKeys.RemoveKeysOf(ctx, username)
	})
	service.CallAfterChange(func(ctx context.Context, username string) error {
		return errors.Join(
			domains.WriteSitesOf(ctx, username), ftpAccounts.FollowAccount(ctx, username), databaseService.FollowAccount(ctx, username),
			mailService.FollowAccount(ctx, username), cronJobs.FollowAccount(ctx, username), sshKeys.FollowAccount(ctx, username),
			ftpAccounts.EndProcessesOf(ctx, username),
		)
	})
	if hostname != "" {
		if err := settingsStore.SetHostname(ctx, hostname); err != nil {
			t.Fatal(err)
		}
	}
	sessions := signin.NewSessions(database, store, settingsStore, now)
	setupCodePath := filepath.Join(folder, "setup-code")
	firstRun := signin.NewFirstRun(store, service, setupCodePath)
	if _, err := firstRun.Start(ctx); err != nil {
		t.Fatal(err)
	}
	messageSystem := messages.New(database, store, now)
	messageSystem.CallToMailCopies(mailService.Send, func() (string, string) {
		hostname := settingsStore.Current().Text(settings.Hostname)
		return hostname, "https://" + hostname + ":2222"
	})
	activityLog := activity.New(database, now)
	tokens := apitokens.New(database, store, now)
	webhooks := &testWebhooks{}
	notifications := notify.New(database, settingsStore, notify.NewSender(webhooks))
	notifications.CallToMail(mailService.Send)
	runUntilTheTestEnds(t, notifications)
	lostPasswords := lostpassword.New(database, store, settingsStore, service.ResetPassword, mailService.Send, now)
	runUntilTheTestEnds(t, lostPasswords)
	selfSigned := &fakeCertificates{}
	siteLogs := sitelogs.Folder{Path: filepath.Join(folder, "site-logs"), Zone: serverZone}
	perlFolder := filepath.Join(folder, "perl5")
	servicesRoot := newFakeServicesRoot()
	isTellingAdmins := func() bool { return settingsStore.Current().IsOn(settings.NotifyAdminsOfDownService) }
	serverServices := services.New(database, servicesRoot, services.Machine{Files: testMachine, Processors: testProcessors}, isTellingAdmins, messageSystem.SendFromServerToAdmins, now)
	firewallRoot := &fakeFirewallRoot{sshPorts: []int{22}}
	serverFirewall := firewall.New(database, firewallRoot, settingsStore, testPanelPort, addressesOfTheServer, sessions.ForgetAddress, isUsernameOf(store), now)
	updatesRoot := newFakeUpdatesRoot()
	runFiles := fstest.MapFS{}
	osUpdates := osupdates.New(updatesRoot, runFiles, now)
	t.Cleanup(osUpdates.Wait)
	logRoot := &fakeLogRoot{}
	usageRoot := &fakeUsageRoot{}
	usageCount := usage.New(database, store, usageRoot, usage.Reach{
		NameOwners:       func(context.Context) (map[string]usage.Owner, error) { return nil, nil },
		DatabaseBytes:    databaseService.BytesOf,
		NetworkInterface: func(context.Context) (string, error) { return testInterface, nil },
		Machine:          fstest.MapFS{},
		SetSuspended:     service.SetSuspendedByPanel,
		SendMessage:      messageSystem.SendFromServer,
		TellAdmins:       messageSystem.SendFromServerToAdmins,
		SendMail:         func(context.Context, string, string, string) error { return nil },
		IsSuspendingResellers: func() bool {
			return settingsStore.Current().IsOn(settings.SuspendResellerOverBandwidth)
		},
		IsOverselling: func() bool { return settingsStore.Current().IsOn(settings.Overselling) },
		PartitionWarning: func() (int, time.Duration) {
			return settingsStore.Current().Number(settings.PartitionWarningPercent), time.Hour
		},
	}, now)
	service.CallOnSuspensionByPerson(usageCount.NoteSuspensionByPerson)
	service.CallToCheckHandingOut(usageCount.CheckHandingOut)
	processesRoot := &fakeProcessesRoot{}
	serverProcesses := processes.New(processesRoot, serverServices.Uptime, now)
	welcomes := welcome.NewStore(database)
	monitoredMachine := fstest.MapFS{}
	mailQueueRoot := &fakeMailQueueRoot{}
	serverMail := mailqueue.New(mailQueueRoot, mailqueue.Reach{
		Senders:     func(context.Context) (map[string]string, error) { return nil, nil },
		SendMessage: messageSystem.SendFromServer,
	})
	serverFigures := figures.New(database, figures.Reach{
		Machine:           monitoredMachine,
		InterfaceCounters: func(context.Context) (figures.Counters, bool, error) { return figures.Counters{}, false, nil },
		Processors:        testProcessors,
		After:             time.After,
		LookAtProcesses:   serverProcesses.LookAt,
		VisitLogs:         func(context.Context) ([]figures.VisitLog, error) { return nil, nil },
		WebWorkers: func(context.Context) (logparse.WebWorkers, error) {
			return logparse.WebWorkers{}, errors.New("the test panel's web server has no status page")
		},
		ReadDatabaseStatus: databaseService.ReadServerFigures,
	}, now)
	siteChecks := checks.New(database, testCheckReach(domains), now)
	t.Cleanup(siteChecks.Wait)
	// The pages read alerts and rules; a test puts alerts in as the look would have opened them.
	serverAlerts := alerts.New(database, alerts.Reach{}, now)
	serverCertificates := certificates.New(database, rootService, settingsStore, domains, now, func() error { return nil })
	panelRoot := &fakePanelRoot{rootVersion: testPanelVersion}
	panelUpdates := panelupdate.New(database, panelRoot, activityLog, panelupdate.Reach{
		Source:      source,
		Client:      client,
		Own:         releaserules.Build{Version: testPanelVersion, Built: 1000, Deploy: 1},
		Folder:      filepath.Join(folder, "update"),
		Channel:     func() string { return settingsStore.Current().Text(settings.ReleaseChannel) },
		IsAutomatic: func() bool { return settingsStore.Current().IsOn(settings.UpdatePanelAutomatically) },
		TellAdmins:  messageSystem.SendFromServerToAdmins,
	}, now)
	t.Cleanup(panelUpdates.Wait)
	handler := NewHandler(Parts{
		Accounts:      service,
		Sessions:      sessions,
		Settings:      settingsStore,
		Messages:      messageSystem,
		Welcome:       welcomes,
		Activity:      activityLog,
		Notifications: notifications,
		IPs:           addresses,
		Sites:         domains,
		DNS:           zones,
		Files:         files.New(home),
		FTP:           ftpAccounts,
		Databases:     databaseService,
		Mail:          mailService,
		CronJobs:      cronJobs,
		GitServers:    gitServers,
		Deployments:   deploymentService,
		Backups:       backupService,
		ServerBackups: serverBackups,
		SiteLogs:      siteLogs,
		PerlModules:   perlmodules.New([]string{perlFolder}, now),
		Services:      serverServices,
		Firewall:      serverFirewall,
		SSHKeys:       sshKeys,
		OSUpdates:     osUpdates,
		ServerLogs:    serverlogs.New(logRoot),
		PanelUpdates:  panelUpdates,
		Usage:         usageCount,
		Figures:       serverFigures,
		Processes:     serverProcesses,
		MailQueue:     serverMail,
		Checks:        siteChecks,
		Alerts:        serverAlerts,
		API: api.NewHandler(api.Parts{
			Accounts: service, Tokens: tokens, Sessions: sessions, FirstRun: firstRun, LostPassword: lostPasswords,
			Settings: settingsStore, Notifications: notifications, Activity: activityLog, Sites: domains, IPs: addresses, DNS: zones, Usage: usageCount,
			Deployments: deploymentService, IsOverDiskLimit: usageCount.IsOverDiskLimit, SetupCodePath: setupCodePath, Now: now,
			Welcome: welcomes, Messages: messageSystem, Mail: mailService,
		}),
		KeepCertificate: selfSigned.keepSelfSigned,
		Certificates:    serverCertificates,
		Now:             now,
	})
	return &testPanel{
		t:                t,
		database:         database,
		handler:          handler,
		store:            store,
		service:          service,
		messages:         messageSystem,
		sessions:         sessions,
		settings:         settingsStore,
		activity:         activityLog,
		tokens:           tokens,
		notifications:    notifications,
		ips:              addresses,
		sites:            domains,
		webhooks:         webhooks,
		certificates:     selfSigned,
		rootService:      rootService,
		deployments:      deploymentService,
		backups:          backupService,
		backupRoot:       backupRoot,
		backupDiskBytes:  backupDiskBytes,
		serverBackups:    serverBackups,
		home:             home,
		setupCodePath:    setupCodePath,
		siteLogs:         siteLogs,
		perlFolder:       perlFolder,
		servicesRoot:     servicesRoot,
		firewall:         serverFirewall,
		firewallRoot:     firewallRoot,
		sshRoot:          sshRoot,
		updatesRoot:      updatesRoot,
		runFiles:         runFiles,
		osUpdates:        osUpdates,
		logRoot:          logRoot,
		usageRoot:        usageRoot,
		panelRoot:        panelRoot,
		panelUpdates:     panelUpdates,
		processesRoot:    processesRoot,
		mailQueueRoot:    mailQueueRoot,
		monitoredMachine: monitoredMachine,
		checks:           siteChecks,
		alerts:           serverAlerts,

		serverCertificates: serverCertificates,
	}
}

// serverZone is the time zone the web server of every test panel writes its error log in.
var serverZone = time.FixedZone("CET", 3600)

// The addresses the server of every test panel carries, each with the netmask 255.255.255.0.
const (
	serverIP     = "203.0.113.10"
	secondIP     = "203.0.113.11"
	thirdIP      = "203.0.113.12"
	fourthIP     = "203.0.113.13"
	netmaskOfIPs = "255.255.255.0"
)

// carriedByTheServer stands in for net.InterfaceAddrs.
func carriedByTheServer() ([]net.Addr, error) {
	var carried []net.Addr
	for _, address := range []string{serverIP, secondIP, thirdIP, fourthIP} {
		carried = append(carried, &net.IPNet{IP: net.ParseIP(address), Mask: net.CIDRMask(24, 32)})
	}
	return carried, nil
}

// putAddress writes an address into the IP manager as it stands, with the accounts whose
// address it is. The root service is not asked, so a test can tell what its own request asked.
func (panel *testPanel) putAddress(address string, status ips.Status, reseller string, usedBy ...string) {
	panel.t.Helper()
	const statement = "INSERT INTO ips (address, netmask, status, reseller) VALUES (?, ?, ?, NULLIF(?, ''))"
	if _, err := panel.database.Exec(statement, address, netmaskOfIPs, string(status), reseller); err != nil {
		panel.t.Fatal(err)
	}
	for _, username := range usedBy {
		if _, err := panel.database.Exec("INSERT INTO account_ips (username, address) VALUES (?, ?)", username, address); err != nil {
			panel.t.Fatal(err)
		}
	}
}

// addressList is the IP manager's list as a text to compare: "203.0.113.10 server; 203.0.113.12
// free of hostco used by alice".
func (panel *testPanel) addressList() string {
	panel.t.Helper()
	all, err := panel.ips.All(context.Background(), panel.account("boss"))
	if err != nil {
		panel.t.Fatal(err)
	}
	var lines []string
	for _, address := range all {
		line := address.Address + " " + string(address.Status)
		if address.Reseller != "" {
			line += " of " + address.Reseller
		}
		if len(address.Accounts) > 0 {
			line += " used by " + strings.Join(address.Accounts, " ")
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "; ")
}

// fakeCertificates stands in for the panel's certificates: it writes down for which names the
// self-signed one was to be kept.
type fakeCertificates struct {
	lock     sync.Mutex
	keptFor  [][]string
	failWith error
}

func (fake *fakeCertificates) keepSelfSigned(hostnames []string) error {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.keptFor = append(fake.keptFor, hostnames)
	return fake.failWith
}

// testWebhooks is the way out of the panel's webhook sender in a test. It leads nowhere until
// a test sets the transport to a receiver of its own.
type testWebhooks struct {
	lock      sync.Mutex
	transport http.RoundTripper
}

func (webhooks *testWebhooks) RoundTrip(request *http.Request) (*http.Response, error) {
	webhooks.lock.Lock()
	transport := webhooks.transport
	webhooks.lock.Unlock()
	if transport == nil {
		return nil, errors.New("this test has no receiver for webhooks")
	}
	return transport.RoundTrip(request)
}

func (webhooks *testWebhooks) goTo(transport http.RoundTripper) {
	webhooks.lock.Lock()
	defer webhooks.lock.Unlock()
	webhooks.transport = transport
}

// runUntilTheTestEnds runs the goroutine of a part that sends later, the notifications of
// sign-ins or the links of lost passwords, as panel-web does, and ends it with the test.
func runUntilTheTestEnds(t *testing.T, runner interface{ Run(ctx context.Context) }) {
	ctx, stop := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		runner.Run(ctx)
	}()
	t.Cleanup(func() {
		stop()
		<-finished
	})
}

// passwordOf is the password every test account gets.
func passwordOf(username string) string {
	return "the password of " + username
}

func newAccount(username, packageName string) accounts.NewAccount {
	return accounts.NewAccount{
		Username:    username,
		Email:       username + "@example.com",
		Password:    passwordOf(username),
		PackageName: packageName,
	}
}

// The accounts most tests use: the admin boss, its reseller hostco and that reseller's user alice.
const (
	resellerPackage = "Reseller_500"
	userPackage     = "Standard"
)

func (panel *testPanel) addBoss() accounts.Account {
	panel.t.Helper()
	boss, err := panel.service.CreateFirstAdmin(context.Background(), newAccount("boss", ""))
	if err != nil {
		panel.t.Fatal(err)
	}
	return boss
}

func (panel *testPanel) addHostco(boss accounts.Account) accounts.Account {
	panel.t.Helper()
	ctx := context.Background()
	// With "Share server IP", so that every user hostco creates can answer on the server's address.
	limits := accounts.LimitsForm{DiskSpaceMB: "100000", NameServers: string(accounts.NameServersNone), ShareServerIP: true}
	if _, err := panel.service.AddPackage(ctx, boss, accounts.KindReseller, accounts.PackageForm{Name: resellerPackage, Limits: limits}); err != nil {
		panel.t.Fatal(err)
	}
	hostco, err := panel.service.CreateReseller(ctx, boss, newAccount("hostco", resellerPackage))
	if err != nil {
		panel.t.Fatal(err)
	}
	return hostco
}

func (panel *testPanel) addAlice(hostco accounts.Account) accounts.Account {
	panel.t.Helper()
	ctx := context.Background()
	limits := accounts.LimitsForm{DiskSpaceMB: "5000", EmailAccounts: "25"}
	if _, err := panel.service.AddPackage(ctx, hostco, accounts.KindUser, accounts.PackageForm{Name: userPackage, Limits: limits}); err != nil {
		panel.t.Fatal(err)
	}
	alice, err := panel.service.CreateUser(ctx, hostco, newAccount("alice", userPackage))
	if err != nil {
		panel.t.Fatal(err)
	}
	return alice
}

// visitor is a browser: it keeps the cookies it was given and sends them with every request.
type visitor struct {
	panel *testPanel
	// cookie is the session cookie, nil while the visitor has none.
	cookie *http.Cookie
	// otherCookies holds the cookie of a sign-in that waits for its second step and the one the
	// device is known by, each by its name.
	otherCookies map[string]*http.Cookie
	// userAgent is the User-Agent header the visitor sends; empty: none.
	userAgent string
}

func (panel *testPanel) newVisitor() *visitor {
	return &visitor{panel: panel}
}

// visitorWithToken is someone who got hold of a copy of a session cookie.
func (panel *testPanel) visitorWithToken(token string) *visitor {
	return &visitor{panel: panel, cookie: &http.Cookie{Name: sessionCookieName, Value: token}}
}

func (visitor *visitor) get(path string) *httptest.ResponseRecorder {
	return visitor.send(httptest.NewRequest(http.MethodGet, path, nil))
}

func (visitor *visitor) post(path string, fields url.Values) *httptest.ResponseRecorder {
	return visitor.send(formRequest(path, fields))
}

func formRequest(path string, fields url.Values) *http.Request {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(fields.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return request
}

// send sends a request with the visitor's cookies and keeps the cookies the answer sets or clears.
func (visitor *visitor) send(request *http.Request) *httptest.ResponseRecorder {
	if visitor.cookie != nil {
		request.AddCookie(visitor.cookie)
	}
	for _, cookie := range visitor.otherCookies {
		request.AddCookie(cookie)
	}
	if visitor.userAgent != "" {
		request.Header.Set("User-Agent", visitor.userAgent)
	}
	answer := httptest.NewRecorder()
	visitor.panel.handler.ServeHTTP(answer, request)
	for _, cookie := range answer.Result().Cookies() {
		visitor.keep(cookie)
	}
	return answer
}

// keep does with a cookie of an answer what a browser does: it replaces the one of that name,
// or drops it when the answer clears it.
func (visitor *visitor) keep(cookie *http.Cookie) {
	isCleared := cookie.MaxAge < 0
	if cookie.Name == sessionCookieName {
		visitor.cookie = cookie
		if isCleared {
			visitor.cookie = nil
		}
		return
	}
	if isCleared {
		delete(visitor.otherCookies, cookie.Name)
		return
	}
	if visitor.otherCookies == nil {
		visitor.otherCookies = map[string]*http.Cookie{}
	}
	visitor.otherCookies[cookie.Name] = cookie
}

// signIn signs the visitor in through the form and fails the test when that is refused.
func (visitor *visitor) signIn(username string) {
	visitor.panel.t.Helper()
	answer := visitor.post("/sign-in", url.Values{"username": {username}, "password": {passwordOf(username)}})
	wantRedirect(visitor.panel.t, answer, "/")
	if visitor.cookie == nil {
		visitor.panel.t.Fatalf("signing in as %s set no session cookie", username)
	}
}

// signedInAs returns the account of the visitor's session, or "" when it has none that counts.
func (visitor *visitor) signedInAs() string {
	visitor.panel.t.Helper()
	if visitor.cookie == nil {
		return ""
	}
	session, err := visitor.panel.sessions.Session(context.Background(), visitor.cookie.Value, "192.0.2.1:1234")
	if errors.Is(err, signin.ErrNotSignedIn) {
		return ""
	}
	if err != nil {
		visitor.panel.t.Fatal(err)
	}
	return session.Account.Username
}

func wantStatus(t *testing.T, answer *httptest.ResponseRecorder, status int) {
	t.Helper()
	if answer.Code != status {
		t.Fatalf("status %d, want %d; the answer was:\n%s", answer.Code, status, answer.Body)
	}
}

func wantRedirect(t *testing.T, answer *httptest.ResponseRecorder, path string) {
	t.Helper()
	if answer.Code != http.StatusSeeOther || answer.Header().Get("Location") != path {
		t.Fatalf("status %d to %q, want a redirect to %q; the answer was:\n%s", answer.Code, answer.Header().Get("Location"), path, answer.Body)
	}
}

func firstRunFields(setupCode string) url.Values {
	return url.Values{
		"username":        {"boss"},
		"email":           {"boss@example.com"},
		"password":        {passwordOf("boss")},
		"password_repeat": {passwordOf("boss")},
		"setup_code":      {setupCode},
	}
}

func (panel *testPanel) setupCode() string {
	panel.t.Helper()
	content, err := os.ReadFile(panel.setupCodePath)
	if err != nil {
		panel.t.Fatal(err)
	}
	return strings.TrimSpace(string(content))
}

// canSignIn says whether the account exists and still has the password the tests gave it.
// It asks from an address of its own, so its failures do not count against a visitor.
func (panel *testPanel) canSignIn(username string) bool {
	panel.t.Helper()
	_, _, err := panel.sessions.SignIn(context.Background(), username, passwordOf(username), false, signin.Browser{RemoteAddr: "198.51.100.1:1000"})
	if err != nil && !errors.Is(err, signin.ErrWrongNameOrPassword) {
		panel.t.Fatal(err)
	}
	return err == nil
}

func TestFirstRun(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	visitor := panel.newVisitor()

	wantRedirect(t, visitor.get("/"), "/first-run")
	wantRedirect(t, visitor.get("/admin"), "/first-run")
	form := visitor.get("/first-run")
	wantStatus(t, form, http.StatusOK)
	wantAll(t, form.Body.String(), `action="/first-run"`, panel.setupCodePath)

	wrongCode := visitor.post("/first-run", firstRunFields("not the code"))
	wantStatus(t, wrongCode, statusRefusedForm)
	wantAll(t, wrongCode.Body.String(), "This is not the setup code", `value="boss"`)
	wantNone(t, wrongCode.Body.String(), passwordOf("boss"))

	noCode := visitor.post("/first-run", firstRunFields(""))
	wantStatus(t, noCode, statusRefusedForm)

	otherRepeat := firstRunFields(panel.setupCode())
	otherRepeat.Set("password_repeat", "another long password")
	notTheSame := visitor.post("/first-run", otherRepeat)
	wantStatus(t, notTheSame, statusRefusedForm)
	wantAll(t, notTheSame.Body.String(), "The two passwords are not the same.")

	shortPassword := firstRunFields(panel.setupCode())
	shortPassword.Set("password", "short")
	shortPassword.Set("password_repeat", "short")
	wantStatus(t, visitor.post("/first-run", shortPassword), statusRefusedForm)

	if panel.canSignIn("boss") {
		t.Fatal("a refused first-run form created the account")
	}
	wantStatus(t, visitor.get("/first-run"), http.StatusOK)

	wantRedirect(t, visitor.post("/first-run", firstRunFields(panel.setupCode())), "/sign-in")
	if _, err := os.Stat(panel.setupCodePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the setup-code file is still there: %v", err)
	}

	wantStatus(t, visitor.get("/first-run"), http.StatusNotFound)
	wantStatus(t, visitor.post("/first-run", firstRunFields("anything")), http.StatusNotFound)
	wantRedirect(t, visitor.get("/"), "/sign-in")

	visitor.signIn("boss")
	wantRedirect(t, visitor.get("/"), "/admin")
	wantStatus(t, visitor.get("/first-run"), http.StatusNotFound)
}

// The panel's own checks cannot know every name the system has; the root service's refusal is
// shown next to the username field and leaves first run open.
func TestFirstRunWithANameTheSystemHas(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.rootService.nameTheSystemHas = "boss"
	visitor := panel.newVisitor()

	answer := visitor.post("/first-run", firstRunFields(panel.setupCode()))
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(),
		`id="field-username-help"`,
		"The server cannot take this username: the system already has a user of that name.")
	wantStatus(t, visitor.get("/first-run"), http.StatusOK)
}

func TestSignInAndSignOut(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()

	form := visitor.get("/sign-in")
	wantStatus(t, form, http.StatusOK)
	wantAll(t, form.Body.String(), `action="/sign-in"`, `name="username"`, `name="password"`)

	wrongPassword := visitor.post("/sign-in", url.Values{"username": {"boss"}, "password": {"not the password"}})
	wantStatus(t, wrongPassword, statusRefusedForm)
	wantAll(t, wrongPassword.Body.String(), "Wrong username or password.")
	unknownName := visitor.post("/sign-in", url.Values{"username": {"nobody"}, "password": {"not the password"}})
	wantStatus(t, unknownName, statusRefusedForm)
	sameButForTheName := strings.ReplaceAll(unknownName.Body.String(), "nobody", "boss")
	if sameButForTheName != wrongPassword.Body.String() {
		t.Error("a wrong password and an unknown name are answered differently")
	}
	if visitor.cookie != nil {
		t.Fatal("a refused sign-in set a session cookie")
	}

	visitor.signIn("boss")
	if visitor.signedInAs() != "boss" {
		t.Fatal("the cookie of the sign-in is not a session of boss")
	}
	wantRedirect(t, visitor.get("/"), "/admin")

	token := visitor.cookie.Value
	wantRedirect(t, visitor.post("/sign-out", nil), "/signed-out")
	if visitor.cookie != nil {
		t.Error("signing out left the cookie in the browser")
	}
	wantStatus(t, visitor.get("/signed-out"), http.StatusOK)

	// The cookie is gone from this browser, but a copy of it must be worthless as well.
	wantRedirect(t, panel.visitorWithToken(token).get("/admin"), "/sign-in")
	wantRedirect(t, visitor.post("/sign-out", nil), "/sign-in")
}

func TestSessionCookie(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()

	first := panel.newVisitor()
	first.signIn("boss")
	cookie := first.cookie
	if cookie.Name != "__Host-panel_session" {
		t.Errorf("the cookie is named %q, want __Host-panel_session", cookie.Name)
	}
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Errorf("the cookie is %q, want Secure, HttpOnly, SameSite=Lax and Path=/", cookie.String())
	}
	if cookie.Domain != "" || cookie.MaxAge != 0 || !cookie.Expires.IsZero() {
		t.Errorf("the cookie is %q, want one without a domain or an end date", cookie.String())
	}
	if len(cookie.Value) != 64 {
		t.Errorf("the token has %d characters, want the 64 of 32 random bytes", len(cookie.Value))
	}

	second := panel.newVisitor()
	second.signIn("boss")
	if second.cookie.Value == cookie.Value {
		t.Error("two sign-ins got the same token")
	}
	first.signIn("boss")
	if first.cookie.Value == cookie.Value {
		t.Error("signing in again kept the old token")
	}
}

func TestCrossSitePostIsRefused(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	visitor.signIn("boss")

	fromAnotherSite := []http.Header{
		{"Sec-Fetch-Site": {"cross-site"}},
		{"Sec-Fetch-Site": {"same-site"}},
		{"Origin": {"https://evil.example"}},
		{"Origin": {"null"}},
		{"Origin": {""}},
		{"Origin": {"http://example.com"}},
		{"Origin": {"https://example.com:2222"}},
		{"Origin": {"https://example.com.evil.example"}},
		{"Origin": {"https://example.com/"}},
		{"Origin": {"https://EXAMPLE.com"}},
		{"Origin": {"https://example.com", "https://evil.example"}},
		{"Referer": {"http://evil.example/page"}},
		{"Referer": {"https://example.com.evil.example/"}},
		{"Referer": {"https://example.com@evil.example/"}},
		{"Referer": {"https://example.com:2222/admin"}},
		{"Referer": {"http://example.com/admin"}},
		{"Referer": {"https://example.com"}},
		{"Referer": {""}},
		{"Referer": {"::not an address"}},
		{"Origin": {"https://example.com"}, "Referer": {"https://evil.example/"}},
		// A browser cannot send this pair; the header that names another site decides.
		{"Sec-Fetch-Site": {"same-origin"}, "Origin": {"https://evil.example"}},
	}
	for _, headers := range fromAnotherSite {
		request := formRequest("/sign-out", nil)
		for name, values := range headers {
			request.Header[name] = values
		}
		wantStatus(t, visitor.send(request), http.StatusForbidden)
		if visitor.signedInAs() != "boss" {
			t.Fatalf("a POST with the headers %v signed boss out", headers)
		}
	}

	credentials := url.Values{"username": {"boss"}, "password": {passwordOf("boss")}}
	stranger := panel.newVisitor()
	request := formRequest("/sign-in", credentials)
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	wantStatus(t, stranger.send(request), http.StatusForbidden)
	if stranger.cookie != nil {
		t.Error("a cross-site sign-in got a session")
	}

	// What a browser sends with a form of the panel itself.
	request = formRequest("/sign-out", nil)
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	request.Header.Set("Origin", "https://"+request.Host)
	request.Header.Set("Referer", "https://"+request.Host+"/admin")
	wantRedirect(t, visitor.send(request), "/signed-out")
}

func TestGetToAPostOnlyRouteChangesNothing(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	visitor.signIn("boss")
	newPassword := "another long password"

	newPasswordFields := url.Values{"password": {newPassword}, "repeat_password": {newPassword}}
	currentPasswordField := url.Values{"current_password": {passwordOf("boss")}}
	everyField := url.Values{"password": {newPassword}, "repeat_password": {newPassword}, "current_password": {passwordOf("boss")}}

	wantStatus(t, visitor.get("/sign-out"), http.StatusMethodNotAllowed)
	wantStatus(t, visitor.get("/user/password?"+everyField.Encode()), http.StatusOK)
	if visitor.signedInAs() != "boss" {
		t.Fatal("a GET ended the session")
	}

	// A field in the address of a POST is not a form field either: the request is refused whole.
	wantStatus(t, visitor.post("/user/password?"+currentPasswordField.Encode(), newPasswordFields), http.StatusBadRequest)
	wantStatus(t, visitor.post("/user/password?"+newPasswordFields.Encode(), currentPasswordField), http.StatusBadRequest)
	if visitor.signedInAs() != "boss" {
		t.Fatal("a POST with fields in its address changed the password")
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete, http.MethodPatch} {
		wantStatus(t, visitor.send(httptest.NewRequest(method, "/sign-out", nil)), http.StatusMethodNotAllowed)
	}
	if visitor.signedInAs() != "boss" {
		t.Fatal("another method than POST ended the session")
	}
}

func TestBodyOverTheCapIsRefused(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	// The 64 KiB of the rule, written out so that a change of the cap fails here.
	const largestBody = 64 << 10
	credentials := url.Values{"username": {"boss"}, "password": {passwordOf("boss")}}
	// padded returns the right credentials in a body of exactly this many bytes.
	padded := func(bytes int) url.Values {
		fields := url.Values{"username": credentials["username"], "password": credentials["password"], "padding": {""}}
		fields.Set("padding", strings.Repeat("x", bytes-len(fields.Encode())))
		return fields
	}

	tooLarge := panel.newVisitor()
	wantStatus(t, tooLarge.post("/sign-in", padded(largestBody+1)), http.StatusRequestEntityTooLarge)
	if tooLarge.cookie != nil {
		t.Error("a sign-in with a body over the cap got a session")
	}
	justFits := panel.newVisitor()
	wantRedirect(t, justFits.post("/sign-in", padded(largestBody)), "/")

	// A body that is not a form is not parsed, and is refused all the same.
	notAForm := httptest.NewRequest(http.MethodPost, "/sign-out", strings.NewReader(strings.Repeat("x", largestBody+1)))
	notAForm.Header.Set("Content-Type", "application/octet-stream")
	wantStatus(t, justFits.send(notAForm), http.StatusRequestEntityTooLarge)
	if justFits.signedInAs() != "boss" {
		t.Error("a sign-out with a body over the cap ended the session")
	}
}

func TestFormThatCannotBeReadIsRefused(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	visitor.signIn("boss")

	request := httptest.NewRequest(http.MethodPost, "/sign-out", strings.NewReader("ticked=alice&ticked=%zz"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wantStatus(t, visitor.send(request), http.StatusBadRequest)
	if visitor.signedInAs() != "boss" {
		t.Error("half a form was acted on")
	}
}

// A handler reads the first value of a field in the body, so a second username or one in the
// address would pass unchecked. Ticked rows are the one field that comes more than once.
func TestRequestThatSaysOneThingTwiceIsRefused(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	visitor.signIn("boss")

	tests := []struct {
		target string
		body   string
		want   int
	}{
		{"/sign-out", "username=boss&username=alice", http.StatusBadRequest},
		{"/sign-out?username=alice", "", http.StatusBadRequest},
		{"/admin/admins/suspend", "ticked=nobody1&ticked=nobody2", http.StatusForbidden},
	}
	for _, test := range tests {
		request := httptest.NewRequest(http.MethodPost, test.target, strings.NewReader(test.body))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		wantStatus(t, visitor.send(request), test.want)
	}
	if visitor.signedInAs() != "boss" {
		t.Error("a request that says one thing twice was acted on")
	}
}

// Every level's pages with every kind of session and with none.
func TestLevelPages(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	boss := panel.addBoss()
	hostco := panel.addHostco(boss)
	panel.addAlice(hostco)

	const noSession = ""
	tests := []struct {
		path  string
		allow []string
	}{
		{"/admin", []string{"boss"}},
		{"/reseller", []string{"boss", "hostco"}},
		{"/user", []string{"boss", "hostco", "alice"}},
		{"/user/password", []string{"boss", "hostco", "alice"}},
	}
	for _, username := range []string{noSession, "boss", "hostco", "alice"} {
		visitor := panel.newVisitor()
		if username != noSession {
			visitor.signIn(username)
		}
		for _, test := range tests {
			answer := visitor.get(test.path)
			switch {
			case username == noSession:
				wantRedirect(t, answer, "/sign-in")
			case contains(test.allow, username):
				wantStatus(t, answer, http.StatusOK)
			default:
				wantStatus(t, answer, http.StatusForbidden)
				wantNone(t, answer.Body.String(), "pf-v6-c-masthead", "/admin/", "/reseller/")
			}
		}
	}

	stranger := panel.newVisitor()
	wantRedirect(t, stranger.post("/user/password", nil), "/sign-in")
	wantRedirect(t, stranger.post("/sign-out", nil), "/sign-in")
	wantStatus(t, stranger.get("/no-such-page"), http.StatusNotFound)
	wantStatus(t, stranger.get("/admin/"), http.StatusNotFound)
	wantStatus(t, stranger.get("/sign-in"), http.StatusOK)
	wantStatus(t, stranger.get("/signed-out"), http.StatusOK)
	wantStatus(t, stranger.get("/static/panel.css"), http.StatusOK)
}

func contains(names []string, name string) bool {
	for _, candidate := range names {
		if candidate == name {
			return true
		}
	}
	return false
}

func TestHomePages(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	boss := panel.addBoss()
	hostco := panel.addHostco(boss)
	panel.addAlice(hostco)
	const adminLink, resellerLink, userLink = `href="/admin"`, `href="/reseller"`, `href="/user"`

	asBoss := panel.newVisitor()
	asBoss.signIn("boss")
	wantRedirect(t, asBoss.get("/"), "/admin")
	adminHome := asBoss.get("/admin").Body.String()
	wantAll(t, adminHome, adminLink, resellerLink, userLink, "Signed in as boss",
		`href="/admin/admins"`, `href="/admin/resellers/create"`, `href="/admin/resellers"`,
		`href="/admin/reseller-packages"`, `href="/admin/users"`, `href="/admin/passwords"`)
	wantInOrder(t, adminHome, tileFigure("Resellers", "1", "")...)
	wantInOrder(t, asBoss.get("/reseller").Body.String(), tileFigure("Domains", "0", "Unlimited")...)

	asHostco := panel.newVisitor()
	asHostco.signIn("hostco")
	wantRedirect(t, asHostco.get("/"), "/reseller")
	resellerHome := asHostco.get("/reseller").Body.String()
	wantAll(t, resellerHome, resellerLink, userLink, "Signed in as hostco · package "+resellerPackage,
		`href="/reseller/users/create"`, `href="/reseller/users"`, `href="/reseller/user-packages"`, `href="/reseller/passwords"`,
	)
	wantInOrder(t, resellerHome, tileFigure("Disk space", "0 MB", "97.6 GB")...)
	wantAll(t, resellerHome, ">All 1 user</a>", "Unlimited")
	wantNone(t, resellerHome, adminLink)

	asAlice := panel.newVisitor()
	asAlice.signIn("alice")
	wantRedirect(t, asAlice.get("/"), "/user")
	userHome := asAlice.get("/user").Body.String()
	wantAll(t, userHome, userLink, "Signed in as alice · package "+userPackage, `href="/user/password"`)
	wantInOrder(t, userHome, tileFigure("Disk space", "0 MB", "4.8 GB")...)
	wantInOrder(t, userHome, tileFigure("E-mail accounts", "0", "25")...)
	wantAll(t, userHome, "Domains 0 of Unlimited")
	wantNone(t, userHome, adminLink, resellerLink)
}

func TestChangeOwnPassword(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	boss := panel.addBoss()
	hostco := panel.addHostco(boss)
	panel.addAlice(hostco)
	const newPassword = "another long password"
	fields := func(current, password, repeat string) url.Values {
		return url.Values{"current_password": {current}, "password": {password}, "repeat_password": {repeat}}
	}

	visitor := panel.newVisitor()
	visitor.signIn("alice")
	elsewhere := panel.newVisitor()
	elsewhere.signIn("alice")
	form := visitor.get("/user/password")
	wantStatus(t, form, http.StatusOK)
	wantAll(t, form.Body.String(), `action="/user/password"`, `name="current_password"`, `name="password"`, `name="repeat_password"`)

	refused := []struct {
		name   string
		fields url.Values
		want   string
	}{
		{"a wrong current password", fields("not the password", newPassword, newPassword), "This is not your current password."},
		{"no current password", fields("", newPassword, newPassword), "This is not your current password."},
		{"a short new password", fields(passwordOf("alice"), "short", "short"), `id="field-password-help"`},
		{"another repeat", fields(passwordOf("alice"), newPassword, newPassword+"!"), "The two passwords are not the same."},
	}
	for _, test := range refused {
		answer := visitor.post("/user/password", test.fields)
		if answer.Code != statusRefusedForm || !strings.Contains(answer.Body.String(), test.want) {
			t.Errorf("%s: status %d, want %d with %q", test.name, answer.Code, statusRefusedForm, test.want)
		}
		wantNone(t, answer.Body.String(), newPassword)
	}
	if visitor.signedInAs() != "alice" || elsewhere.signedInAs() != "alice" {
		t.Fatal("a refused form ended a session")
	}
	if !panel.canSignIn("alice") {
		t.Fatal("a refused form changed the password")
	}

	oldToken := visitor.cookie.Value
	wantRedirect(t, visitor.post("/user/password", fields(passwordOf("alice"), newPassword, newPassword)), "/sign-in")
	if visitor.cookie != nil {
		t.Error("the cookie of the ended session was left in the browser")
	}
	wantRedirect(t, panel.visitorWithToken(oldToken).get("/user"), "/sign-in")
	wantRedirect(t, elsewhere.get("/user"), "/sign-in")

	wantStatus(t, visitor.post("/sign-in", url.Values{"username": {"alice"}, "password": {passwordOf("alice")}}), statusRefusedForm)
	wantRedirect(t, visitor.post("/sign-in", url.Values{"username": {"alice"}, "password": {newPassword}}), "/")
	wantStatus(t, visitor.get("/user"), http.StatusOK)
}

// A session stops working at the next request once its account, or the creator of a user, is suspended.
func TestSuspensionEndsTheSessionAtTheNextRequest(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	boss := panel.addBoss()
	hostco := panel.addHostco(boss)
	panel.addAlice(hostco)
	asHostco, asAlice := panel.newVisitor(), panel.newVisitor()
	asHostco.signIn("hostco")
	asAlice.signIn("alice")

	if err := panel.service.Suspend(context.Background(), boss, accounts.LevelAdmin, []string{"hostco"}); err != nil {
		t.Fatal(err)
	}
	wantRedirect(t, asHostco.get("/reseller"), "/sign-in")
	wantRedirect(t, asAlice.get("/user"), "/sign-in")
	for _, username := range []string{"hostco", "alice"} {
		refused := panel.newVisitor().post("/sign-in", url.Values{"username": {username}, "password": {passwordOf(username)}})
		wantStatus(t, refused, statusRefusedForm)
	}
}

func TestSignInBlockIgnoresForwardingHeaders(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	signIn := func(password, forwardedFor string) *httptest.ResponseRecorder {
		request := formRequest("/sign-in", url.Values{"username": {"boss"}, "password": {password}})
		request.Header.Set("X-Forwarded-For", forwardedFor)
		request.Header.Set("X-Real-IP", forwardedFor)
		request.Header.Set("Forwarded", "for="+forwardedFor)
		return visitor.send(request)
	}

	for attempt := range 10 {
		wantStatus(t, signIn("not the password", "203.0.113."+string(rune('0'+attempt))), statusRefusedForm)
	}
	blocked := signIn(passwordOf("boss"), "203.0.113.99")
	wantStatus(t, blocked, http.StatusTooManyRequests)
	wantAll(t, blocked.Body.String(), "Too many failed sign-ins")
	if visitor.cookie != nil {
		t.Error("a blocked address got a session")
	}

	// Another address is not held up by it.
	fromElsewhere := formRequest("/sign-in", url.Values{"username": {"boss"}, "password": {passwordOf("boss")}})
	fromElsewhere.RemoteAddr = "198.51.100.7:40000"
	wantRedirect(t, panel.newVisitor().send(fromElsewhere), "/")
}

// A failure of the panel itself is answered as one, without saying why, and never with the page.
func TestPagesFailWhenTheDatabaseIsGone(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	visitor.signIn("boss")
	panel.database.Close()

	credentials := url.Values{"username": {"boss"}, "password": {passwordOf("boss")}}
	answers := map[string]*httptest.ResponseRecorder{
		"GET /":           visitor.get("/"),
		"GET /admin":      visitor.get("/admin"),
		"GET /first-run":  visitor.get("/first-run"),
		"POST /first-run": visitor.post("/first-run", firstRunFields("anything")),
		"POST /sign-in":   visitor.post("/sign-in", credentials),
		"POST /sign-out":  visitor.post("/sign-out", nil),
	}
	for request, answer := range answers {
		if answer.Code != http.StatusInternalServerError {
			t.Errorf("%s: status %d, want 500", request, answer.Code)
		}
		wantAll(t, answer.Body.String(), "Something went wrong")
		wantNone(t, answer.Body.String(), "sql", "database is closed", "pf-v6-c-masthead")
	}
}

// isUsernameOf takes the usernames for the names of the test panel; the program also asks the FTP
// accounts and the mailboxes.
func isUsernameOf(store *accounts.Store) firewall.IsServerName {
	return func(ctx context.Context, name string) (bool, error) {
		_, found, err := store.Account(ctx, name)
		return found, err
	}
}
