package mail

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
)

func typedMailbox(name, size string) TypedMailbox {
	return TypedMailbox{Name: name, Password: goodPassword, Size: size}
}

// Rule: a created mailbox starts from an empty folder, is written with the domain's mail and
// given its password, then its row is finished; the address is the job's subject.
func TestCreateMailbox(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	watcher := newWatcher()
	address, err := fixture.service.CreateMailbox(ctx, fixture.account("alice"), fixture.domain(aliceDomain), typedMailbox("Info", "50"), watcher)
	if err != nil {
		t.Fatal(err)
	}
	if address != "info@"+aliceDomain {
		t.Errorf("the address is %q", address)
	}
	fixture.wantRows(aliceDomain, "info:50")
	fixture.wantAsked("remove-folders alice "+aliceDomain+" info", "write alice "+aliceDomain+" [info:50]", "password alice info@"+aliceDomain+" password="+goodPassword)
	folder := mailrules.MailboxFolder("alice", aliceDomain, "info")
	if want := "info@" + aliceDomain + ": Remove folders " + folder + "; Write mail of " + aliceDomain + "; Set password of info@" + aliceDomain; watcher.jobs() != want {
		t.Errorf("the job is %q, want %q", watcher.jobs(), want)
	}
}

// Rule: a typed field that breaks a rule is refused at its field, and nothing changes.
func TestCreateMailboxRefusesTypedFields(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addForwarder(aliceDomain, "sales", "a@example.net")
	for _, test := range []struct {
		typed TypedMailbox
		field string
	}{
		{typedMailbox("", "0"), FieldName},
		{typedMailbox("bad name", "0"), FieldName},
		{typedMailbox("alice", "0"), FieldName},
		{typedMailbox("info", "0"), FieldName},
		{typedMailbox("sales", "0"), FieldName},
		{TypedMailbox{Name: "shop", Password: "short", Size: "0"}, FieldPassword},
		{typedMailbox("shop", "-1"), FieldSize},
		{typedMailbox("shop", "lots"), FieldSize},
	} {
		_, err := fixture.service.CreateMailbox(ctx, fixture.account("alice"), fixture.domain(aliceDomain), test.typed, newWatcher())
		var fieldError *accounts.FieldError
		if !errors.As(err, &fieldError) || fieldError.Field != test.field {
			t.Errorf("%+v answers %v, want a refusal at %q", test.typed, err, test.field)
		}
	}
	wantRefusedAt(t, func() error {
		_, err := fixture.service.CreateMailbox(ctx, fixture.account("alice"), fixture.domain(aliceDomain), typedMailbox("sales", "0"), newWatcher())
		return err
	}(), FieldName, "This domain has a mail account or forwarder of that name already.")
	fixture.wantRows(aliceDomain, "info:0")
	fixture.wantAsked()
}

// Rule: without a hostname nothing of the mail changes.
func TestMailNeedsHostname(t *testing.T) {
	t.Parallel()
	fixture := newFixtureWithHostname(t, "")
	fixture.addMailbox(aliceDomain, "info", 0, false)
	alice, domain := fixture.account("alice"), fixture.domain(aliceDomain)
	_, createErr := fixture.service.CreateMailbox(ctx, alice, domain, typedMailbox("shop", "0"), newWatcher())
	for _, err := range []error{
		createErr,
		fixture.service.ChangeMailbox(ctx, alice, domain, "info", typedMailbox("", "5"), newWatcher()),
		fixture.service.DeleteMailboxes(ctx, alice, domain, []string{"info"}, newWatcher()),
		fixture.service.SetMainPassword(ctx, alice, goodPassword, newWatcher()),
	} {
		wantRefusedAt(t, err, "", NoHostnameText)
	}
	if fixture.service.HasHostname() {
		t.Error("HasHostname is true without one")
	}
	fixture.wantRows(aliceDomain, "info:0")
	fixture.wantAsked()
}

// Rule: when the mail server is not installed the new row goes again; when a step fails
// otherwise it stays marked not finished; and the page says why in the mail server's words.
func TestCreateMailboxThatFails(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		failing, code, rows, reason string
	}{
		{writeDomain, rootapi.CodeUnreachable, "", ""},
		{writeDomain, rootapi.CodeExists, "shop:0*", "The mail server holds this domain or a name of it for another account."},
		{setPassword, rootapi.CodeInvalid, "shop:0*", "The mail server did not accept a name, a size or the password."},
		{setPassword, rootapi.CodeFailed, "shop:0*", "The mail server did not finish the change; see Activity."},
	} {
		fixture := newFixture(t)
		fixture.rootService.failures[test.failing] = refusedWith(test.code)
		_, err := fixture.service.CreateMailbox(ctx, fixture.account("alice"), fixture.domain(aliceDomain), typedMailbox("shop", "0"), newWatcher())
		if test.code == rootapi.CodeUnreachable {
			wantRefusedAt(t, err, "", NotInstalledText)
		} else {
			wantFailedWith(t, err, test.reason)
		}
		fixture.wantRows(aliceDomain, test.rows)
	}
}

