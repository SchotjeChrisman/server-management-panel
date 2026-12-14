package ips

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

// Rule: "Add IP" takes an address by the address rule and a netmask of 8 to 32 leading one-bits,
// both exactly as one of the server's interfaces carries them, each address once.
func TestAddRefusesWhatTheServerDoesNotCarry(t *testing.T) {
	fixture := newFixture(t)
	boss := fixture.account("boss")
	fixture.put(Address{Address: serverAddress, Status: Server})
	tests := []struct {
		why, address, netmask string
		field, says           string
	}{
		{"a leading zero", "203.0.113.011", netmask, FieldAddress, "without leading zeros"},
		{"no address", "example.com", netmask, FieldAddress, "IPv4"},
		{"IPv6", "2001:db8::1", "255.255.255.0", FieldAddress, "IPv4"},
		{"the loopback address, which the server carries", "127.0.0.1", "255.0.0.0", FieldAddress, "No site can answer"},
		{"the unspecified address", "0.0.0.0", netmask, FieldAddress, "No site can answer"},
		{"a netmask with a gap", second, "255.255.0.255", FieldNetmask, "netmask"},
		{"a netmask of 7 bits", second, "254.0.0.0", FieldNetmask, "netmask"},
		{"a netmask as a number of bits", second, "24", FieldNetmask, "netmask"},
		{"an address the server does not carry", "203.0.113.200", netmask, FieldAddress, "does not have this address"},
		{"an address the server carries with another netmask", second, "255.255.0.0", FieldAddress, "does not have this address"},
		{"an address that is listed", serverAddress, netmask, FieldAddress, "in the list already"},
	}
	for _, test := range tests {
		wantRefused(t, fixture.service.Add(context.Background(), boss, test.address, test.netmask, nil), test.field, test.says)
	}
	fixture.wantList(serverAddress + " server")
	fixture.wantAsked()
}

// Rule: the first address added becomes the server's; later ones start free and no reseller's.
// Every change of the list has the root service write the default sites for the whole list,
// lowest address first, and load them.
func TestAddListsTheAddressAndWritesTheDefaultSites(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	boss := fixture.account("boss")
	for _, address := range []string{serverAddress, second, ninth} {
		if err := fixture.service.Add(ctx, boss, address, netmask, nil); err != nil {
			t.Fatal(err)
		}
	}
	fixture.wantList(ninth + " free; " + serverAddress + " server; " + second + " free")
	fixture.wantAsked(
		"write "+serverAddress, "reload",
		"write "+serverAddress+" "+second, "reload",
		"write "+ninth+" "+serverAddress+" "+second, "reload",
	)
	all, err := fixture.service.All(ctx, boss)
	if err != nil || len(all) != 3 || all[1].Netmask != netmask {
		t.Errorf("the netmask is not kept: %+v, %v", all, err)
	}
}

func TestAddStopsAtTheMostAddressesTheListTakes(t *testing.T) {
	fixture := newFixture(t)
	for count := range MaxAddresses {
		fixture.put(Address{Address: netip.AddrFrom4([4]byte{198, 51, 100, byte(count)}).String(), Status: Free})
	}
	wantRefused(t, fixture.service.Add(context.Background(), fixture.account("boss"), second, netmask, nil), FieldAddress, "takes no more")
	fixture.wantAsked()
}

