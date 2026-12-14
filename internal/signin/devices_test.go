package signin

import (
	"context"
	"slices"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
)

func TestDeviceLabel(t *testing.T) {
	tests := []struct {
		userAgent string
		want      string
	}{
		{"Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0", "Firefox on Linux"},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36", "Chrome on Windows"},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36 Edg/140.0.0.0", "Edge on Windows"},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36 OPR/120.0.0.0", "Opera on macOS"},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15", "Safari on macOS"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1", "Safari on iPhone"},
		{"Mozilla/5.0 (iPad; CPU OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/140.0.0.0 Mobile/15E148 Safari/604.1", "Chrome on iPad"},
		{"Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Mobile Safari/537.36", "Chrome on Android"},
		{"Mozilla/5.0 (Android 15; Mobile; rv:140.0) Gecko/140.0 Firefox/140.0", "Firefox on Android"},
		{"curl/8.14.1", "curl"},
		{"Go-http-client/2.0", "Browser"},
		{"", "Browser"},
		{"<script>alert(1)</script> on Linux", "Browser on Linux"},
	}
	for _, test := range tests {
		if got := DeviceLabel(test.userAgent); got != test.want {
			t.Errorf("DeviceLabel(%q) = %q, want %q", test.userAgent, got, test.want)
		}
	}
}

func TestDevicesAreKnownByTheirToken(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	signIn := func(deviceToken string) SignedIn {
		t.Helper()
		signedIn, _, err := panel.sessions.SignIn(ctx, "boss", passwordOf("boss"), false, Browser{RemoteAddr: testAddress, DeviceToken: deviceToken})
		if err != nil {
			t.Fatal(err)
		}
		return signedIn
	}

	first := signIn("")
	if len(first.NewDeviceToken) != 2*tokenBytes || !first.IsFromNewDevice {
		t.Fatalf("a browser without a device token got %q, from a new device: %v", first.NewDeviceToken, first.IsFromNewDevice)
	}
	var stored string
	if err := panel.database.QueryRow("SELECT token_hash FROM devices WHERE username = 'boss'").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != hashOf(first.NewDeviceToken) {
		t.Errorf("the database holds %q, want only the SHA-256 of the device token", stored)
	}

	again := signIn(first.NewDeviceToken)
	if again.NewDeviceToken != "" || again.IsFromNewDevice {
		t.Errorf("a known browser got the token %q, from a new device: %v", again.NewDeviceToken, again.IsFromNewDevice)
	}
	for _, notOfThePanel := range []string{"1234", "not a token of the panel, but as long as one of them really is", first.NewDeviceToken + "00"} {
		planted := signIn(notOfThePanel)
		if planted.NewDeviceToken == "" || planted.NewDeviceToken == notOfThePanel || !planted.IsFromNewDevice {
			t.Errorf("the cookie value %q was taken as a device token", notOfThePanel)
		}
	}

	panel.clock.advance(DeviceRemembered - time.Hour)
	if signIn(first.NewDeviceToken).IsFromNewDevice {
		t.Error("a device used within 365 days was forgotten")
	}
	panel.clock.advance(DeviceRemembered)
	if !signIn(first.NewDeviceToken).IsFromNewDevice {
		t.Error("a device unused for 365 days is still known")
	}
}