// Rule: a mailbox that is not finished is listed and written, but cannot be changed.
func TestNotFinishedMailbox(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "shop", 10, true)
	domain := fixture.domain(aliceDomain)
	if _, err := fixture.service.Mailbox(ctx, domain, "shop"); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a not finished mailbox is opened with %v, want it refused", err)
	}
	if err := fixture.service.ChangeMailbox(ctx, fixture.account("alice"), domain, "shop", typedMailbox("", "5"), newWatcher()); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a not finished mailbox is changed with %v, want it refused", err)
	}
	if _, err := fixture.service.Mailbox(ctx, domain, "nobody"); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("an unknown mailbox is opened with %v, want it refused", err)
	}
	if _, err := fixture.service.CreateMailbox(ctx, fixture.account("alice"), domain, typedMailbox("info", "0"), newWatcher()); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("remove-folders alice "+aliceDomain+" info", "write alice "+aliceDomain+" [info:0 shop:10]", "password alice info@"+aliceDomain+" password="+goodPassword)
}

// Rule: the mail of a domain that is not finished, or of another account, is not changed.
func TestMailOfDomainThatIsNotFinished(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	_, err := fixture.service.CreateMailbox(ctx, fixture.account("alice"), fixture.domain(unfinished), typedMailbox("info", "0"), newWatcher())
	if !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a mailbox of a domain that is not finished answers %v, want it refused", err)
	}
	fixture.wantRows(unfinished, "")
	fixture.wantAsked()
}

// Rule: Change stores a new size and writes it, and sets a typed password; empty keeps it; an
// unchanged form runs no job.
func TestChangeMailbox(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 50, false)
	alice, domain := fixture.account("alice"), fixture.domain(aliceDomain)

	if err := fixture.service.ChangeMailbox(ctx, alice, domain, "info", TypedMailbox{Size: "50"}, newWatcher()); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked()

	if err := fixture.service.ChangeMailbox(ctx, alice, domain, "info", TypedMailbox{Size: "100"}, newWatcher()); err != nil {
		t.Fatal(err)
	}
	fixture.wantRows(aliceDomain, "info:100")
	fixture.wantAsked("write alice " + aliceDomain + " [info:100]")
	fixture.forgetAsked()

	if err := fixture.service.ChangeMailbox(ctx, alice, domain, "info", TypedMailbox{Password: otherPassword, Size: "100"}, newWatcher()); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("password alice info@" + aliceDomain + " password=" + otherPassword)

	wantRefusedAt(t, fixture.service.ChangeMailbox(ctx, alice, domain, "info", TypedMailbox{Password: "short", Size: "100"}, newWatcher()), FieldPassword, mailrules.CheckPassword("short").Error())
	var fieldError *accounts.FieldError
	if err := fixture.service.ChangeMailbox(ctx, alice, domain, "info", TypedMailbox{Size: ""}, newWatcher()); !errors.As(err, &fieldError) || fieldError.Field != FieldSize {
		t.Errorf("an empty size answers %v, want a refusal at the size", err)
	}
}

// Rule: when the new size is not written the old one is stored again; when it was written and
// the password failed, the new size stays.
func TestChangeMailboxThatFails(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 50, false)
	alice, domain := fixture.account("alice"), fixture.domain(aliceDomain)

	fixture.rootService.failures[writeDomain] = refusedWith(rootapi.CodeFailed)
	err := fixture.service.ChangeMailbox(ctx, alice, domain, "info", TypedMailbox{Password: otherPassword, Size: "100"}, newWatcher())
	wantFailedWith(t, err, "The mail server did not finish the change; see Activity.")
	fixture.wantRows(aliceDomain, "info:50")

	delete(fixture.rootService.failures, writeDomain)
	fixture.rootService.failures[setPassword] = refusedWith(rootapi.CodeFailed)
	err = fixture.service.ChangeMailbox(ctx, alice, domain, "info", TypedMailbox{Password: otherPassword, Size: "100"}, newWatcher())
	wantFailedWith(t, err, "The mail server did not finish the change; see Activity.")
	fixture.wantRows(aliceDomain, "info:100")
}

