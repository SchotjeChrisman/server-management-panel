package ips

import (
	"context"
	"testing"
)

// The states an address can be in, by status, assignment and use. Each test puts the server's
// address and one more of webhaus beside it.
var states = map[string]Address{
	"server":                   {Address: serverAddress, Status: Server, Accounts: []string{"carol"}},
	"free, no reseller's":      {Address: second, Status: Free},
	"free, of hostco":          {Address: second, Status: Free, Reseller: "hostco"},
	"shared, of hostco":        {Address: second, Status: Shared, Reseller: "hostco"},
	"shared and used":          {Address: second, Status: Shared, Reseller: "hostco", Accounts: []string{"hostco"}},
	"owned by alice":           {Address: second, Status: Owned, Reseller: "hostco", Accounts: []string{"alice"}},
	"free, of webhaus":         {Address: fourth, Status: Free, Reseller: "webhaus"},
	"an address nobody listed": {Address: "203.0.113.200"},
}

// button is one button of the two pages, pressed by one account for one ticked address.
type button struct {
	name  string
	actor string
	press func(fixture *fixture, address string) error
}

var (
	assignToHostco = button{"Assign to hostco", "boss", func(fixture *fixture, address string) error {
		return fixture.service.Assign(context.Background(), fixture.account("boss"), "hostco", []string{address})
	}}
	unassign = button{"Remove from reseller", "boss", func(fixture *fixture, address string) error {
		return fixture.service.Unassign(context.Background(), fixture.account("boss"), []string{address})
	}}
	deleteIt = button{"Delete", "boss", func(fixture *fixture, address string) error {
		return fixture.service.Delete(context.Background(), fixture.account("boss"), []string{address}, nil)
	}}
)

func share(actor string) button {
	return button{"Share selected", actor, func(fixture *fixture, address string) error {
		return fixture.service.Share(context.Background(), fixture.account(actor), []string{address})
	}}
}

func free(actor string) button {
	return button{"Free selected", actor, func(fixture *fixture, address string) error {
		return fixture.service.Free(context.Background(), fixture.account(actor), []string{address})
	}}
}

// gone is what a deleted address is afterwards.
const gone = ""

// Rule: every status change, by status, assignment and who asks. A request is either carried out,
// and after is the ticked address as the list then has it, or refused with these words or with
// notAllowed, and changes nothing.

