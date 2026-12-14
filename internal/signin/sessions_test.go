package signin

import (
	"context"
	"testing"
	"time"

	"serverpanel/internal/accounts"
)

func TestStillCounts(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	changed := now.Add(-2 * time.Hour)
	account := accounts.Account{Username: "alice", Role: accounts.RoleUser, SessionsCountFrom: changed}
	suspendedAccount := account
	suspendedAccount.Suspended = true
	reseller := accounts.Account{Username: "hostco", Role: accounts.RoleReseller}
	suspendedReseller := reseller
	suspendedReseller.Suspended = true

	const idleLimit = time.Hour
	tests := []struct {
		name        string
		began       time.Time
		lastRequest time.Time
		account     accounts.Account
		creator     accounts.Account
		want        bool
	}{
		{"used a moment ago", now.Add(-time.Hour), now.Add(-time.Second), account, reseller, true},
		{"59 minutes and 59 seconds without a request", now.Add(-time.Hour), now.Add(-time.Hour + time.Second), account, reseller, true},
		{"60 minutes without a request", now.Add(-time.Hour), now.Add(-time.Hour), account, reseller, false},
		{"begun a day ago and used ever since", now.Add(-24 * time.Hour), now.Add(-time.Minute), accounts.Account{}, reseller, true},
		{"begun before the account's sessions were ended", changed.Add(-time.Second), now.Add(-time.Second), account, reseller, false},
		{"begun at the very moment the account's sessions were ended", changed, now.Add(-time.Second), account, reseller, false},
		{"begun right after the account's sessions were ended", changed.Add(time.Nanosecond), now.Add(-time.Second), account, reseller, true},
		{"of a suspended account", now.Add(-time.Hour), now.Add(-time.Second), suspendedAccount, reseller, false},
		{"of a user whose creator is suspended", now.Add(-time.Hour), now.Add(-time.Second), account, suspendedReseller, false},
		{"of a reseller whose creator is suspended", now.Add(-time.Hour), now.Add(-time.Second), reseller, suspendedReseller, true},
	}
	for _, test := range tests {
		found := storedSession{username: "alice", began: test.began, lastRequest: test.lastRequest}
		if got := stillCounts(found, test.account, test.creator, idleLimit, now); got != test.want {
			t.Errorf("%s: stillCounts = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestSignIn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")

	token := panel.signIn("boss")
	if len(token) != 2*tokenBytes {
		t.Errorf("the token %q is not 32 bytes in hex", token)
	}
	panel.wantSignedIn(token, "boss")

	var stored string
	if err := panel.database.QueryRowContext(ctx, "SELECT token_hash FROM sessions").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == token || stored != hashOf(token) {
		t.Errorf("the database holds %q, want only the SHA-256 of the token", stored)
	}

	if again := panel.signIn("boss"); again == token {
		t.Error("two sign-ins got the same token")
	}

	if _, err := panel.signInFrom("boss", "not the password", testAddress); err != ErrWrongNameOrPassword {
		t.Errorf("a wrong password: %v, want ErrWrongNameOrPassword", err)
	}
	if _, err := panel.signInFrom("nobody", passwordOf("boss"), testAddress); err != ErrWrongNameOrPassword {
		t.Errorf("a name without an account: %v, want ErrWrongNameOrPassword", err)
	}
	panel.wantNotSignedIn("", "no token")
	panel.wantNotSignedIn(hashOf(token), "the stored hash used as a token")
}

func TestSignInRefusesAccountsThatCannotEnter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	boss := panel.addFirstAdmin("boss")
	hostco := panel.addReseller(boss, "hostco")
	panel.addUser(hostco, "alice")

	panel.afterChange(panel.service.Suspend(ctx, boss, accounts.LevelAdmin, []string{"hostco"}))
	panel.wantRefused("hostco", "a suspended reseller with the right password")
	panel.wantRefused("alice", "a user below a suspended reseller with the right password")

	// alice is suspended on its own, then the reseller comes back.
	panel.afterChange(panel.service.Suspend(ctx, boss, accounts.LevelAdmin, []string{"alice", "hostco"}))
	panel.wantRefused("alice", "a user suspended on its own after its reseller is unsuspended")
	panel.signIn("hostco")

	// While the system user is being made the account exists but is not finished.
	panel.systemUsers.duringCreate = func(username string) {
		panel.wantRefused(username, "an account that is not finished with the right password")
	}
	panel.addUser(hostco, "bob")
	panel.signIn("bob")
}

// Suspending an admin reaches the users it made itself, and nobody else it made or that they made.
func TestASuspendedAdminKeepsOutOnlyItsOwnUsers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	boss := panel.addFirstAdmin("boss")
	second, err := panel.service.CreateAdmin(ctx, boss, formFor("second", ""))
	panel.afterChange(err)
	hostco := panel.addReseller(boss, "hostco")
	panel.addUser(hostco, "alice")
	panel.addUser(boss, "dave")

	stayIn := map[string]string{}
	for _, username := range []string{"second", "hostco", "alice"} {
		stayIn[username] = panel.signIn(username)
	}
	daveToken := panel.signIn("dave")

	panel.afterChange(panel.service.Suspend(ctx, second, accounts.LevelAdmin, []string{"boss"}))
	panel.wantRefused("boss", "a suspended admin")
	panel.wantRefused("dave", "a user made by a suspended admin")
	panel.wantNotSignedIn(daveToken, "the session of a user whose creator was suspended")
	for username, token := range stayIn {
		panel.wantSignedIn(token, username)
		panel.signIn(username)
	}
}

