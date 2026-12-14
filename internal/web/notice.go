package web

import (
	"net/http"
	"serverpanel/internal/api"
	"strings"
)

// This file holds the messages a page shows in its corner after a POST that worked. The browser
// is sent on with "?notice=<key>", and the page it lands on shows the message of that key. The
// address carries the key alone, so nobody can make the panel say words of their own: a key
// that is not in the table shows nothing.

// paramNotice is the name a notice travels under in the address.
const paramNotice = "notice"

// The keys of the notices.
const (
	noticeAccountCreated    = "account-created"
	noticeAccountModified   = "account-modified"
	noticeAccountsSuspended = "accounts-suspended"
	noticeAccountsDeleted   = "accounts-deleted"
	noticeCommentsSaved     = "comments-saved"
	noticePackageAdded      = "package-added"
	noticePackageSaved      = "package-saved"
	noticePackagesDeleted   = "packages-deleted"
	noticeAppearanceChanged = "appearance-changed"
	noticeDeviceSignedOut   = "device-signed-out"
	noticeOthersSignedOut   = "others-signed-out"
	noticeTwoStepOff        = "two-step-off"

	noticeAccountCreatedUnwelcomed = "account-created-without-welcome"
	noticeAccountCreatedUnmailed   = "account-created-without-mail"
	noticeWelcomeSaved             = "welcome-message-saved"
	noticeWelcomeReset             = "welcome-message-reset"
	noticeMessageSent              = "message-sent"
	noticeMessagesDeleted          = "messages-deleted"
	noticeCopyAddressSaved         = "copy-address-saved"
	noticeTicketCreated            = "ticket-created"
	noticeReplySaved               = "reply-saved"
	noticeTicketStatusSaved        = "ticket-status-saved"
	noticeTicketOptionsSaved       = "ticket-options-saved"

	noticeSettingsSaved        = "settings-saved"
	noticeSettingsSavedFTPNot  = "settings-saved-ftp-not"
	noticeSettingsSavedMailNot = "settings-saved-mail-not"
	noticeSettingsSavedCertNot = "settings-saved-certificate-not"
	noticeTokenRevoked         = "token-revoked"
	noticeNotificationsSaved   = "notifications-saved"

	// noticeServerCertificateIssued follows "Request a certificate now".
	noticeServerCertificateIssued = "server-certificate-issued"

	noticeIPAdded       = "ip-added"
	noticeIPsAssigned   = "ips-assigned"
	noticeIPsUnassigned = "ips-unassigned"
	noticeIPsDeleted    = "ips-deleted"
	noticeIPsShared     = "ips-shared"
	noticeIPsFreed      = "ips-freed"

	noticeNameServersCreated = "name-servers-created"
	noticeNameServersDeleted = "name-servers-deleted"

	noticeDomainAdded      = "domain-added"
	noticeDomainsSuspended = "domains-suspended"
	noticeDomainsDeleted   = "domains-deleted"

	noticeSubdomainCreated  = "subdomain-created"
	noticeSubdomainsDeleted = "subdomains-deleted"
	noticePointerAdded      = "pointer-added"
	noticePointersDeleted   = "pointers-deleted"
	noticeRedirectAdded     = "redirect-added"
	noticeRedirectsDeleted  = "redirects-deleted"
	noticeMimeTypeAdded     = "mime-type-added"
	noticeMimeTypesDeleted  = "mime-types-deleted"
	noticeHandlerAdded      = "handler-added"
	noticeHandlersDeleted   = "handlers-deleted"
	noticeCronJobAdded      = "cron-job-added"
	noticeCronJobsDeleted   = "cron-jobs-deleted"
	noticeRepositorySaved   = "repository-saved"
	noticeKeyMade           = "key-made"
	noticeScriptSaved       = "script-saved"
	noticeDeploymentStarted = "deployment-started"
	noticeDeploymentRemoved = "deployment-removed"
	noticeBackupStarted     = "backup-started"
	noticeBackupDeleted     = "backup-deleted"
	noticeRestoreStarted    = "restore-started"
	noticeGitServerAdded    = "git-server-added"
	noticeGitServerSaved    = "git-server-saved"
	noticeGitServersDeleted = "git-servers-deleted"
	noticeStorageAdded      = "storage-added"
	noticeStorageSaved      = "storage-saved"
	noticeStorageChecked    = "storage-checked"
	noticeStorageDeleted    = "storage-deleted"
	noticeBackupRunStarted  = "backup-run-started"
	noticeScheduleSaved     = "schedule-saved"
	noticeBackupRunDeleted  = "backup-run-deleted"
	noticeRecordAdded       = "record-added"
	noticeRecordsDeleted    = "records-deleted"
	noticeMXRecordAdded     = "mx-record-added"
	noticeMXRecordsDeleted  = "mx-records-deleted"

	noticeDirectoryProtected    = "directory-protected"
	noticeProtectionRemoved     = "protection-removed"
	noticeDirectoryUsersDeleted = "directory-users-deleted"
	noticeErrorPageSaved        = "error-page-saved"
	noticeErrorPageReset        = "error-page-reset"

	noticeServersCertificateUsed     = "servers-certificate-used"
	noticeCertificateCreated         = "certificate-created"
	noticeCertificateRequestCreated  = "certificate-request-created"
	noticeCertificateStored          = "certificate-stored"
	noticeCertificateStoredWithoutCA = "certificate-stored-without-ca"
	noticeAuthoritiesStored          = "ca-certificates-stored"
	noticeCertificateIssued          = "certificate-issued"

	noticePHPSaved         = "php-saved"
	noticePHPReset         = "php-reset"
	noticePHPDefaultsSaved = "php-defaults-saved"

	noticeEmailSaved = "email-saved"

	noticeFolderCreated = "folder-created"
	noticeFileSaved     = "file-saved"
	noticeFileCopied    = "file-copied"
	noticePermissionSet = "permission-set"
	noticeFilesMoved    = "files-moved"
	noticeFilesCopied   = "files-copied"
	noticeFilesDeleted  = "files-deleted"
	noticeEntryRenamed  = "renamed"
	noticeFilesUploaded = "files-uploaded"

	noticeFTPAccountCreated  = "ftp-account-created"
	noticeFTPAccountModified = "ftp-account-modified"
	noticeFTPAccountsDeleted = "ftp-accounts-deleted"
	noticeAnonymousFTPSaved  = "anonymous-ftp-saved"

	noticeDatabaseCreated         = "database-created"
	noticeDatabasesDeleted        = "databases-deleted"
	noticeDatabaseUserCreated     = "database-user-created"
	noticeDatabasePasswordChanged = "database-password-changed"
	noticeDatabaseUsersDeleted    = "database-users-deleted"
	noticeExportStarted           = "export-started"
	noticeImportStarted           = "import-started"

	noticeMailboxSaved          = "mailbox-saved"
	noticeMailboxesDeleted      = "mailboxes-deleted"
	noticeCatchAllSaved         = "catch-all-saved"
	noticeForwarderSaved        = "forwarder-saved"
	noticeForwardersDeleted     = "forwarders-deleted"
	noticeAutoresponderSaved    = "autoresponder-saved"
	noticeAutorespondersDeleted = "autoresponders-deleted"
	noticeVacationSaved         = "vacation-saved"
	noticeVacationsDeleted      = "vacations-deleted"
	noticeBlockAdded            = "block-added"
	noticeBlocksDeleted         = "blocks-deleted"
	noticeAdultFilterSaved      = "adult-filter-saved"

	noticePasswordReset = "password-reset"

	noticeServiceStarted   = "service-started"
	noticeServiceStopped   = "service-stopped"
	noticeServiceRestarted = "service-restarted"

	noticeRuleAdded        = "rule-added"
	noticeRuleDeleted      = "rule-deleted"
	noticeFirewallOn       = "firewall-on"
	noticeFirewallOff      = "firewall-off"
	noticeAddressBlocked   = "address-blocked"
	noticeAddressUnblocked = "address-unblocked"

	noticeUpdatesCheckStarted   = "updates-check-started"
	noticeUpdatesInstallStarted = "updates-install-started"
	noticeAutomaticUpdatesSaved = "automatic-updates-saved"
	noticeRestartStarted        = "restart-started"
	noticePanelChecked          = "panel-checked"
	noticePanelUpdateStarted    = "panel-update-started"

	noticeKeyAdded            = "key-added"
	noticeKeyDeleted          = "key-deleted"
	noticePasswordLoginsSaved = "password-logins-saved"

	noticeProcessStopped = "process-stopped"
	noticeQueryStopped   = "query-stopped"
	noticeMailSentOn     = "mail-sent-on"
	noticeMailDeleted    = "mail-deleted"

	noticeRenewalStarted = "renewal-started"

	noticeCheckAdded     = "check-added"
	noticeCheckSaved     = "check-saved"
	noticeCheckPaused    = "check-paused"
	noticeCheckResumed   = "check-resumed"
	noticeCheckDeleted   = "check-deleted"
	noticeCheckMailSaved = "check-mail-saved"

	noticeAlertAcknowledged = "alert-acknowledged"
	noticeAlertMuted        = "alert-muted"
	noticeAlertRuleAdded    = "alert-rule-added"
	noticeAlertRuleSaved    = "alert-rule-saved"
	noticeAlertRuleOn       = "alert-rule-on"
	noticeAlertRuleOff      = "alert-rule-off"
	noticeAlertRuleDeleted  = "alert-rule-deleted"
	noticeHeartbeatSaved    = "heartbeat-saved"
)