// Rule: when the root service refuses or gives no answer, the change of the list is undone, and
// what the root service said goes into the error for the server's log and onto no page.
func TestAChangeOfTheListIsUndoneWhenTheRootServiceFails(t *testing.T) {
	ctx := context.Background()
	failures := []struct {
		why                   string
		failWrite, failReload error
		asked                 []string
	}{
		{"the write is refused", &rootapi.RefusedError{Reason: "no"}, nil, []string{"write"}},
		{"the test of the reload fails", nil, &rootapi.RefusedError{Reason: "the web server did not accept its configuration"}, []string{"write", "reload"}},
		{"no answer comes", nil, errors.New("reach the root service: timeout"), []string{"write", "reload"}},
	}
	for _, failure := range failures {
		t.Run(failure.why, func(t *testing.T) {
			fixture := newFixture(t)
			boss := fixture.account("boss")
			fixture.put(Address{Address: serverAddress, Status: Server}, Address{Address: second, Status: Free})
			before := fixture.list()
			fixture.webServer.failWrite, fixture.webServer.failReload = failure.failWrite, failure.failReload
			fixture.webServer.output = []string{"AH00526: Syntax error on line 3 of panel-other.example.conf"}

			changes := map[string]func() error{
				"add":    func() error { return fixture.service.Add(ctx, boss, third, netmask, nil) },
				"delete": func() error { return fixture.service.Delete(ctx, boss, []string{second}, nil) },
			}
			for name, change := range changes {
				fixture.webServer.asked = nil
				err := change()
				if answerOf(err) != "failed" || !strings.Contains(err.Error(), "panel-other.example.conf") {
					t.Errorf("%s: the answer is %q (%v), want a failure that carries the root service's output", name, answerOf(err), err)
				}
				if len(fixture.webServer.asked) != len(failure.asked) {
					t.Errorf("%s: the root service was asked %v, want %v", name, fixture.webServer.asked, failure.asked)
				}
				fixture.wantList(before)
			}
		})
	}
}

// An address of the server's interfaces is written "203.0.113.10/24": that is what Add reads.
func TestInterfaceAddressesAreWrittenAsAPrefix(t *testing.T) {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Skipf("this machine does not tell its interface addresses: %v", err)
	}
	for _, address := range addresses {
		if _, err := netip.ParsePrefix(address.String()); err != nil {
			t.Errorf("the interface address %q is no address with a netmask: %v", address, err)
		}
	}
}

func TestAddFailsWhenTheInterfacesCannotBeRead(t *testing.T) {
	fixture := newFixture(t)
	fixture.service.interfaceAddresses = func() ([]net.Addr, error) { return nil, errors.New("netlink is not allowed") }
	if answer := answerOf(fixture.service.Add(context.Background(), fixture.account("boss"), serverAddress, netmask, nil)); answer != "failed" {
		t.Errorf("the answer is %q, want a failure", answer)
	}
	fixture.wantList("")
}

// Rule: a reseller may not get more than its IPs limit; an admin has none.
func TestAssignKeepsToTheIPsLimit(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	boss := fixture.account("boss")
	fixture.put(
		Address{Address: serverAddress, Status: Server},
		Address{Address: second, Status: Shared, Reseller: "hostco"},
		Address{Address: third, Status: Free, Reseller: "hostco"},
		Address{Address: fourth, Status: Free},
		Address{Address: ninth, Status: Free},
	)
	before := fixture.list()
	// hostco may have 3 and has 2.
	wantRefused(t, fixture.service.Assign(ctx, boss, "hostco", []string{fourth, ninth}), "", "hostco may have 3 IP addresses and has 2")
	fixture.wantList(before)
	if err := fixture.service.Assign(ctx, boss, "hostco", []string{fourth, fourth}); err != nil {
		t.Fatalf("the third address of hostco, ticked twice: %v", err)
	}
	wantRefused(t, fixture.service.Assign(ctx, boss, "hostco", []string{ninth}), "", "hostco may have 3 IP addresses and has 3")
	if err := fixture.service.Assign(ctx, boss, "boss", []string{ninth}); err != nil {
		t.Fatalf("an address for an admin: %v", err)
	}
	fixture.wantList(ninth + " free of boss; " + serverAddress + " server; " + second + " shared of hostco; " + third + " free of hostco; " + fourth + " free of hostco")
	fixture.wantAsked()
}

// Rule: an address is assigned to an account with Reseller level that exists and is finished.
func TestAssignGoesToAnAccountWithResellerLevel(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	boss := fixture.account("boss")
	fixture.put(Address{Address: serverAddress, Status: Server}, Address{Address: second, Status: Free})
	fixture.addAccount("half", accounts.RoleReseller, "boss", accounts.UnlimitedLimits())
	fixture.exec("UPDATE accounts SET not_finished = 1 WHERE username = 'half'")
	before := fixture.list()
	for _, receiver := range []string{"alice", "nosuch", "", "half"} {
		wantRefused(t, fixture.service.Assign(ctx, boss, receiver, []string{second}), FieldReseller, "Choose the reseller")
	}
	fixture.wantList(before)
}

