package api

import (
	"net/http"
	"slices"
	"testing"
	"time"
)

// Each list holds the domains its caller may see: its own, its users', or every one.
func TestDomainLists(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.exec(`INSERT INTO domains (name, username, suspended, not_finished, memory_mb, upload_mb, run_seconds, opcache, show_errors)
		VALUES ('hostco-own.example', 'hostco', 0, 0, 256, 64, 60, 1, 0), ('boss-own.example', 'boss', 0, 0, 256, 64, 60, 1, 0)`)
	for _, username := range []string{"alice", "hostco", "boss"} {
		fixture.givePassword(username)
	}
	listed := func(path, username string) []string {
		t.Helper()
		answer := fixture.call("GET", path, bearer(fixture.signIn(username)))
		if answer.Code != http.StatusOK {
			t.Fatalf("GET %s as %s: %d %s", path, username, answer.Code, answer.Body)
		}
		var names []string
		for _, domain := range decode[DomainList](t, answer).Domains {
			names = append(names, domain.Name+" "+domain.Account+" "+domain.Role)
		}
		return names
	}
	// The fixture gives alice four domains.
	alices := []string{"alice.example alice user", "blog.example alice user", "coming.example alice user", "shop.example alice user"}
	for _, test := range []struct {
		path, username string
		want           []string
	}{
		{"/api/v1/account/domains", "alice", alices},
		{"/api/v1/account/domains", "hostco", []string{"hostco-own.example hostco reseller"}},
		{"/api/v1/reseller/domains", "hostco", alices},
		{"/api/v1/reseller/domains", "boss", nil},
		{"/api/v1/admin/domains", "boss", []string{"alice.example alice user", "blog.example alice user", "boss-own.example boss admin",
			"coming.example alice user", "hostco-own.example hostco reseller", "shop.example alice user"}},
	} {
		if got := listed(test.path, test.username); !slices.Equal(got, test.want) {
			t.Errorf("GET %s as %s lists %q, want %q", test.path, test.username, got, test.want)
		}
	}
	for path, username := range map[string]string{"/api/v1/admin/domains": "hostco", "/api/v1/reseller/domains": "alice"} {
		if answer := fixture.call("GET", path, bearer(fixture.signIn(username))); answer.Code != http.StatusForbidden {
			t.Errorf("GET %s as %s answered %d", path, username, answer.Code)
		}
	}
}

// An account reads the newest entries done for itself, and no other account's.
func TestRecentActivity(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	for number := range RecentActivityShown + 1 {
		fixture.exec("INSERT INTO activity (what, done_for, started_by, started, took, result) VALUES (?, 'alice', 'hostco as alice', ?, 0, 'done')",
			"Step "+string(rune('a'+number)), testNow.Add(-time.Duration(RecentActivityShown-number)*time.Minute).UnixNano())
	}
	fixture.exec("INSERT INTO activity (what, done_for, started_by, started, took, result) VALUES ('Bob only', 'bob', 'bob', ?, 0, 'done')", testNow.UnixNano())
	fixture.givePassword("alice")
	recent := decode[RecentActivity](t, fixture.call("GET", "/api/v1/account/activity", bearer(fixture.signIn("alice")))).Entries
	if len(recent) != RecentActivityShown || recent[0].What != "Step f" || recent[0].StartedBy != "hostco as alice" || recent[0].Result != "done" {
		t.Errorf("alice's recent activity is %+v", recent)
	}
	for _, entry := range recent {
		if entry.What == "Bob only" || entry.What == "Step a" {
			t.Errorf("alice's recent activity holds %q", entry.What)
		}
	}
}
