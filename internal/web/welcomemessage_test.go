package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

// welcomePages are the pages that edit a welcome message, one for each create form.
var welcomePages = map[string]struct{ path, title string }{
	"admin":    {"/admin/admins/welcome-message", "Edit admin message"},
	"reseller": {"/admin/resellers/welcome-message", "Edit reseller message"},
	"user":     {"/reseller/users/welcome-message", "Edit user message"},
}

// Rule: each create form leads to the page that edits the welcome message of the accounts it
// creates. The text is the creator's own; until it saves one, and after a reset, the default applies.
func TestWelcomeMessageIsEdited(t *testing.T) {
	t.Parallel()
	for _, form := range createForms {
		t.Run(form.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			visitor := panel.visitorAs(form.session)
			page := welcomePages[form.name]

			wantAll(t, visitor.get(form.path).Body.String(), `<a class="pf-v6-c-button pf-m-link" href="`+page.path+`">`, page.title)
			shown := visitor.get(page.path)
			wantStatus(t, shown, http.StatusOK)
			wantAll(t, shown.Body.String(), `id="page-title">`+page.title+`</h1>`, `method="post" action="`+page.path+`"`, `href="`+form.path+`"`,
				`formaction="`+page.path+`/reset"`, "Reset to default", "is now ready for use.", "Dear customer,", "Username: |username|", "To sign in, follow this link: |panel|",
				"Words between bars, such as |username| and |package|")

			typed := url.Values{"subject": {"Welcome, |username|"}, "message": {"Hello |username|,\r\n\r\nyou are on |package|."}}
			wantRedirect(t, visitor.post(page.path, typed), page.path+"?notice=welcome-message-saved")
			saved := visitor.get(page.path).Body.String()
			wantAll(t, saved, `name="subject" value="Welcome, |username|"`, "Hello |username|,\n\nyou are on |package|.")
			wantNone(t, saved, "Dear customer,")

			// Another creator still has the default.
			other := "second"
			if form.session == "hostco" {
				other = "webhaus"
			}
			wantAll(t, panel.visitorAs(other).get(page.path).Body.String(), "Dear customer,")

			wantEachRefused(t, panel, visitor, page.path, []wrongField{
				{"no subject", with(typed, "subject", ""), "subject"},
				{"a subject of 201 characters", with(typed, "subject", strings.Repeat("é", 201)), "subject"},
				{"no text", with(typed, "message", ""), "message"},
				{"a text of 5001 characters", with(typed, "message", strings.Repeat("é", 5001)), "message"},
			})

			// The reset posts the fields as well and does not look at them.
			wantRedirect(t, visitor.post(page.path+"/reset", url.Values{"subject": {""}, "message": {"ignored"}}), page.path+"?notice=welcome-message-reset")
			wantAll(t, visitor.get(page.path).Body.String(), "Dear customer,")
			if rows := panel.rowsOf("welcome_messages"); rows != "" {
				t.Errorf("after the reset the panel still holds:\n%s", rows)
			}
		})
	}
}

// Rule: creating an account puts the creator's welcome message, with the new account's details
// in place of the words between bars, into the new account's Message system.
func TestNewAccountGetsTheWelcomeMessage(t *testing.T) {
	t.Parallel()
	for _, form := range createForms {
		t.Run(form.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			visitor := panel.visitorAs(form.session)
			page := welcomePages[form.name]
			messageSystem := messageSystemPath(highestLevel(accounts.Account{Role: form.role}))

			typed := url.Values{"subject": {"Welcome, |username|"}, "message": {"Hello |username| <|email|>,\nyou are on |package|. Sign in at |panel| with |password|. |nosuch|"}}
			wantRedirect(t, visitor.post(page.path, typed), page.path+"?notice=welcome-message-saved")
			created := visitor.send(arrivingAt(formRequest(form.path, accountFields("newacc", form.ownPackage)), publicAddress))
			if form.role == accounts.RoleAdmin {
				wantRedirect(t, created, "/admin/admins?notice=account-created")
			} else {
				wantStatus(t, created, http.StatusOK)
				wantAll(t, created.Body.String(), "Welcome message put into the Message system of newacc")
				wantNone(t, created.Body.String(), "was not stored")
			}

			asNew := panel.visitorAs("newacc")
			wantAll(t, asNew.get(messageSystem).Body.String(), waitingLink(messageSystem, "1 message waiting"),
				`<a href="`+messageSystem+`/1">Welcome, newacc</a>`, `data-label="From">`+form.session+`</td>`)
			message := asNew.get(messageSystem + "/1").Body.String()
			wantAll(t, message, entryBy(form.session), "Hello newacc &lt;newacc@example.com&gt;,\nyou are on "+form.ownPackage+". Sign in at https://example.com:2222 with (not shown). |nosuch|")
			wantNone(t, message, passwordOf("newacc"))
			wantWaiting(t, panel, form.session, 0)

			// Without a connection to read the port from, the address is the hostname alone.
			visitor.post(form.path, accountFields("newacd", form.ownPackage))
			wantAll(t, panel.visitorAs("newacd").get(messageSystem+"/2").Body.String(), "Sign in at https://example.com with")
		})
	}
}

