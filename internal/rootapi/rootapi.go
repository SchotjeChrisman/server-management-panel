// Package rootapi is everything the web part can ask the root service to do.
// Both programs import it, so the two sides cannot disagree about an operation or about what a username is.
package rootapi

import (
	"encoding/json/jsontext"
	"time"
)

// SocketPath is where panel-root listens and panel-web connects.
const SocketPath = "/run/server-panel/root.sock"

// SiteLogsFolder is where the web server writes the logs of the sites, in a folder per domain
// that panel-root makes and panel-web reads.
const SiteLogsFolder = "/var/log/server-panel/sites"

// MaxRequestBytes bounds the one line of JSON a request is.
const MaxRequestBytes = 131072

// MaxAnswerBytes bounds the one line of JSON an answer is.
const MaxAnswerBytes = 131072

// AnswerWait is how long the web part waits for the answer to one request. Every program the root
// service starts is killed after 60 seconds, so an answer that has not come by then never will.
const AnswerWait = 90 * time.Second

// CertbotAnswerWait is how long the web part waits for the answer of an operation that starts
// certbot: the root service gives the run of certbot's unit 200 seconds.
const CertbotAnswerWait = 230 * time.Second

// AccountsGroup holds exactly the system users create_user made; delete_user touches no one else.
const AccountsGroup = "panel-accounts"

// WebUser is the only system user the root service takes requests from.
const WebUser = "panel"

type Operation string