func TestTrustedDevice(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	first, _, err := panel.sessions.SignIn(ctx, "boss", passwordOf("boss"), false, firefox)
	if err != nil {
		t.Fatal(err)
	}
	laptop, phone := firefox, firefox
	laptop.DeviceToken = first.NewDeviceToken
	phone.DeviceToken = randomHex(tokenBytes)
	key, _ := panel.turnOnTwoStep("boss", first.SessionToken)

	// codeStep signs in with password and code, and says whether the password alone was enough.
	passwordAloneSignsIn := func(browser Browser, password string) bool {
		t.Helper()
		signedIn, pendingToken, err := panel.sessions.SignIn(ctx, "boss", password, false, browser)
		if err != nil {
			t.Fatal(err)
		}
		return pendingToken == "" && signedIn.SessionToken != ""
	}
	trust := func(browser Browser, password string) SignedIn {
		t.Helper()
		_, pendingToken, err := panel.sessions.SignIn(ctx, "boss", password, false, browser)
		if err != nil || pendingToken == "" {
			t.Fatalf("the password step: %v, pending %q", err, pendingToken)
		}
		signedIn, err := panel.sessions.EnterCode(ctx, pendingToken, panel.nextCode(key), true, browser)
		if err != nil {
			t.Fatal(err)
		}
		return signedIn
	}

	if passwordAloneSignsIn(laptop, passwordOf("boss")) {
		t.Fatal("a known device that was never trusted needs no code")
	}
	trust(laptop, passwordOf("boss"))
	if !passwordAloneSignsIn(laptop, passwordOf("boss")) {
		t.Fatal("a trusted device still needs a code")
	}
	if passwordAloneSignsIn(phone, passwordOf("boss")) {
		t.Fatal("the trust in one device let another one in")
	}
	noDevice := firefox
	if passwordAloneSignsIn(noDevice, passwordOf("boss")) {
		t.Fatal("a browser without a device token needs no code")
	}
	if _, _, err := panel.sessions.SignIn(ctx, "boss", "not the password", false, laptop); err != ErrWrongNameOrPassword {
		t.Fatalf("a wrong password from a trusted device: %v, want ErrWrongNameOrPassword", err)
	}

	panel.clock.advance(trustLasts - time.Hour)
	if !passwordAloneSignsIn(laptop, passwordOf("boss")) {
		t.Error("the trust ended before 30 days were over")
	}
	panel.clock.advance(time.Hour)
	if passwordAloneSignsIn(laptop, passwordOf("boss")) {
		t.Error("a device is still trusted after 30 days")
	}

	trust(laptop, passwordOf("boss"))
	const newPassword = "another long password"
	panel.afterChange(panel.service.SetPasswordOnServer(ctx, "boss", newPassword))
	if passwordAloneSignsIn(laptop, newPassword) {
		t.Error("a device is still trusted after the password was set")
	}

	trust(laptop, newPassword)
	onPhone := trust(phone, newPassword)
	if err := panel.sessions.SignOutEverywhereElse(ctx, "boss", onPhone.SessionToken, phone.DeviceToken); err != nil {
		t.Fatal(err)
	}
	if passwordAloneSignsIn(laptop, newPassword) {
		t.Error("another device is still trusted after Sign out everywhere else")
	}
	if !passwordAloneSignsIn(phone, newPassword) {
		t.Error("Sign out everywhere else took the trust from the device it was sent from")
	}

	// Turning two-step sign-in on takes the trust from every device, this one included.
	if err := panel.sessions.TurnOffTwoStep(ctx, "boss", newPassword, panel.nextCode(key)); err != nil {
		t.Fatal(err)
	}
	if err := panel.sessions.StartTwoStep(ctx, "boss"); err != nil {
		t.Fatal(err)
	}
	key = panel.twoStep("boss").KeyBeingSetUp
	if _, err := panel.sessions.TurnOnTwoStep(ctx, "boss", onPhone.SessionToken, newPassword, panel.nextCode(key)); err != nil {
		t.Fatal(err)
	}
	if passwordAloneSignsIn(phone, newPassword) {
		t.Error("a device is still trusted after two-step sign-in was turned on anew")
	}
}