// The default text names the new account's limits.
func TestDefaultWelcomeMessageIsFilledIn(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	wantStatus(t, panel.visitorAs("hostco").post("/reseller/users/create", accountFields("newacc", userPackage)), http.StatusOK)
	message := panel.visitorAs("newacc").get("/user/messages/1").Body.String()
	wantAll(t, message, `id="page-title">Your account is now ready for use.</h1>`, "Dear customer,", "Username: newacc", "To sign in, follow this link: https://example.com", "megabytes")
	wantNone(t, message, "|")
}

// Rule: an account whose welcome message could not be stored exists all the same, and the
// answer says that the message is missing.
func TestAccountIsCreatedWithoutItsWelcomeMessage(t *testing.T) {
	t.Parallel()
	for _, form := range createForms {
		t.Run(form.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			visitor := panel.visitorAs(form.session)
			const refuseEveryMessage = `CREATE TRIGGER refuse_every_message BEFORE INSERT ON messages BEGIN SELECT RAISE(ABORT, 'no room'); END`
			if _, err := panel.database.Exec(refuseEveryMessage); err != nil {
				t.Fatal(err)
			}

			created := visitor.post(form.path, accountFields("newacc", form.ownPackage))
			if form.role == accounts.RoleAdmin {
				wantRedirect(t, created, "/admin/admins?notice=account-created-without-welcome")
				created = visitor.get(created.Header().Get("Location"))
			}
			wantStatus(t, created, http.StatusOK)
			wantAll(t, created.Body.String(), `<div class="pf-v6-c-alert pf-m-warning`, "The welcome message was not stored in the new account&#39;s Message system.")
			wantNone(t, created.Body.String(), "Welcome message put into", "no room")
			if !panel.canSignIn("newacc") {
				t.Error("the account without its welcome message cannot sign in")
			}
			wantWaiting(t, panel, "newacc", 0)
		})
	}
}

// Rule: each create form has the tick "Send e-mail notification", ticked at first, with the
// drawn help of its kind of account.
func TestCreateFormHasTheTickThatMailsTheWelcomeMessage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	helps := map[string]string{
		"admin":    "Sends the account details to the new admin.",
		"reseller": "Sends the account details to the reseller.",
		"user":     "Sends the account details to the customer.",
	}
	for _, form := range createForms {
		html := panel.visitorAs(form.session).get(form.path).Body.String()
		wantInOrder(t, html, `name="send_email" checked`, "Send e-mail notification", helps[form.name])
	}
}

// Rule: with the tick the welcome message, as the Message system has it, is also mailed to the
// new account's address; without it nothing is mailed.
func TestTheWelcomeMessageIsMailedWithTheTick(t *testing.T) {
	t.Parallel()
	for _, form := range createForms {
		t.Run(form.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			visitor := panel.visitorAs(form.session)

			created := visitor.post(form.path, with(accountFields("newacc", form.ownPackage), "send_email", "on"))
			if form.role == accounts.RoleAdmin {
				wantRedirect(t, created, "/admin/admins?notice=account-created")
			} else {
				wantStatus(t, created, http.StatusOK)
				wantAll(t, created.Body.String(), "Welcome message handed to the mail server for newacc@example.com")
			}
			mailed := panel.waitForMailTo("newacc@example.com")
			if !strings.Contains(mailed, "|Your ") || !strings.Contains(mailed, "Username: newacc") || strings.Contains(mailed, passwordOf("newacc")) {
				t.Errorf("mailed %q, want the filled default text without the password", mailed)
			}

			visitor.post(form.path, accountFields("newacd", form.ownPackage))
			for _, mailed := range panel.rootService.mailSent() {
				if strings.HasPrefix(mailed, "newacd@") {
					t.Errorf("mailed %q without the tick", mailed)
				}
			}
		})
	}
}

// Rule: a welcome message the mail server does not take leaves the account as it is, and the
// answer says so.
func TestAWelcomeMessageThatIsNotMailedIsNamed(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.rootService.lock.Lock()
	panel.rootService.failSendMail = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	panel.rootService.lock.Unlock()

	created := panel.visitorAs("hostco").post("/reseller/users/create", with(accountFields("newacc", userPackage), "send_email", "on"))
	wantStatus(t, created, http.StatusOK)
	wantAll(t, created.Body.String(), "The welcome message was not sent by e-mail", "The server cannot send e-mail yet, so the welcome message was not mailed.",
		"Welcome message put into the Message system of newacc")

	listed := panel.visitorAs("boss").post("/admin/admins/create", with(accountFields("newadm", ""), "send_email", "on"))
	wantRedirect(t, listed, "/admin/admins?notice=account-created-without-mail")
	if !panel.canSignIn("newacc") || !panel.canSignIn("newadm") {
		t.Error("an account whose welcome message was not mailed cannot sign in")
	}
}
