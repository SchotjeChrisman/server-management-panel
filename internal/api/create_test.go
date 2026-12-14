package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"serverpanel/internal/activity"
)

func TestCreateAnAdmin(t *testing.T) {
	fixture := newFixture(t)
	write := bearer(fixture.writeToken)
	const base = "/api/v1/admin/admins"
	body := `{"username":"carla","email":"carla@example.com","password":"a long enough password","send_email":false}`

	wantError(t, "a read token", fixture.send("POST", base, bearer(fixture.readToken), body), http.StatusForbidden)
	created := decodeAt[CreatedAccount](t, fixture.send("POST", base, write, body), http.StatusCreated)
	if created.Account.Username != "carla" || created.Account.Role != "admin" || !created.WelcomeStored || len(created.Warnings) != 0 {
		t.Errorf("created %+v", created)
	}
	wantFieldError(t, fixture.send("POST", base, write, body), "username")
	wantError(t, "a field of a reseller", fixture.send("POST", base, write, strings.Replace(body, "}", `,"package":"Gold"}`, 1)), http.StatusBadRequest)

	entries := fixture.entries()
	if len(entries) != 1 || entries[0].What != "Create admin carla" || entries[0].For != "carla" || entries[0].Result != activity.Done {
		t.Errorf("Activity holds %+v", entries)
	}
	// Users are created at Reseller level, not under the users of Admin level.
	wantStatusOf(t, fixture.send("POST", "/api/v1/admin/users", write, body), http.StatusNotFound)
}

func TestTheWelcomeMessageOfNewAccounts(t *testing.T) {
	fixture := newFixture(t)
	write := bearer(fixture.writeToken)
	const path = "/api/v1/admin/welcome-messages/resellers"

	defaults := decode[WelcomeMessage](t, fixture.call("GET", path, write))
	if defaults.Subject == "" || !strings.Contains(defaults.Message, "|username|") {
		t.Errorf("the default is %+v", defaults)
	}
	own := WelcomeMessage{Subject: "Welcome", Message: "Hello |username|."}
	if saved := decode[WelcomeMessage](t, fixture.send("PUT", path, write, `{"subject":"Welcome","message":"Hello |username|."}`)); saved != own {
		t.Errorf("saved %+v", saved)
	}
	if shown := decode[WelcomeMessage](t, fixture.call("GET", path, write)); shown != own {
		t.Errorf("reads back as %+v", shown)
	}
	if answer := fixture.call("DELETE", path, write); answer.Code != http.StatusNoContent {
		t.Errorf("reset: %d %s", answer.Code, answer.Body)
	}
	if shown := decode[WelcomeMessage](t, fixture.call("GET", path, write)); shown != defaults {
		t.Errorf("after the reset it reads %+v", shown)
	}
	// What a token changes is written to the log.
	var got []string
	for _, entry := range fixture.entries() {
		got = append(got, entry.What)
	}
	if want := "Reset the welcome message of resellers|Save the welcome message of resellers"; strings.Join(got, "|") != want {
		t.Errorf("Activity holds %q, want %q", got, want)
	}
	wantStatusOf(t, fixture.call("GET", "/api/v1/admin/welcome-messages/users", write), http.StatusNotFound)
}

func wantStatusOf(t *testing.T, answer *httptest.ResponseRecorder, status int) {
	t.Helper()
	if answer.Code != status {
		t.Errorf("status %d, want %d: %s", answer.Code, status, answer.Body)
	}
}
