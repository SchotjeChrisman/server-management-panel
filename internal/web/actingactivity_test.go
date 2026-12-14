package web

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/ips"
	"serverpanel/internal/rootapi"
)

// actingStep is one POST route as an acting session uses it.
type actingStep struct {
	// pattern is the route as it is registered; in is what its address names in this request.
	pattern string
	in      string
	fields  url.Values
	// what and doneFor are the entry the request leaves; no what: the route leaves none.
	what    string
	doneFor string
	// alsoWhat is a second entry the request leaves for the same account: that of a job it runs.
	alsoWhat string
	// uploaded are files the request carries, by name, after its fields; none: it is a form.
	uploaded map[string]string
	// number is what {number} stands for in an address that also names a domain in in.
	number string
	// afterwards is what the test waits for before it looks at the log, such as a job that ends
	// in the background; nil: nothing.
	afterwards func()
}

func (step actingStep) request() *http.Request {
	if step.uploaded != nil {
		return uploadRequest(step.path(), step.fields, step.uploaded)
	}
	return formRequest(step.path(), step.fields)
}

func (step actingStep) path() string {
	_, path, _ := strings.Cut(step.pattern, " ")
	if step.number != "" {
		path = strings.ReplaceAll(path, "{number}", step.number)
	}
	return strings.NewReplacer("{username}", step.in, "{name}", step.in, "{number}", step.in, "{domain}", step.in, "{code}", "404", "{local}", "web", "{database}", step.in, "{user}", "alice_report", "{mailbox}", "info", "{forwarder}", "sales", "{autoresponder}", "sales").Replace(path)
}