func TestStatusChanges(t *testing.T) {
	const (
		serverLine  = serverAddress + " server used by carol"
		webhausLine = fourth + " free of webhaus"
	)
	tests := []struct {
		button  button
		state   string
		after   string
		refusal string
	}{
		{assignToHostco, "server", "", "the server's address and cannot be assigned"},
		{assignToHostco, "free, no reseller's", second + " free of hostco", ""},
		{assignToHostco, "free, of hostco", "", "assigned to hostco already"},
		{assignToHostco, "shared, of hostco", "", "assigned to hostco already"},
		{assignToHostco, "owned by alice", "", "assigned to hostco already"},
		{assignToHostco, "free, of webhaus", "", "assigned to webhaus already"},
		{assignToHostco, "an address nobody listed", "", notAllowed},

		{unassign, "server", "", "belongs to no reseller"},
		{unassign, "free, no reseller's", "", "not assigned to a reseller"},
		{unassign, "free, of hostco", second + " free", ""},
		{unassign, "shared, of hostco", "", "only a free address can be taken back"},
		{unassign, "shared and used", "", "only a free address can be taken back"},
		{unassign, "owned by alice", "", "only a free address can be taken back"},
		{unassign, "an address nobody listed", "", notAllowed},

		{deleteIt, "server", "", "only when it is the last address"},
		{deleteIt, "free, no reseller's", gone, ""},
		{deleteIt, "free, of hostco", "", "assigned to hostco"},
		{deleteIt, "shared, of hostco", "", "assigned to hostco"},
		{deleteIt, "owned by alice", "", "assigned to hostco"},
		{deleteIt, "an address nobody listed", "", notAllowed},

		{share("hostco"), "server", "", "not yours to change"},
		{share("hostco"), "free, no reseller's", "", notAllowed},
		{share("hostco"), "free, of hostco", second + " shared of hostco", ""},
		{share("hostco"), "shared, of hostco", "", "shared already"},
		{share("hostco"), "owned by alice", "", "belongs to the user alice and cannot be shared"},
		{share("hostco"), "free, of webhaus", "", notAllowed},
		{share("hostco"), "an address nobody listed", "", notAllowed},

		{free("hostco"), "server", "", "not yours to change"},
		{free("hostco"), "free, no reseller's", "", notAllowed},
		{free("hostco"), "free, of hostco", "", "free already"},
		{free("hostco"), "shared, of hostco", second + " free of hostco", ""},
		{free("hostco"), "shared and used", "", "accounts still use it"},
		{free("hostco"), "owned by alice", "", "belongs to the user alice"},
		{free("hostco"), "free, of webhaus", "", notAllowed},

		// Who asks: the server's address is on the page of an account whose accounts may use
		// it, and an address of one reseller is on no other page, an admin's included.
		{share("webhaus"), "server", "", notAllowed},
		{free("webhaus"), "server", "", notAllowed},
		{share("boss"), "server", "", "not yours to change"},
		{share("boss"), "free, of hostco", "", notAllowed},
		{free("boss"), "shared, of hostco", "", notAllowed},
		{share("webhaus"), "free, of webhaus", fourth + " shared of webhaus", ""},
		{share("alice"), "free, of hostco", "", notAllowed},
		{free("alice"), "shared, of hostco", "", notAllowed},
		{button{"Assign to hostco", "hostco", func(fixture *fixture, address string) error {
			return fixture.service.Assign(context.Background(), fixture.account("hostco"), "hostco", []string{address})
		}}, "free, no reseller's", "", notAllowed},
		{button{"Remove from reseller", "hostco", func(fixture *fixture, address string) error {
			return fixture.service.Unassign(context.Background(), fixture.account("hostco"), []string{address})
		}}, "free, of hostco", "", notAllowed},
		{button{"Delete", "hostco", func(fixture *fixture, address string) error {
			return fixture.service.Delete(context.Background(), fixture.account("hostco"), []string{address}, nil)
		}}, "free, no reseller's", "", notAllowed},
	}
	for _, test := range tests {
		t.Run(test.button.name+" by "+test.button.actor+": "+test.state, func(t *testing.T) {
			fixture := newFixture(t)
			state := states[test.state]
			rows := []Address{{Address: serverAddress, Status: Server, Accounts: []string{"carol"}}}
			if state.Status != Server && state.Status != "" {
				rows = append(rows, state)
			}
			if state.Address != fourth {
				rows = append(rows, Address{Address: fourth, Status: Free, Reseller: "webhaus"})
			}
			fixture.put(rows...)
			before := fixture.list()

			err := test.button.press(fixture, state.Address)
			switch test.refusal {
			case "":
				if err != nil {
					t.Fatalf("the answer is %q (%v), want it done", answerOf(err), err)
				}
				want := serverLine
				if test.after != gone {
					want += "; " + test.after
				}
				if state.Address != fourth {
					want += "; " + webhausLine
				}
				fixture.wantList(want)
			case notAllowed:
				if answerOf(err) != notAllowed {
					t.Errorf("the answer is %q (%v), want not allowed", answerOf(err), err)
				}
				fixture.wantList(before)
			default:
				wantRefused(t, err, "", test.refusal)
				fixture.wantList(before)
			}
		})
	}
}

// Rule: one ticked address that does not allow it refuses the whole request, and changes nothing.
func TestOneTickedAddressRefusesTheWholeRequest(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	boss, hostco := fixture.account("boss"), fixture.account("hostco")
	fixture.put(
		Address{Address: serverAddress, Status: Server},
		Address{Address: second, Status: Free},
		Address{Address: third, Status: Free, Reseller: "hostco"},
		Address{Address: fourth, Status: Shared, Reseller: "hostco"},
	)
	before := fixture.list()
	requests := map[string]func() error{
		"assign a free one and an assigned one": func() error { return fixture.service.Assign(ctx, boss, "webhaus", []string{second, third}) },
		"take back a free one and a shared one": func() error { return fixture.service.Unassign(ctx, boss, []string{third, fourth}) },
		"delete a free one and an assigned one": func() error { return fixture.service.Delete(ctx, boss, []string{second, third}, nil) },
		"delete a free one and one not listed":  func() error { return fixture.service.Delete(ctx, boss, []string{second, "203.0.113.200"}, nil) },
		"share a free one and a shared one":     func() error { return fixture.service.Share(ctx, hostco, []string{third, fourth}) },
		"free a shared one and a free one":      func() error { return fixture.service.Free(ctx, hostco, []string{fourth, third}) },
		"share its own and the server's":        func() error { return fixture.service.Share(ctx, hostco, []string{third, serverAddress}) },
	}
	for name, request := range requests {
		if err := request(); err == nil {
			t.Errorf("%s: the request was carried out", name)
		}
		fixture.wantList(before)
	}
	fixture.wantAsked()
}

