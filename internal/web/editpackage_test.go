package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
)

// Rule: the names in the lists of packages lead to the form of Add package with the name fixed
// and the limits the package has.
func TestEditPackageFormIsShown(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	for _, pages := range packagePagesTested {
		visitor := panel.visitorAs(pages.session)
		editPath := pages.path + "/edit/" + pages.inUse
		wantAll(t, visitor.get(pages.path).Body.String(),
			`<a href="`+editPath+`">`+pages.inUse+`</a>`, `<a href="`+pages.path+`/edit/`+pages.spare+`">`+pages.spare+`</a>`)

		answer := visitor.get(editPath)
		wantStatus(t, answer, http.StatusOK)
		html := answer.Body.String()
		wantAll(t, html, "Edit package "+pages.inUse, `method="post" action="`+editPath+`"`,
			`id="field-package_name" name="package_name" value="`+pages.inUse+`" aria-describedby="field-package_name-help" disabled>`,
			"The name cannot be changed", `href="`+pages.path+`">`, "Cancel", limitsDescription, `name="bandwidth" value=""`)
		for _, name := range resellerOnlyFieldNames {
			if strings.Contains(html, `name="`+name+`"`) != (pages.kind == accounts.KindReseller) {
				t.Errorf("%s: the field %s is there or missing by mistake", pages.name, name)
			}
		}
	}
	// The limits the two packages were made with.
	wantAll(t, panel.visitorAs("boss").get("/admin/reseller-packages/edit/"+resellerPackage).Body.String(), `name="disk_space" value="100000"`)
	wantAll(t, panel.visitorAs("hostco").get("/reseller/user-packages/edit/"+userPackage).Body.String(), `name="disk_space" value="5000"`, `name="email_accounts" value="25"`)
}

// Rule: saving gives the new limits to every account that names the package, and leaves
// accounts with limits set by hand as they are.
func TestEditPackageReachesItsAccounts(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco := panel.visitorAs("boss"), panel.visitorAs("hostco")
	// webhaus leaves the package: its limits are set by hand from here on.
	byHand := with(limitValues(), "domains", "77")
	wantRedirect(t, asBoss.post("/admin/resellers/webhaus/modify", byHand), "/admin/resellers/webhaus?notice=account-modified")
	bobbyBefore, carolBefore := panel.account("bobby").Limits, panel.account("carol").Limits

	edited := with(with(limitValues(), "domains", "41"), "disk_space", "123456")
	editPath := "/admin/reseller-packages/edit/" + resellerPackage
	wantRedirect(t, asBoss.post(editPath, edited), "/admin/reseller-packages?notice=package-saved")

	hostco, webhaus := panel.account("hostco"), panel.account("webhaus")
	if hostco.PackageName != resellerPackage || hostco.Limits.Domains.Value != 41 || hostco.Limits.DiskSpaceMB.Value != 123456 || !hostco.Limits.MySQLDatabases.Unlimited {
		t.Errorf("hostco, which is on the package, has %+v", hostco.Limits)
	}
	if webhaus.PackageName != "" || webhaus.Limits.Domains.Value != 77 || webhaus.Limits.DiskSpaceMB.Value != 5000 {
		t.Errorf("webhaus, whose limits are set by hand, has %+v", webhaus.Limits)
	}
	wantAll(t, asBoss.get(editPath).Body.String(), `name="domains" value="41"`, `name="disk_space" value="123456"`)
	listed := asBoss.get("/admin/reseller-packages?notice=package-saved").Body.String()
	wantAll(t, listed, "123456 MB", successMessageMark, "Package saved", "Every account on this package has the new limits.")
	wantAll(t, asBoss.get("/admin/resellers/hostco").Body.String(), "0 MB of 120.5 GB")

	// A user package of the same owner, and the accounts of other packages, are not touched.
	wantRedirect(t, asHostco.post("/reseller/user-packages/edit/"+userPackage, with(limitValues(), "domains", "9")), "/reseller/user-packages?notice=package-saved")
	if alice := panel.account("alice"); alice.Limits.Domains.Value != 9 || alice.PackageName != userPackage {
		t.Errorf("alice, which is on the package, has %+v", alice.Limits)
	}
	if panel.account("bobby").Limits != bobbyBefore || panel.account("carol").Limits != carolBefore || panel.account("hostco").Limits != hostco.Limits {
		t.Error("editing a package changed an account that is not on it")
	}
}