// Rule: the server's address can be deleted only when it is the last address, no account has it
// and no domain exists.
func TestDeleteOfTheServerAddress(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		why        string
		others     []Address
		usedBy     []string
		hasDomains bool
		ticked     []string
		want       string
	}{
		{"it is the last address", nil, nil, false, []string{serverAddress}, done},
		{"another address is listed", []Address{{Address: second, Status: Free}}, nil, false, []string{serverAddress}, "the last address"},
		{"the other address is ticked with it", []Address{{Address: second, Status: Free}}, nil, false, []string{second, serverAddress}, "the last address"},
		{"an account has it", nil, []string{"hostco"}, false, []string{serverAddress}, "no account and no domain"},
		{"a domain exists", nil, nil, true, []string{serverAddress}, "no account and no domain"},
	}
	for _, test := range tests {
		t.Run(test.why, func(t *testing.T) {
			fixture := newFixture(t)
			fixture.hasDomains = test.hasDomains
			fixture.put(Address{Address: serverAddress, Status: Server, Accounts: test.usedBy})
			fixture.put(test.others...)
			before := fixture.list()
			err := fixture.service.Delete(ctx, fixture.account("boss"), test.ticked, nil)
			if test.want == done {
				if err != nil {
					t.Fatal(err)
				}
				fixture.wantList("")
				fixture.wantAsked("write ", "reload")
				return
			}
			wantRefused(t, err, "", test.want)
			fixture.wantList(before)
			fixture.wantAsked()
		})
	}
}

// Rule: after the server's address was deleted, the next address added is the server's again.
func TestTheFirstAddressAfterAnEmptyListIsTheServers(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	boss := fixture.account("boss")
	fixture.put(Address{Address: serverAddress, Status: Server})
	if err := fixture.service.Delete(ctx, boss, []string{serverAddress}, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Add(ctx, boss, second, netmask, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantList(second + " server")
}

// The tables themselves hold what the service never writes.
func TestTablesRefuseWhatCannotBe(t *testing.T) {
	fixture := newFixture(t)
	fixture.put(Address{Address: serverAddress, Status: Server}, Address{Address: second, Status: Shared, Reseller: "hostco", Accounts: []string{"hostco"}})
	statements := map[string]string{
		"a second server address":            "INSERT INTO ips (address, netmask, status) VALUES ('203.0.113.12', '255.255.255.0', 'server')",
		"a shared address without reseller":  "INSERT INTO ips (address, netmask, status) VALUES ('203.0.113.12', '255.255.255.0', 'shared')",
		"a server address of a reseller":     "UPDATE ips SET reseller = 'hostco' WHERE status = 'server'",
		"a status that is none":              "INSERT INTO ips (address, netmask, status) VALUES ('203.0.113.12', '255.255.255.0', 'taken')",
		"a reseller that is no account":      "INSERT INTO ips (address, netmask, status, reseller) VALUES ('203.0.113.12', '255.255.255.0', 'free', 'nosuch')",
		"a second address for one account":   "INSERT INTO account_ips (username, address) VALUES ('hostco', '203.0.113.10')",
		"an address that is not listed":      "INSERT INTO account_ips (username, address) VALUES ('alice', '203.0.113.99')",
		"an address of no account":           "INSERT INTO account_ips (username, address) VALUES ('nosuch', '203.0.113.10')",
		"deleting an address an account has": "DELETE FROM ips WHERE address = '203.0.113.11'",
		"deleting an account with addresses": "DELETE FROM accounts WHERE username = 'hostco'",
	}
	for why, statement := range statements {
		if _, err := fixture.database.Exec(statement); err == nil {
			t.Errorf("%s: the database took it", why)
		}
	}
}