// Nothing ticked asks for nothing: no change, and no request to the root service.
func TestNothingTickedChangesNothing(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	boss := fixture.account("boss")
	fixture.put(Address{Address: serverAddress, Status: Server})
	for name, err := range map[string]error{
		"assign": fixture.service.Assign(ctx, boss, "", nil), "take back": fixture.service.Unassign(ctx, boss, nil),
		"delete": fixture.service.Delete(ctx, boss, nil, nil), "share": fixture.service.Share(ctx, boss, nil), "free": fixture.service.Free(ctx, boss, nil),
	} {
		if err != nil {
			t.Errorf("%s with nothing ticked: %v", name, err)
		}
	}
	fixture.wantList(serverAddress + " server")
	fixture.wantAsked()
}

// Rule: IP assignment shows the server's address to an account whose accounts may use it, and
// each account with Reseller level its own addresses.
func TestWhatIPAssignmentShows(t *testing.T) {
	fixture := newFixture(t)
	fixture.put(
		Address{Address: serverAddress, Status: Server},
		Address{Address: second, Status: Shared, Reseller: "hostco", Accounts: []string{"hostco"}},
		Address{Address: third, Status: Owned, Reseller: "hostco", Accounts: []string{"alice"}},
		Address{Address: fourth, Status: Free, Reseller: "webhaus"},
		Address{Address: ninth, Status: Free},
	)
	shown := map[string]string{
		"boss":    serverAddress + " server",
		"hostco":  serverAddress + " server; " + second + " shared of hostco used by hostco; " + third + " owned of hostco used by alice",
		"webhaus": fourth + " free of webhaus",
	}
	for username, want := range shown {
		addresses, err := fixture.service.Of(context.Background(), fixture.account(username))
		if err != nil || describe(addresses) != want {
			t.Errorf("%s sees %q, %v; want %q", username, describe(addresses), err, want)
		}
	}
	if _, err := fixture.service.Of(context.Background(), fixture.account("alice")); answerOf(err) != notAllowed {
		t.Errorf("a user asks for IP assignment: %v, want not allowed", err)
	}
	if _, err := fixture.service.All(context.Background(), fixture.account("hostco")); answerOf(err) != notAllowed {
		t.Errorf("a reseller asks for the IP manager: %v, want not allowed", err)
	}
}

// Rule: an address that carries a name server cannot be taken from its reseller or deleted; its
// status and its use for sites are not affected, and both lists show the name it carries.
func TestAnAddressWithANameServerStays(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	boss, hostco := fixture.account("boss"), fixture.account("hostco")
	fixture.put(
		Address{Address: serverAddress, Status: Server},
		Address{Address: second, Status: Free},
		Address{Address: third, Status: Free, Reseller: "hostco"},
	)
	fixture.nameServers = map[string]string{second: "ns1.boss.example", third: "ns2.hostco.example"}
	before := fixture.list()

	wantRefused(t, fixture.service.Unassign(ctx, boss, []string{third}), "", "203.0.113.12 carries the name server ns2.hostco.example. Delete its name servers first.")
	wantRefused(t, fixture.service.Delete(ctx, boss, []string{second}, nil), "", "203.0.113.11 carries the name server ns1.boss.example. Delete its name servers first.")
	fixture.wantList(before)
	fixture.wantAsked()

	if err := fixture.service.Share(ctx, hostco, []string{third}); err != nil {
		t.Errorf("an address with a name server was not shared: %v", err)
	}
	all, err := fixture.service.All(ctx, boss)
	if err != nil || len(all) != 3 || all[1].NameServer != "ns1.boss.example" || all[2].NameServer != "ns2.hostco.example" || all[0].NameServer != "" {
		t.Errorf("the IP manager lists %+v (%v), want the names the addresses carry", all, err)
	}
	own, err := fixture.service.Of(ctx, hostco)
	if err != nil || len(own) != 2 || own[1].NameServer != "ns2.hostco.example" {
		t.Errorf("IP assignment lists %+v (%v), want the name the address carries", own, err)
	}
}
