package rootservice

import (
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/dbrules"
	"serverpanel/internal/mariadb"
	"serverpanel/internal/rootapi"
)

const nativeHash = "*6BB4837EB74329105EE4568DDA7DC67ED2CA2AD9"

func doorAccount(user string) mariadb.Account {
	return mariadb.Account{User: user, Host: mariadb.UserHost}
}

func checkedDatabaseOf(t *testing.T, name, user string) checkedDatabase {
	t.Helper()
	database, err := dbrules.CheckDatabaseName(alice, name)
	if err != nil {
		t.Fatal(err)
	}
	checkedUser, err := dbrules.CheckUserName(alice, user)
	if err != nil {
		t.Fatal(err)
	}
	return checkedDatabase{name: database, user: checkedUser}
}

// Rule: a database is dumped only through a user of the account at the server itself that holds
// the grant on it and has a hash of the panel's form; every other is left out with "Create a
// database user first."
func TestOnlyAUsableUserOpensADoor(t *testing.T) {
	shop, blog, gone, plugin := alice+"_shop", alice+"_blog", alice+"_gone", alice+"_plugin"
	picture := mariadb.Picture{
		Databases: []string{shop, blog, plugin},
		Users:     []mariadb.Account{doorAccount(shop), doorAccount(blog), doorAccount(plugin)},
		Grants:    []mariadb.Grant{{Database: shop, Account: doorAccount(shop)}, {Database: plugin, Account: doorAccount(plugin)}},
	}
	hashes := []mariadb.UserHash{
		{Account: doorAccount(shop), Plugin: mariadb.NativePlugin, AuthenticationString: nativeHash},
		{Account: doorAccount(blog), Plugin: mariadb.NativePlugin, AuthenticationString: nativeHash},
		{Account: doorAccount(plugin), Plugin: "ed25519", AuthenticationString: "x"},
	}
	asked := []checkedDatabase{
		checkedDatabaseOf(t, shop, shop), checkedDatabaseOf(t, blog, blog), checkedDatabaseOf(t, gone, gone), checkedDatabaseOf(t, plugin, plugin),
	}
	usable, leftOut := doorUsersOf(picture, hashes, asked)
	if len(usable) != 1 || usable[0].database.String() != shop {
		t.Errorf("usable %+v, want only %s", usable, shop)
	}
	var names []string
	for _, left := range leftOut {
		if left.Reason != rootapi.NoDatabaseUser {
			t.Errorf("%s left out for %q", left.Database, left.Reason)
		}
		names = append(names, left.Database)
	}
	if !slices.Equal(names, []string{blog, gone, plugin}) {
		t.Errorf("left out %q", names)
	}
}

// Rule: closing sets every user of the account at the server itself whose hash is the panel's
// back to that hash alone; other accounts' users and other hosts are not touched.
func TestClosingTheDoorsTouchesOnlyTheAccountsUsers(t *testing.T) {
	hashes := []mariadb.UserHash{
		{Account: doorAccount(alice + "_shop"), Plugin: mariadb.NativePlugin, AuthenticationString: nativeHash},
		{Account: mariadb.Account{User: alice + "_shop", Host: "%"}, Plugin: mariadb.NativePlugin, AuthenticationString: nativeHash},
		{Account: doorAccount("bob_shop"), Plugin: mariadb.NativePlugin, AuthenticationString: nativeHash},
		{Account: doorAccount(alice + "_other"), Plugin: "unix_socket"},
	}
	statements := closeStatements(alice, hashes, nil)
	if len(statements) != 1 || !strings.Contains(statements[0], alice+"_shop") || strings.Contains(statements[0], "unix_socket") {
		t.Errorf("the statements are %q", statements)
	}
}
