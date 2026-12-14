package sites

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
)

var ctx = context.Background()

// Rule: a new domain is made in this order: folders, PHP pool, PHP reloaded, site, web server
// reloaded. The row is not finished until the last step is done, and a new domain starts with
// the PHP settings of a fresh install, on the address of its account, with CGI as the limits say.
func TestAddMakesTheSiteStepByStep(t *testing.T) {
	fixture := newFixture(t)
	if err := fixture.service.Add(ctx, fixture.account("alan"), "alan.example.org", nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"folders alan.example.org of alan",
		"pool alan.example.org of alan 256/64/60 opcache=true errors=false",
		"reload-php",
		"site alan.example.org of alan on "+sharedAddress+" cgi",
		"reload-web",
	)
	fixture.wantRows("alan.example.org of alan")

	// alice has no CGI, an admin answers on the server's address.
	fixture.add("alice", "alice.example.org")
	fixture.forgetAsked()
	if err := fixture.service.Add(ctx, fixture.account("boss"), "boss.example.org", nil); err != nil {
		t.Fatal(err)
	}
	if asked := fixture.asked(); !strings.Contains(asked, "site boss.example.org of boss on "+serverAddress+" cgi") {
		t.Errorf("the site of an admin was asked as %q", asked)
	}
}

// Rule: when a step fails, the domain stays not finished, nothing after that step is asked, and
// its site and pool are taken off the server again so that it is never served; its folder stays.
// The page gets a fixed sentence, or the root service's own reason for a field it refused; its
// output goes to the error for the log and never into the sentence. A domain that is not
// finished can only be deleted.
func TestAddStopsAtTheStepThatFails(t *testing.T) {
	steps := []string{makeFolders, writePool, reloadPHP, writeSite, reloadWebServer}
	refusalSays := map[string]string{
		makeFolders:     "The server refused: the root service says no.",
		writePool:       "The server refused: the root service says no.",
		reloadPHP:       "PHP did not accept the change.",
		writeSite:       "The server refused: the root service says no.",
		reloadWebServer: "The web server did not accept the change.",
	}
	for position, failing := range steps {
		for _, failure := range []error{refusal, notAnswered} {
			fixture := newFixture(t)
			fixture.rootService.failures[failing] = failure
			fixture.rootService.output = []string{outputOfTest}

			err := fixture.service.Add(ctx, fixture.account("alice"), "alice.example.org", nil)
			want := refusalSays[failing]
			if failure == notAnswered {
				want = "The server gave no answer."
			}
			wantFailed(t, err, want)
			var failed *FailedError
			if errors.As(err, &failed) && strings.Contains(failed.Reason, "secret.example.net") {
				t.Errorf("%s: the sentence for the page carries the root service's output: %q", failing, failed.Reason)
			}
			if err == nil || !strings.Contains(err.Error(), outputOfTest) {
				t.Errorf("%s: the error for the log is %q, want the root service's output in it", failing, err)
			}
			fixture.wantRows("alice.example.org of alice not finished")
			asked := fixture.rootService.asked
			if len(asked) != position+1+len(takenOff) || !slices.Equal(asked[position+1:], takenOff) {
				t.Errorf("%s failed, and the root service was asked %q, want the steps up to it and then %q", failing, asked, takenOff)
			}

			fixture.rootService.failures = map[string]error{}
			var refused *accounts.FieldError
			if err := fixture.service.Suspend(ctx, fixture.account("alice"), []string{"alice.example.org"}, nil); !errors.As(err, &refused) {
				t.Errorf("suspending a domain that is not finished: %v, want a refusal", err)
			}
			fixture.wantRows("alice.example.org of alice not finished")
			if err := fixture.service.Delete(ctx, fixture.account("alice"), []string{"alice.example.org"}, nil); err != nil {
				t.Errorf("deleting a domain that is not finished: %v", err)
			}
			fixture.wantRows("")
		}
	}
}

// Rule: a name is answered by one site, and the names above and under a domain stay with the
// account that has it. The panel's own names are taken. A refused name writes nothing and asks
// the root service nothing, and its message names no domain of another account.
func TestNamesThatCollide(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "alice.example.org")
	fixture.add("webhaus", "shop.webhaus.example")
	// The panel keeps answering on its previous name beside the new one.
	fixture.saveServerCard("new.example.net", "3")
	const (
		onServer       = "This domain is on the server already."
		ofAnother      = "This name belongs with a domain of another account."
		ofThePanel     = "The panel itself answers on this name."
		labelsAndChars = "Give a name such as example.com"
		withoutWWW     = "Leave out www. in front"
	)
	tests := []struct {
		username, name string
		says           string // empty: the domain is added
	}{
		{"alan", "alice.example.org", onServer},
		{"alice", "alice.example.org", onServer},
		{"alan", "blog.alice.example.org", ofAnother},
		{"alan", "deep.blog.alice.example.org", ofAnother},
		{"alan", "webhaus.example", ofAnother},
		{"alan", "new.example.net", ofThePanel},
		{"alan", panelHostname, ofThePanel},
		{"alan", "Alan.example.org", labelsAndChars},
		{"alan", "https://alan.example.org", labelsAndChars},
		{"alan", "", labelsAndChars},
		{"alan", "www.alan.example.org", withoutWWW},
		// The names under an account's own domain are its own, and a name that only looks alike
		// belongs with nothing.
		{"alice", "blog.alice.example.org", ""},
		{"alan", "malice.example.org", ""},
		{"webhaus", "example.net", ""},
	}
	for _, test := range tests {
		before := fixture.rows()
		err := fixture.service.Add(ctx, fixture.account(test.username), test.name, nil)
		if test.says == "" {
			if err != nil {
				t.Errorf("%s adds %q: %v, want it added", test.username, test.name, err)
			}
			continue
		}
		var refused *accounts.FieldError
		if !errors.As(err, &refused) || refused.Field != FieldDomain || !strings.HasPrefix(refused.Message, test.says) {
			t.Errorf("%s adds %q: %v, want a refusal at the domain field that starts with %q", test.username, test.name, err, test.says)
			continue
		}
		for _, foreign := range []string{"alice.example.org", "webhaus.example"} {
			if test.name != foreign && strings.Contains(refused.Message, foreign) {
				t.Errorf("%s adds %q: the message names %s: %q", test.username, test.name, foreign, refused.Message)
			}
		}
		if fixture.rows() != before {
			t.Errorf("%s adds %q: refused, but the table changed to %q", test.username, test.name, fixture.rows())
		}
	}
}