// Rule: the account's own mailbox is given its password under the username.
func TestSetMainPassword(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	watcher := newWatcher()
	if err := fixture.service.SetMainPassword(ctx, fixture.account("alice"), goodPassword, watcher); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("password alice alice password=" + goodPassword)
	if want := "alice: Set password of alice"; watcher.jobs() != want {
		t.Errorf("the job is %q, want %q", watcher.jobs(), want)
	}
	wantRefusedAt(t, fixture.service.SetMainPassword(ctx, fixture.account("alice"), "", newWatcher()), FieldPassword, mailrules.CheckPassword("").Error())
}

// Rule: Delete removes the rows with their vacation messages, writes the domain's mail and then
// removes the folders, in that order.
func TestDeleteMailboxes(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addMailbox(aliceDomain, "shop", 0, true)
	fixture.addMailbox(aliceDomain, "stays", 0, false)
	fixture.addVacation(aliceDomain, "info")
	fixture.addVacation(aliceDomain, "stays")
	watcher := newWatcher()
	err := fixture.service.DeleteMailboxes(ctx, fixture.account("alice"), fixture.domain(aliceDomain), []string{"shop", "info", "shop"}, watcher)
	if err != nil {
		t.Fatal(err)
	}
	fixture.wantRows(aliceDomain, "stays:0 vacations:stays")
	fixture.wantAsked("write alice "+aliceDomain+" [stays:0]", "remove-folders alice "+aliceDomain+" info+shop")
	folders := mailrules.MailboxFolder("alice", aliceDomain, "info") + ", " + mailrules.MailboxFolder("alice", aliceDomain, "shop")
	if want := aliceDomain + ": Write mail of " + aliceDomain + "; Remove folders " + folders; watcher.jobs() != want {
		t.Errorf("the job is %q, want %q", watcher.jobs(), want)
	}
}

// Rule: a delete with a name that is not a mailbox of the domain, more than 100 names, or the
// address the catch-all sends to, is refused whole and changes nothing.
func TestDeleteMailboxesRefused(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addMailbox(aliceDomain, "all", 0, false)
	fixture.addMailbox(alanDomain, "other", 0, false)
	fixture.addPointer(aliceDomain, "alice.example.com")
	alice, domain := fixture.account("alice"), fixture.domain(aliceDomain)

	for _, ticked := range [][]string{{"info", "other"}, {"alice"}} {
		if err := fixture.service.DeleteMailboxes(ctx, alice, domain, ticked, newWatcher()); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("deleting %q answers %v, want it refused", ticked, err)
		}
	}
	tooMany := make([]string, 101)
	for position := range tooMany {
		tooMany[position] = "info"
	}
	wantRefusedAt(t, fixture.service.DeleteMailboxes(ctx, alice, domain, tooMany, newWatcher()), "", "Tick at most 100 rows at a time.")

	for _, catchAll := range []string{"all@" + aliceDomain, "all@alice.example.com"} {
		fixture.exec("DELETE FROM mail_domains")
		fixture.setCatchAll(aliceDomain, CatchAllAddress, catchAll)
		err := fixture.service.DeleteMailboxes(ctx, alice, domain, []string{"info", "all"}, newWatcher())
		wantRefusedAt(t, err, "", "The catch-all sends to this address. Change the catch-all first.")
	}
	fixture.wantRows(aliceDomain, "all:0 info:0")
	fixture.wantAsked()

	// The same name at another domain is no address of this one.
	fixture.exec("UPDATE mail_domains SET catch_all_address = 'all@example.net'")
	if err := fixture.service.DeleteMailboxes(ctx, alice, domain, []string{"all"}, newWatcher()); err != nil {
		t.Errorf("deleting a mailbox the catch-all does not send to answers %v", err)
	}
}

// Rule: when the domain's mail is not written the rows are put back; when only the folders are
// not removed the rows stay "Not finished", and the page names the folders that are left, until
// a delete removes them.
func TestDeleteMailboxesThatFails(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 25, false)
	fixture.addVacation(aliceDomain, "info")
	alice, domain := fixture.account("alice"), fixture.domain(aliceDomain)

	fixture.rootService.failures[writeDomain] = refusedWith(rootapi.CodeUnreachable)
	wantRefusedAt(t, fixture.service.DeleteMailboxes(ctx, alice, domain, []string{"info"}, newWatcher()), "", NotInstalledText)
	fixture.wantRows(aliceDomain, "info:25 vacations:info")

	delete(fixture.rootService.failures, writeDomain)
	stopped := newWatcher()
	stopped.stopAt = 0
	if err := fixture.service.DeleteMailboxes(ctx, alice, domain, []string{"info"}, stopped); err == nil {
		t.Error("a stopped delete answers nothing")
	}
	fixture.wantRows(aliceDomain, "info:25 vacations:info")

	fixture.rootService.failures[removeFolders] = refusedWith(rootapi.CodeFailed)
	err := fixture.service.DeleteMailboxes(ctx, alice, domain, []string{"info"}, newWatcher())
	wantFailedWith(t, err, "The mail accounts no longer sign in, but their folders are still in the home: "+mailrules.MailboxFolder("alice", aliceDomain, "info")+". Delete them again.")
	fixture.wantRows(aliceDomain, "info:25*")

	delete(fixture.rootService.failures, removeFolders)
	if err := fixture.service.DeleteMailboxes(ctx, alice, domain, []string{"info"}, newWatcher()); err != nil {
		t.Fatal(err)
	}
	fixture.wantRows(aliceDomain, "")
}

