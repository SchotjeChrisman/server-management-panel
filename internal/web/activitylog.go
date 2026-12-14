package web

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"slices"
	"time"

	"serverpanel/internal/activity"
	"serverpanel/internal/signin"
)

// This file holds how the pages write to the Activity log. Every POST route behind a level
// guard has its phrase in activityPhrases, and the guard writes the entry around the handler,
// so the handlers and the packages they call do not know the log. What changes the server step
// by step is the exception: its handler hands the job a watcher of the log (watchJobs), which
// writes the entry while the job runs. "What" is a phrase of the program with a name the
// handler or the job accepted behind it; it is never text someone typed, except the name of an
// API token.

// activityWhen says for which sessions a POST route is written to the log.
type activityWhen int

const (
	// fromActingSession is written when somebody works in the session as another account, so
	// that "chris as hostco" stands in the log for whatever hostco's users see as coming from
	// hostco.
	fromActingSession activityWhen = iota + 1
	// always is written for every session.
	always
	// asNoted is written for every session by the handler, which names each thing it did with
	// noteActivity, one entry for each ticked row, or hands what changes the server step by
	// step a watcher from watchJobs, which writes the entry of each job while it runs. The
	// guard writes only that the request failed, and only when no job has an entry that says so.
	asNoted
	// asNotedWhenActing is asNoted for acting sessions only: what the file manager does is
	// written for nobody else, and its Delete first only asks for the word.
	asNotedWhenActing
	// never is a POST that changes nothing: it shows the form of what is to be done.
	never
)

// activityPhrase is what the log says about one POST route.
type activityPhrase struct {
	// what is said was done. A route with a name in its address gets that name behind it:
	// "Modify reseller" becomes "Modify reseller hostco".
	what string
	when activityWhen
	// isAboutServer says the route changes the server and no account.
	isAboutServer bool
}

