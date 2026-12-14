package checks

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"syscall"
	"testing"
	"time"

	"serverpanel/internal/monitorrules"
)

// adminCheck is a check of Admin level as the form would store it, without the database.
func adminCheck(kind monitorrules.Kind, address monitorrules.Address) Check {
	return Check{Kind: kind, Address: address, ExpectedStatus: 200, Seconds: 2, Every: 60, FailuresForDown: 2}
}

func webCheck(host string) Check {
	return adminCheck(monitorrules.KindWeb, monitorrules.Address{Scheme: "http", Host: host, Path: "/"})
}

// Rule: every connection of a check of Admin level goes to a public address alone, judged on the
// address dialled: a name that points inward reaches nothing and is never dialled.
func TestChecksReachPublicAddressesOnly(t *testing.T) {
	for _, inward := range []string{"127.0.0.1", "10.0.0.5", "169.254.169.254", "::1", "::ffff:127.0.0.1", "192.168.1.1"} {
		fixture := newFixture(t)
		fixture.serve(func(w http.ResponseWriter, r *http.Request) {})
		fixture.network.answers["inward.example"] = [][]netip.Addr{{netip.MustParseAddr(inward)}}
		for _, check := range []Check{
			webCheck("inward.example"),
			adminCheck(monitorrules.KindPort, monitorrules.Address{Host: "inward.example", Port: 25}),
			adminCheck(monitorrules.KindPing, monitorrules.Address{Host: "inward.example"}),
		} {
			want := ReasonNotPublic
			if check.Kind == monitorrules.KindPing && !netip.MustParseAddr(inward).Unmap().Is4() {
				want = ReasonName
			}
			if result := fixture.service.ask(ctx, check, fixture.sites); result.Failure.Reason != want {
				t.Errorf("a %s check of a name that points to %s: %+v, want %s", check.Kind, inward, result, want)
			}
		}
		if dialled := fixture.network.dialledAddresses(); len(dialled) != 0 || len(fixture.network.pinged) != 0 {
			t.Errorf("%s was reached: dialled %v, pinged %v", inward, dialled, fixture.network.pinged)
		}
	}
}

// Rule: of several addresses only the public ones are dialled, and an address the name points to
// at the second look-up is judged again at that run.
func TestTheDialledAddressIsWhatCounts(t *testing.T) {
	fixture := newFixture(t)
	fixture.serve(func(w http.ResponseWriter, r *http.Request) {})
	private := netip.MustParseAddr("10.0.0.5")
	fixture.network.answers["shop.example.org"] = [][]netip.Addr{{private, publicAddress}, {private}}
	check := webCheck("shop.example.org")

	if result := fixture.service.ask(ctx, check, fixture.sites); !result.HasPassed() {
		t.Errorf("the first run: %+v, want it passed through the public address", result)
	}
	if result := fixture.service.ask(ctx, check, fixture.sites); result.Failure.Reason != ReasonNotPublic {
		t.Errorf("the second run, the name now private: %+v, want not public", result)
	}
	if dialled := fixture.network.dialledAddresses(); !slices.Equal(dialled, []string{netip.AddrPortFrom(publicAddress, 80).String()}) {
		t.Errorf("dialled %v, want the public address once", dialled)
	}
}

// Rule: an admin's Port check may reach a host that points at this server's own public address;
// that is what the rule leaves.
func TestAPortCheckMayReachTheServersOwnPublicAddress(t *testing.T) {
	fixture := newFixture(t)
	fixture.serve(func(w http.ResponseWriter, r *http.Request) {})
	fixture.network.answers["own.example"] = [][]netip.Addr{{publicAddress}}
	if result := fixture.service.ask(ctx, adminCheck(monitorrules.KindPort, monitorrules.Address{Host: "own.example", Port: 25}), fixture.sites); !result.HasPassed() {
		t.Errorf("a Port check of the server's own address: %+v, want it passed", result)
	}
	fixture.network.dialErr = syscall.ECONNREFUSED
	if result := fixture.service.ask(ctx, adminCheck(monitorrules.KindPort, monitorrules.Address{Host: "own.example", Port: 26}), fixture.sites); result.Failure.Reason != ReasonRefused {
		t.Errorf("a refused port: %+v, want refused", result)
	}
}

