package api

import (
	"net/http"
	"strings"
	"testing"

	"serverpanel/internal/apitokens"
)

func TestAddressesOfTheIPManagerAndIPAssignment(t *testing.T) {
	fixture := newFixture(t)
	const free, other = "203.0.113.11", "203.0.113.12"
	for _, address := range []string{free, other} {
		fixture.exec("INSERT INTO ips (address, netmask, status) VALUES (?, '255.255.255.0', 'free')", address)
	}
	boss := bearer(fixture.writeToken)
	hostco := bearer(fixture.createToken("hostco", "Script", apitokens.CanEverything))
	// An admin has Reseller level.
	second := bearer(fixture.createToken("second", "Script", apitokens.CanEverything))
	fixture.exec(`UPDATE accounts SET limits = '{"IPs":{"Unlimited":true}}' WHERE username = 'second'`)

	if list := decode[IPAddressList](t, fixture.call("GET", "/api/v1/admin/ips", boss)); len(list.Addresses) != 2 {
		t.Fatalf("the IP manager lists %+v", list)
	}
	wantError(t, "a reseller in the IP manager", fixture.call("GET", "/api/v1/admin/ips", hostco), http.StatusForbidden)
	wantFieldError(t, fixture.send("PUT", "/api/v1/admin/ips/"+free+"/reseller", boss, `{"reseller":""}`), "reseller")
	assigned := decode[IPAddress](t, fixture.send("PUT", "/api/v1/admin/ips/"+free+"/reseller", boss, `{"reseller":"second"}`))
	if assigned.Reseller != "second" || assigned.Status != "free" {
		t.Errorf("assigned %+v", assigned)
	}
	wantError(t, "an address nobody listed", fixture.send("PUT", "/api/v1/admin/ips/203.0.113.99/reseller", boss, `{"reseller":"hostco"}`), http.StatusForbidden)

	if own := decode[IPAddressList](t, fixture.call("GET", "/api/v1/reseller/ips", second)); len(own.Addresses) != 1 || own.Addresses[0].Address != free {
		t.Errorf("second has %+v", own)
	}
	wantFieldError(t, fixture.send("PATCH", "/api/v1/reseller/ips/"+free, second, `{"status":"owned"}`), "status")
	if shared := decode[IPAddress](t, fixture.send("PATCH", "/api/v1/reseller/ips/"+free, second, `{"status":"shared"}`)); shared.Status != "shared" {
		t.Errorf("shared %+v", shared)
	}
	wantError(t, "an address of nobody's", fixture.send("PATCH", "/api/v1/reseller/ips/"+other, second, `{"status":"shared"}`), http.StatusForbidden)
	if freed := decode[IPAddress](t, fixture.send("PATCH", "/api/v1/reseller/ips/"+free, second, `{"status":"free"}`)); freed.Status != "free" {
		t.Errorf("freed %+v", freed)
	}
	if back := decode[IPAddress](t, fixture.call("DELETE", "/api/v1/admin/ips/"+free+"/reseller", boss)); back.Reseller != "" {
		t.Errorf("taken back %+v", back)
	}

	if pairs := decode[NameServers](t, fixture.call("GET", "/api/v1/reseller/name-servers", hostco)); len(pairs.Pairs) != 0 || pairs.Domains == nil {
		t.Errorf("hostco's name servers are %+v", pairs)
	}
	wantError(t, "a pair nobody made", fixture.call("DELETE", "/api/v1/reseller/name-servers/example.com", hostco), http.StatusForbidden)

	var got []string
	for _, entry := range fixture.entries() {
		got = append(got, entry.What)
	}
	want := "Take the IP address " + free + " back from its reseller|Free the IP address " + free + "|Share the IP address " + free + "|Assign the IP address " + free + " to second"
	if joined := strings.Join(got, "|"); joined != want {
		t.Errorf("Activity holds %s, want %s", joined, want)
	}
}
