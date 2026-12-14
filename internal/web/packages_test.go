package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
)

// packagePagesOf is one of the two sets of package pages, with who uses it in these tests.
type packagePagesOf struct {
	name    string
	session string
	path    string
	kind    accounts.PackageKind
	// inUse is a package of the session that an account has; spare is one that none has;
	// anothers is a package of this kind that belongs to someone else.
	inUse, spare, anothers string
	limitFields            []string
}

var packagePagesTested = []packagePagesOf{
	{
		name: "reseller packages", session: "boss", path: "/admin/reseller-packages", kind: accounts.KindReseller,
		inUse: resellerPackage, spare: spareResellerPackage, anothers: secondsPackage,
		limitFields: append(limitFieldNames, "ips"),
	},
	{
		name: "user packages", session: "hostco", path: "/reseller/user-packages", kind: accounts.KindUser,
		inUse: userPackage, spare: spareUserPackage, anothers: webhausPackage,
		limitFields: limitFieldNames,
	},
}

func TestPackageList(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	for _, pages := range packagePagesTested {
		html := panel.visitorAs(pages.session).get(pages.path).Body.String()
		wantAll(t, html, rowOf(pages.inUse), rowOf(pages.spare),
			`<a class="pf-v6-c-button pf-m-primary" href="`+pages.path+`/add">`, "Add package",
			`formaction="`+pages.path+`/delete"`, "Delete selected", `commandfor="confirm-delete"`,
			`<span class="pf-v6-c-table__text">Package</span>`, `<span class="pf-v6-c-table__text">Bandwidth</span>`, `<span class="pf-v6-c-table__text">Disk space</span>`, `<span class="pf-v6-c-table__text">Domains</span>`, "Unlimited")
		wantNone(t, html, rowOf(pages.anothers), "/suspend")
	}
	// The one column that differs, with the limit of the package in it.
	wantAll(t, panel.visitorAs("boss").get("/admin/reseller-packages").Body.String(), `<span class="pf-v6-c-table__text">IPs</span>`, "100000 MB")
	wantAll(t, panel.visitorAs("hostco").get("/reseller/user-packages").Body.String(), `<span class="pf-v6-c-table__text">E-mail accounts</span>`, "5000 MB", `data-label="E-mail accounts">25</td>`)
}

func TestAddPackageFormIsShown(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	for _, pages := range packagePagesTested {
		html := panel.visitorAs(pages.session).get(pages.path + "/add").Body.String()
		wantAll(t, html, `action="`+pages.path+`/add"`, `name="package_name"`, `href="`+pages.path+`">`, "Cancel", limitsDescription)
		for _, name := range pages.limitFields {
			wantAll(t, html, `name="`+name+`" value=""`)
		}
		for _, name := range resellerOnlyFieldNames {
			if strings.Contains(html, `name="`+name+`"`) != (pages.kind == accounts.KindReseller) {
				t.Errorf("%s: the field %s is there or missing by mistake", pages.name, name)
			}
		}
	}
}

func TestAddPackage(t *testing.T) {
	t.Parallel()
	for _, pages := range packagePagesTested {
		t.Run(pages.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			visitor := panel.visitorAs(pages.session)
			addPath := pages.path + "/add"
			valid := packageFields("New-pack_1")

			wrong := wrongLimits(valid, pages.limitFields)
			notNames := []string{"", "has space", " Lead", "Trail ", strings.Repeat("a", 33), "naïve", "semi;colon", "a/b", pages.inUse, pages.spare}
			for _, name := range notNames {
				wrong = append(wrong, wrongField{"the name " + name, with(valid, "package_name", name), "package_name"})
			}
			if pages.kind == accounts.KindReseller {
				wrong = append(wrong, wrongField{"no choice of name servers", with(valid, "name_servers", ""), "name_servers"})
				wrong = append(wrong, wrongField{"a choice of name servers that is none", with(valid, "name_servers", "5-ips"), "name_servers"})
			}
			wantEachRefused(t, panel, visitor, addPath, wrong)
			refused := visitor.post(addPath, with(valid, "domains", "many")).Body.String()
			wantAll(t, refused, `name="package_name" value="New-pack_1"`, `name="domains" value="many"`, `name="ssl" checked`)

			wantRedirect(t, visitor.post(addPath, valid), pages.path+"?notice=package-added")
			// A name of 32 characters, one of another owner and one that differs only in case are all free.
			for _, name := range []string{strings.Repeat("a", 32), pages.anothers, strings.ToLower(pages.inUse)} {
				wantRedirect(t, visitor.post(addPath, packageFields(name)), pages.path+"?notice=package-added")
			}
			names := panel.packageNames(pages.session, pages.kind)
			for _, name := range []string{"New-pack_1", strings.Repeat("a", 32), pages.anothers, strings.ToLower(pages.inUse), pages.inUse} {
				if !contains(strings.Fields(names), name) {
					t.Errorf("the package %s is not among %q", name, names)
				}
			}
			listed := visitor.get(pages.path).Body.String()
			wantAll(t, listed, rowOf("New-pack_1"), "50000 MB", `data-label="Domains">3</td>`)

			// The new package can be given, and carries the limits that were typed.
			owner := panel.account(pages.session)
			stored, err := panel.service.Packages(t.Context(), owner, pages.kind)
			if err != nil {
				t.Fatal(err)
			}
			for _, pkg := range stored {
				if pkg.Name != "New-pack_1" {
					continue
				}
				limits := pkg.Limits
				if pkg.Owner != pages.session || pkg.Kind != pages.kind || limits.DiskSpaceMB.Value != 5000 || !limits.MySQLDatabases.Unlimited || !limits.CGI || limits.SSH {
					t.Errorf("the package was stored as %+v", pkg)
				}
			}
		})
	}
}

