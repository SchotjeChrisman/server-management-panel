package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mail"
	"serverpanel/internal/rootapi"
)

const (
	mailList           = "/user/domains/alice.example.org/mail/accounts"
	createMailRoute    = mailList + "/create"
	deleteMailRoute    = mailList + "/delete"
	mailPassword       = "correct-horse-battery"
	otherMailPassword  = "another-password-1"
	mainMailbox        = "/user/mail/main?domain=alice.example.org"
	mailboxCreatedText = " can receive mail now"
)

func mailboxFields(name, size string) url.Values {
	return url.Values{"name": {name}, "password": {mailPassword}, "size": {size}}
}

// confirmedMailDelete is a delete of these mailboxes of alice.example.org with the word its
// question asks for: the address of one, or "delete".
func confirmedMailDelete(names ...string) url.Values {
	addresses := make([]string, len(names))
	for position, name := range names {
		addresses[position] = name + "@alice.example.org"
	}
	return url.Values{"ticked": names, "confirmation": {accounts.ConfirmationWord(addresses)}}
}

// aliceWithMailboxes is alice with the domain alice.example.org and these mailboxes, made as the
// page makes them.
func (panel *testPanel) aliceWithMailboxes(names ...string) *visitor {
	panel.t.Helper()
	alice := panel.aliceWithDomains("alice.example.org")
	for _, name := range names {
		answer := alice.post(createMailRoute, mailboxFields(name, "0"))
		wantStatus(panel.t, answer, http.StatusOK)
		wantAll(panel.t, answer.Body.String(), name+"@alice.example.org"+mailboxCreatedText)
	}
	return alice
}

func (panel *testPanel) exec(statement string, values ...any) {
	panel.t.Helper()
	if _, err := panel.database.Exec(statement, values...); err != nil {
		panel.t.Fatal(err)
	}
}

// E-mail accounts as drawn on 113: the account's own mailbox first and without a tick box, then
// the domain's by name, each with what it holds and "change"; one that is not finished says so.
func TestMailAccountsPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailboxes("sales")
	panel.exec("INSERT INTO mailboxes (domain, name, size_mb, not_finished, created, last_sign_in) VALUES ('alice.example.org', 'info', 5120, 0, 0, ?), ('alice.example.org', 'shop', 0, 1, 0, 0)",
		time.Date(2025, time.December, 3, 9, 0, 0, 0, time.Local).Unix())
	panel.rootService.lock.Lock()
	panel.rootService.mailUsage = map[string]int64{"alice": 3481, "info": 214748365}
	panel.rootService.lock.Unlock()
	page := alice.get(mailList).Body.String()
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">E-mail accounts</h1>`,
		`href="/user/domains/alice.example.org/mail/accounts/create"`, "Create mail account",
		`formaction="/user/domains/alice.example.org/mail/accounts/delete"`, "Delete selected",
		"1 - 4 of 4",
		cellOf("Account", "alice@alice.example.org"), cellOf("Used", "3.4 KB"), cellOf("Last sign-in", "Never"),
		cellOf("Password", `<a href="/user/mail/main?domain=alice.example.org">change</a>`),
		rowOf("info"), cellOf("Account", "info@alice.example.org"), cellOf("Used", "205 MB of 5 GB"), cellOf("Last sign-in", "3 December 2025"),
		cellOf("Password", `<a href="/user/domains/alice.example.org/mail/accounts/info">change</a>`),
		rowOf("sales"), cellOf("Account", "sales@alice.example.org"), cellOf("Used", "-"),
		rowOf("shop"), cellOf("Account", "shop@alice.example.org"), cellOf("Password", statusLabel("pf-m-red", "Not finished")),
		"alice@alice.example.org belongs to the account and cannot be deleted.",
	)
	wantNone(t, page, rowOf("alice"), "Open webmail", "pf-v6-c-alert pf-m-warning")
}