// A user's session must not come back when its creator is unsuspended before the user asks for
// the next page.
func TestSessionOfAUserEndsWhenItsCreatorIsSuspendedForAMoment(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	boss := panel.addFirstAdmin("boss")
	hostco := panel.addReseller(boss, "hostco")
	panel.addUser(hostco, "alice")
	panel.addUser(boss, "dave")
	aliceToken := panel.signIn("alice")
	daveToken := panel.signIn("dave")

	panel.afterChange(panel.service.Suspend(ctx, boss, accounts.LevelAdmin, []string{"hostco"}))
	panel.afterChange(panel.service.Suspend(ctx, boss, accounts.LevelAdmin, []string{"hostco"}))

	panel.wantNotSignedIn(aliceToken, "the session of a user whose creator was suspended for a moment")
	panel.wantSignedIn(daveToken, "dave")
	panel.signIn("alice")
}

func TestSessionEndsWithoutRequests(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	token := panel.signIn("boss")
	idleLimit := panel.sessions.idleLimit()

	// Every request gives the session another hour.
	for range 3 {
		panel.clock.advance(idleLimit - time.Second)
		panel.wantSignedIn(token, "boss")
	}
	panel.clock.advance(idleLimit)
	panel.wantNotSignedIn(token, "60 minutes after the last request")

	// A session nobody came back to has its row removed at the next sign-in.
	panel.signIn("boss")
	panel.clock.advance(idleLimit)
	fresh := panel.signIn("boss")
	var count int
	if err := panel.database.QueryRowContext(ctx, "SELECT COUNT(*) FROM sessions").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("%d sessions are stored, want only the fresh one", count)
	}
	panel.wantSignedIn(fresh, "boss")
}

func TestSessionEndsOnSignOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	token := panel.signIn("boss")
	other := panel.signIn("boss")

	if err := panel.sessions.SignOut(ctx, token); err != nil {
		t.Fatal(err)
	}
	panel.wantNotSignedIn(token, "after sign-out")
	panel.wantSignedIn(other, "boss")
	if err := panel.sessions.SignOut(ctx, token); err != nil {
		t.Errorf("signing out twice: %v", err)
	}
}

func TestSessionEndsWhenTheAccountChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	boss := panel.addFirstAdmin("boss")
	hostco := panel.addReseller(boss, "hostco")
	alice := panel.addUser(hostco, "alice")
	bossToken := panel.signIn("boss")
	newPassword := accounts.NewPassword{Password: "another long password", Repeat: "another long password"}

	token := panel.signIn("alice")
	panel.afterChange(panel.service.SetPassword(ctx, hostco, accounts.LevelReseller, "alice", newPassword))
	panel.wantNotSignedIn(token, "after the reseller set the password")
	panel.wantRefused("alice", "the old password")

	token, err := panel.signInFrom("alice", newPassword.Password, testAddress)
	if err != nil {
		t.Fatal(err)
	}
	panel.wantSignedIn(token, "alice")
	panel.afterChange(panel.service.ChangeOwnPassword(ctx, alice, newPassword.Password, accounts.NewPassword{
		Password: passwordOf("alice"),
		Repeat:   passwordOf("alice"),
	}))
	panel.wantNotSignedIn(token, "after the user changed its own password")

	token = panel.signIn("alice")
	panel.afterChange(panel.service.Suspend(ctx, hostco, accounts.LevelReseller, []string{"alice"}))
	panel.wantNotSignedIn(token, "after the account was suspended")
	panel.afterChange(panel.service.Suspend(ctx, hostco, accounts.LevelReseller, []string{"alice"}))
	panel.wantNotSignedIn(token, "a session from before the suspension, after it was lifted")

	token = panel.signIn("alice")
	panel.afterChange(panel.service.Suspend(ctx, boss, accounts.LevelAdmin, []string{"hostco"}))
	panel.wantNotSignedIn(token, "after the reseller above the account was suspended")
	panel.afterChange(panel.service.Suspend(ctx, boss, accounts.LevelAdmin, []string{"hostco"}))
	panel.wantNotSignedIn(token, "a session that was refused once, after the reseller came back")

	token = panel.signIn("alice")
	panel.afterChange(panel.service.Delete(ctx, hostco, accounts.LevelReseller, []string{"alice"}))
	panel.wantNotSignedIn(token, "after the account was deleted")

	panel.wantSignedIn(bossToken, "boss")
}

func TestSessionOfADeletedAccountDoesNotPassToItsName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	boss := panel.addFirstAdmin("boss")
	hostco := panel.addReseller(boss, "hostco")
	panel.addUser(hostco, "alice")
	token := panel.signIn("alice")

	panel.afterChange(panel.service.Delete(ctx, hostco, accounts.LevelReseller, []string{"alice"}))
	panel.addUser(hostco, "alice")
	panel.wantNotSignedIn(token, "the session of a deleted account, for a new account of the same name")
	panel.signIn("alice")
}