func TestDeletePackages(t *testing.T) {
	t.Parallel()
	for _, pages := range packagePagesTested {
		t.Run(pages.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			visitor := panel.visitorAs(pages.session)
			deletePath := pages.path + "/delete"
			before := panel.state()

			// Another owner's package, or one that does not exist, refuses the whole request.
			notOnes := []string{pages.anothers, "NoSuch", "", strings.ToLower(pages.spare)}
			for _, name := range notOnes {
				wantStatus(t, visitor.post(deletePath, url.Values{"ticked": {pages.spare, name}}), http.StatusForbidden)
				wantStatus(t, visitor.post(deletePath, url.Values{"ticked": {name, pages.spare}}), http.StatusForbidden)
			}
			// A package that an account still has cannot go. Each row is its own request, by name:
			// the refused row stops the rows after it, and the rows before it are deleted.
			inUse := visitor.post(deletePath, url.Values{"ticked": {pages.inUse}})
			wantStatus(t, inUse, statusRefusedForm)
			wantAll(t, inUse.Body.String(), failureMessageMark, "Package "+pages.inUse+" cannot be deleted",
				rowOf(pages.inUse)+` aria-label="Select `+pages.inUse+`" checked>`)
			if panel.state() != before {
				t.Fatal("a refused delete changed what is stored")
			}

			wantRedirect(t, visitor.post(deletePath, nil), pages.path)
			if panel.state() != before {
				t.Fatal("a delete without ticked rows changed what is stored")
			}
			wantRedirect(t, visitor.post(deletePath, url.Values{"ticked": {pages.spare}}), pages.path+"?notice=packages-deleted")
			if names := panel.packageNames(pages.session, pages.kind); names != pages.inUse {
				t.Errorf("after deleting %s the packages are %q, want only %s", pages.spare, names, pages.inUse)
			}
			wantNone(t, visitor.get(pages.path).Body.String(), rowOf(pages.spare))

			// By name, A_first comes before the package in use and Z_last after it.
			for _, name := range []string{"A_first", "Z_last"} {
				wantRedirect(t, visitor.post(pages.path+"/add", packageFields(name)), pages.path+"?notice=package-added")
			}
			wantStatus(t, visitor.post(deletePath, url.Values{"ticked": {"Z_last", pages.inUse, "A_first"}}), statusRefusedForm)
			if names, want := panel.packageNames(pages.session, pages.kind), pages.inUse+" Z_last"; names != want {
				t.Errorf("after a refused row the packages are %q, want %q", names, want)
			}
		})
	}
}

// A page that cannot read the packages it needs is a failure of the panel, answered as one.
func TestPagesFailWhenPackagesCannotBeRead(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco := panel.visitorAs("boss"), panel.visitorAs("hostco")
	if _, err := panel.database.Exec("DROP TABLE packages"); err != nil {
		t.Fatal(err)
	}
	answers := map[string]*httptest.ResponseRecorder{
		"the list of packages":    asBoss.get("/admin/reseller-packages"),
		"a refused package list":  asHostco.post("/reseller/user-packages/delete", url.Values{"ticked": {spareUserPackage}}),
		"the create form":         asHostco.get("/reseller/users/create"),
		"a refused create form":   asBoss.post("/admin/resellers/create", accountFields("Wrong", resellerPackage)),
		"the Modify page":         asBoss.get("/admin/resellers/hostco/modify"),
		"a refused Modify page":   asHostco.post("/reseller/users/alice/modify", with(limitValues(), "domains", "many")),
		"the Add package form":    asHostco.post("/reseller/user-packages/add", packageFields("New")),
		"giving a package":        asHostco.post("/reseller/users/alice/modify", url.Values{"package": {userPackage}}),
		"creating with a package": asHostco.post("/reseller/users/create", accountFields("newuser", userPackage)),
	}
	for request, answer := range answers {
		if answer.Code != http.StatusInternalServerError {
			t.Errorf("%s: status %d, want 500", request, answer.Code)
		}
		wantAll(t, answer.Body.String(), "Something went wrong")
		wantNone(t, answer.Body.String(), "sql", "no such table", "pf-v6-c-masthead")
	}
	if panel.hasAccount("newuser") {
		t.Error("an account was made although its package could not be read")
	}
}