const (
	CreateUser            Operation = "create_user"
	DeleteUser            Operation = "delete_user"
	MakeSiteFolders       Operation = "make_site_folders"
	RemoveSiteFolders     Operation = "remove_site_folders"
	MakeSubdomainFolder   Operation = "make_subdomain_folder"
	RemoveSubdomainFolder Operation = "remove_subdomain_folder"
	WritePHPPool          Operation = "write_php_pool"
	ReloadPHP             Operation = "reload_php"
	WriteSite             Operation = "write_site"
	RemoveSite            Operation = "remove_site"
	WriteDefaultSites     Operation = "write_default_sites"
	ReloadWebServer       Operation = "reload_web_server"
	SetDirectoryUser      Operation = "set_directory_user"
	RemoveDirectoryUsers  Operation = "remove_directory_users"
	ReadErrorPages        Operation = "read_error_pages"
	ReadErrorPage         Operation = "read_error_page"
	WriteErrorPage        Operation = "write_error_page"
	RemoveErrorPage       Operation = "remove_error_page"
	ListFolders           Operation = "list_folders"
	WriteLogRotation      Operation = "write_log_rotation"
	WriteZones            Operation = "write_zones"
	RemoveZones           Operation = "remove_zones"
	ReloadNameServer      Operation = "reload_name_server"

	// The FTP operations: the FTP account file, the FTP server's configuration and the end of
	// what a kept-out account runs.
	SetFTPAccount       Operation = "set_ftp_account"
	RemoveFTPAccounts   Operation = "remove_ftp_accounts"
	RemoveAllFTP        Operation = "remove_all_ftp"
	LockFTP             Operation = "lock_ftp"
	EndAccountProcesses Operation = "end_account_processes"
	WriteFTPServer      Operation = "write_ftp_server"

	// The home operations (homework.go): the work of the file manager in an account's home.
	ListFolder           Operation = "list_folder"
	ReadFile             Operation = "read_file"
	WriteFile            Operation = "write_file"
	MakeFolder           Operation = "make_folder"
	MakeFile             Operation = "make_file"
	RenameEntry          Operation = "rename_entry"
	DuplicateFile        Operation = "duplicate_file"
	CopyEntries          Operation = "copy_entries"
	MoveEntries          Operation = "move_entries"
	DeleteEntries        Operation = "delete_entries"
	SetPermission        Operation = "set_permission"
	RemoveEmptyFolder    Operation = "remove_empty_folder"
	MakeAnonymousFolders Operation = "make_anonymous_folders"

	// The database operations (databases.go): databases and their users in MariaDB. Each of
	// them that is not done answers with a code instead of a sentence.
	CreateDatabase      Operation = "create_database"
	CreateDatabaseUser  Operation = "create_database_user"
	SetDatabasePassword Operation = "set_database_password"
	RemoveDatabaseUsers Operation = "remove_database_users"
	RemoveDatabase      Operation = "remove_database"
	LockDatabaseUsers   Operation = "lock_database_users"
	ReadDatabases       Operation = "read_databases"
	// CheckDatabaseLeftovers changes nothing: an account's delete asks it before its first step.
	CheckDatabaseLeftovers Operation = "check_database_leftovers"

	// The mail operations (mail.go): the files Exim and Dovecot read. Each of them that is not
	// done answers with a code instead of a sentence, as the database operations do.
	WriteMailServer   Operation = "write_mail_server"
	WriteMailDomain   Operation = "write_mail_domain"
	SetMailText       Operation = "set_mail_text"
	SetMailPassword   Operation = "set_mail_password"
	LockMainMailbox   Operation = "lock_main_mailbox"
	RemoveMailFolders Operation = "remove_mail_folders"
	RemoveMailDomain  Operation = "remove_mail_domain"
	ReadMailUsage     Operation = "read_mail_usage"
	SendMail          Operation = "send_mail"

	// The certificate operations (certificates.go): the store of pairs and the copies the
	// services read. Each of them that is not done answers with a code instead of a sentence.
	KeepServerCertificate     Operation = "keep_server_certificate"
	MakeSelfSignedCertificate Operation = "make_self_signed_certificate"
	MakeCertificateRequest    Operation = "make_certificate_request"
	StoreCertificate          Operation = "store_certificate"
	StoreCACertificates       Operation = "store_ca_certificates"
	RemoveCertificate         Operation = "remove_certificate"
	ReadCertificate           Operation = "read_certificate"
	// RequestCertificate and RequestServerCertificate start certbot, which asks Let's Encrypt,
	// and wait for it.
	RequestCertificate       Operation = "request_certificate"
	RequestServerCertificate Operation = "request_server_certificate"

	// The cron operations (cron.go): the crontab of an account.
	WriteCrontab  Operation = "write_crontab"
	RemoveCrontab Operation = "remove_crontab"

	// The deploy operations (deploy.go): the pinned host keys of the git servers, a domain's
	// deploy key, and a deployment, which runs in a unit of its own and is waited for.
	WriteGitHosts Operation = "write_git_hosts"
	MakeDeployKey Operation = "make_deploy_key"
	Deploy        Operation = "deploy"

	// The backup operations (backups.go, restore.go): a backup of an account and its restore,
	// both long jobs, the manifest of a backup, and the doors of the database users that dumps
	// and imports run through.
	CreateBackup       Operation = "create_backup"
	RestoreBackup      Operation = "restore_backup"
	ReadBackupManifest Operation = "read_backup_manifest"
	CloseDatabaseDoors Operation = "close_database_doors"

	// The database jobs (databasejobs.go): the export of one database into the account's folder
	// of backups and the import of a file of its home, long jobs with one door each.
	ExportDatabase Operation = "export_database"
	ImportDatabase Operation = "import_database"

	// The storage operations (storage.go): the key of a backup storage, and the transfers there,
	// which run in a unit of their own and are waited for.
	MakeStorageKey   Operation = "make_storage_key"
	RemoveStorageKey Operation = "remove_storage_key"
	CheckStorage     Operation = "check_storage"
	SendBackup       Operation = "send_backup"
	RemoveStored     Operation = "remove_stored"
	// RemoveRun removes a run of the server's backups from the server's own folder.
	RemoveRun Operation = "remove_run"

	// The operations of server care and usage: the firewall (firewall.go), operating-system
	// updates (osupdates.go), SSH (sshaccess.go), the services and panel-root's version
	// (services.go), the logs (serverlogs.go), and what the accounts used (usage.go).
	WriteFirewall         Operation = "write_firewall"
	ReadFTPSignInFailures Operation = "read_ftp_sign_in_failures"
	ReadUpdates           Operation = "read_updates"
	RefreshUpdates        Operation = "refresh_updates"
	InstallUpdates        Operation = "install_updates"
	WriteAutomaticUpdates Operation = "write_automatic_updates"
	RestartServer         Operation = "restart_server"
	ReadSSH               Operation = "read_ssh"
	WriteSSHServer        Operation = "write_ssh_server"
	WriteRootKeys         Operation = "write_root_keys"
	WriteAccountSSH       Operation = "write_account_ssh"
	LockSystemUser        Operation = "lock_system_user"
	ReadServices          Operation = "read_services"
	ControlService        Operation = "control_service"
	ReadRootVersion       Operation = "read_root_version"
	ReadLog               Operation = "read_log"
	ReadBandwidth         Operation = "read_bandwidth"
	CountDiskUsage        Operation = "count_disk_usage"
	ReadFileSystems       Operation = "read_file_systems"

	// The operations of monitoring (monitoring.go).
	ReadProcesses      Operation = "read_processes"
	StopProcess        Operation = "stop_process"
	ReadDatabaseStatus Operation = "read_database_status"
	StopDatabaseQuery  Operation = "stop_database_query"
	ReadMailQueue      Operation = "read_mail_queue"
	SendQueuedMail     Operation = "send_queued_mail"
	RemoveQueuedMail   Operation = "remove_queued_mail"
	WriteMailHolds     Operation = "write_mail_holds"
	ReadMailLog        Operation = "read_mail_log"
	ReadSignIns        Operation = "read_sign_ins"
	ReadDiskHealth     Operation = "read_disk_health"

	// The operations of Panel updates (panelupdate.go).
	StagePanelUpdate Operation = "stage_panel_update"
	ReadPanelUpdate  Operation = "read_panel_update"
)

// Request is one line of JSON from the web part. Fields holds the fields of that one operation
// (fields.go) and is read only after the operation is known.
type Request struct {
	Operation Operation      `json:"operation"`
	Fields    jsontext.Value `json:"fields"`
}

// Answer is the one line of JSON the root service sends back.
// OK is true only when the system is in the state the request asked for.
type Answer struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	// Output is what the root service did, step by step, and the last lines of a program that failed.
	// It can name files of other accounts, so it is for the Activity entry and the server's log only.
	Output []string `json:"output,omitempty"`
	// Result is what an operation that reads found (results.go, homework.go).
	Result jsontext.Value `json:"result,omitempty"`
	// End marks the answer that ends a conversation of several lines (conversation.go).
	End bool `json:"end,omitzero"`
}