// Rule: every POST route done from an acting session leaves an Activity entry started by
// "boss as hostco", so the log tells what hostco's users see as coming from hostco apart from
// what hostco did. The routes tried here and the ones an acting session is refused are together
// every POST route below Admin level.
func TestEveryPostOfAnActingSessionIsWrittenToActivity(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	// alice's ticket is number 1, for hostco to answer. Written from its own session, it is not logged.
	wantRedirect(t, panel.visitorAs("alice").post("/user/messages/create", draftFields("Mail is broken", "Nothing arrives.")), "/user/messages?notice=ticket-created")

	message := draftFields("Maintenance", "The server restarts at 02:00.")
	welcomeText := url.Values{"subject": {"Welcome"}, "message": {"Hello |username|."}}
	copyAddress := url.Values{"copy_enabled": {"on"}, "copy_address": {"copies@example.com"}}
	asHostco := []actingStep{
		{pattern: "POST /appearance", fields: url.Values{"return_to": {"/reseller"}}, what: "Change the appearance", doneFor: "hostco"},
		// The ticket hostco sends to the admins is number 2.
		{pattern: "POST /reseller/contact-admin", fields: message, what: "Create a ticket", doneFor: "hostco"},
		{pattern: "POST /reseller/messages/{number}/reply", in: "2", fields: replyFields("Any news?"), what: "Reply to ticket 2", doneFor: "hostco"},
		{pattern: "POST /reseller/messages/copy-address", fields: copyAddress, what: "Save the copy address", doneFor: "hostco"},
		// hostco received no message: a tick that names none deletes nothing and leaves no entry.
		{pattern: "POST /reseller/messages/delete", fields: url.Values{"ticked": {"1"}}},
		{pattern: "POST /reseller/support/{number}/status", in: "1", fields: url.Values{"status": {"closed"}}, what: "Set the status of ticket 1", doneFor: "hostco"},
		// The answer opens the ticket again, for alice's reply further down.
		{pattern: "POST /reseller/support/{number}/reply", in: "1", fields: answerFields("Try again now.", "open"), what: "Answer ticket 1", doneFor: "hostco"},
		{pattern: "POST /reseller/support/options", fields: url.Values{"tickets_enabled": {"on"}, "text_when_off": {"Call us."}}, what: "Save the ticket options", doneFor: "hostco"},
		// The message to every user is number 3.
		{pattern: "POST /reseller/message-all-users", fields: message, what: "Send a message to users", doneFor: "hostco"},
		{pattern: "POST /reseller/ips/share", fields: url.Values{"ticked": {thirdIP}}, what: "Share the IP address " + thirdIP, doneFor: "hostco"},
		{pattern: "POST /reseller/ips/free", fields: url.Values{"ticked": {thirdIP}}, what: "Free the IP address " + thirdIP, doneFor: "hostco"},
		{pattern: "POST /reseller/users/message", fields: url.Values{"ticked": {"alice"}}},
		{pattern: "POST /reseller/users/message/send", fields: messageTo("Maintenance", "alice"), what: "Send a message to users", doneFor: "hostco"},
		{pattern: "POST /reseller/users/welcome-message", fields: welcomeText, what: "Save the welcome message of users", doneFor: "hostco"},
		{pattern: "POST /reseller/users/welcome-message/reset", what: "Reset the welcome message of users", doneFor: "hostco"},
		{pattern: "POST /reseller/users/create", fields: accountFields("newuser", userPackage), what: "Create user newuser", doneFor: "newuser", alsoWhat: "Add domain newuser.example.org"},
		{pattern: "POST /reseller/name-servers/create", fields: url.Values{"ticked": {secondIP, thirdIP}, "domain": {"newuser.example.org"}}, what: "Create name servers of newuser.example.org", doneFor: "hostco"},
		{pattern: "POST /reseller/name-servers/delete", fields: url.Values{"ticked": {secondIP}}, what: "Delete the name servers of newuser.example.org", doneFor: "hostco"},
		{pattern: "POST /reseller/users/suspend", fields: url.Values{"ticked": {"newuser"}}, what: "Suspend user newuser", doneFor: "newuser"},
		{pattern: "POST /reseller/users/suspend", fields: url.Values{"ticked": {"newuser"}}, what: "Unsuspend user newuser", doneFor: "newuser"},
		{pattern: "POST /reseller/users/{username}/modify", in: "newuser", fields: limitValues(), what: "Modify user newuser", doneFor: "newuser"},
		{pattern: "POST /reseller/users/{username}/comments", in: "newuser", fields: url.Values{"comment": {"Pays late."}}, what: "Save the comments on user newuser", doneFor: "newuser"},
		{pattern: "POST /reseller/passwords", fields: setPasswordFields("newuser", "a new long password"), what: "Set the password of newuser", doneFor: "newuser"},
		{pattern: "POST /reseller/users/delete", fields: confirmedDelete("newuser"), what: "Delete user newuser", doneFor: "newuser"},
		{pattern: "POST /reseller/user-packages/add", fields: packageFields("Extra"), what: "Add user package Extra", doneFor: "hostco"},
		{pattern: "POST /reseller/user-packages/edit/{name}", in: "Extra", fields: limitValues(), what: "Edit user package Extra", doneFor: "hostco"},
		{pattern: "POST /reseller/user-packages/delete", fields: url.Values{"ticked": {"Extra"}}, what: "Delete user package Extra", doneFor: "hostco"},
		{pattern: "POST /sign-out", what: "Sign out", doneFor: "hostco"},
	}
	// alice needs an address before it can have a domain, and DNS control for its zone.
	panel.putAddress(fourthIP, ips.Owned, "hostco", "alice")
	panel.giveAliceDNSControl()
	panel.giveAliceSSL()
	panel.home.put("alice", "site", fileEntry("index.html", 405, "644"))
	panel.home.putFile("alice", "site/index.html", "<p>hi</p>")
	asAlice := []actingStep{
		{pattern: "POST /user/domains/add", fields: url.Values{"domain": {"alice.example.org"}, "php_version": {"8.5"}}, what: "Add domain alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/suspend", fields: url.Values{"ticked": {"alice.example.org"}}, what: "Suspend domain alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/suspend", fields: url.Values{"ticked": {"alice.example.org"}}, what: "Unsuspend domain alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/subdomains/create", in: "alice.example.org", fields: url.Values{"subdomain": {"blog"}}, what: "Create subdomain blog.alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/subdomains/delete", in: "alice.example.org", fields: url.Values{"ticked": {"blog"}}, what: "Delete subdomains of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/pointers/add", in: "alice.example.org", fields: url.Values{"pointer": {"alice.example.net"}}, what: "Add pointer alice.example.net to alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/pointers/delete", in: "alice.example.org", fields: url.Values{"ticked": {"alice.example.net"}}, what: "Delete pointers of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/redirects/add", in: "alice.example.org", fields: url.Values{"path": {"/old"}, "destination": {"https://example.net/"}, "code": {"301"}}, what: "Add redirect /old to alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/redirects/delete", in: "alice.example.org", fields: url.Values{"ticked": {"/old"}}, what: "Delete redirects of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mime-types/add", in: "alice.example.org", fields: url.Values{"mime_type": {"text/x-example"}, "extensions": {"abc"}}, what: "Add mime type text/x-example to alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mime-types/delete", in: "alice.example.org", fields: url.Values{"ticked": {"text/x-example"}}, what: "Delete mime types of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/handlers/add", in: "alice.example.org", fields: url.Values{"handler": {"server-parsed"}, "extensions": {"shtml"}}, what: "Add handler server-parsed to alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/handlers/delete", in: "alice.example.org", fields: url.Values{"ticked": {"server-parsed"}}, what: "Delete handlers of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/cron-jobs/add", in: "alice.example.org", fields: cronJobFields("0", "date"), what: "Add a cron job", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/cron-jobs/delete", in: "alice.example.org", fields: url.Values{"ticked": {"1"}}, what: "Delete cron jobs", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/monitoring/checks/add", in: "alice.example.org", fields: checkFormFields("Home", "https://alice.example.org/"), what: "Add check Home", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/monitoring/checks/{number}/edit", in: "alice.example.org", number: "1", fields: checkFormFields("Home page", "https://alice.example.org/"), what: "Change check Home page", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/monitoring/checks/test", in: "alice.example.org", fields: checkFormFields("", "https://alice.example.org/")},
		{pattern: "POST /user/domains/{domain}/monitoring/checks/pause", in: "alice.example.org", fields: url.Values{"check": {"1"}}, what: "Pause check Home page", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/monitoring/checks/delete", in: "alice.example.org", fields: url.Values{"check": {"1"}}, what: "Delete check Home page", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/monitoring/mail", in: "alice.example.org", what: "Turn the mail of the checks off", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/protected-directories/protect", in: "alice.example.org", fields: url.Values{"path": {"members"}, "protect": {"on"}, "prompt": {"Members only"}, "user": {"betauser"}, "password": {"a long password"}}, what: "Protect /domains/alice.example.org/public_html/members", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/protected-directories/users/delete", in: "alice.example.org", fields: url.Values{"path": {"members"}, "ticked": {"betauser"}}, what: "Delete users of /domains/alice.example.org/public_html/members", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/protected-directories/protect", in: "alice.example.org", fields: url.Values{"path": {"members"}}, what: "Remove the protection of /domains/alice.example.org/public_html/members", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/error-pages/{code}", in: "alice.example.org", fields: url.Values{"text": {"Not here."}}, what: "Save error page 404 of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/error-pages/{code}/reset", in: "alice.example.org", what: "Reset error page 404 of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/php", in: "alice.example.org", fields: phpFields(), what: "Save PHP settings of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/php/reset", in: "alice.example.org", what: "Reset PHP settings of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/ssl/create", in: "alice.example.org", fields: subjectFields("request"), what: "Create certificate request for alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/ssl/paste", in: "alice.example.org", fields: url.Values{"text": {pairFor(t, "alice.example.org")}}, what: "Store certificate for alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/ssl/ca", in: "alice.example.org", what: "Store CA certificates for alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/ssl", in: "alice.example.org", fields: url.Values{"choice": {"server"}}, what: "Use the server's certificate for alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/ssl/renew", in: "alice.example.org", what: "Request certificate for alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/ftp/create", in: "alice.example.org", fields: ftpFields("web", "domain"), what: "Create FTP account web@alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/ftp/accounts/{local}", in: "alice.example.org", fields: ftpFields("", "ftp"), what: "Modify FTP account web@alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/ftp/delete", in: "alice.example.org", fields: url.Values{"ticked": {"web"}}, what: "Delete FTP accounts of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/ftp/anonymous", in: "alice.example.org", fields: url.Values{"welcome": {""}}, what: "Save anonymous FTP settings of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/ftp/main", fields: url.Values{"password": {ftpPassword}}, what: "Modify FTP account alice", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/accounts/create", in: "alice.example.org", fields: mailboxFields("info", "0"), what: "Create mail account info@alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/accounts/{mailbox}", in: "alice.example.org", fields: url.Values{"size": {"20"}}, what: "Modify mail account info@alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/catch-all", in: "alice.example.org", fields: url.Values{"catch_all": {"ignore"}}, what: "Set catch-all of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/forwarders/create", in: "alice.example.org", fields: forwarderFields("sales", "a@example.net"), what: "Create forwarder sales@alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/forwarders/{forwarder}", in: "alice.example.org", fields: forwarderFields("", ":blackhole:"), what: "Modify forwarder sales@alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/forwarders/delete", in: "alice.example.org", fields: url.Values{"ticked": {"sales"}}, what: "Delete forwarders of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/autoresponders/create", in: "alice.example.org", fields: autoresponderFields("sales", "Away."), what: "Create autoresponder sales@alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/autoresponders/{autoresponder}", in: "alice.example.org", fields: autoresponderFields("", "Back."), what: "Modify autoresponder sales@alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/autoresponders/delete", in: "alice.example.org", fields: url.Values{"ticked": {"sales"}}, what: "Delete autoresponders of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/vacations/create", in: "alice.example.org", fields: vacationFields("info", "Away."), what: "Create vacation message for info@alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/vacations/{mailbox}", in: "alice.example.org", fields: vacationFields("", "Back."), what: "Modify vacation message for info@alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/vacations/delete", in: "alice.example.org", fields: url.Values{"ticked": {"info"}}, what: "Delete vacation messages of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/spam/blocks/create", in: "alice.example.org", fields: url.Values{"kind": {"word"}, "value": {"lottery"}}, what: "Add block to alice.example.org", doneFor: "alice"},
		// The block is the first of the server, so its number is 1.
		{pattern: "POST /user/domains/{domain}/mail/spam/blocks/delete", in: "alice.example.org", fields: url.Values{"ticked": {"1"}}, what: "Delete blocks of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mail/spam/adult", in: "alice.example.org", fields: url.Values{"adult": {"on"}}, what: "Set adult filter of alice.example.org", doneFor: "alice"},
		// The first delete asks for the word and changes nothing.
		{pattern: "POST /user/domains/{domain}/mail/accounts/delete", in: "alice.example.org", fields: url.Values{"ticked": {"info"}}},
		{pattern: "POST /user/domains/{domain}/mail/accounts/delete", in: "alice.example.org", fields: confirmedMailDelete("info"), what: "Delete mail accounts of alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/mail/main", fields: url.Values{"password": {mailPassword}, "domain": {"alice.example.org"}}, what: "Set password of the account's mailbox", doneFor: "alice"},
		{pattern: "POST /user/databases/create", fields: databaseFields("shop", "shop"), what: "Create database alice_shop", doneFor: "alice"},
		{pattern: "POST /user/databases/{database}/users/create", in: "alice_shop", fields: databaseUserFields("report"), what: "Create database user alice_report", doneFor: "alice"},
		{pattern: "POST /user/databases/{database}/users/{user}/password", in: "alice_shop", fields: url.Values{"password": {newDatabasePassword}}, what: "Change password of database user alice_report", doneFor: "alice"},
		{pattern: "POST /user/databases/{database}/users/delete", in: "alice_shop", fields: url.Values{"ticked": {"alice_report"}}, what: "Delete database users of alice_shop", doneFor: "alice"},
		// An export's and an import's own entries are the jobs', which end in the background.
		{pattern: "POST /user/databases/{database}/export", in: "alice_shop", what: "Export database alice_shop", doneFor: "alice", afterwards: panel.backups.Wait},
		{pattern: "POST /user/databases/{database}/import", in: "alice_shop", fields: url.Values{"path": {"site/dump.sql"}}, what: "Import into database alice_shop", doneFor: "alice", afterwards: panel.backups.Wait},
		// Delete asks for the word first, which changes nothing and is not written down.
		{pattern: "POST /user/databases/delete", fields: url.Values{"ticked": {"alice_shop"}}},
		{pattern: "POST /user/databases/delete", fields: confirmedDelete("alice_shop"), what: "Delete database alice_shop", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/statistics/email", in: "alice.example.org", fields: url.Values{"email": {"alice@example.net"}}, what: "Change the own e-mail address", doneFor: "alice"},
		// The file manager's entries name no file: a file name is text someone typed.
		{pattern: "POST /user/files/folder", fields: url.Values{"path": {"site"}, "name": {"new"}}, what: "Create a folder", doneFor: "alice"},
		{pattern: "POST /user/files/file", fields: url.Values{"path": {"site"}, "name": {"new.html"}}, what: "Create a file", doneFor: "alice"},
		{pattern: "POST /user/files/rename", fields: url.Values{"path": {"site/index.html"}, "new_name": {"main.html"}}, what: "Rename a file or folder", doneFor: "alice"},
		{pattern: "POST /user/files/duplicate", fields: url.Values{"path": {"site"}, "name": {"index.html"}}, what: "Copy files", doneFor: "alice"},
		{pattern: "POST /user/files/permission", fields: url.Values{"path": {"site"}, "ticked": {"index.html"}, "mode": {"600"}}, what: "Set permissions", doneFor: "alice"},
		{pattern: "POST /user/files/move", fields: url.Values{"path": {"site"}, "ticked": {"index.html"}, "to": {"/"}}, what: "Move files", doneFor: "alice"},
		{pattern: "POST /user/files/copy", fields: url.Values{"path": {"site"}, "ticked": {"index.html"}, "to": {"/"}}, what: "Copy files", doneFor: "alice"},
		// Delete asks for the word first, which changes nothing and is not written down.
		{pattern: "POST /user/files/delete", fields: url.Values{"path": {"site"}, "ticked": {"index.html"}}},
		{pattern: "POST /user/files/delete", fields: url.Values{"path": {"site"}, "ticked": {"index.html"}, "confirmation": {"index.html"}}, what: "Delete files", doneFor: "alice"},
		{pattern: "POST /user/files/edit", fields: url.Values{"path": {"site/index.html"}, "name": {"index.html"}, "text": {"<p>hi</p>"}}, what: "Save a file", doneFor: "alice"},
		{pattern: "POST /user/files/upload", fields: url.Values{"path": {"site"}}, uploaded: map[string]string{"secret-name.txt": "data"}, what: "Upload files", doneFor: "alice"},
		// The process was listed by the read of Resource usage before these steps.
		{pattern: "POST /user/resources/stop", fields: stopFields(aliceImport), what: "Stop process 48213 of alice", doneFor: "alice"},
	}
	// A deployment runs in the background; "again" needs the first to have ended with a commit.
	deploying := []actingStep{
		{pattern: "POST /user/domains/{domain}/deployments/edit", in: "alice.example.org", fields: repositoryFields(gitHubAddress), what: "Change a repository", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/deployments/key", in: "alice.example.org", what: "Make a deploy key", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/deployments/script", in: "alice.example.org", fields: url.Values{"script": {"npm ci"}}, what: "Save a deploy script", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/deployments/deploy", in: "alice.example.org", what: "Deploy a site", doneFor: "alice"},
	}
	afterDeploying := []actingStep{
		{pattern: "POST /user/domains/{domain}/deployments/{number}/again", in: "alice.example.org", number: "1", what: "Deploy a site again from deployment 1", doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/deployments/remove", in: "alice.example.org", what: "Remove a deployment", doneFor: "alice"},
	}
	// A backup's own entry is the job's, which ends in the background.
	backingUp := []actingStep{
		{pattern: "POST /user/backups/create", fields: allParts(), what: "Back up alice", doneFor: "alice", afterwards: panel.backups.Wait},
		{pattern: "POST /user/backups/restore", fields: restoreForm(testBackup, backupfile.PartDomainsDirectory), what: "Restore alice from a backup", doneFor: "alice", afterwards: panel.backups.Wait},
		{pattern: "POST /user/backups/delete", fields: url.Values{"file": {testBackup}}, what: "Delete a backup", doneFor: "alice"},
	}
	// What follows the zone pages, whose steps name records by the numbers they got with the domain.
	asAliceAfterHerZone := []actingStep{
		// Delete asks for the word first, which changes nothing and is not written down.
		{pattern: "POST /user/domains/delete", fields: url.Values{"ticked": {"alice.example.org"}}},
		{pattern: "POST /user/domains/delete", fields: confirmedDelete("alice.example.org"), what: "Delete domain alice.example.org", doneFor: "alice"},
		{pattern: "POST /user/messages/create", fields: message, what: "Create a ticket", doneFor: "alice"},
		{pattern: "POST /user/messages/{number}/reply", in: "1", fields: replyFields("Works."), what: "Reply to ticket 1", doneFor: "alice"},
		{pattern: "POST /user/messages/copy-address", fields: copyAddress, what: "Save the copy address", doneFor: "alice"},
		{pattern: "POST /user/messages/delete", fields: url.Values{"ticked": {"3"}}, what: "Delete message 3", doneFor: "alice"},
	}
	// Somebody who works as another account does not go on to a third, and the routes about
	// the account's own way in are for its owner.
	refused := []actingStep{
		{pattern: "POST /reseller/users/{username}/sign-in-as", in: "alice"},
		{pattern: "POST /user/password", fields: url.Values{"current_password": {passwordOf("hostco")}, "password": {"a new long password"}, "repeat_password": {"a new long password"}}},
		{pattern: "POST /user/devices/sign-out"},
		{pattern: "POST /user/devices/sign-out-others"},
		{pattern: "POST /user/two-step/start"},
		{pattern: "POST /user/two-step"},
		{pattern: "POST /user/two-step/off"},
		{pattern: "POST /user/two-step/recovery-codes"},
		{pattern: "POST /user/api-tokens/create"},
		{pattern: "POST /user/api-tokens/revoke", fields: url.Values{"token": {"1"}}},
	}

	covered := map[string]bool{}
	run := func(visitor *visitor, startedBy string, steps []actingStep) {
		t.Helper()
		count := len(panel.logged())
		for _, step := range steps {
			covered[step.pattern] = true
			if answer := visitor.send(step.request()); answer.Code >= http.StatusBadRequest {
				t.Fatalf("%s as %s: status %d: %s", step.path(), startedBy, answer.Code, answer.Body)
			}
			if step.afterwards != nil {
				step.afterwards()
			}
			var want []logged
			if step.what != "" {
				want = []logged{did(step.what, step.doneFor, startedBy)}
			}
			if step.alsoWhat != "" {
				want = append(want, did(step.alsoWhat, step.doneFor, startedBy))
			}
			count = wantLoggedNext(t, panel, count, step.path()+" as "+startedBy, want...)
		}
	}

	// hostco's name servers need a second address of its own.
	if _, err := panel.database.Exec("UPDATE ips SET reseller = 'hostco' WHERE address = ?", secondIP); err != nil {
		t.Fatal(err)
	}
	inHostco := panel.visitorAs("boss")
	wantRedirect(t, inHostco.post("/admin/resellers/hostco/sign-in-as", nil), "/")
	wantLogged(t, panel, "signing in as hostco", did("Sign in as hostco", "hostco", "boss"))
	before := panel.state()
	for _, step := range refused {
		covered[step.pattern] = true
		wantStatus(t, inHostco.post(step.path(), step.fields), http.StatusForbidden)
	}
	if panel.state() != before {
		t.Error("a route an acting session is refused changed what is stored")
	}
	run(inHostco, "boss as hostco", asHostco)

	inAlice := panel.visitorAs("hostco")
	wantRedirect(t, inAlice.post("/reseller/users/alice/sign-in-as", nil), "/")
	panel.runningProcesses(aliceImport)
	inAlice.get("/user/resources")
	run(inAlice, "hostco as alice", asAlice)
	panel.backupRoot.result = rootapi.BackupResult{File: testBackup}
	panel.putBackups("alice", fileEntry(testBackup, 100, "600"))
	panel.putBackupFile(testBackup, backupfile.Manifest{Username: "alice", Parts: []string{backupfile.PartDomainsDirectory}})
	run(inAlice, "hostco as alice", backingUp)
	panel.addGitHub()
	panel.answerDeployments(rootapi.DeployResult{EndedWell: true, Commit: testCommit})
	run(inAlice, "hostco as alice", deploying)
	panel.deployments.Wait()
	run(inAlice, "hostco as alice", afterDeploying)
	panel.deployments.Wait()
	run(inAlice, "hostco as alice", panel.zoneStepsOfAlice())
	run(inAlice, "hostco as alice", asAliceAfterHerZone)

	// The pages that do what they do through the API leave the Activity log to it, so the
	// page table does not name them.
	belowAdminLevel := []string{
		"POST /appearance", "POST /sign-out", "POST /reseller/users/{username}/sign-in-as",
		"POST /user/password", "POST /user/devices/sign-out", "POST /user/devices/sign-out-others",
		"POST /user/two-step/start", "POST /user/two-step", "POST /user/two-step/off", "POST /user/two-step/recovery-codes",
		"POST /user/api-tokens/create", "POST /user/api-tokens/revoke",
		"POST /reseller/users/suspend", "POST /reseller/users/delete", "POST /reseller/users/{username}/modify",
		"POST /reseller/users/{username}/comments", "POST /reseller/passwords",
		"POST /reseller/user-packages/add", "POST /reseller/user-packages/delete", "POST /reseller/user-packages/edit/{name}",
		"POST /reseller/users/create", "POST /reseller/users/welcome-message", "POST /reseller/users/welcome-message/reset",
		"POST /reseller/users/message", "POST /reseller/users/message/send", "POST /reseller/message-all-users",
		"POST /reseller/support/{number}/reply", "POST /reseller/support/{number}/status", "POST /reseller/support/options",
		"POST /reseller/contact-admin", "POST /reseller/messages/delete", "POST /reseller/messages/copy-address", "POST /reseller/messages/{number}/reply",
		"POST /user/messages/create", "POST /user/messages/delete", "POST /user/messages/copy-address", "POST /user/messages/{number}/reply",
		"POST /reseller/ips/share", "POST /reseller/ips/free", "POST /reseller/name-servers/create", "POST /reseller/name-servers/delete",
	}
	for pattern := range activityPhrases {
		if !strings.HasPrefix(pattern, "POST /admin/") {
			belowAdminLevel = append(belowAdminLevel, pattern)
		}
	}
	slices.Sort(belowAdminLevel)
	if tried := slices.Sorted(maps.Keys(covered)); !slices.Equal(tried, belowAdminLevel) {
		t.Errorf("the test tries the routes\n%v, the POST routes below Admin level are\n%v", tried, belowAdminLevel)
	}
}

// zoneStepsOfAlice are the POST routes of the zone pages of alice.example.org as an acting
// session uses them: each deletes a record the domain was made with.
func (panel *testPanel) zoneStepsOfAlice() []actingStep {
	panel.t.Helper()
	const domain = "alice.example.org"
	return []actingStep{
		{pattern: "POST /user/domains/{domain}/dns/add", in: domain, fields: url.Values{"name": {"shop"}, "type": {"A"}, "value": {fourthIP}}, what: "Add DNS record to " + domain, doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/dns/delete", in: domain, fields: ticked(panel.recordNumber(domain, "ftp", "A")), what: "Delete DNS records of " + domain, doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mx/add", in: domain, fields: url.Values{"mail_server": {"mail2.example.net."}, "priority": {"20"}}, what: "Add MX record to " + domain, doneFor: "alice"},
		{pattern: "POST /user/domains/{domain}/mx/delete", in: domain, fields: ticked(panel.recordNumber(domain, "", "MX")), what: "Delete MX records of " + domain, doneFor: "alice"},
	}
}
