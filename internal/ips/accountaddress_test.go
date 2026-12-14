package ips

import (
	"context"
	"testing"

	"serverpanel/internal/accounts"
)

// theList is a list with something of every kind for hostco.
func (fixture *fixture) putTheList() {
	fixture.t.Helper()
	fixture.put(
		Address{Address: serverAddress, Status: Server, Accounts: []string{"carol"}},
		Address{Address: second, Status: Shared, Reseller: "hostco", Accounts: []string{"hostco"}},
		Address{Address: third, Status: Free, Reseller: "hostco"},
		Address{Address: fourth, Status: Free, Reseller: "webhaus"},
		Address{Address: ninth, Status: Free},
	)
}

// Rule: the IP choice of Create account holds the server's address (for an admin, or a reseller
// whose limits have "Share server IP"), each of the creator's shared addresses and each of its
// free ones. An address a user owns is not on it.
func TestAddressListOfCreateAccount(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	fixture.putTheList()
	fixture.exec("UPDATE ips SET status = 'owned' WHERE address = ?", fourth)
	fixture.exec("INSERT INTO account_ips VALUES ('bobby', ?)", fourth)
	choices := map[string]string{
		"boss":    serverAddress + " server used by carol",
		"hostco":  serverAddress + " server used by carol; " + second + " shared of hostco used by hostco; " + third + " free of hostco",
		"webhaus": "",
	}
	for creator, want := range choices {
		offered, err := fixture.service.ChoicesFor(ctx, fixture.account(creator))
		if err != nil || describe(offered) != want {
			t.Errorf("%s is offered %q, %v; want %q", creator, describe(offered), err, want)
		}
	}
	if _, err := fixture.service.ChoicesFor(ctx, fixture.account("alice")); answerOf(err) != notAllowed {
		t.Errorf("a user asks for the choices: %v, want not allowed", err)
	}
}

// Rule: an address that is not on the creator's list refuses the form; a free one becomes owned
// by the new user, a shared one and the server's stay what they are.
func TestGiveUserAddress(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		why, creator, address string
		// after is the address in the list once alice has it; empty: the choice is refused.
		after string
	}{
		{"a shared address of the creator", "hostco", second, second + " shared of hostco used by alice hostco"},
		{"a free address of the creator", "hostco", third, third + " owned of hostco used by alice"},
		{"the server's address, which hostco may share", "hostco", serverAddress, serverAddress + " server used by alice carol"},
		{"an address of another reseller", "hostco", fourth, ""},
		{"an address no reseller has", "hostco", ninth, ""},
		{"an address that is not listed", "hostco", "203.0.113.200", ""},
		{"nothing chosen", "hostco", "", ""},
		{"the server's address, which webhaus may not share", "webhaus", serverAddress, ""},
	}
	for _, test := range tests {
		t.Run(test.why, func(t *testing.T) {
			fixture := newFixture(t)
			fixture.putTheList()
			creator := fixture.account(test.creator)
			before := fixture.list()
			check := fixture.service.CheckUserAddress(ctx, creator, test.address)
			if list := fixture.list(); list != before {
				t.Errorf("the check changed the list to %q", list)
			}
			err := fixture.service.GiveUserAddress(ctx, creator, "alice", test.address)
			if test.after == "" {
				wantRefused(t, check, FieldIP, "Choose one of the addresses")
				wantRefused(t, err, FieldIP, "Choose one of the addresses")
				fixture.wantList(before)
				return
			}
			if check != nil || err != nil {
				t.Fatalf("the check answered %v and the giving %v", check, err)
			}
			address, has, err := fixture.service.AddressOf(ctx, fixture.account("alice"))
			if err != nil || !has || address != test.address {
				t.Errorf("the address of alice is %q, %v, %v; want %q", address, has, err, test.address)
			}
			if all, _ := fixture.service.All(ctx, fixture.account("boss")); !containsLine(all, test.after) {
				t.Errorf("the list is %q, want it to hold %q", describe(all), test.after)
			}
		})
	}
}

func containsLine(addresses []Address, line string) bool {
	for _, address := range addresses {
		if describe([]Address{address}) == line {
			return true
		}
	}
	return false
}