// Rule: a mailbox's last sign-in reads "Today 12:31" today, "3 December" earlier this year, with
// the year before it, and "Never" when there was none.
func TestLastSignInText(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 14, 13, 2, 0, 0, time.Local)
	for _, test := range []struct {
		moment time.Time
		want   string
	}{
		{time.Time{}, "Never"},
		{time.Date(2026, time.December, 14, 12, 31, 0, 0, time.Local), "Today 12:31"},
		{time.Date(2026, time.December, 3, 23, 59, 0, 0, time.Local), "3 December"},
		{time.Date(2025, time.December, 3, 8, 0, 0, 0, time.Local), "3 December 2025"},
	} {
		if got := lastSignInText(test.moment, now); got != test.want {
			t.Errorf("%s reads %q, want %q", test.moment, got, test.want)
		}
	}
}

func TestUsedText(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		mailbox mail.Mailbox
		want    string
	}{
		{mail.Mailbox{}, "-"},
		{mail.Mailbox{SizeMB: 50}, "-"},
		{mail.Mailbox{IsUsageKnown: true}, "0 B"},
		{mail.Mailbox{UsedBytes: 3481, IsUsageKnown: true}, "3.4 KB"},
		{mail.Mailbox{UsedBytes: 1 << 20, SizeMB: 10, IsUsageKnown: true}, "1 MB of 10 MB"},
	} {
		if got := usedText(test.mailbox); got != test.want {
			t.Errorf("%+v is shown as %q, want %q", test.mailbox, got, test.want)
		}
	}
}

// Create mail account as drawn on 114, and its answer as drawn on 115: the settings of the new
// mailbox for a mail program.
func TestCreateMailAccount(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantInOrder(t, alice.get(createMailRoute).Body.String(),
		`<a href="/user/domains/alice.example.org/mail/accounts" class="pf-v6-c-breadcrumb__link">E-mail accounts</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Create mail account</h1>`,
		`action="/user/domains/alice.example.org/mail/accounts/create"`,
		"Username", `name="name" value="" autocomplete="off" required`, "<span>@alice.example.org</span>",
		"A name that a mail account or forwarder already has cannot be used.",
		"Password", `<input type="password" id="field-password" name="password" autocomplete="new-password" required>`,
		"Mailbox size (MB)", `name="size" value="0"`, "0 means no limit.",
		"Create", `href="/user/domains/alice.example.org/mail/accounts"`, "Cancel",
	)

	asked := panel.rootService.requests()
	fields := mailboxFields("Info", "50")
	fields.Set("username", "hostco")
	answer := alice.post(createMailRoute, fields)
	wantStatus(t, answer, http.StatusOK)
	wantInOrder(t, answer.Body.String(),
		`<a href="/user/domains/alice.example.org/mail/accounts" class="pf-v6-c-breadcrumb__link">E-mail accounts</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Mail account created</h1>`,
		"info@alice.example.org can receive mail now",
		"Settings for the mail program",
		"Username", "<code>info@alice.example.org</code>",
		"Password", "The one just entered",
		"Incoming mail server", "<code>example.com</code>",
		"Outgoing mail server", "<code>example.com</code>",
		"Outgoing mail", "Needs authentication, with the same username and password",
		"Ports", "IMAP 993 or POP3 995 for incoming mail, 587 for outgoing mail, each with TLS.",
		`href="/user/domains/alice.example.org/mail/accounts"`, "Back to e-mail accounts",
	)
	wantNone(t, answer.Body.String(), mailPassword, "mail.alice.example.org", "signs its own certificate")
	want := "remove mail folders info of alice.example.org, write mail of alice.example.org [info:50], set the mail password of info@alice.example.org of alice"
	if got := panel.askedSince(asked); got != want {
		t.Errorf("creating asked the root service %q, want %q", got, want)
	}
	wantLoggedNext(t, panel, len(panel.logged())-1, "creating a mail account", did("Create mail account info@alice.example.org", "alice", "alice"))
	if rows := panel.rowsOf("mailboxes"); !strings.HasPrefix(rows, "alice.example.org info 50 0 ") {
		t.Errorf("the rows are %q", rows)
	}
}

// Rule: while the server has no hostname, the settings for the mail program name the domain's
// mail name.
func TestMailAccountCreatedWithoutHostname(t *testing.T) {
	t.Parallel()
	settings := mailAccountCreated("info@alice.example.org", "alice.example.org", "").Settings
	incoming := settings[slices.IndexFunc(settings, func(setting MailSetting) bool { return setting.Term == "Incoming mail server" })]
	if incoming.Value != "mail.alice.example.org" {
		t.Errorf("the incoming mail server is %q", incoming.Value)
	}
}