// Rule: a redirect is the answer and is not followed, wherever it leads.
func TestARedirectIsNotFollowed(t *testing.T) {
	fixture := newFixture(t)
	asked := 0
	fixture.serve(func(w http.ResponseWriter, r *http.Request) {
		asked++
		http.Redirect(w, r, "http://127.0.0.1/", http.StatusFound)
	})
	fixture.network.answers["shop.example.org"] = [][]netip.Addr{{publicAddress}}
	result := fixture.service.ask(ctx, webCheck("shop.example.org"), fixture.sites)
	if result.Failure != (Failure{Reason: ReasonStatus, First: http.StatusFound, Second: http.StatusOK}) || asked != 1 {
		t.Errorf("a 302 to 127.0.0.1: %+v after %d requests, want status 302 instead of 200 after one", result, asked)
	}
}

// Rule: a Web page check sends its User-Agent and no header of its own beyond it, fails on a
// wrong status or a missing text, and passes otherwise.
func TestAWebPageCheckAsksOnePlainRequest(t *testing.T) {
	fixture := newFixture(t)
	var headers http.Header
	fixture.serve(func(w http.ResponseWriter, r *http.Request) {
		headers = r.Header.Clone()
		if r.URL.Path == "/broken" {
			w.WriteHeader(http.StatusBadGateway)
		}
		fmt.Fprint(w, "status: ok")
	})
	fixture.network.answers["shop.example.org"] = [][]netip.Addr{{publicAddress}}
	check := webCheck("shop.example.org")
	check.PageText = "ok"
	if result := fixture.service.ask(ctx, check, fixture.sites); !result.HasPassed() {
		t.Errorf("a page that holds the text: %+v", result)
	}
	if want := (http.Header{"User-Agent": {userAgent}}); fmt.Sprint(headers) != fmt.Sprint(want) {
		t.Errorf("the request carried %v, want %v alone", headers, want)
	}
	check.PageText = "welcome"
	if result := fixture.service.ask(ctx, check, fixture.sites); result.Failure.Reason != ReasonText {
		t.Errorf("a page without the text: %+v", result)
	}
	check.Address.Path = "/broken"
	if result := fixture.service.ask(ctx, check, fixture.sites); result.Failure != (Failure{Reason: ReasonStatus, First: 502, Second: 200}) {
		t.Errorf("a page that answers 502: %+v", result)
	}
}

// Rule: a certificate is checked against the authorities and the host; the end of one that is
// valid is kept.
func TestCertificatesAreChecked(t *testing.T) {
	fixture := newFixture(t)
	fixture.network.answers["example.com"] = [][]netip.Addr{{publicAddress}}
	check := webCheck("example.com")
	check.Address.Scheme = "https"

	fixture.serveTLS(func(w http.ResponseWriter, r *http.Request) {}, false)
	if result := fixture.service.ask(ctx, check, fixture.sites); result.Failure.Reason != ReasonCertificate {
		t.Errorf("a certificate of an unknown authority: %+v", result)
	}
	fixture.serveTLS(func(w http.ResponseWriter, r *http.Request) {}, true)
	if result := fixture.service.ask(ctx, check, fixture.sites); !result.HasPassed() || result.CertificateEnds == 0 {
		t.Errorf("a valid certificate: %+v, want it passed with the certificate's end", result)
	}
	fixture.network.answers["other.example"] = [][]netip.Addr{{publicAddress}}
	check.Address.Host = "other.example"
	if result := fixture.service.ask(ctx, check, fixture.sites); result.Failure.Reason != ReasonCertificate {
		t.Errorf("a certificate for another host: %+v", result)
	}
}

// Rule: a check that gets no answer within its seconds fails with them.
func TestACheckGivesUpAfterItsSeconds(t *testing.T) {
	fixture := newFixture(t)
	fixture.network.answers["slow.example"] = [][]netip.Addr{{publicAddress}}
	fixture.network.hold = make(chan struct{})
	check := webCheck("slow.example")
	check.Seconds = 1
	if result := fixture.service.ask(ctx, check, fixture.sites); result.Failure != (Failure{Reason: ReasonTimeout, First: 1}) {
		t.Errorf("a server that does not answer: %+v", result)
	}
}