// An owned address is one user's: the next user of the same reseller is not offered it.
func TestAnOwnedAddressIsGivenOnce(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	fixture.putTheList()
	hostco := fixture.account("hostco")
	fixture.addAccount("dave", accounts.RoleUser, "hostco", accounts.Limits{})
	if err := fixture.service.GiveUserAddress(ctx, hostco, "alice", third); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, fixture.service.GiveUserAddress(ctx, hostco, "dave", third), FieldIP, "Choose one of the addresses")
}

func limitOf(ips int) accounts.Limits {
	return accounts.Limits{IPs: accounts.Limit{Value: int64(ips)}}
}

// Rule: a new reseller gets as many free addresses that no reseller has as its package's IPs,
// lowest first, as far as there are. "Shared - server" gives it the server's address; "Assigned"
// makes the first of its new addresses shared and gives it that one, and is refused when no
// address is free.
func TestAddressesOfANewReseller(t *testing.T) {
	ctx := context.Background()
	unlimited := accounts.Limits{IPs: accounts.Limit{Unlimited: true}}
	// The list has two addresses that are free and no reseller's: ninth and third.
	tests := []struct {
		why     string
		limits  accounts.Limits
		choice  DomainIP
		after   string // the addresses of the new reseller afterwards
		own     string
		missing int
		refusal string
	}{
		{"the server's address and no IPs", limitOf(0), SharedServer, "", serverAddress, 0, ""},
		{"the server's address and one IP", limitOf(1), SharedServer, ninth + " free of newres", serverAddress, 0, ""},
		{"the server's address and more IPs than are free", limitOf(3), SharedServer, ninth + " free of newres; " + third + " free of newres", serverAddress, 1, ""},
		{"an address of its own", limitOf(2), Assigned, ninth + " shared of newres used by newres; " + third + " free of newres", ninth, 0, ""},
		{"an address of its own and more IPs than are free", limitOf(5), Assigned, ninth + " shared of newres used by newres; " + third + " free of newres", ninth, 3, ""},
		{"an address of its own and no IPs", limitOf(0), Assigned, "", "", 0, "gives the reseller no IP addresses"},
		{"IPs without a number give none by themselves", unlimited, SharedServer, "", serverAddress, 0, ""},
		{"IPs without a number and an address of its own", unlimited, Assigned, ninth + " shared of newres used by newres", ninth, 0, ""},
		{"no choice", limitOf(1), "", "", "", 0, "Choose the address"},
		{"a choice that is none", limitOf(1), "owned", "", "", 0, "Choose the address"},
	}
	for _, test := range tests {
		t.Run(test.why, func(t *testing.T) {
			fixture := newFixture(t)
			fixture.put(
				Address{Address: serverAddress, Status: Server},
				Address{Address: second, Status: Free, Reseller: "hostco"},
				Address{Address: third, Status: Free},
				Address{Address: ninth, Status: Free},
			)
			fixture.addAccount("newres", accounts.RoleReseller, "boss", test.limits)
			newres := fixture.account("newres")
			before := fixture.list()

			check := fixture.service.CheckResellerAddress(ctx, test.limits, test.choice)
			if list := fixture.list(); list != before {
				t.Errorf("the check changed the list to %q", list)
			}
			missing, err := fixture.service.GiveResellerAddresses(ctx, newres, test.choice)
			if test.refusal != "" {
				wantRefused(t, check, FieldDomainIP, test.refusal)
				wantRefused(t, err, FieldDomainIP, test.refusal)
				fixture.wantList(before)
				return
			}
			if check != nil || err != nil {
				t.Fatalf("the check answered %v and the giving %v", check, err)
			}
			if missing != test.missing {
				t.Errorf("%d addresses are missing, want %d", missing, test.missing)
			}
			all, _ := fixture.service.All(ctx, fixture.account("boss"))
			if got := describe(assignedTo(all, "newres")); got != test.after {
				t.Errorf("the reseller has %q, want %q", got, test.after)
			}
			if own, has, err := fixture.service.AddressOf(ctx, newres); err != nil || !has || own != test.own {
				t.Errorf("its own address is %q, %v, %v; want %q", own, has, err, test.own)
			}
		})
	}
}