func TestKeptSessionEndsThirtyDaysAfterTheSignIn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	kept, _, err := panel.sessions.SignIn(ctx, "boss", passwordOf("boss"), true, firefox)
	if err != nil {
		t.Fatal(err)
	}
	notKept := panel.signIn("boss")
	if !kept.IsKept {
		t.Fatal("the sign-in with Keep me signed in is not kept")
	}

	// Days without a request do not end a kept session; any other is gone after the timeout.
	panel.clock.advance(KeptSessionLasts - time.Hour)
	panel.wantSignedIn(kept.SessionToken, "boss")
	panel.wantNotSignedIn(notKept, "a session that is not kept, days after its last request")
	// A request a moment ago does not carry a kept session past its 30 days.
	panel.clock.advance(time.Hour)
	panel.wantNotSignedIn(kept.SessionToken, "a kept session 30 days after the sign-in")

	// The rows of both kinds go at the next sign-in.
	old, _, err := panel.sessions.SignIn(ctx, "boss", passwordOf("boss"), true, firefox)
	if err != nil {
		t.Fatal(err)
	}
	panel.clock.advance(KeptSessionLasts)
	panel.signIn("boss")
	if panel.rowCount("sessions", "boss") != 1 {
		t.Errorf("%d sessions are stored, want only the fresh one", panel.rowCount("sessions", "boss"))
	}
	panel.wantNotSignedIn(old.SessionToken, "a kept session of 30 days ago")
}

func TestSessionTimeoutIsTheSetting(t *testing.T) {
	t.Parallel()
	panel := newPanel(t)
	panel.addFirstAdmin("boss")
	token := panel.signIn("boss")
	panel.setServerSettings(map[settings.Key]string{settings.SessionTimeoutMinutes: "5"})

	panel.clock.advance(5*time.Minute - time.Second)
	panel.wantSignedIn(token, "boss")
	panel.clock.advance(5 * time.Minute)
	panel.wantNotSignedIn(token, "five minutes after the last request, with a timeout of five minutes")
}