// Rule: a refused form comes back with the reason at its field, as typed and escaped, without the
// password, and changes nothing.
func TestCreateMailAccountRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailboxes("info")
	panel.exec("INSERT INTO mail_forwarders (domain, name, destination) VALUES ('alice.example.org', 'sales', 'a@example.net')")
	before, asked := panel.state(), panel.rootService.requests()
	for _, refused := range []struct {
		fields       url.Values
		field, error string
	}{
		{mailboxFields("info", "0"), "name", "This domain has a mail account or forwarder of that name already."},
		{mailboxFields("sales", "0"), "name", "This domain has a mail account or forwarder of that name already."},
		{mailboxFields(`<script>x</script>`, "0"), "name", ""},
		{mailboxFields("alice", "0"), "name", ""},
		{with(mailboxFields("shop", "0"), "password", "short"), "password", ""},
		{mailboxFields("shop", "-5"), "size", ""},
	} {
		answer := alice.post(createMailRoute, refused.fields)
		wantStatus(t, answer, statusRefusedForm)
		page := answer.Body.String()
		wantAll(t, page, fieldErrorMark(refused.field), refused.error, `<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Create mail account</h1>`)
		wantNone(t, page, "<script>x", mailPassword)
	}
	wantAll(t, alice.post(createMailRoute, mailboxFields(`<b>`, "7")).Body.String(), `name="name" value="&lt;b&gt;"`, `name="size" value="7"`)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused mailbox changed what is stored or asked the root service %q", panel.askedSince(asked))
	}
}

// Rule: when the mail server is not installed the mailbox is not kept and the pages say so; when
// a step fails otherwise the row stays not finished and the page names the mail server's reason.
func TestCreateMailAccountThatFails(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.rootService.failWriteMail = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	answer := alice.post(createMailRoute, mailboxFields("info", "0"))
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), mail.NotInstalledText, `name="name" value="info"`)
	if rows := panel.rowsOf("mailboxes"); rows != "" {
		t.Errorf("a mailbox without a mail server is stored: %q", rows)
	}

	panel.rootService.failWriteMail = nil
	panel.rootService.failMailPassword = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	answer = alice.post(createMailRoute, mailboxFields("info", "0"))
	wantStatus(t, answer, http.StatusInternalServerError)
	wantAll(t, answer.Body.String(), failureMessageMark, "The mail server did not finish the change; see Activity.")
	wantAll(t, alice.get(mailList).Body.String(), rowOf("info"), statusLabel("pf-m-red", "Not finished"))

	panel.rootService.failMailPassword = nil
	panel.rootService.failMailUsage = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	wantInOrder(t, alice.get(mailList).Body.String(), `id="page-title"`, "pf-v6-c-alert pf-m-warning", mail.NotInstalledText, cellOf("Account", "alice@alice.example.org"))
}

// Rule: the limit of e-mail accounts counts the account's own mailbox, and the home page and
// Statistics / logs show the real counts.
func TestMailAccountsLimitAndCounts(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailboxes("info", "sales")
	panel.exec(`UPDATE accounts SET limits = json_set(limits, '$.EmailAccounts', json('{"Unlimited":false,"Value":3}')) WHERE username = 'alice'`)
	refused := alice.post(createMailRoute, mailboxFields("more", "0"))
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), "This account has as many e-mail accounts as its limit allows.")

	wantAll(t, alice.get("/user").Body.String(), `<span class="pf-v6-c-description-list__text">E-mail accounts</span>`, ">3 of 3<")
	panel.exec("INSERT INTO mail_forwarders (domain, name, destination) VALUES ('alice.example.org', 'all', 'a@example.net')")
	wantInOrder(t, alice.get(statisticsPath).Body.String(),
		cellOf("Setting", "Subdomains"),
		cellOf("Setting", "E-mail accounts"), cellOf("alice.example.org", "3"), cellOf("Whole account", "3"), cellOf("Maximum usage", "3"),
		cellOf("Setting", "E-mail forwarders"), cellOf("alice.example.org", "1"), cellOf("Whole account", "1"),
		cellOf("Setting", "Autoresponders"), cellOf("alice.example.org", "0"),
	)
}