// Rule: "Assigned" is refused when no address is free, and "Shared - server" while the list has
// no address at all.
func TestANewResellerNeedsAnAddressToStandOn(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	wantRefused(t, fixture.service.CheckResellerAddress(ctx, limitOf(1), SharedServer), FieldDomainIP, "has no address yet")
	fixture.put(Address{Address: serverAddress, Status: Server}, Address{Address: second, Status: Free, Reseller: "hostco"})
	wantRefused(t, fixture.service.CheckResellerAddress(ctx, limitOf(1), Assigned), FieldDomainIP, "No address is free")
	if err := fixture.service.CheckResellerAddress(ctx, limitOf(1), SharedServer); err != nil {
		t.Errorf("the server's address with no free address left: %v", err)
	}
}

// Rule: an admin's sites answer on the server's address; an account that was given none has none.
func TestAddressOf(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	if _, has, err := fixture.service.AddressOf(ctx, fixture.account("boss")); has || err != nil {
		t.Errorf("an admin has an address before one is listed: %v, %v", has, err)
	}
	fixture.putTheList()
	want := map[string]string{"boss": serverAddress, "hostco": second, "carol": serverAddress, "alice": "", "webhaus": ""}
	for username, address := range want {
		got, has, err := fixture.service.AddressOf(ctx, fixture.account(username))
		if err != nil || got != address || has != (address != "") {
			t.Errorf("the address of %s is %q, %v, %v; want %q", username, got, has, err, address)
		}
	}
}

// Rule: only a user that has its address for itself owns one; an address shared by one account
// alone, the server's address and no address are not owned.
func TestOwnedAddressOf(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	fixture.put(
		Address{Address: serverAddress, Status: Server, Accounts: []string{"carol"}},
		Address{Address: second, Status: Shared, Reseller: "hostco", Accounts: []string{"hostco"}},
		Address{Address: third, Status: Owned, Reseller: "hostco", Accounts: []string{"alice"}},
	)
	want := map[string]string{"alice": third, "hostco": "", "carol": "", "boss": "", "bobby": ""}
	for username, address := range want {
		got, isOwned, err := fixture.service.OwnedAddressOf(ctx, fixture.account(username))
		if err != nil || got != address || isOwned != (address != "") {
			t.Errorf("the owned address of %s is %q, %v, %v; want %q", username, got, isOwned, err, address)
		}
	}
}

// Rule: deleting a user frees an address it owned, which stays its reseller's. Deleting a
// reseller, after its users, unassigns its addresses and sets them free. After that the rows of
// the accounts can go.
func TestReleaseFreesWhatAnAccountHas(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	fixture.put(
		Address{Address: serverAddress, Status: Server, Accounts: []string{"carol"}},
		Address{Address: second, Status: Shared, Reseller: "hostco", Accounts: []string{"hostco"}},
		Address{Address: third, Status: Owned, Reseller: "hostco", Accounts: []string{"alice"}},
		Address{Address: fourth, Status: Owned, Reseller: "webhaus", Accounts: []string{"bobby"}},
	)
	const webhausLine = fourth + " owned of webhaus used by bobby"

	if err := fixture.service.Release(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	fixture.wantList(serverAddress + " server used by carol; " + second + " shared of hostco used by hostco; " + third + " free of hostco; " + webhausLine)
	fixture.exec("DELETE FROM accounts WHERE username = 'alice'")

	if err := fixture.service.Release(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	fixture.wantList(serverAddress + " server used by carol; " + second + " free; " + third + " free; " + webhausLine)
	fixture.exec("DELETE FROM accounts WHERE username = 'hostco'")

	// A user on the server's address leaves it as it is, and an account without an address
	// lets go of nothing.
	for _, username := range []string{"carol", "boss", "nosuch"} {
		if err := fixture.service.Release(ctx, username); err != nil {
			t.Fatal(err)
		}
	}
	fixture.wantList(serverAddress + " server; " + second + " free; " + third + " free; " + webhausLine)
	fixture.wantAsked()
}