var notices = map[string]Alert{
	noticeAccountCreated:    {Kind: Success, Title: "Account created"},
	noticeAccountModified:   {Kind: Success, Title: "Account modified", Text: "The account has its new limits."},
	noticeAccountsSuspended: {Kind: Success, Title: "Suspension changed", Text: "Each ticked account that was active is suspended, and each that was suspended is active again."},
	noticeAccountsDeleted:   {Kind: Success, Title: "Accounts deleted", Text: "The ticked accounts are gone, with their system users and home folders."},
	noticeCommentsSaved:     {Kind: Success, Title: "Comments saved"},
	noticePackageAdded:      {Kind: Success, Title: "Package added"},
	noticePackageSaved:      {Kind: Success, Title: "Package saved", Text: "Every account on this package has the new limits."},
	noticePackagesDeleted:   {Kind: Success, Title: "Packages deleted"},
	noticeAppearanceChanged: {Kind: Success, Title: "Appearance changed"},
	noticeDeviceSignedOut:   {Kind: Success, Title: "Device signed out"},
	noticeOthersSignedOut:   {Kind: Success, Title: "Signed out everywhere else"},
	noticeTwoStepOff:        {Kind: Success, Title: "Two-step sign-in is off"},

	noticeAccountCreatedUnwelcomed: {Kind: Warning, Title: "Account created", Text: api.WelcomeNotStoredText},
	noticeAccountCreatedUnmailed:   {Kind: Warning, Title: "Account created", Text: "The welcome message was not sent by e-mail. The log on the server says why."},
	noticeWelcomeSaved:             {Kind: Success, Title: "Message saved", Text: "New accounts get this text from now on."},
	noticeWelcomeReset:             {Kind: Success, Title: "Message reset", Text: "New accounts get the default text again."},
	noticeMessageSent:              {Kind: Success, Title: "Message sent"},
	noticeMessagesDeleted:          {Kind: Success, Title: "Messages deleted"},
	noticeCopyAddressSaved:         {Kind: Success, Title: "Copy address saved"},
	noticeTicketCreated:            {Kind: Success, Title: "Ticket created"},
	noticeReplySaved:               {Kind: Success, Title: "Reply saved"},
	noticeTicketStatusSaved:        {Kind: Success, Title: "Status saved"},
	noticeTicketOptionsSaved:       {Kind: Success, Title: "Ticket options saved"},

	noticeSettingsSaved:        {Kind: Success, Title: "Settings saved"},
	noticeSettingsSavedFTPNot:  {Kind: Warning, Title: "Saved. The FTP server did not take the change; see Activity."},
	noticeSettingsSavedMailNot: {Kind: Warning, Title: "Saved. The mail server did not take the new hostname; see Activity."},
	noticeSettingsSavedCertNot: {Kind: Warning, Title: "Saved. The certificates for the new hostname were not made; see Activity."},
	noticeTokenRevoked:         {Kind: Success, Title: "Token revoked", Text: "A script that still sends it is refused from now on."},
	noticeNotificationsSaved:   {Kind: Success, Title: "Notification settings saved"},

	noticeServerCertificateIssued: {Kind: Success, Title: "Certificate issued", Text: "The server uses certificates from Let's Encrypt for its hostname from now on."},

	noticeIPAdded:       {Kind: Success, Title: "Address added"},
	noticeIPsAssigned:   {Kind: Success, Title: "Addresses assigned", Text: "The reseller can share them among its users or give one to a user."},
	noticeIPsUnassigned: {Kind: Success, Title: "Addresses taken back", Text: "They are free and no reseller's."},
	noticeIPsDeleted:    {Kind: Success, Title: "Addresses deleted"},
	noticeIPsShared:     {Kind: Success, Title: "Addresses shared", Text: "Any number of your users can be given them."},
	noticeIPsFreed:      {Kind: Success, Title: "Addresses freed"},

	noticeNameServersCreated: {Kind: Success, Title: "Name servers created", Text: "The records ns1 and ns2 of the domain have the two addresses."},
	noticeNameServersDeleted: {Kind: Success, Title: "Name servers deleted", Text: "The records ns1 and ns2 and the NS records that name them stay until they are changed on DNS records."},

	noticeDomainAdded:      {Kind: Success, Title: "Domain added", Text: "Its site answers on the account's IP address."},
	noticeDomainsSuspended: {Kind: Success, Title: "Suspension changed", Text: "Each ticked domain that was active is suspended, and each that was suspended is active again."},
	noticeDomainsDeleted:   {Kind: Success, Title: "Domains deleted", Text: "The ticked domains are gone, with their sites and folders."},

	noticeSubdomainCreated:  {Kind: Success, Title: "Subdomain created", Text: "Its site answers from the folder of that name in the domain's site."},
	noticeSubdomainsDeleted: {Kind: Success, Title: "Subdomains deleted"},
	noticePointerAdded:      {Kind: Success, Title: "Pointer added"},
	noticePointersDeleted:   {Kind: Success, Title: "Pointers deleted"},
	noticeRedirectAdded:     {Kind: Success, Title: "Redirect saved"},
	noticeRedirectsDeleted:  {Kind: Success, Title: "Redirects deleted"},
	noticeMimeTypeAdded:     {Kind: Success, Title: "Mime type added"},
	noticeMimeTypesDeleted:  {Kind: Success, Title: "Mime types deleted"},
	noticeHandlerAdded:      {Kind: Success, Title: "Handler added"},
	noticeHandlersDeleted:   {Kind: Success, Title: "Handlers deleted"},
	noticeCronJobAdded:      {Kind: Success, Title: "Cron job added"},
	noticeCronJobsDeleted:   {Kind: Success, Title: "Cron jobs deleted"},
	noticeRepositorySaved:   {Kind: Success, Title: "Repository saved"},
	noticeKeyMade:           {Kind: Success, Title: "New deploy key made", Text: "Add it to the repository in place of the old one."},
	noticeScriptSaved:       {Kind: Success, Title: "Deploy script saved"},
	noticeDeploymentStarted: {Kind: Success, Title: "Deployment started"},
	noticeDeploymentRemoved: {Kind: Success, Title: "Deployment removed", Text: "The deploy folder stays; delete it in the file manager."},
	noticeBackupStarted:     {Kind: Success, Title: "Backup started"},
	noticeBackupDeleted:     {Kind: Success, Title: "Backup deleted"},
	noticeRestoreStarted:    {Kind: Success, Title: "Restore started"},
	noticeGitServerAdded:    {Kind: Success, Title: "Git server added"},
	noticeGitServerSaved:    {Kind: Success, Title: "Host keys saved"},
	noticeGitServersDeleted: {Kind: Success, Title: "Git servers deleted"},
	noticeStorageAdded:      {Kind: Success, Title: "Storage added", Text: "Add its public key at the storage, then press Check."},
	noticeStorageSaved:      {Kind: Success, Title: "Storage saved"},
	noticeStorageChecked:    {Kind: Success, Title: "The storage is reachable"},
	noticeStorageDeleted:    {Kind: Success, Title: "Storage deleted"},
	noticeBackupRunStarted:  {Kind: Success, Title: "Backup started", Text: "It runs in the background; Activity shows each account as it goes."},
	noticeScheduleSaved:     {Kind: Success, Title: "Schedule saved"},
	noticeBackupRunDeleted:  {Kind: Success, Title: "Backup deleted"},
	noticeRecordAdded:       {Kind: Success, Title: "Record added"},
	noticeRecordsDeleted:    {Kind: Success, Title: "Records deleted"},
	noticeMXRecordAdded:     {Kind: Success, Title: "MX record added"},
	noticeMXRecordsDeleted:  {Kind: Success, Title: "MX records deleted"},

	noticeDirectoryProtected:    {Kind: Success, Title: "Protection saved", Text: "The folder asks for the password of one of its users."},
	noticeProtectionRemoved:     {Kind: Success, Title: "Protection removed", Text: "The folder is open to everyone again, and its users are gone."},
	noticeDirectoryUsersDeleted: {Kind: Success, Title: "Users deleted"},
	noticeErrorPageSaved:        {Kind: Success, Title: "Error page saved", Text: "The site shows your page from now on."},
	noticeErrorPageReset:        {Kind: Success, Title: "Error page removed", Text: "The site shows the server's page again."},

	noticeServersCertificateUsed:     {Kind: Success, Title: "Certificate changed", Text: "The site uses the server's certificate from now on."},
	noticeCertificateCreated:         {Kind: Success, Title: "Certificate created", Text: "The site uses it from now on."},
	noticeCertificateRequestCreated:  {Kind: Success, Title: "Certificate request created"},
	noticeCertificateStored:          {Kind: Success, Title: "Stored", Text: "The site uses the certificate from now on."},
	noticeCertificateStoredWithoutCA: {Kind: Success, Title: "Stored", Text: "Paste the CA certificate again if the authority gave you one."},
	noticeAuthoritiesStored:          {Kind: Success, Title: "CA certificates saved"},
	noticeCertificateIssued:          {Kind: Success, Title: "Certificate issued", Text: "The site uses the certificate from Let's Encrypt from now on."},

	noticePHPSaved:         {Kind: Success, Title: "PHP settings saved", Text: "PHP is reloaded and runs the site with them."},
	noticePHPReset:         {Kind: Success, Title: "PHP settings reset", Text: "The site has the server's defaults again, without extra lines."},
	noticePHPDefaultsSaved: {Kind: Success, Title: "Defaults saved", Text: "A new site starts with them. The sites that exist keep their settings."},

	noticeEmailSaved: {Kind: Success, Title: "E-mail address saved"},

	noticeFolderCreated: {Kind: Success, Title: "Folder created"},
	noticeFileSaved:     {Kind: Success, Title: "File saved"},
	noticeFileCopied:    {Kind: Success, Title: "File copied"},
	noticePermissionSet: {Kind: Success, Title: "Permission set"},
	noticeFilesMoved:    {Kind: Success, Title: "Files moved"},
	noticeFilesCopied:   {Kind: Success, Title: "Files copied"},
	noticeFilesDeleted:  {Kind: Success, Title: "Files deleted"},
	noticeEntryRenamed:  {Kind: Success, Title: "Renamed"},
	noticeFilesUploaded: {Kind: Success, Title: "Files uploaded"},

	noticeFTPAccountCreated:  {Kind: Success, Title: "FTP account created"},
	noticeFTPAccountModified: {Kind: Success, Title: "FTP account modified", Text: "It signs in with the password typed."},
	noticeFTPAccountsDeleted: {Kind: Success, Title: "FTP accounts deleted", Text: "Their folders stay unless they were empty."},
	noticeAnonymousFTPSaved:  {Kind: Success, Title: "Anonymous FTP settings saved"},

	noticeDatabaseCreated:         {Kind: Success, Title: "Database created", Text: "Its user has every right on it and signs in from this server."},
	noticeDatabasesDeleted:        {Kind: Success, Title: "Databases deleted", Text: "The ticked databases are gone, with their users and everything stored in them."},
	noticeDatabaseUserCreated:     {Kind: Success, Title: "Database user created", Text: "It has every right on this database and signs in from this server."},
	noticeDatabasePasswordChanged: {Kind: Success, Title: "Password changed", Text: "Programs that were signed in with the old one were disconnected."},
	noticeDatabaseUsersDeleted:    {Kind: Success, Title: "Database users deleted", Text: "Programs that signed in with them stop working."},
	noticeExportStarted:           {Kind: Success, Title: "Export started", Text: "The file goes into /backups.", Link: exportsFolder},
	noticeImportStarted:           {Kind: Success, Title: "Import started"},

	noticeMailboxSaved:          {Kind: Success, Title: "Mail account saved"},
	noticeMailboxesDeleted:      {Kind: Success, Title: "Mail accounts deleted", Text: "Their mail is gone with them."},
	noticeCatchAllSaved:         {Kind: Success, Title: "Catch-all saved"},
	noticeForwarderSaved:        {Kind: Success, Title: "Forwarder saved"},
	noticeForwardersDeleted:     {Kind: Success, Title: "Forwarders deleted"},
	noticeAutoresponderSaved:    {Kind: Success, Title: "Autoresponder saved"},
	noticeAutorespondersDeleted: {Kind: Success, Title: "Autoresponders deleted"},
	noticeVacationSaved:         {Kind: Success, Title: "Vacation message saved"},
	noticeVacationsDeleted:      {Kind: Success, Title: "Vacation messages deleted"},
	noticeBlockAdded:            {Kind: Success, Title: "Block added"},
	noticeBlocksDeleted:         {Kind: Success, Title: "Blocks deleted"},
	noticeAdultFilterSaved:      {Kind: Success, Title: "Adult filter saved"},

	noticePasswordReset: {Kind: Success, Title: "Password saved", Text: "Sign in with the new password."},

	noticeServiceStarted:   {Kind: Success, Title: "Service started"},
	noticeServiceStopped:   {Kind: Success, Title: "Service stopped", Text: "It stays stopped until something starts it again."},
	noticeServiceRestarted: {Kind: Success, Title: "Service restarted"},

	noticeRuleAdded:        {Kind: Success, Title: "Rule added", Text: "The firewall allows it now."},
	noticeRuleDeleted:      {Kind: Success, Title: "Rule deleted", Text: "The firewall refuses what only it allowed."},
	noticeFirewallOn:       {Kind: Success, Title: "Firewall on", Text: "Everything the rules do not allow is refused."},
	noticeFirewallOff:      {Kind: Success, Title: "Firewall off", Text: "The panel's rules and blocks are gone from the server."},
	noticeAddressBlocked:   {Kind: Success, Title: "Address blocked", Text: "It reaches nothing on this server until the block ends."},
	noticeAddressUnblocked: {Kind: Success, Title: "Address unblocked"},

	noticeUpdatesCheckStarted:   {Kind: Success, Title: "Checking for updates", Text: "This page loads again until the check has ended."},
	noticeUpdatesInstallStarted: {Kind: Success, Title: "Installing the updates", Text: "This page loads again until they are installed."},
	noticeAutomaticUpdatesSaved: {Kind: Success, Title: "Automatic updates saved", Text: "The switches show what Ubuntu does now."},
	noticeRestartStarted:        {Kind: Success, Title: "The server restarts", Text: "The panel is away until the server is back."},
	noticePanelChecked:          {Kind: Success, Title: "Checked for a newer version"},
	noticePanelUpdateStarted:    {Kind: Success, Title: "The panel is being updated", Text: "It restarts and is away for up to two minutes."},

	noticeKeyAdded:            {Kind: Success, Title: "Key added", Text: "It logs in from the next login on."},
	noticeKeyDeleted:          {Kind: Success, Title: "Key deleted", Text: "It no longer logs in."},
	noticePasswordLoginsSaved: {Kind: Success, Title: "Password logins saved", Text: "The switch shows what the SSH server does now."},

	noticeProcessStopped: {Kind: Success, Title: "Process stopped"},
	noticeQueryStopped:   {Kind: Success, Title: "Query stopped", Text: "Its connection stays open."},
	noticeMailSentOn:     {Kind: Success, Title: "Sending on", Text: "Exim tries the ticked messages again now."},
	noticeMailDeleted:    {Kind: Success, Title: "Messages deleted", Text: "The ticked messages are gone for good."},

	noticeRenewalStarted: {Kind: Success, Title: "Renewal started", Text: "The ticked certificates are renewed one after the other in the background; Activity shows each."},

	noticeCheckAdded:     {Kind: Success, Title: "Check added", Text: "It runs within the minute."},
	noticeCheckSaved:     {Kind: Success, Title: "Check saved", Text: "Its next run asks the new way."},
	noticeCheckPaused:    {Kind: Success, Title: "Check paused", Text: "It does not run until it is resumed."},
	noticeCheckResumed:   {Kind: Success, Title: "Check resumed", Text: "It runs within the minute."},
	noticeCheckDeleted:   {Kind: Success, Title: "Check deleted", Text: "Its runs and outages are gone with it."},
	noticeCheckMailSaved: {Kind: Success, Title: "Mail setting saved"},

	noticeAlertAcknowledged: {Kind: Success, Title: "Acknowledged", Text: "No more reminders. The alert still closes by itself."},
	noticeAlertMuted:        {Kind: Success, Title: "Muted for a day", Text: "Nothing is sent about this alert for 24 hours."},
	noticeAlertRuleAdded:    {Kind: Success, Title: "Rule added", Text: "It is on from the next look."},
	noticeAlertRuleSaved:    {Kind: Success, Title: "Rule saved", Text: "The next look uses it."},
	noticeAlertRuleOn:       {Kind: Success, Title: "Rule switched on"},
	noticeAlertRuleOff:      {Kind: Success, Title: "Rule switched off", Text: "Its open alerts close at the next look."},
	noticeAlertRuleDeleted:  {Kind: Success, Title: "Rule deleted", Text: "Its alerts are gone with it."},
	noticeHeartbeatSaved:    {Kind: Success, Title: "Heartbeat saved"},
}

// sendOnWithNotice answers a POST that worked: the browser goes on to the page at path, which
// shows the notice of this key in its corner. path may carry a query of its own.
func sendOnWithNotice(w http.ResponseWriter, r *http.Request, path, key string) {
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	http.Redirect(w, r, path+separator+paramNotice+"="+key, http.StatusSeeOther)
}

// noticeOf returns the message the address of a request asks the page to show, or none.
func noticeOf(r *http.Request) Alert {
	if r.Method != http.MethodGet {
		return Alert{}
	}
	return notices[r.URL.Query().Get(paramNotice)]
}