func TestSignedInDevices(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	panel.addReseller(panel.addFirstAdmin("boss"), "hostco")
	iPhone := Browser{RemoteAddr: "198.51.100.9:2000", UserAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Version/18.0 Mobile/15E148 Safari/604.1"}

	onLaptop, _, err := panel.sessions.SignIn(ctx, "hostco", passwordOf("hostco"), false, firefox)
	if err != nil {
		t.Fatal(err)
	}
	panel.clock.advance(time.Minute)
	onPhone, _, err := panel.sessions.SignIn(ctx, "hostco", passwordOf("hostco"), false, iPhone)
	if err != nil {
		t.Fatal(err)
	}
	ofBoss := panel.signIn("boss")
	devices := func(username string) []SignedInDevice {
		t.Helper()
		listed, err := panel.sessions.Devices(ctx, username)
		if err != nil {
			t.Fatal(err)
		}
		return listed
	}

	listed := devices("hostco")
	if len(listed) != 2 {
		t.Fatalf("%d devices are listed, want 2", len(listed))
	}
	phone, laptop := listed[0], listed[1]
	if phone.Label != "Safari on iPhone" || phone.Address != "198.51.100.9" || laptop.Label != "Firefox on Linux" || laptop.Address != "203.0.113.7" {
		t.Errorf("the list is %+v, want the phone first and each with its label and address", listed)
	}
	if !laptop.LastRequest.Before(phone.LastRequest) || phone.ActingFor != "" {
		t.Errorf("the list is %+v", listed)
	}
	for _, device := range listed {
		if len(device.PublicID) != 2*publicIDBytes || device.PublicID == laptop.PublicID && device != laptop {
			t.Errorf("the public id %q is not 16 characters of its own", device.PublicID)
		}
	}
	panel.clock.advance(time.Second)
	session, err := panel.sessions.Session(ctx, onLaptop.SessionToken, "192.0.2.55:3000")
	if err != nil || session.PublicID != laptop.PublicID {
		t.Fatalf("the session on the laptop has the id %q, the list says %q: %v", session.PublicID, laptop.PublicID, err)
	}
	if moved := devices("hostco")[0]; moved.PublicID != laptop.PublicID || moved.Address != "192.0.2.55" {
		t.Errorf("after a request from another address the list starts with %+v", moved)
	}

	// The id of another account's session changes nothing.
	bossDevice := devices("boss")[0]
	if err := panel.sessions.SignOutDevice(ctx, "hostco", bossDevice.PublicID); err != nil {
		t.Fatal(err)
	}
	panel.wantSignedIn(ofBoss, "boss")
	if err := panel.sessions.SignOutDevice(ctx, "hostco", phone.PublicID); err != nil {
		t.Fatal(err)
	}
	panel.wantNotSignedIn(onPhone.SessionToken, "a session that was signed out from the list")
	panel.wantSignedIn(onLaptop.SessionToken, "hostco")

	panel.signIn("hostco")
	panel.signIn("hostco")
	if err := panel.sessions.SignOutEverywhereElse(ctx, "hostco", onLaptop.SessionToken, ""); err != nil {
		t.Fatal(err)
	}
	if left := devices("hostco"); len(left) != 1 || left[0].PublicID != laptop.PublicID {
		t.Errorf("after Sign out everywhere else the list is %+v, want the laptop alone", left)
	}
	panel.wantSignedIn(ofBoss, "boss")

	// A session that has ended is not listed, also before its row is gone.
	panel.clock.advance(panel.sessions.idleLimit())
	if left := devices("hostco"); len(left) != 0 {
		t.Errorf("a session that ran out is still listed: %+v", left)
	}
}

func TestDeletingAnAccountTakesItsSignInAlong(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	boss := panel.addFirstAdmin("boss")
	second, err := panel.service.CreateAdmin(ctx, boss, formFor("second", ""))
	panel.afterChange(err)
	hostco := panel.addReseller(boss, "hostco")
	panel.turnOnTwoStep("hostco", panel.signIn("hostco"))
	panel.pendingSignInOf("hostco")
	if _, err := panel.sessions.SignInAs(ctx, panel.signIn("second"), accounts.LevelAdmin, "hostco", firefox); err != nil {
		t.Fatal(err)
	}
	tables := []string{"sessions", "pending_sign_ins", "two_step", "recovery_codes", "devices"}
	for _, table := range tables {
		if panel.rowCount(table, "hostco") == 0 {
			t.Fatalf("the table %s holds nothing about hostco before it is deleted", table)
		}
	}
	actedIn := func() int {
		var count int
		if err := panel.database.QueryRow("SELECT COUNT(*) FROM sessions WHERE acting_for = 'second'").Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	if actedIn() != 1 {
		t.Fatal("no session is stored in which second works as hostco")
	}

	// Deleting the person who works in a session takes that session; the account keeps its own.
	panel.afterChange(panel.service.Delete(ctx, boss, accounts.LevelAdmin, []string{second.Username}))
	if actedIn() != 0 || panel.rowCount("sessions", "hostco") == 0 {
		t.Errorf("after second was deleted %d sessions it worked in are left, and %d of hostco", actedIn(), panel.rowCount("sessions", "hostco"))
	}
	panel.afterChange(panel.service.Delete(ctx, boss, accounts.LevelAdmin, []string{hostco.Username}))
	for _, table := range tables {
		if left := panel.rowCount(table, "hostco"); left != 0 {
			t.Errorf("the table %s still holds %d rows about the deleted account", table, left)
		}
	}
}

func TestSignInAs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	boss := panel.addFirstAdmin("boss")
	second, err := panel.service.CreateAdmin(ctx, boss, formFor("second", ""))
	panel.afterChange(err)
	hostco := panel.addReseller(boss, "hostco")
	panel.addUser(hostco, "alice")
	panel.addUser(hostco, "bob")
	// An account that asks for a second step asks none of whoever signs in as it.
	panel.turnOnTwoStep("alice", panel.signIn("alice"))

	bossToken := panel.signIn("boss")
	refused := []struct {
		name     string
		level    accounts.Level
		username string
	}{
		{"another admin", accounts.LevelAdmin, "second"},
		{"itself", accounts.LevelAdmin, "boss"},
		{"a reseller's user at Reseller level", accounts.LevelReseller, "alice"},
		{"a reseller at User level", accounts.LevelUser, "hostco"},
		{"a name without an account", accounts.LevelAdmin, "nobody"},
	}
	for _, test := range refused {
		if _, err := panel.sessions.SignInAs(ctx, bossToken, test.level, test.username, firefox); err != accounts.ErrNotAllowed {
			t.Errorf("signing in as %s: %v, want ErrNotAllowed", test.name, err)
		}
	}
	panel.afterChange(panel.service.Suspend(ctx, boss, accounts.LevelAdmin, []string{"bob"}))
	if _, err := panel.sessions.SignInAs(ctx, bossToken, accounts.LevelAdmin, "bob", firefox); err != accounts.ErrNotAllowed {
		t.Errorf("signing in as a suspended account: %v, want ErrNotAllowed", err)
	}
	panel.wantSignedIn(bossToken, "boss")
	if _, err := panel.sessions.SignInAs(ctx, "no session", accounts.LevelAdmin, "hostco", firefox); err != ErrNotSignedIn {
		t.Errorf("signing in as someone without a session: %v, want ErrNotSignedIn", err)
	}

	asHostco, err := panel.sessions.SignInAs(ctx, bossToken, accounts.LevelAdmin, "hostco", firefox)
	if err != nil {
		t.Fatal(err)
	}
	panel.wantNotSignedIn(bossToken, "the own session, after signing in as someone")
	session, err := panel.sessions.Session(ctx, asHostco.SessionToken, testAddress)
	if err != nil {
		t.Fatal(err)
	}
	if session.Account.Username != "hostco" || session.ActingFor != "boss" || !session.IsActing() || asHostco.IsKept || asHostco.NewDeviceToken != "" {
		t.Fatalf("the session is of %q for %q, kept %v", session.Account.Username, session.ActingFor, asHostco.IsKept)
	}
	listed, err := panel.sessions.Devices(ctx, "hostco")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(listed, func(device SignedInDevice) bool { return device.ActingFor == "boss" }) {
		t.Errorf("the devices of hostco do not show the session boss works in: %+v", listed)
	}

	// Whoever works as another account does not go on to a third.
	if _, err := panel.sessions.SignInAs(ctx, asHostco.SessionToken, accounts.LevelReseller, "alice", firefox); err != accounts.ErrNotAllowed {
		t.Errorf("signing in as a user from a session somebody works in: %v, want ErrNotAllowed", err)
	}
	panel.wantSignedIn(asHostco.SessionToken, "hostco")

	// The account can end it from its list of devices like any of its sessions.
	if err := panel.sessions.SignOutDevice(ctx, "hostco", session.PublicID); err != nil {
		t.Fatal(err)
	}
	panel.wantNotSignedIn(asHostco.SessionToken, "a session somebody worked in, signed out by the account")

	actAs := func(person string, level accounts.Level, username string) string {
		t.Helper()
		signedIn, err := panel.sessions.SignInAs(ctx, panel.signIn(person), level, username, firefox)
		if err != nil {
			t.Fatalf("%s signing in as %s: %v", person, username, err)
		}
		return signedIn.SessionToken
	}

	// It stops when the sessions of either account end, or the person may no longer sign in as it.
	acting := actAs("boss", accounts.LevelAdmin, "hostco")
	panel.afterChange(panel.service.SetPasswordOnServer(ctx, "boss", passwordOf("boss")))
	panel.wantNotSignedIn(acting, "a session boss works in, after the password of boss was set")

	acting = actAs("boss", accounts.LevelAdmin, "hostco")
	panel.afterChange(panel.service.SetPasswordOnServer(ctx, "hostco", passwordOf("hostco")))
	panel.wantNotSignedIn(acting, "a session boss works in, after the password of hostco was set")

	acting = actAs("boss", accounts.LevelAdmin, "alice")
	panel.afterChange(panel.service.Suspend(ctx, second, accounts.LevelAdmin, []string{"hostco"}))
	panel.wantNotSignedIn(acting, "a session boss works in as a user, after the user's reseller was suspended")
	panel.afterChange(panel.service.Suspend(ctx, second, accounts.LevelAdmin, []string{"hostco"}))

	acting = actAs("hostco", accounts.LevelReseller, "alice")
	panel.afterChange(panel.service.Suspend(ctx, boss, accounts.LevelAdmin, []string{"hostco"}))
	panel.wantNotSignedIn(acting, "a session a reseller works in, after the reseller was suspended")
}
