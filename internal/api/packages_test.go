package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
)

// addPackage stores a package with unlimited limits.
func (fixture *fixture) addPackage(owner string, kind accounts.PackageKind, name string) {
	fixture.t.Helper()
	limits, err := json.Marshal(accounts.UnlimitedLimits())
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.exec("INSERT INTO packages (owner, kind, name, limits) VALUES (?, ?, ?, ?)", owner, string(kind), name, string(limits))
}

// newPackageBody is the body that adds a package of this name with unlimited limits.
func newPackageBody(t *testing.T, name string) string {
	t.Helper()
	body, err := json.Marshal(NewPackage{Name: name, Limits: LimitsOf(accounts.UnlimitedLimits())})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestPackagesOfTheCaller(t *testing.T) {
	fixture := newFixture(t)
	fixture.addPackage("boss", accounts.KindReseller, "Gold")
	fixture.addPackage("second", accounts.KindReseller, "Silver")
	fixture.addPackage("boss", accounts.KindUser, "Direct")
	write := bearer(fixture.writeToken)
	const base = "/api/v1/admin/reseller-packages"

	listed := decode[PackageList](t, fixture.call("GET", base, write))
	if len(listed.Packages) != 1 || listed.Packages[0].Name != "Gold" || listed.Packages[0].Limits.Domains != nil {
		t.Errorf("the reseller packages of boss are %+v, want only Gold, unlimited", listed)
	}

	added := decodeAt[Package](t, fixture.send("POST", base, write, newPackageBody(t, "Bronze")), http.StatusCreated)
	if added.Name != "Bronze" {
		t.Errorf("added %+v", added)
	}
	wantError(t, "a name taken", fixture.send("POST", base, write, newPackageBody(t, "Bronze")), http.StatusUnprocessableEntity)
	wantFieldError(t, fixture.send("POST", base, write, newPackageBody(t, "no spaces")), FieldPackageName)
	wantFieldError(t, fixture.send("POST", base, write, `{"name":"Iron","limits":{"domains":1}}`), "anonymous_ftp")

	limits := LimitsOf(accounts.UnlimitedLimits())
	limits.Domains = new(int64(3))
	body, err := json.Marshal(limits)
	if err != nil {
		t.Fatal(err)
	}
	edited := decode[Package](t, fixture.send("PUT", base+"/Bronze/limits", write, string(body)))
	if edited.Limits.Domains == nil || *edited.Limits.Domains != 3 {
		t.Errorf("after the edit Bronze is %+v", edited)
	}
	if shown := decode[Package](t, fixture.call("GET", base+"/Bronze", write)); shown.Limits.Domains == nil || *shown.Limits.Domains != 3 {
		t.Errorf("Bronze reads back as %+v", shown)
	}

	// A package an account has cannot go.
	fixture.exec("UPDATE accounts SET package_owner = 'boss', package_name = 'Gold' WHERE username = 'hostco'")
	wantError(t, "a package in use", fixture.call("DELETE", base+"/Gold", write), http.StatusUnprocessableEntity)
	if answer := fixture.call("DELETE", base+"/Bronze", write); answer.Code != http.StatusNoContent {
		t.Errorf("deleting Bronze: %d %s", answer.Code, answer.Body)
	}

	// The log lists the newest first.
	want := []string{"Delete reseller package Bronze", "Edit reseller package Bronze", "Add reseller package Bronze"}
	var got []string
	for _, entry := range fixture.entries() {
		if entry.Result == activity.Done {
			got = append(got, entry.What)
		}
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("Activity holds %q, want %q", got, want)
	}
}

// Rule: a package of another owner or of the other kind is not found, in the words of one that does
// not exist, and nothing changes.
func TestAPackageOfAnotherIsNotFound(t *testing.T) {
	fixture := newFixture(t)
	fixture.addPackage("second", accounts.KindReseller, "Silver")
	fixture.addPackage("boss", accounts.KindUser, "Direct")
	write := bearer(fixture.writeToken)
	const base = "/api/v1/admin/reseller-packages"
	body, err := json.Marshal(LimitsOf(accounts.UnlimitedLimits()))
	if err != nil {
		t.Fatal(err)
	}
	var refusals []string
	for _, name := range []string{"Silver", "Direct", "nosuch"} {
		for _, answer := range []*httptest.ResponseRecorder{
			fixture.call("GET", base+"/"+name, write),
			fixture.send("PUT", base+"/"+name+"/limits", write, string(body)),
			fixture.call("DELETE", base+"/"+name, write),
		} {
			if answer.Code != http.StatusForbidden {
				t.Errorf("%s: status %d, want 403", name, answer.Code)
			}
			refusals = append(refusals, answer.Body.String())
		}
	}
	for _, refusal := range refusals {
		if refusal != refusals[0] {
			t.Errorf("the refusals differ: %q and %q", refusal, refusals[0])
		}
	}
	if len(fixture.entries()) != 0 {
		t.Errorf("refused requests wrote %+v", fixture.entries())
	}
	// A read token reads but does not add.
	read := bearer(fixture.readToken)
	if answer := fixture.call("GET", base, read); answer.Code != http.StatusOK {
		t.Errorf("a read token got %d on the list", answer.Code)
	}
	wantError(t, "a read token adding", fixture.send("POST", base, read, newPackageBody(t, "Bronze")), http.StatusForbidden)
}

func wantFieldError(t *testing.T, answer *httptest.ResponseRecorder, field string) {
	t.Helper()
	got := decodeAt[ErrorAnswer](t, answer, http.StatusUnprocessableEntity)
	if got.Field != field {
		t.Errorf("refused on %q, want %q: %+v", got.Field, field, got)
	}
}