// Rule: the limits follow the rules of Add package, and the name cannot be changed.
func TestEditPackageFollowsTheLimitRules(t *testing.T) {
	t.Parallel()
	for _, pages := range packagePagesTested {
		t.Run(pages.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			visitor := panel.visitorAs(pages.session)
			editPath := pages.path + "/edit/" + pages.inUse
			valid := limitValues()

			wrong := wrongLimits(valid, pages.limitFields)
			if pages.kind == accounts.KindReseller {
				wrong = append(wrong, wrongField{"a choice of name servers that is none", with(valid, "name_servers", "5-ips"), "name_servers"})
			}
			wantEachRefused(t, panel, visitor, editPath, wrong)
			refused := visitor.post(editPath, with(valid, "domains", "many")).Body.String()
			wantAll(t, refused, "Edit package "+pages.inUse, `action="`+editPath+`"`, `name="package_name" value="`+pages.inUse+`"`, `name="domains" value="many"`, `name="ssl" checked`)

			// The package is the one in the address: a name in the form is not read.
			namesBefore := panel.packageNames(pages.session, pages.kind)
			for _, name := range []string{"Renamed", pages.spare, "", markup} {
				wantRedirect(t, visitor.post(editPath, with(valid, "package_name", name)), pages.path+"?notice=package-saved")
			}
			if names := panel.packageNames(pages.session, pages.kind); names != namesBefore {
				t.Errorf("the packages are %q, want %q as before", names, namesBefore)
			}
		})
	}
}

// Rule: a name the session may not touch gets the same 403 as one that does not exist.
func TestEditPackageOfOwnPackagesOnly(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	before := panel.state()
	for _, pages := range packagePagesTested {
		visitor := panel.visitorAs(pages.session)
		// A package of this kind that is another's, one of the owner's other kind, and no package.
		otherKind := map[accounts.PackageKind]string{accounts.KindReseller: bossUserPackage, accounts.KindUser: resellerPackage}[pages.kind]
		for _, name := range []string{pages.anothers, otherKind, "nosuch", strings.ToLower(pages.inUse), url.PathEscape(markup), url.PathEscape("a b"), "%00"} {
			editPath := pages.path + "/edit/" + name
			shown, saved := visitor.get(editPath), visitor.post(editPath, limitValues())
			if shown.Code != statusOfLevelGuard || saved.Code != statusOfLevelGuard {
				t.Errorf("%s: GET %d and POST %d, want 403 for both", editPath, shown.Code, saved.Code)
			}
			if shown.Body.String() != saved.Body.String() {
				t.Errorf("%s: the two refusals differ", editPath)
			}
			wantNone(t, shown.Body.String(), markup, "pf-v6-c-masthead")
		}
		// The refusal of another's package is the refusal of no package, word for word.
		anothers, none := visitor.get(pages.path+"/edit/"+pages.anothers), visitor.get(pages.path+"/edit/nosuch")
		if anothers.Body.String() != none.Body.String() {
			t.Errorf("%s: another's package is refused in other words than one that does not exist", pages.name)
		}
		wantStatus(t, visitor.get(pages.path+"/edit"), statusOfMissingPage)
		wantStatus(t, visitor.get(pages.path+"/edit/"+pages.inUse+"/more"), statusOfMissingPage)
	}
	if panel.state() != before {
		t.Error("a refused request changed a package or an account")
	}
}