// Modify mail account as drawn on 116, and what it does: a new size, and a new password when one
// is typed.
func TestModifyMailAccount(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailboxes("info")
	const modify = mailList + "/info"
	wantInOrder(t, alice.get(modify).Body.String(),
		`<a href="/user/domains/alice.example.org/mail/accounts" class="pf-v6-c-breadcrumb__link">E-mail accounts</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Modify mail account</h1>`,
		"Account", `value="info@alice.example.org"`, "disabled",
		"New password", "Empty keeps the password.",
		"Mailbox size (MB)", `name="size" value="0"`, "0 means no limit.",
		"Update", "Cancel",
	)
	refused := alice.post(modify, url.Values{"password": {"short"}, "size": {"20"}})
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), fieldErrorMark("password"), `name="size" value="20"`)

	asked := panel.rootService.requests()
	wantRedirect(t, alice.post(modify, url.Values{"password": {""}, "size": {"20"}}), mailList+"?notice=mailbox-saved")
	wantRedirect(t, alice.post(modify, url.Values{"password": {otherMailPassword}, "size": {"20"}}), mailList+"?notice=mailbox-saved")
	want := "write mail of alice.example.org [info:20], set the mail password of info@alice.example.org of alice"
	if got := panel.askedSince(asked); got != want {
		t.Errorf("modifying asked the root service %q, want %q", got, want)
	}
	wantLoggedNext(t, panel, len(panel.logged())-2, "modifying a mail account",
		did("Modify mail account info@alice.example.org", "alice", "alice"), did("Modify mail account info@alice.example.org", "alice", "alice"))
	wantAll(t, alice.get(mailList+"?notice=mailbox-saved").Body.String(), "Mail account saved")
}

// Rule: the account's own mailbox has its own page, opened from a finished domain, where it sets
// the password alone; its way back is that domain's E-mail accounts.
func TestMainMailbox(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantInOrder(t, alice.get(mainMailbox).Body.String(),
		`<a href="/user/domains/alice.example.org/mail/accounts" class="pf-v6-c-breadcrumb__link">E-mail accounts</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Modify mail account</h1>`,
		"This mailbox signs in as alice, without a domain. It cannot sign in until a password is set here.",
		`action="/user/mail/main"`, `name="domain" value="alice.example.org"`, `value="alice"`, "New password",
		`href="/user/domains/alice.example.org/mail/accounts"`, "Cancel",
	)
	wantNone(t, alice.get(mainMailbox).Body.String(), `name="size"`)
	fields := url.Values{"password": {mailPassword}, "domain": {"alice.example.org"}, "username": {"hostco"}}
	refused := alice.post(mainMailboxPath, with(fields, "password", ""))
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), fieldErrorMark("password"))

	asked := panel.rootService.requests()
	wantRedirect(t, alice.post(mainMailboxPath, fields), mailList+"?notice=mailbox-saved")
	if got := panel.askedSince(asked); got != "set the mail password of alice of alice" {
		t.Errorf("setting the password asked the root service %q", got)
	}
	wantLoggedNext(t, panel, len(panel.logged())-1, "setting the password", did("Set password of the account's mailbox", "alice", "alice"))

	before := panel.state()
	for _, domain := range []string{"nobody.example.org", "bobby.example.org"} {
		wantStatus(t, alice.get(mainMailboxPath+"?domain="+domain), http.StatusForbidden)
		wantStatus(t, alice.post(mainMailboxPath, with(fields, "domain", domain)), http.StatusForbidden)
	}
	if panel.state() != before {
		t.Error("a refused password changed what is stored")
	}
}

