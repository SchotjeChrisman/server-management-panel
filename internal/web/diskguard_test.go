package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/usage"
)

// Rule: the table of routes that add data names every POST route at User level, and names no
// route of the pages that does not exist.
func TestTheDiskTableNamesEveryPostRouteAtUserLevel(t *testing.T) {
	t.Parallel()
	isAtUserLevel := func(pattern string) bool {
		return strings.HasPrefix(pattern, "POST /user/") || pattern == "POST /sign-out" || pattern == "POST /appearance"
	}
	for pattern := range activityPhrases {
		if _, isNamed := dataUseOfRoutes[pattern]; isAtUserLevel(pattern) && !isNamed {
			t.Errorf("the table of routes that add data does not name %s", pattern)
		}
	}
	for pattern := range dataUseOfRoutes {
		if _, isRoute := activityPhrases[pattern]; !isRoute && !strings.HasPrefix(pattern, "POST "+apiPath) {
			t.Errorf("the table of routes that add data names %s, which is no route at User level", pattern)
		}
	}
}

// Rule: a POST route at User level that the table does not name answers 500 before anything
// else is looked at.
func TestARouteTheDiskTableDoesNotNameFails(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequest(http.MethodPost, "/user/new-route", nil)
	request.Pattern = "POST /user/new-route"
	answer := httptest.NewRecorder()
	if !(&site{}).isRefusedForDisk(answer, request, accounts.Account{Username: "alice"}) {
		t.Fatal("a route the table does not name was let through to its handler")
	}
	wantStatus(t, answer, http.StatusInternalServerError)
}

// Rule: while the count has an account marked over its disk space limit, a route that adds data
// is refused with 422 and does nothing; one that adds none, such as Delete, stays open, and an
// account under its limit adds data as before.
func TestAnAccountOverItsDiskLimitAddsNothing(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithSiteFiles()
	panel.home.put("alice", "site", fileEntry("index.html", 405, "644"))
	if _, err := panel.database.Exec("INSERT INTO usage_marks (username, month, bandwidth_mark, disk_mark, over_disk) VALUES ('alice', '2026-12', 0, 100, 1)"); err != nil {
		t.Fatal(err)
	}

	before := panel.home.requests()
	answer := alice.post(makeFolderPath, url.Values{"path": {"site"}, "name": {"new"}})
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	wantAll(t, answer.Body.String(), usage.OverDiskLimitText)
	answer = alice.post(uploadPath, url.Values{"path": {"site"}})
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	answer = alice.post("/user/databases/alice_db/export", url.Values{})
	wantStatus(t, answer, http.StatusUnprocessableEntity)
	if asked := panel.home.requests(); asked != before {
		t.Errorf("the home was asked %q while the account is over its limit", strings.TrimPrefix(asked, before))
	}
	wantRedirect(t, alice.post(deleteFilesPath, url.Values{"path": {"site"}, "ticked": {"index.html"}, "confirmation": {"index.html"}}),
		"/user/files?path=site&notice=files-deleted")

	if _, err := panel.database.Exec("UPDATE usage_marks SET over_disk = 0 WHERE username = 'alice'"); err != nil {
		t.Fatal(err)
	}
	wantRedirect(t, alice.post(makeFolderPath, url.Values{"path": {"site"}, "name": {"new"}}), "/user/files?path=site&notice=folder-created")
}

// Rule: the routes that make folders or write files in an account's home, or make a database,
// add data; renaming and moving add none.
func TestTheRoutesThatMakeSomethingAddData(t *testing.T) {
	t.Parallel()
	for _, pattern := range []string{
		"POST /user/domains/add", "POST /user/domains/{domain}/subdomains/create", "POST /user/domains/{domain}/deployments/key",
		"POST /user/domains/{domain}/error-pages/{code}", "POST /user/domains/{domain}/ftp/create", "POST /user/domains/{domain}/ftp/anonymous",
		"POST /user/databases/create", "POST /user/databases/{database}/export",
	} {
		if isAddingData, _ := routeAddsData(pattern); !isAddingData {
			t.Errorf("%s adds no data, says the table", pattern)
		}
	}
	for _, pattern := range []string{"POST /user/files/rename", "POST /user/files/move"} {
		if isAddingData, _ := routeAddsData(pattern); isAddingData {
			t.Errorf("%s adds data, says the table", pattern)
		}
	}
}