// Rule: a delete cut off after the mailbox's lines are gone and before its folder is (a restart
// of panel-root or panel-web, or Stop) leaves the row "Not finished", so no new mailbox of that
// name is made over the old mail.
func TestDeleteMailboxesCutOffBeforeTheFolders(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 25, false)
	fixture.addVacation(aliceDomain, "info")
	alice, domain := fixture.account("alice"), fixture.domain(aliceDomain)

	cutOff := newWatcher()
	cutOff.stopAt = 1
	if err := fixture.service.DeleteMailboxes(ctx, alice, domain, []string{"info"}, cutOff); err == nil {
		t.Error("a cut-off delete answers nothing")
	}
	fixture.wantRows(aliceDomain, "info:25*")
	fixture.wantAsked("write alice " + aliceDomain + " []")
	wantRefusedAt(t, func() error {
		_, err := fixture.service.CreateMailbox(ctx, alice, domain, typedMailbox("info", "0"), newWatcher())
		return err
	}(), FieldName, "This domain has a mail account or forwarder of that name already.")
}

// Rule: the list holds the account's own mailbox first and then the domain's by name, with what
// each holds; a read that does not answer in time leaves the usage unknown, and an answer that
// the mail server is not installed says so.
func TestMailboxes(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "shop", 10, true)
	fixture.addMailbox(aliceDomain, "info", 50, false)
	fixture.rootService.usage = map[string]int64{"alice": 2048, "info": 1 << 20}
	domain := fixture.domain(aliceDomain)

	listing, err := fixture.service.Mailboxes(ctx, domain)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, mailbox := range listing.Mailboxes {
		texts = append(texts, describe(mailbox))
	}
	want := "alice@alice.example.org own 2048, info@alice.example.org 50MB 1048576, shop@alice.example.org 10MB not-finished -"
	if got := strings.Join(texts, ", "); got != want || listing.IsNotInstalled {
		t.Errorf("the list is %q (not installed %t), want %q", got, listing.IsNotInstalled, want)
	}

	fixture.rootService.failures[readUsage] = refusedWith(rootapi.CodeUnreachable)
	listing, err = fixture.service.Mailboxes(ctx, domain)
	if err != nil || !listing.IsNotInstalled || listing.Mailboxes[1].IsUsageKnown {
		t.Errorf("without a mail server the list is %+v, %v", listing, err)
	}

	delete(fixture.rootService.failures, readUsage)
	fixture.rootService.holdUsage = true
	fixture.service.usageWait = 10 * time.Millisecond
	listing, err = fixture.service.Mailboxes(ctx, domain)
	if err != nil || listing.IsNotInstalled || listing.Mailboxes[0].IsUsageKnown {
		t.Errorf("without an answer in time the list is %+v, %v", listing, err)
	}
}

func describe(mailbox Mailbox) string {
	text := mailbox.Address
	if mailbox.IsAccountsOwn {
		text += " own"
	}
	if mailbox.SizeMB > 0 {
		text += " " + strconv.Itoa(mailbox.SizeMB) + "MB"
	}
	if mailbox.IsNotFinished {
		text += " not-finished"
	}
	if !mailbox.IsUsageKnown {
		return text + " -"
	}
	return text + " " + strconv.FormatInt(mailbox.UsedBytes, 10)
}

// Rule: the ticked mailboxes for the question are named each once, and an unknown name refuses
// them all.
func TestMailboxesNamed(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addMailbox(aliceDomain, "shop", 0, true)
	named, err := fixture.service.MailboxesNamed(ctx, fixture.domain(aliceDomain), []string{"shop", "info", "info"})
	if err != nil || len(named) != 2 || named[0].Address != "info@"+aliceDomain || !named[1].IsNotFinished {
		t.Errorf("the named mailboxes are %+v, %v", named, err)
	}
	if _, err := fixture.service.MailboxesNamed(ctx, fixture.domain(aliceDomain), []string{"info", "nobody"}); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("an unknown name answers %v, want it refused", err)
	}
}