// Rule (drawing 148): "Delete selected" asks for a typed word, the address of one mailbox or
// "delete" for several; only the right word deletes, the rows first and then the folders.
func TestDeleteMailAccounts(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailboxes("info", "sales", "shop")
	before, asked := panel.state(), panel.rootService.requests()
	wantRedirect(t, alice.post(deleteMailRoute, nil), mailList)
	question := alice.post(deleteMailRoute, url.Values{"ticked": {"info"}})
	wantStatus(t, question, http.StatusOK)
	wantInOrder(t, question.Body.String(),
		rowOf("info")+` aria-label="Select info@alice.example.org" checked>`,
		typedConfirmDialog,
		"Delete mail account info@alice.example.org?",
		`action="/user/domains/alice.example.org/mail/accounts/delete"`,
		`<input type="hidden" name="ticked" value="info">`,
		"Deletes the mail account and all mail in it. This cannot be undone.",
		"Type info@alice.example.org to confirm", "Delete mail account",
	)
	for _, word := range []string{"", "info", "delete"} {
		wrong := alice.post(deleteMailRoute, url.Values{"ticked": {"info"}, "confirmation": {word}})
		wantStatus(t, wrong, statusRefusedForm)
		wantAll(t, wrong.Body.String(), typedConfirmDialog, fieldErrorMark("confirmation"))
	}
	several := alice.post(deleteMailRoute, url.Values{"ticked": {"info", "sales"}})
	wantInOrder(t, several.Body.String(), typedConfirmDialog, "Delete 2 mail accounts?",
		"Deletes the 2 mail accounts and all mail in them. This cannot be undone.", "Type delete to confirm", "Delete mail accounts")
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Fatalf("asking for the word changed what is stored or asked %q", panel.askedSince(asked))
	}

	count := len(panel.logged())
	wantRedirect(t, alice.post(deleteMailRoute, confirmedMailDelete("info", "sales")), mailList+"?notice=mailboxes-deleted")
	want := "write mail of alice.example.org [shop:0], remove mail folders info+sales of alice.example.org"
	if got := panel.askedSince(asked); got != want {
		t.Errorf("deleting asked the root service %q, want %q", got, want)
	}
	wantLoggedNext(t, panel, count, "deleting mail accounts", did("Delete mail accounts of alice.example.org", "alice", "alice"))
	page := alice.get(mailList + "?notice=mailboxes-deleted").Body.String()
	wantAll(t, page, "Mail accounts deleted", rowOf("shop"))
	wantNone(t, page, rowOf("info"), rowOf("sales"))
}

// Rule: a delete of a name that is not a mailbox of the domain refuses the whole request before
// anything changes; more than 100 rows, or the address of the catch-all, are refused with the
// reason; a delete that is not written leaves the rows.
func TestDeleteMailAccountsRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailboxes("info")
	before, asked := panel.state(), panel.rootService.requests()
	for _, fields := range []url.Values{
		confirmedMailDelete("info", "nobody"),
		confirmedMailDelete("alice"),
		{"ticked": {"nobody"}},
	} {
		wantStatus(t, alice.post(deleteMailRoute, fields), http.StatusForbidden)
	}
	var many []string
	for number := range 101 {
		many = append(many, fmt.Sprintf("box%d", number))
	}
	tooMany := alice.post(deleteMailRoute, confirmedMailDelete(many...))
	wantStatus(t, tooMany, statusRefusedForm)
	wantAll(t, tooMany.Body.String(), "Tick at most 100 rows at a time.")
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused delete changed what is stored or asked %q", panel.askedSince(asked))
	}

	panel.exec("INSERT INTO mail_domains (domain, catch_all_kind, catch_all_address, adult) VALUES ('alice.example.org', 'address', 'info@alice.example.org', 0)")
	catchAll := alice.post(deleteMailRoute, confirmedMailDelete("info"))
	wantStatus(t, catchAll, statusRefusedForm)
	wantAll(t, catchAll.Body.String(), "The catch-all sends to this address. Change the catch-all first.", rowOf("info")+` aria-label="Select info@alice.example.org" checked>`)
	panel.exec("DELETE FROM mail_domains")

	panel.rootService.failWriteMail = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	failed := alice.post(deleteMailRoute, confirmedMailDelete("info"))
	wantStatus(t, failed, http.StatusInternalServerError)
	wantAll(t, failed.Body.String(), failureMessageMark, "The mail server did not finish the change; see Activity.", rowOf("info"))
	if !strings.HasPrefix(panel.rowsOf("mailboxes"), "alice.example.org info 0 0 ") {
		t.Errorf("a delete that was not written left the rows %q", panel.rowsOf("mailboxes"))
	}
}