// activityPhrases has every POST route that a level guard lets in, by the pattern it is
// registered with. A route that is missing here answers every request with a failure.
var activityPhrases = map[string]activityPhrase{
	"POST /sign-out":   {what: "Sign out", when: fromActingSession},
	"POST /appearance": {what: "Change the appearance", when: fromActingSession},

	"POST /admin/admins/suspend":               {what: "Suspend or unsuspend admins", when: asNoted},
	"POST /admin/admins/delete":                {what: "Delete admins", when: asNoted},
	"POST /admin/admins/message":               {when: never},
	"POST /admin/admins/message/send":          {what: "Send a message to admins", when: fromActingSession},
	"POST /admin/admins/create":                {what: "Create an admin", when: asNoted},
	"POST /admin/admins/welcome-message":       {what: "Save the welcome message of admins", when: fromActingSession},
	"POST /admin/admins/welcome-message/reset": {what: "Reset the welcome message of admins", when: fromActingSession},

	"POST /admin/resellers/suspend":               {what: "Suspend or unsuspend resellers", when: asNoted},
	"POST /admin/resellers/delete":                {what: "Delete resellers", when: asNoted},
	"POST /admin/resellers/message":               {when: never},
	"POST /admin/resellers/message/send":          {what: "Send a message to resellers", when: fromActingSession},
	"POST /admin/resellers/create":                {what: "Create a reseller", when: asNoted},
	"POST /admin/resellers/welcome-message":       {what: "Save the welcome message of resellers", when: fromActingSession},
	"POST /admin/resellers/welcome-message/reset": {what: "Reset the welcome message of resellers", when: fromActingSession},
	"POST /admin/resellers/{username}/sign-in-as": {what: "Sign in as", when: always},
	"POST /admin/resellers/{username}/modify":     {what: "Modify reseller", when: always},
	"POST /admin/resellers/{username}/comments":   {what: "Save the comments on reseller", when: fromActingSession},

	"POST /admin/users/suspend":               {what: "Suspend or unsuspend users", when: asNoted},
	"POST /admin/users/delete":                {what: "Delete users", when: asNoted},
	"POST /admin/users/message":               {when: never},
	"POST /admin/users/message/send":          {what: "Send a message to users", when: fromActingSession},
	"POST /admin/users/{username}/sign-in-as": {what: "Sign in as", when: always},

	"POST /admin/reseller-packages/add":         {what: "Add a reseller package", when: asNoted},
	"POST /admin/reseller-packages/delete":      {what: "Delete reseller packages", when: asNoted},
	"POST /admin/reseller-packages/edit/{name}": {what: "Edit reseller package", when: always},
	"POST /admin/passwords":                     {what: "Set a password", when: asNoted},

	"POST /admin/messages/delete":                {what: "Delete messages", when: fromActingSession},
	"POST /admin/messages/copy-address":          {what: "Save the copy address", when: fromActingSession},
	"POST /admin/support/{number}/reply":         {what: "Answer ticket", when: fromActingSession},
	"POST /admin/support/{number}/status":        {what: "Set the status of ticket", when: fromActingSession},
	"POST /admin/support/options":                {what: "Save the ticket options", when: fromActingSession},
	"POST /admin/settings/administrator":         {what: "Save Administrator settings", when: always, isAboutServer: true},
	"POST /admin/settings/server":                {what: "Save Server settings", when: always, isAboutServer: true},
	"POST /admin/settings/certificate":           {what: "Request a certificate for the server", when: asNoted, isAboutServer: true},
	"POST /admin/php/defaults":                   {what: "Save the PHP defaults for new sites", when: always, isAboutServer: true},
	"POST /admin/api-tokens/create":              {what: "Create an API token", when: asNoted},
	"POST /admin/api-tokens/revoke":              {what: "Revoke an API token", when: asNoted},
	"POST /admin/notifications":                  {what: "Save the notification settings", when: fromActingSession},
	"POST /admin/notifications/test":             {what: "Send a test notification", when: fromActingSession},
	"POST /admin/source-control/add":             {what: "Add a git server", when: always, isAboutServer: true},
	"POST /admin/source-control/{number}/edit":   {what: "Change the host keys of git server", when: always, isAboutServer: true},
	"POST /admin/source-control/delete":          {what: "Delete git servers", when: always, isAboutServer: true},
	"POST /admin/backup-storage/add":             {what: "Add a backup storage", when: always, isAboutServer: true},
	"POST /admin/backup-storage/{number}/edit":   {what: "Change backup storage", when: always, isAboutServer: true},
	"POST /admin/backup-storage/{number}/check":  {what: "Check backup storage", when: always, isAboutServer: true},
	"POST /admin/backup-storage/{number}/delete": {what: "Delete backup storage", when: always, isAboutServer: true},
	"POST /admin/backups/schedule":               {what: "Change the schedule of backups", when: always, isAboutServer: true},
	"POST /admin/backups/run":                    {what: "Back up the server", when: asNoted, isAboutServer: true},
	"POST /admin/backups/{number}/delete":        {what: "Delete backup run", when: always, isAboutServer: true},
	"POST /admin/activity/{number}/stop":         {what: "Stop Activity entry", when: fromActingSession},
	"POST /admin/services/control":               {what: "Start, stop or restart a service", when: asNoted, isAboutServer: true},
	"POST /admin/firewall/switch":                {what: "Turn the firewall on or off", when: asNoted, isAboutServer: true},
	"POST /admin/firewall/rules/add":             {what: "Add a firewall rule", when: asNoted, isAboutServer: true},
	"POST /admin/firewall/rules/delete":          {what: "Delete firewall rules", when: asNoted, isAboutServer: true},
	"POST /admin/firewall/blocked/add":           {what: "Block an address", when: asNoted, isAboutServer: true},
	"POST /admin/firewall/blocked/remove":        {what: "Unblock addresses", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/processes/stop":      {what: "Stop a process", when: asNoted},
	"POST /admin/updates/check":                  {what: "Check for operating system updates", when: asNoted, isAboutServer: true},
	"POST /admin/updates/install":                {what: "Install operating system updates", when: asNoted, isAboutServer: true},
	"POST /admin/updates/automatic":              {what: "Save the automatic updates", when: asNoted, isAboutServer: true},
	"POST /admin/restart":                        {what: "Restart the server", when: asNoted, isAboutServer: true},
	"POST /admin/ssh-keys/add":                   {what: "Add an SSH key", when: asNoted, isAboutServer: true},
	"POST /admin/ssh-keys/delete":                {what: "Delete an SSH key", when: asNoted, isAboutServer: true},
	"POST /admin/ssh-keys/password-logins":       {what: "Turn password logins over SSH off or on", when: asNoted, isAboutServer: true},
	"POST /admin/panel/check":                    {when: never},
	"POST /admin/panel/update":                   {what: "Update the panel", when: asNoted, isAboutServer: true},

	"POST /admin/monitoring/database-server/stop-query": {what: "Stop a query", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/mail-queue/send":            {what: "Send on queued mail", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/mail-queue/delete":          {what: "Delete queued mail", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/sign-ins/block":             {what: "Block addresses", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/sign-ins/unblock":           {what: "Unblock addresses", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/checks/add":                 {what: "Add a check", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/checks/{number}/edit":       {what: "Change a check", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/checks/test":                {when: never},
	"POST /admin/monitoring/checks/pause":               {what: "Pause or resume a check", when: asNoted},
	"POST /admin/monitoring/checks/delete":              {what: "Delete a check", when: asNoted},
	"POST /admin/monitoring/alerts/acknowledge":         {what: "Acknowledge alerts", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/alerts/mute":                {what: "Mute an alert", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/rules/add":                  {what: "Add an alert rule", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/rules/{number}/edit":        {what: "Change an alert rule", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/rules/switch":               {what: "Switch an alert rule", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/rules/delete":               {what: "Delete an alert rule", when: asNoted, isAboutServer: true},
	"POST /admin/monitoring/heartbeat":                  {what: "Save the heartbeat", when: always, isAboutServer: true},
	"POST /admin/monitoring/certificates/renew":         {what: "Renew certificates", when: asNoted, isAboutServer: true},

	"POST /admin/ips/add":      {what: "Add an IP address", when: asNoted, isAboutServer: true},
	"POST /admin/ips/assign":   {what: "Assign IP addresses", when: asNoted, isAboutServer: true},
	"POST /admin/ips/unassign": {what: "Take IP addresses back from a reseller", when: asNoted, isAboutServer: true},
	"POST /admin/ips/delete":   {what: "Delete IP addresses", when: asNoted, isAboutServer: true},

	"POST /admin/dns/{domain}/add":    {what: "Add a DNS record", when: asNoted},
	"POST /admin/dns/{domain}/delete": {what: "Delete DNS records", when: asNoted},

	"POST /reseller/users/suspend":               {what: "Suspend or unsuspend users", when: asNoted},
	"POST /reseller/users/delete":                {what: "Delete users", when: asNoted},
	"POST /reseller/users/message":               {when: never},
	"POST /reseller/users/message/send":          {what: "Send a message to users", when: fromActingSession},
	"POST /reseller/users/create":                {what: "Create a user", when: asNoted},
	"POST /reseller/users/welcome-message":       {what: "Save the welcome message of users", when: fromActingSession},
	"POST /reseller/users/welcome-message/reset": {what: "Reset the welcome message of users", when: fromActingSession},
	"POST /reseller/users/{username}/sign-in-as": {what: "Sign in as", when: always},
	"POST /reseller/users/{username}/modify":     {what: "Modify user", when: always},
	"POST /reseller/users/{username}/comments":   {what: "Save the comments on user", when: fromActingSession},

	"POST /reseller/user-packages/add":         {what: "Add a user package", when: asNoted},
	"POST /reseller/user-packages/delete":      {what: "Delete user packages", when: asNoted},
	"POST /reseller/user-packages/edit/{name}": {what: "Edit user package", when: always},
	"POST /reseller/passwords":                 {what: "Set a password", when: asNoted},

	"POST /reseller/ips/share": {what: "Share IP addresses", when: asNoted},
	"POST /reseller/ips/free":  {what: "Free IP addresses", when: asNoted},

	"POST /reseller/name-servers/create": {what: "Create name servers", when: asNoted},
	"POST /reseller/name-servers/delete": {what: "Delete name servers", when: asNoted},

	"POST /reseller/message-all-users":       {what: "Send a message to all users", when: fromActingSession},
	"POST /reseller/contact-admin":           {what: "Create a ticket", when: fromActingSession},
	"POST /reseller/messages/delete":         {what: "Delete messages", when: fromActingSession},
	"POST /reseller/messages/copy-address":   {what: "Save the copy address", when: fromActingSession},
	"POST /reseller/messages/{number}/reply": {what: "Reply to ticket", when: fromActingSession},
	"POST /reseller/support/{number}/reply":  {what: "Answer ticket", when: fromActingSession},
	"POST /reseller/support/{number}/status": {what: "Set the status of ticket", when: fromActingSession},
	"POST /reseller/support/options":         {what: "Save the ticket options", when: fromActingSession},

	"POST /user/domains/add":     {what: "Add a domain", when: asNoted},
	"POST /user/resources/stop":  {what: "Stop a process", when: asNoted},
	"POST /user/domains/suspend": {what: "Suspend or unsuspend domains", when: asNoted},
	"POST /user/domains/delete":  {what: "Delete domains", when: asNoted},

	"POST /user/domains/{domain}/subdomains/create":               {what: "Create a subdomain", when: asNoted},
	"POST /user/domains/{domain}/subdomains/delete":               {what: "Delete subdomains", when: asNoted},
	"POST /user/domains/{domain}/pointers/add":                    {what: "Add a domain pointer", when: asNoted},
	"POST /user/domains/{domain}/pointers/delete":                 {what: "Delete domain pointers", when: asNoted},
	"POST /user/domains/{domain}/redirects/add":                   {what: "Add a redirect", when: asNoted},
	"POST /user/domains/{domain}/redirects/delete":                {what: "Delete redirects", when: asNoted},
	"POST /user/domains/{domain}/mime-types/add":                  {what: "Add a mime type", when: asNoted},
	"POST /user/domains/{domain}/mime-types/delete":               {what: "Delete mime types", when: asNoted},
	"POST /user/domains/{domain}/handlers/add":                    {what: "Add a handler", when: asNoted},
	"POST /user/domains/{domain}/handlers/delete":                 {what: "Delete handlers", when: asNoted},
	"POST /user/domains/{domain}/cron-jobs/add":                   {what: "Add a cron job", when: fromActingSession},
	"POST /user/domains/{domain}/cron-jobs/delete":                {what: "Delete cron jobs", when: fromActingSession},
	"POST /user/domains/{domain}/monitoring/checks/add":           {what: "Add a check", when: asNoted},
	"POST /user/domains/{domain}/monitoring/checks/{number}/edit": {what: "Change a check", when: asNoted},
	"POST /user/domains/{domain}/monitoring/checks/test":          {when: never},
	"POST /user/domains/{domain}/monitoring/checks/pause":         {what: "Pause or resume a check", when: asNoted},
	"POST /user/domains/{domain}/monitoring/checks/delete":        {what: "Delete a check", when: asNoted},
	"POST /user/domains/{domain}/monitoring/mail":                 {what: "Save the mail of the checks", when: asNoted},
	"POST /user/domains/{domain}/deployments/edit":                {what: "Change a repository", when: fromActingSession},
	"POST /user/domains/{domain}/deployments/key":                 {what: "Make a deploy key", when: fromActingSession},
	"POST /user/domains/{domain}/deployments/script":              {what: "Save a deploy script", when: fromActingSession},
	"POST /user/domains/{domain}/deployments/deploy":              {what: "Deploy a site", when: fromActingSession},
	"POST /user/domains/{domain}/deployments/{number}/again":      {what: "Deploy a site again from deployment", when: fromActingSession},
	"POST /user/domains/{domain}/deployments/remove":              {what: "Remove a deployment", when: fromActingSession},
	"POST /user/domains/{domain}/dns/add":                         {what: "Add a DNS record", when: asNoted},
	"POST /user/domains/{domain}/dns/delete":                      {what: "Delete DNS records", when: asNoted},
	"POST /user/domains/{domain}/mx/add":                          {what: "Add an MX record", when: asNoted},
	"POST /user/domains/{domain}/mx/delete":                       {what: "Delete MX records", when: asNoted},

	"POST /user/domains/{domain}/protected-directories/protect":      {what: "Protect a directory", when: asNoted},
	"POST /user/domains/{domain}/protected-directories/users/delete": {what: "Delete users of a protected directory", when: asNoted},
	"POST /user/domains/{domain}/error-pages/{code}":                 {what: "Save an error page", when: asNoted},
	"POST /user/domains/{domain}/error-pages/{code}/reset":           {what: "Reset an error page", when: asNoted},
	"POST /user/domains/{domain}/ssl":                                {what: "Save the choice of SSL certificate", when: asNoted},
	"POST /user/domains/{domain}/ssl/renew":                          {what: "Renew a Let's Encrypt certificate", when: asNoted},
	"POST /user/domains/{domain}/ssl/create":                         {what: "Create a certificate", when: asNoted},
	"POST /user/domains/{domain}/ssl/paste":                          {what: "Store a pasted certificate", when: asNoted},
	"POST /user/domains/{domain}/ssl/ca":                             {what: "Store CA certificates", when: asNoted},
	"POST /user/domains/{domain}/php":                                {what: "Save PHP settings", when: asNoted},
	"POST /user/domains/{domain}/php/reset":                          {what: "Reset PHP settings", when: asNoted},
	"POST /user/domains/{domain}/statistics/email":                   {what: "Change the own e-mail address", when: fromActingSession},

	"POST /user/backups/create":  {what: "Create a backup", when: fromActingSession},
	"POST /user/backups/restore": {what: "Restore a backup", when: fromActingSession},
	"POST /user/backups/delete":  {what: "Delete a backup", when: fromActingSession},

	"POST /user/files/folder":     {what: "Create a folder", when: fromActingSession},
	"POST /user/files/file":       {what: "Create a file", when: fromActingSession},
	"POST /user/files/rename":     {what: "Rename a file or folder", when: fromActingSession},
	"POST /user/files/duplicate":  {what: "Copy files", when: fromActingSession},
	"POST /user/files/permission": {what: "Set permissions", when: fromActingSession},
	"POST /user/files/move":       {what: "Move files", when: fromActingSession},
	"POST /user/files/copy":       {what: "Copy files", when: fromActingSession},
	"POST /user/files/delete":     {what: deleteFilesPhrase, when: asNotedWhenActing},
	"POST /user/files/edit":       {what: "Save a file", when: fromActingSession},
	"POST /user/files/upload":     {what: "Upload files", when: fromActingSession},

	"POST /user/domains/{domain}/ftp/create":           {what: "Create an FTP account", when: asNoted},
	"POST /user/domains/{domain}/ftp/accounts/{local}": {what: "Modify an FTP account", when: asNoted},
	"POST /user/domains/{domain}/ftp/delete":           {what: "Delete FTP accounts", when: asNoted},
	"POST /user/domains/{domain}/ftp/anonymous":        {what: "Save anonymous FTP settings", when: asNoted},
	"POST /user/ftp/main":                              {what: "Modify an FTP account", when: asNoted},

	"POST /user/databases/create":                           {what: "Create a database", when: asNoted},
	"POST /user/databases/delete":                           {what: "Delete databases", when: asNoted},
	"POST /user/databases/{database}/users/create":          {what: "Create a database user", when: asNoted},
	"POST /user/databases/{database}/users/{user}/password": {what: "Change the password of a database user", when: asNoted},
	"POST /user/databases/{database}/users/delete":          {what: "Delete database users", when: asNoted},
	"POST /user/databases/{database}/export":                {what: "Export a database", when: fromActingSession},
	"POST /user/databases/{database}/import":                {what: "Import a database", when: fromActingSession},

	"POST /user/domains/{domain}/mail/accounts/create":    {what: "Create a mail account", when: asNoted},
	"POST /user/domains/{domain}/mail/accounts/{mailbox}": {what: "Modify a mail account", when: asNoted},
	"POST /user/domains/{domain}/mail/accounts/delete":    {what: "Delete mail accounts", when: asNoted},
	"POST /user/mail/main":                                {what: "Set the password of the account's mailbox", when: asNoted},

	"POST /user/domains/{domain}/mail/catch-all":                      {what: "Set the catch-all", when: asNoted},
	"POST /user/domains/{domain}/mail/forwarders/create":              {what: "Create a forwarder", when: asNoted},
	"POST /user/domains/{domain}/mail/forwarders/{forwarder}":         {what: "Modify a forwarder", when: asNoted},
	"POST /user/domains/{domain}/mail/forwarders/delete":              {what: "Delete forwarders", when: asNoted},
	"POST /user/domains/{domain}/mail/autoresponders/create":          {what: "Create an autoresponder", when: asNoted},
	"POST /user/domains/{domain}/mail/autoresponders/{autoresponder}": {what: "Modify an autoresponder", when: asNoted},
	"POST /user/domains/{domain}/mail/autoresponders/delete":          {what: "Delete autoresponders", when: asNoted},
	"POST /user/domains/{domain}/mail/vacations/create":               {what: "Create a vacation message", when: asNoted},
	"POST /user/domains/{domain}/mail/vacations/{mailbox}":            {what: "Modify a vacation message", when: asNoted},
	"POST /user/domains/{domain}/mail/vacations/delete":               {what: "Delete vacation messages", when: asNoted},
	"POST /user/domains/{domain}/mail/spam/blocks/create":             {what: "Add a block", when: asNoted},
	"POST /user/domains/{domain}/mail/spam/blocks/delete":             {what: "Delete blocks", when: asNoted},
	"POST /user/domains/{domain}/mail/spam/adult":                     {what: "Set the adult filter", when: asNoted},

	"POST /user/messages/create":         {what: "Create a ticket", when: fromActingSession},
	"POST /user/messages/delete":         {what: "Delete messages", when: fromActingSession},
	"POST /user/messages/copy-address":   {what: "Save the copy address", when: fromActingSession},
	"POST /user/messages/{number}/reply": {what: "Reply to ticket", when: fromActingSession},

	// An acting session is refused on the routes about the account's own way in, so of these
	// only the two that are always written ever reach the log.
	"POST /user/password":                {what: "Change the own password", when: fromActingSession},
	"POST /user/devices/sign-out":        {what: "Sign out a device", when: fromActingSession},
	"POST /user/devices/sign-out-others": {what: "Sign out everywhere else", when: fromActingSession},
	"POST /user/two-step/start":          {what: "Start to set up two-step sign-in", when: fromActingSession},
	"POST /user/two-step/recovery-codes": {what: "Make new recovery codes", when: fromActingSession},
	"POST /user/two-step":                {what: "Turn on two-step sign-in", when: always},
	"POST /user/two-step/off":            {what: "Turn off two-step sign-in", when: always},
}

// addressNames are the names a route of the panel has for the one thing its address names:
// an account, a package, or a message or ticket.
var addressNames = []string{"username", "name", "number"}

// isWrittenFor says whether the route is written to the log for this session.
func (phrase activityPhrase) isWrittenFor(session signin.Session) bool {
	switch phrase.when {
	case never:
		return false
	case fromActingSession, asNotedWhenActing:
		return session.IsActing()
	}
	return true
}

// activityNote is one thing a handler says it did.
type activityNote struct {
	what    string
	doneFor string
}

// activityNotes collects what the handler of one request says it did.
type activityNotes struct {
	done []activityNote
	// jobs are the watchers the handler handed to jobs. Their entries are in the log already.
	jobs []*activity.Watcher
}

// hasEntriesOfJobs says whether a job of the request was begun, and so has an entry that tells
// how it ended.
func (notes *activityNotes) hasEntriesOfJobs() bool {
	return slices.ContainsFunc(notes.jobs, (*activity.Watcher).HasBegun)
}

type activityNotesKey struct{}

// noteActivity is for the handler of a route whose phrase is asNoted: it says, once for each
// thing it has done, what that was and for which account. what is a phrase of the program with
// a name the account service accepted, and doneFor that account's username.
func noteActivity(r *http.Request, what, doneFor string) {
	notes := r.Context().Value(activityNotesKey{}).(*activityNotes)
	notes.done = append(notes.done, activityNote{what: what, doneFor: doneFor})
}

// watchJobs is for the handler of a route whose phrase is asNoted and that changes the server
// step by step: it returns the watcher to hand to the package that runs the jobs. Each job gets
// an entry of its own, written while it runs, with its steps and what the root service
// answered. what names the entry from the job's subject, a name that package has checked, and
// doneFor is the account the jobs are for, or activity.ForServer.
func (site *site) watchJobs(r *http.Request, doneFor string, what func(subject string) string) *activity.Watcher {
	whoStarted := startedBy(sessionOf(r))
	watcher := site.activity.Watch(func(subject string) activity.Entry {
		return activity.Entry{What: what(subject), For: doneFor, StartedBy: whoStarted}
	})
	notes := r.Context().Value(activityNotesKey{}).(*activityNotes)
	notes.jobs = append(notes.jobs, watcher)
	return watcher
}

// statusRecorder keeps the status a handler answered with.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (recorder *statusRecorder) WriteHeader(status int) {
	if recorder.status == 0 {
		recorder.status = status
	}
	recorder.ResponseWriter.WriteHeader(status)
}

func (recorder *statusRecorder) Write(body []byte) (int, error) {
	if recorder.status == 0 {
		recorder.status = http.StatusOK
	}
	return recorder.ResponseWriter.Write(body)
}

// Unwrap lets http.ResponseController reach the connection: a transfer moves its deadlines.
func (recorder *statusRecorder) Unwrap() http.ResponseWriter {
	return recorder.ResponseWriter
}

// hasFailed says the panel could not do what was asked.
func (recorder *statusRecorder) hasFailed() bool {
	return recorder.status >= http.StatusInternalServerError
}

// wasRefused says the request changed nothing: a form shown again, a refusal, a page not found.
func (recorder *statusRecorder) wasRefused() bool {
	return recorder.status >= http.StatusBadRequest && !recorder.hasFailed()
}

// wasBusy says the request waited in vain for the job that runs, and so did nothing.
func (recorder *statusRecorder) wasBusy() bool {
	return recorder.status == http.StatusServiceUnavailable
}

// recorded runs the handler of a POST route and writes what it did to the Activity log. session
// is the request's session as it was before the handler ran: signing out and signing in as
// somebody end it.
func (site *site) recorded(w http.ResponseWriter, r *http.Request, session signin.Session, handler levelHandler) {
	phrase, hasPhrase := activityPhrases[r.Pattern]
	if !hasPhrase {
		fail(w, fmt.Errorf("the route %q has no phrase for the Activity log", r.Pattern))
		return
	}
	notes := &activityNotes{}
	recorder := &statusRecorder{ResponseWriter: w}
	started := site.now()
	handler(recorder, r.WithContext(context.WithValue(r.Context(), activityNotesKey{}, notes)), session.Account)
	if !phrase.isWrittenFor(session) {
		return
	}

	entry := activity.Entry{StartedBy: startedBy(session), Started: started, Took: site.took(started), Result: activity.Done}
	for _, note := range notes.done {
		entry.What, entry.For = note.what, note.doneFor
		site.recordActivity(r.Context(), entry)
	}
	hasNothingToAdd := recorder.wasRefused() || recorder.wasBusy() || notes.hasEntriesOfJobs() ||
		(!recorder.hasFailed() && (phrase.when == asNoted || phrase.when == asNotedWhenActing || len(notes.done) > 0))
	if hasNothingToAdd {
		return
	}
	entry.What, entry.For = phrase.what, session.Account.Username
	if phrase.isAboutServer {
		entry.For = activity.ForServer
	}
	if recorder.hasFailed() {
		// The handler may have failed before it looked at the name in the address, so the entry
		// does without it.
		entry.Result = activity.Failed
	} else if name := nameInAddress(r); name != "" {
		entry.What += " " + name
		if username := r.PathValue("username"); username != "" {
			entry.For = username
		}
	}
	site.recordActivity(r.Context(), entry)
}

// nameInAddress returns the name the address of a request carries, which its handler accepted
// when it did what was asked; "" for a route without one.
func nameInAddress(r *http.Request) string {
	for _, name := range addressNames {
		if value := r.PathValue(name); value != "" {
			return value
		}
	}
	return ""
}

// startedBy names who works in a session: the account, or "chris as hostco".
func startedBy(session signin.Session) string {
	if session.IsActing() {
		return activity.StartedByActing(session.ActingFor, session.Account.Username)
	}
	return session.Account.Username
}

// recordActivity writes one entry. What the entry tells of is done by then, so an entry that
// cannot be written goes to the server's log and the request is answered as it went.
func (site *site) recordActivity(ctx context.Context, entry activity.Entry) {
	// The entry is written although the browser went away: what it tells of has happened.
	if err := site.activity.Record(context.WithoutCancel(ctx), entry); err != nil {
		log.Print(err)
	}
}

// took is how long something took that began at started.
func (site *site) took(started time.Time) time.Duration {
	return site.now().Sub(started)
}
