package api

import (
	"net/http"
	"testing"
)

// An account reads its own bandwidth per day, an admin the server's; a reseller or a user is not
// let at the server's.
func TestBandwidthPerDay(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.exec("INSERT INTO bandwidth_days VALUES ('alice', '', 'web', '2026-12-09', 5)")
	fixture.exec("INSERT INTO bandwidth_days VALUES ('bob', '', 'web', '2026-12-09', 7)")
	fixture.exec("INSERT INTO bandwidth_days VALUES ('bob', '', 'web', '2026-11-09', 9)")
	fixture.givePassword("alice")
	fixture.givePassword("hostco")

	alices := decode[BandwidthHistory](t, fixture.call("GET", "/api/v1/account/bandwidth", bearer(fixture.signIn("alice"))))
	server := decode[BandwidthHistory](t, fixture.call("GET", "/api/v1/admin/bandwidth", bearer(fixture.readToken)))
	for what, history := range map[string]BandwidthHistory{"alice's": alices, "the server's": server} {
		if len(history.Days) != BandwidthDaysShown || history.Days[0].Day != "2026-11-10" || history.Days[BandwidthDaysShown-1].Day != "2026-12-09" {
			t.Fatalf("%s days are %+v", what, history.Days)
		}
	}
	if got := alices.Days[BandwidthDaysShown-1].Bytes; got != 5 {
		t.Errorf("alice's last day has %d bytes, want 5", got)
	}
	if got := server.Days[BandwidthDaysShown-1].Bytes; got != 12 {
		t.Errorf("the server's last day has %d bytes, want 12", got)
	}
	answer := fixture.call("GET", "/api/v1/admin/bandwidth", bearer(fixture.signIn("hostco")))
	if answer.Code != http.StatusForbidden {
		t.Errorf("a reseller reading the server's bandwidth got %d", answer.Code)
	}
}