// Rule: the pages say above everything when the domain's MX records name another server. Without
// a hostname the panel answers only on the loopback names; the mail package tests that note.
func TestMailNotes(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailboxes("info")
	elsewhere := "Mail for alice.example.org goes to another server: its MX records do not name this one."
	wantNone(t, alice.get(mailList).Body.String(), elsewhere)
	panel.exec("DELETE FROM dns_records WHERE domain = 'alice.example.org' AND type = 'MX'")
	panel.exec("INSERT INTO dns_records (domain, name, type, value, priority, subdomain) VALUES ('alice.example.org', '', 'MX', 'mx.other.example', 10, 0)")
	for _, page := range []string{mailList, createMailRoute, mailList + "/info", mainMailbox} {
		wantInOrder(t, alice.get(page).Body.String(), `id="page-title"`, "pf-v6-c-alert pf-m-warning", elsewhere, "What is set here works for mail that still arrives here.", "</form>")
	}

}

// Rule: every mail route needs a session, a finished domain of the session's account, and a name
// that is a finished mailbox of that domain; anything else is refused and changes nothing.
func TestMailRoutesOfAnotherAccountOrNoAccountAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailboxes("info")
	panel.exec("INSERT INTO mailboxes (domain, name, size_mb, not_finished, created) VALUES ('alice.example.org', 'shop', 0, 1, 0)")
	before, asked := panel.state(), panel.rootService.requests()
	panel.exec("UPDATE domains SET not_finished = 1 WHERE name = 'alice.example.org'")
	hostco, signedOut := panel.visitorAs("hostco"), panel.newVisitor()
	for _, visitor := range []*visitor{hostco, alice} {
		for _, domain := range []string{"alice.example.org", "nobody.example.org"} {
			pages := "/user/domains/" + domain + "/mail/accounts"
			for _, page := range []string{pages, pages + "/create", pages + "/info", "/user/mail/main?domain=" + domain} {
				wantStatus(t, visitor.get(page), http.StatusForbidden)
			}
			wantStatus(t, visitor.post(pages+"/create", mailboxFields("new", "0")), http.StatusForbidden)
			wantStatus(t, visitor.post(pages+"/info", url.Values{"size": {"1"}}), http.StatusForbidden)
			wantStatus(t, visitor.post(pages+"/delete", confirmedMailDelete("info")), http.StatusForbidden)
			wantStatus(t, visitor.post(mainMailboxPath, url.Values{"password": {mailPassword}, "domain": {domain}}), http.StatusForbidden)
		}
	}
	panel.exec("UPDATE domains SET not_finished = 0 WHERE name = 'alice.example.org'")
	for _, name := range []string{"nobody", "alice", "shop", "%3Cb%3E"} {
		wantStatus(t, alice.get(mailList+"/"+name), http.StatusForbidden)
		wantStatus(t, alice.post(mailList+"/"+name, url.Values{"size": {"1"}}), http.StatusForbidden)
	}
	for _, page := range []string{mailList, createMailRoute, mailList + "/info", mainMailbox} {
		wantRedirect(t, signedOut.get(page), "/sign-in")
	}
	wantRedirect(t, signedOut.post(createMailRoute, mailboxFields("new", "0")), "/sign-in")
	wantRedirect(t, signedOut.post(mailList+"/info", url.Values{"size": {"1"}}), "/sign-in")
	wantRedirect(t, signedOut.post(deleteMailRoute, confirmedMailDelete("info")), "/sign-in")
	wantRedirect(t, signedOut.post(mainMailboxPath, url.Values{"password": {mailPassword}}), "/sign-in")
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused request changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}
}

// Rule: the home page leads to E-mail accounts for the chosen domain while it is finished.
func TestHomeMailAccountsLinkFollowsTheChosenDomainBeingFinished(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	const homePage = "/user?domain=alice.example.org"
	link := `<a href="/user/domains/alice.example.org/mail/accounts">E-mail accounts</a>`
	wantAll(t, alice.get(homePage).Body.String(), link)
	panel.exec("UPDATE domains SET not_finished = 1 WHERE name = 'alice.example.org'")
	wantNone(t, alice.get(homePage).Body.String(), link)
}