// Rule: the www form of a name is the same site: a domain whose www form the panel or another
// site answers on is refused.
func TestWWWFormsCollide(t *testing.T) {
	existing := newHosted([]Domain{{Name: "www.shop.example.org", Username: "alice"}}, nil, nil)
	if err := checkName("shop.example.org", "alan", FieldDomain, existing, nil); err == nil {
		t.Error("shop.example.org was taken beside a site that answers on www.shop.example.org")
	}
	if err := checkName("panel.example.net", "alan", FieldDomain, hosted{}, []string{"www.panel.example.net"}); err == nil {
		t.Error("panel.example.net was taken while the panel answers on www.panel.example.net")
	}
	if err := checkName("other.example.org", "alan", FieldDomain, existing, []string{"www.panel.example.net"}); err != nil {
		t.Errorf("a name that collides with nothing was refused: %v", err)
	}
}

// Rule: an account's domains, unfinished ones included, count against its Domains limit, and
// those of a user also against the limit of the account that created it, with that account's
// own domains and those of its other users. A limit without a number refuses nothing.
func TestLimits(t *testing.T) {
	const (
		ofAccount  = "This account has as many domains as its limit allows."
		ofReseller = "The reseller of this account has as many domains as its limit allows."
	)
	fixture := newFixture(t)
	// alice may have 2, alan 2 and hostco 3 with those of its users.
	fixture.add("alice", "one.example.org")
	fixture.rootService.failures[makeFolders] = notAnswered
	if err := fixture.service.Add(ctx, fixture.account("alice"), "two.example.org", nil); err == nil {
		t.Fatal("the second domain was to stay not finished")
	}
	fixture.rootService.failures = map[string]error{}
	wantRefused(t, fixture.service.Add(ctx, fixture.account("alice"), "three.example.org", nil), ofAccount)

	fixture.add("alan", "four.example.org")
	wantRefused(t, fixture.service.Add(ctx, fixture.account("alan"), "five.example.org", nil), ofReseller)
	wantRefused(t, fixture.service.Add(ctx, fixture.account("hostco"), "six.example.org", nil), ofAccount)
	fixture.wantRows("four.example.org of alan; one.example.org of alice; two.example.org of alice not finished")
	fixture.wantAsked()

	if counted, err := fixture.service.CountedAgainst(ctx, fixture.account("hostco")); err != nil || counted != 3 {
		t.Errorf("%d domains count against hostco (%v), want 3", counted, err)
	}
	if counted, err := fixture.service.CountedAgainst(ctx, fixture.account("alice")); err != nil || counted != 2 {
		t.Errorf("%d domains count against alice (%v), want 2", counted, err)
	}

	// A deleted domain makes room again.
	if err := fixture.service.Delete(ctx, fixture.account("alice"), []string{"two.example.org"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.add("hostco", "six.example.org")

	for number := range 5 {
		fixture.add("webhaus", "site"+string(rune('a'+number))+".example.com")
	}
}

// Rule: a domain needs the address its site answers on.
func TestAddNeedsAnAddress(t *testing.T) {
	fixture := newFixture(t)
	err := fixture.service.Add(ctx, fixture.account("bobby"), "bobby.example.org", nil)
	wantRefused(t, err, "This account has no IP address yet, so it cannot have a domain.")
	fixture.wantRows("")
	fixture.wantAsked()
}

// Rule: the create forms check the first domain of an account that does not exist yet as Add
// would, and write nothing.
func TestCheckFirst(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "alice.example.org")
	fixture.add("alan", "alan.example.org", "alan.example.com")
	newUser := accounts.Account{Username: "newuser", Role: accounts.RoleUser, Creator: "webhaus", Limits: accounts.Limits{Domains: accounts.Limit{Value: 1}}}
	if err := fixture.service.CheckFirst(ctx, newUser, "newuser.example.org"); err != nil {
		t.Errorf("a first domain that fits was refused: %v", err)
	}
	wantRefused(t, fixture.service.CheckFirst(ctx, newUser, "alice.example.org"), "This domain is on the server already.")
	wantRefused(t, fixture.service.CheckFirst(ctx, newUser, "blog.alice.example.org"), "This name belongs with a domain of another account.")

	withoutRoom := newUser
	withoutRoom.Limits.Domains = accounts.Limit{}
	wantRefused(t, fixture.service.CheckFirst(ctx, withoutRoom, "newuser.example.org"), "This account has as many domains as its limit allows.")
	ofHostco := newUser
	ofHostco.Creator = "hostco"
	wantRefused(t, fixture.service.CheckFirst(ctx, ofHostco, "newuser.example.org"), "The reseller of this account has as many domains as its limit allows.")

	fixture.wantRows("alan.example.com of alan; alan.example.org of alan; alice.example.org of alice")
	fixture.wantAsked()
}