// Rule: a Web page check of a name a site of this server answers on connects to the address the
// panel holds for the site, on 80 or 443, and never looks the name up; a user's check whose name
// is no longer its site's is not run.
func TestASitesCheckGoesToItsStoredAddress(t *testing.T) {
	fixture := newFixture(t)
	fixture.addSite("alice", "alice.test")
	fixture.serve(func(w http.ResponseWriter, r *http.Request) {})
	fixture.network.answers["alice.test"] = [][]netip.Addr{{publicAddress}}
	check := webCheck("www.alice.test")
	check.Owner = Owner{Username: "alice", Domain: "alice.test"}
	if result := fixture.service.ask(ctx, check, fixture.sites); !result.HasPassed() {
		t.Errorf("a user's check of its site: %+v", result)
	}
	if dialled := fixture.network.dialledAddresses(); !slices.Equal(dialled, []string{netip.AddrPortFrom(siteAddress, 80).String()}) || len(fixture.network.lookedUp) != 0 {
		t.Errorf("dialled %v after looking up %v, want the site's address on 80 and no look-up", dialled, fixture.network.lookedUp)
	}

	delete(fixture.sites, "www.alice.test")
	if result := fixture.service.ask(ctx, check, fixture.sites); result.Failure.Reason != ReasonName {
		t.Errorf("a user's check of a name its site no longer has: %+v, want not found", result)
	}
}

// Rule: a user's check asks its own site and nothing else, whether the name is another site of
// this server or any public name; neither is dialled.
func TestAUsersCheckAsksOnlyItsOwnSite(t *testing.T) {
	fixture := newFixture(t)
	fixture.addSite("alice", "alice.test")
	fixture.addSite("bob", "bob.test")
	fixture.serve(func(w http.ResponseWriter, r *http.Request) {})
	fixture.network.answers["shop.example.org"] = [][]netip.Addr{{publicAddress}}
	for _, host := range []string{"bob.test", "shop.example.org"} {
		check := webCheck(host)
		check.Owner = Owner{Username: "alice", Domain: "alice.test"}
		if result := fixture.service.ask(ctx, check, fixture.sites); result.Failure.Reason != ReasonName {
			t.Errorf("alice's check of %s: %+v, want not found", host, result)
		}
	}
	if dialled := fixture.network.dialledAddresses(); len(dialled) != 0 {
		t.Errorf("dialled %v, want nothing", dialled)
	}
}

// Rule: an address that net/url reads otherwise than the package took it apart is not dialled
// before a run, as one with a user name in its host would be.
func TestAnAddressThatReadsOtherwiseIsNotDialled(t *testing.T) {
	fixture := newFixture(t)
	fixture.serve(func(w http.ResponseWriter, r *http.Request) {})
	fixture.network.answers["evil.example"] = [][]netip.Addr{{publicAddress}}
	fixture.network.answers["user@evil.example"] = [][]netip.Addr{{publicAddress}}
	if result := fixture.service.ask(ctx, webCheck("user@evil.example"), fixture.sites); result.Failure.Reason != ReasonConnection {
		t.Errorf("a check of user@evil.example: %+v, want a connection failure", result)
	}
	if dialled := fixture.network.dialledAddresses(); len(dialled) != 0 {
		t.Errorf("dialled %v, want nothing", dialled)
	}
}

// Rule: Ping sends to the first IPv4 address of the name once it is public, and fails with the
// fixed sentence where the server lets the panel ping nothing.
func TestPingSendsToThePublicAddress(t *testing.T) {
	fixture := newFixture(t)
	fixture.network.answers["mail.example.com"] = [][]netip.Addr{{netip.MustParseAddr("2a01:4f8::1"), publicAddress}}
	check := adminCheck(monitorrules.KindPing, monitorrules.Address{Host: "mail.example.com"})
	if result := fixture.service.ask(ctx, check, fixture.sites); !result.HasPassed() || !slices.Equal(fixture.network.pinged, []netip.Addr{publicAddress}) {
		t.Errorf("a ping: %+v, pinged %v", result, fixture.network.pinged)
	}
	fixture.network.mayPing = false
	if result := fixture.service.ask(ctx, check, fixture.sites); result.Failure.Reason != ReasonNoPing {
		t.Errorf("a ping with the socket refused: %+v", result)
	}
}

