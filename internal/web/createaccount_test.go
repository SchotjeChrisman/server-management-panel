package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
)

// createForm is one of the three create forms, with who posts it in these tests.
type createForm struct {
	name    string
	session string
	path    string
	role    accounts.Role
	// ownPackage is a package the session may give; empty for the form without a package.
	ownPackage string
	// otherPackages exist, but are another owner's or of the other kind.
	otherPackages []string
	// offered and notOffered are what the package choice of the form holds and does not hold.
	offered    []string
	notOffered []string
}

var createForms = []createForm{
	{name: "admin", session: "boss", path: "/admin/admins/create", role: accounts.RoleAdmin},
	{
		name: "reseller", session: "boss", path: "/admin/resellers/create", role: accounts.RoleReseller,
		ownPackage: resellerPackage, otherPackages: []string{secondsPackage, bossUserPackage},
		offered: []string{resellerPackage, spareResellerPackage}, notOffered: []string{secondsPackage, bossUserPackage},
	},
	{
		name: "user", session: "hostco", path: "/reseller/users/create", role: accounts.RoleUser,
		ownPackage: userPackage, otherPackages: []string{webhausPackage, bossUserPackage, resellerPackage},
		offered: []string{userPackage, spareUserPackage}, notOffered: []string{webhausPackage, bossUserPackage, resellerPackage},
	},
}

func TestCreateFormIsShown(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	for _, form := range createForms {
		html := panel.visitorAs(form.session).get(form.path).Body.String()
		wantAll(t, html, `action="`+form.path+`"`, `name="username"`, `name="email"`, `name="password"`, usernameHelp, passwordHelp)
		for _, name := range form.offered {
			wantAll(t, html, `<option value="`+name+`">`)
		}
		for _, name := range form.notOffered {
			wantNone(t, html, `<option value="`+name+`"`)
		}
		if form.ownPackage == "" {
			wantNone(t, html, `name="package"`)
		}
	}
}

// Each field of each create form wrong in every way the rules name: the form comes back with
// the error under that field, and nothing is stored and no system user is made.
func TestCreateFormWithAFieldWrong(t *testing.T) {
	t.Parallel()
	const nameTheSystemHas = "taken1"
	for _, form := range createForms {
		t.Run(form.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			panel.rootService.nameTheSystemHas = nameTheSystemHas
			visitor := panel.visitorAs(form.session)
			valid := accountFields("newacc", form.ownPackage)

			wrong := []wrongField{
				{"a username of 3 characters", with(valid, "username", "abc"), "username"},
				{"a username of 9 characters", with(valid, "username", "abcdefghi"), "username"},
				{"no username", with(valid, "username", ""), "username"},
				{"a username with a capital", with(valid, "username", "Newacc"), "username"},
				{"a username that starts with a digit", with(valid, "username", "1newacc"), "username"},
				{"a username with a hyphen", with(valid, "username", "new-acc"), "username"},
				{"a username with a space after it", with(valid, "username", "newacc "), "username"},
				{"a username with a space before it", with(valid, "username", " newacc"), "username"},
				{"a username with a letter outside ASCII", with(valid, "username", "newäcc"), "username"},
				{"a reserved username", with(valid, "username", "root"), "username"},
				{"the panel's own username", with(valid, "username", "panel"), "username"},
				{"a username that is taken", with(valid, "username", "alice"), "username"},
				{"a username the system has", with(valid, "username", nameTheSystemHas), "username"},
				{"no e-mail address", with(valid, "email", ""), "email"},
				{"an e-mail address without @", with(valid, "email", "newacc.example.com"), "email"},
				{"a name before the e-mail address", with(valid, "email", "New <newacc@example.com>"), "email"},
				{"a password of 11 characters", with(valid, "password", "elevenchars"), "password"},
				{"no password", with(valid, "password", ""), "password"},
				{"a password of 1025 bytes", with(valid, "password", strings.Repeat("x", 1025)), "password"},
			}
			if form.ownPackage != "" {
				for _, name := range append(form.otherPackages, "", "NoSuch", strings.ToLower(form.ownPackage)) {
					wrong = append(wrong, wrongField{"the package " + name, with(valid, "package", name), "package"})
				}
			}
			wantEachRefused(t, panel, visitor, form.path, wrong)
			if asked := panel.rootService.requests(); asked != "create "+nameTheSystemHas {
				t.Errorf("the root service was asked %q, want only the one name the panel could not know about", asked)
			}
		})
	}
}

func TestCreateFormShowsAgainWhatWasTyped(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	fields := url.Values{"username": {"Typed"}, "email": {"typed@example.com"}, "password": {passwordOf("typed")}, "package": {spareUserPackage}}
	html := panel.visitorAs("hostco").post("/reseller/users/create", fields).Body.String()
	wantAll(t, html, `value="Typed"`, `value="typed@example.com"`, `<option value="`+spareUserPackage+`" selected>`)
	wantNone(t, html, passwordOf("typed"))
}