// Rule: a DNS record check compares the answers as text and connects to none of them, a private
// address included.
func TestADNSCheckComparesAndConnectsToNothing(t *testing.T) {
	fixture := newFixture(t)
	fixture.network.answers["inward.example"] = [][]netip.Addr{{netip.MustParseAddr("10.0.0.5")}}
	fixture.network.mxRecord = []*net.MX{{Host: "mx1.example.com.", Pref: 10}}
	fixture.network.records["TXT example.com"] = []string{"v=spf1 -all"}
	for _, example := range []struct {
		recordType, name, expected string
		want                       Reason
	}{
		{"A", "inward.example", "10.0.0.5", ""},
		{"A", "inward.example", "10.0.0.6", ReasonAnswer},
		{"AAAA", "inward.example", "", ReasonName},
		{"A", "missing.example", "", ReasonName},
		{"MX", "example.com", "mx1.example.com", ""},
		{"TXT", "example.com", "v=spf1 -all", ""},
	} {
		check := adminCheck(monitorrules.KindDNS, monitorrules.Address{Host: example.name})
		check.RecordType, check.ExpectedAnswer = example.recordType, example.expected
		if result := fixture.service.ask(ctx, check, fixture.sites); result.Failure.Reason != example.want {
			t.Errorf("%s record of %s expecting %q: %+v, want %q", example.recordType, example.name, example.expected, result, example.want)
		}
	}
	if dialled := fixture.network.dialledAddresses(); len(dialled) != 0 {
		t.Errorf("a DNS record check dialled %v", dialled)
	}
}

// Rule: "Test now" runs the typed check under the same rule and stores nothing; a second while
// one runs and the eleventh within 600 seconds are refused.
func TestTestNowKeepsTheRuleAndItsCaps(t *testing.T) {
	fixture := newFixture(t)
	fixture.serve(func(w http.ResponseWriter, r *http.Request) {})
	fixture.network.answers["inward.example"] = [][]netip.Addr{{netip.MustParseAddr("127.0.0.1")}}
	_, result, err := fixture.service.Test(ctx, "chris", Owner{}, monitorrules.KindWeb, webForm("", "http://inward.example/"))
	if err != nil || result.Failure.Reason != ReasonNotPublic {
		t.Fatalf("Test now of an inward name: %+v, %v, want not public", result, err)
	}
	if checks, _ := fixture.service.All(ctx); len(checks) != 0 {
		t.Errorf("Test now stored %v", checks)
	}

	fixture.network.answers["slow.example"] = [][]netip.Addr{{publicAddress}}
	fixture.network.hold = make(chan struct{})
	slow := webForm("", "http://slow.example/")
	slow.Set(FieldSeconds, "5")
	done := make(chan error)
	go func() {
		_, _, err := fixture.service.Test(ctx, "chris", Owner{}, monitorrules.KindWeb, slow)
		done <- err
	}()
	for len(fixture.network.dialledAddresses()) == 0 {
		time.Sleep(time.Millisecond)
	}
	if _, _, err := fixture.service.Test(ctx, "chris", Owner{}, monitorrules.KindWeb, webForm("", "http://inward.example/")); err != ErrTestedTooOften {
		t.Errorf("a second Test now while one runs: %v, want too often", err)
	}
	close(fixture.network.hold)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	fixture.network.hold = nil

	for test := 3; test <= monitorrules.MaxTestsPerAccount; test++ {
		if _, _, err := fixture.service.Test(ctx, "chris", Owner{}, monitorrules.KindWeb, webForm("", "http://inward.example/")); err != nil {
			t.Fatalf("test %d: %v", test, err)
		}
	}
	typed := webForm("", "http://inward.example/")
	if _, _, err := fixture.service.Test(ctx, "chris", Owner{}, monitorrules.KindWeb, typed); err != ErrTestedTooOften {
		t.Errorf("the eleventh Test now within 600 seconds: %v, want too often", err)
	}
	if _, _, err := fixture.service.Test(ctx, "dana", Owner{}, monitorrules.KindWeb, typed); err != nil {
		t.Errorf("another account's Test now: %v", err)
	}
	fixture.clock.advance(monitorrules.TestWindowSeconds * time.Second)
	if _, _, err := fixture.service.Test(ctx, "chris", Owner{}, monitorrules.KindWeb, url.Values(typed)); err != nil {
		t.Errorf("Test now after the window: %v", err)
	}
}