func TestCreateAccount(t *testing.T) {
	t.Parallel()
	for _, form := range createForms {
		t.Run(form.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			visitor := panel.visitorAs(form.session)

			answer := visitor.post(form.path, accountFields("newacc", form.ownPackage))
			if form.role == accounts.RoleAdmin {
				wantRedirect(t, answer, "/admin/admins?notice=account-created")
			} else {
				wantStatus(t, answer, http.StatusOK)
				wantAll(t, answer.Body.String(), "newacc created", "System user newacc created", "Home folder /home/newacc created", "Package "+form.ownPackage+" given")
			}

			created := panel.account("newacc")
			if created.Role != form.role || created.Creator != form.session || created.Email != "newacc@example.com" {
				t.Errorf("created %+v, want role %s made by %s", created, form.role, form.session)
			}
			if created.NotFinished || created.Suspended {
				t.Errorf("the new account is not finished or suspended: %+v", created)
			}
			if form.ownPackage != "" && (created.PackageName != form.ownPackage || created.PackageOwner != form.session) {
				t.Errorf("package %s of %s, want %s of %s", created.PackageName, created.PackageOwner, form.ownPackage, form.session)
			}
			wantAsked := "create newacc"
			if form.role != accounts.RoleAdmin {
				wantAsked += ", folders of newacc.example.org for newacc, pool of newacc.example.org, reload PHP, site of newacc.example.org on " + serverIP + ", reload the web server, " +
					"write mail of newacc.example.org []"
			}
			if asked := panel.rootService.requests(); asked != wantAsked {
				t.Errorf("the root service was asked %q, want one system user made, and for all but an admin its first domain", asked)
			}
			if !panel.canSignIn("newacc") {
				t.Error("the new account cannot sign in")
			}

			again := visitor.post(form.path, accountFields("newacc", form.ownPackage))
			wantStatus(t, again, statusRefusedForm)
			wantAll(t, again.Body.String(), fieldErrorMark("username"), "This username is taken.")
		})
	}
}

// Rule: the address a create form chose is held for the create from its check until the new
// account has it. An admin who takes it back from the reseller meanwhile waits for the create
// and is then refused, since a user owns it; the account never stands without its address.
func TestAnAddressTakenBackDuringACreateIsHeldForIt(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	takenBack := make(chan *httptest.ResponseRecorder, 1)
	panel.rootService.whileUserIsCreated = func() {
		go func() { takenBack <- boss.post("/admin/ips/unassign", ticked(thirdIP)) }()
		// Long enough for the request to go through when nothing holds the address.
		time.Sleep(300 * time.Millisecond)
	}

	created := panel.visitorAs("hostco").post("/reseller/users/create", with(accountFields("newuser", userPackage), "ip", thirdIP))
	wantStatus(t, created, http.StatusOK)
	wantNone(t, created.Body.String(), "could not be created")
	wantStatus(t, <-takenBack, statusRefusedForm)
	if list := panel.addressList(); !strings.Contains(list, thirdIP+" owned of hostco used by newuser") {
		t.Errorf("the list is %q, want %s owned by newuser", list, thirdIP)
	}
}

// Rule 11: what an account or a package becomes follows from the session and the route alone.
func TestSubmittedRoleCreatorAndOwnerAreIgnored(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco := panel.visitorAs("boss"), panel.visitorAs("hostco")
	forged := func(fields url.Values, role, owner string) url.Values {
		for _, name := range []string{"creator", "owner", "package_owner", "actor"} {
			fields.Set(name, owner)
		}
		for _, name := range []string{"role", "level", "kind"} {
			fields.Set(name, role)
		}
		return fields
	}

	wantStatus(t, asHostco.post("/reseller/users/create", forged(accountFields("forged1", userPackage), "admin", "boss")), http.StatusOK)
	wantRedirect(t, asBoss.post("/admin/admins/create", forged(accountFields("forged2", ""), "user", "second")), "/admin/admins?notice=account-created")
	wantStatus(t, asBoss.post("/admin/resellers/create", forged(accountFields("forged3", resellerPackage), "admin", "second")), http.StatusOK)
	created := []struct {
		username string
		role     accounts.Role
		creator  string
	}{
		{"forged1", accounts.RoleUser, "hostco"},
		{"forged2", accounts.RoleAdmin, "boss"},
		{"forged3", accounts.RoleReseller, "boss"},
	}
	for _, want := range created {
		account := panel.account(want.username)
		if account.Role != want.role || account.Creator != want.creator {
			t.Errorf("%s is a %s made by %s, want a %s made by %s", want.username, account.Role, account.Creator, want.role, want.creator)
		}
		if account.Role != accounts.RoleAdmin && account.PackageOwner != want.creator {
			t.Errorf("%s has a package of %s, want one of %s", want.username, account.PackageOwner, want.creator)
		}
	}

	wantRedirect(t, asHostco.post("/reseller/user-packages/add", forged(packageFields("Forged"), "reseller", "webhaus")), "/reseller/user-packages?notice=package-added")
	wantRedirect(t, asBoss.post("/admin/reseller-packages/add", forged(packageFields("Forged"), "user", "second")), "/admin/reseller-packages?notice=package-added")
	if names := panel.packageNames("hostco", accounts.KindUser); !strings.Contains(names, "Forged") {
		t.Errorf("hostco's user packages are %q, want Forged among them", names)
	}
	if names := panel.packageNames("boss", accounts.KindReseller); !strings.Contains(names, "Forged") {
		t.Errorf("boss's reseller packages are %q, want Forged among them", names)
	}
	others := panel.packageNames("webhaus", accounts.KindUser) + panel.packageNames("second", accounts.KindReseller) +
		panel.packageNames("second", accounts.KindUser) + panel.packageNames("boss", accounts.KindUser)
	if strings.Contains(others, "Forged") {
		t.Errorf("a package went to the owner or the kind a form field named: %q", others)
	}

	wantRedirect(t, asHostco.post("/reseller/users/alice/modify", forged(url.Values{"package": {spareUserPackage}}, "reseller", "webhaus")), "/reseller/users/alice?notice=account-modified")
	if alice := panel.account("alice"); alice.PackageOwner != "hostco" || alice.Role != accounts.RoleUser || alice.Creator != "hostco" {
		t.Errorf("after a forged modify alice is %+v", alice)
	}
}
