package rootservice

import (
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/dbrules"
	"serverpanel/internal/mariadb"
	"serverpanel/internal/rootapi"
)

// The database operations against a stand-in that plays MariaDB.

const (
	databasePassword = `Corr3ct-horse"battery\staple;x`
	// databaseHash is what MariaDB 11.8 answered for the password.
	databaseHash = "*36BBAE2AE3DA079BA8257A5FA9FA4AA66887D1D6"
	aliceShop    = "alice1_shop"
	aliceAnna    = "alice1_anna"
	pictureRun   = mariadb.PictureStatements + "\n"
)

var (
	clientCommand = []string{
		"/usr/bin/mariadb", "--no-defaults", "--protocol=socket", "--socket=/run/mysqld/mysqld.sock", "--user=root",
		"--batch", "--skip-column-names", "--binary-mode", "--connect-timeout=10", "--skip-print-query-on-error",
	}
	hashShape = regexp.MustCompile(`\*[0-9A-F]{40}`)
	// failingStatementOutput is what the client prints for a failed CREATE USER without
	// --skip-print-query-on-error, and a syntax error's line that quotes the hash.
	failingStatementOutput = "--------------\n" +
		"CREATE USER 'alice1_anna'@'localhost' IDENTIFIED VIA mysql_native_password USING '" + databaseHash + "' WITH MAX_USER_CONNECTIONS 30\n" +
		"--------------\n\n" +
		"ERROR 1064 (42000) at line 2: You have an error in your SQL syntax near 'USINGX '" + databaseHash + "''\n"
)

// playedDatabaseServer answers the picture statements with its picture and every other run of the
// client with output and err.
type playedDatabaseServer struct {
	picture    []string
	pictureErr error
	output     string
	err        error
}

func (server *playedDatabaseServer) answer(command Command) ([]byte, error) {
	if command.Input == pictureRun {
		return []byte(strings.Join(server.picture, "")), server.pictureErr
	}
	return []byte(server.output), server.err
}

func hexOf(name string) string {
	return strings.ToUpper(hex.EncodeToString([]byte(name)))
}

func databaseLine(name string) string {
	return "database\t" + hexOf(name) + "\n"
}

func userLine(user, host string) string {
	return "user\t" + hexOf(user) + "\t" + hexOf(host) + "\n"
}

func grantLine(database, user, host string) string {
	return "grant\t" + hexOf(database) + "\t" + hexOf(user) + "\t" + hexOf(host) + "\n"
}

// asInstalled is the picture of MariaDB as Ubuntu installs it, with the lines given added.
func asInstalled(lines ...string) []string {
	return append([]string{
		databaseLine("information_schema"), databaseLine("mysql"), databaseLine("performance_schema"), databaseLine("sys"),
		userLine("mariadb.sys", "localhost"), userLine("root", "localhost"), userLine("mysql", "localhost"),
	}, lines...)
}

// databaseSystem is alice1 and bob12 on a machine with MariaDB installed, played by server.
func databaseSystem(t *testing.T, server *playedDatabaseServer) (*job, *fakeSystem) {
	t.Helper()
	system := twoAccounts()
	system.paths = []string{databaseServerProgram, databaseDataFolder}
	system.answerCommand = server.answer
	return newJob(t, system), system
}

func databaseName(t *testing.T, name string) dbrules.DatabaseName {
	t.Helper()
	database, err := dbrules.CheckDatabaseName(strings.SplitN(name, "_", 2)[0], name)
	if err != nil {
		t.Fatal(err)
	}
	return database
}

// run is the client's input for one run of the statements.
func run(statements ...string) string {
	return strings.Join(statements, "\n") + "\n"
}

// wantRuns fails the test unless the client, and nothing else, was started once per run, with
// these inputs.
func wantRuns(t *testing.T, system *fakeSystem, runs ...string) {
	t.Helper()
	for _, command := range system.commandsRun() {
		if !slices.Equal(command, clientCommand) {
			t.Errorf("ran %q, want the client alone", command)
		}
	}
	if !slices.Equal(system.inputs, runs) {
		t.Errorf("the client read\n%q\nwant\n%q", system.inputs, runs)
	}
}

// wantCode runs the operation, wants it refused with the code and returns its reason.
func wantCode(t *testing.T, job *job, operation rootapi.Operation, fields any, code string) string {
	t.Helper()
	err := refused(t, job, operation, fields)
	var coded *codedError
	if !errors.As(err, &coded) || coded.code != code {
		t.Fatalf("%s: got error %v, want the code %s", operation, err, code)
	}
	return coded.reason.Error()
}

func shopFields() rootapi.DatabaseUserFields {
	return rootapi.DatabaseUserFields{Username: alice, Database: aliceShop, User: aliceShop, Password: databasePassword}
}

func annaFieldsOfShop() rootapi.DatabaseUserFields {
	return rootapi.DatabaseUserFields{Username: alice, Database: aliceShop, User: aliceAnna, Password: databasePassword}
}

func TestCreateDatabaseCreatesItWithItsUserInOneRun(t *testing.T) {
	job, system := databaseSystem(t, &playedDatabaseServer{picture: asInstalled()})

	ask(t, job, rootapi.CreateDatabase, shopFields())

	wantRuns(t, system, pictureRun, "CREATE DATABASE `alice1_shop`;\n"+
		"CREATE USER 'alice1_shop'@'localhost' IDENTIFIED VIA mysql_native_password USING '"+databaseHash+"' WITH MAX_USER_CONNECTIONS 30;\n"+
		"GRANT ALL PRIVILEGES ON `alice1\\_shop`.* TO 'alice1_shop'@'localhost';\n")
}

func TestCreateDatabaseRefusesWhatThePictureHolds(t *testing.T) {
	var thousandDatabases []string
	for number := range dbrules.MaxDatabasesPerAccount {
		thousandDatabases = append(thousandDatabases, databaseLine(fmt.Sprintf("alice1_%d", number)))
	}
	tests := []struct {
		about    string
		picture  []string
		wantCode string
	}{
		{"the database", asInstalled(databaseLine(aliceShop)), rootapi.CodeExists},
		{"the user at localhost", asInstalled(userLine(aliceShop, "localhost")), rootapi.CodeExists},
		{"the user at %", asInstalled(userLine(aliceShop, "%")), rootapi.CodeExists},
		{"a grant row on the name as it stands", asInstalled(grantLine(aliceShop, "alice1_old", "localhost")), rootapi.CodeExists},
		{"a grant row on the escaped name alone", asInstalled(grantLine(`alice1\_shop`, "alice1_old", "localhost")), rootapi.CodeExists},
		{"the cap of databases under the prefix", asInstalled(thousandDatabases...), rootapi.CodeTooMany},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, system := databaseSystem(t, &playedDatabaseServer{picture: test.picture})

			wantCode(t, job, rootapi.CreateDatabase, shopFields(), test.wantCode)
			wantRuns(t, system, pictureRun)
		})
	}
}

// Databases of the account alice12 begin with "alice1", but not with alice1's prefix.
func TestCreateDatabaseCountsOnlyTheDatabasesUnderThePrefix(t *testing.T) {
	picture := asInstalled()
	for number := range dbrules.MaxDatabasesPerAccount - 1 {
		picture = append(picture, databaseLine(fmt.Sprintf("alice1_%d", number)), databaseLine(fmt.Sprintf("alice12_%d", number)))
	}
	job, system := databaseSystem(t, &playedDatabaseServer{picture: picture})

	ask(t, job, rootapi.CreateDatabase, shopFields())

	if len(system.inputs) != 2 {
		t.Errorf("started the client %d times, want 2", len(system.inputs))
	}
}

func TestCreateDatabaseUserCreatesItWithItsGrant(t *testing.T) {
	job, system := databaseSystem(t, &playedDatabaseServer{picture: asInstalled(databaseLine(aliceShop))})

	ask(t, job, rootapi.CreateDatabaseUser, annaFieldsOfShop())

	wantRuns(t, system, pictureRun, "CREATE USER 'alice1_anna'@'localhost' IDENTIFIED VIA mysql_native_password USING '"+databaseHash+"' WITH MAX_USER_CONNECTIONS 30;\n"+
		"GRANT ALL PRIVILEGES ON `alice1\\_shop`.* TO 'alice1_anna'@'localhost';\n")
}

func TestCreateDatabaseUserRefusesWhatThePictureHolds(t *testing.T) {
	grantsOnShop := func(count int) []string {
		lines := []string{databaseLine(aliceShop)}
		for number := range count {
			lines = append(lines, grantLine(`alice1\_shop`, fmt.Sprintf("alice1_u%d", number), "localhost"))
		}
		return asInstalled(lines...)
	}
	tests := []struct {
		about    string
		picture  []string
		wantCode string
	}{
		{"no such database", asInstalled(), rootapi.CodeMissing},
		{"the user at localhost", asInstalled(databaseLine(aliceShop), userLine(aliceAnna, "localhost")), rootapi.CodeExists},
		{"the user at another host", asInstalled(databaseLine(aliceShop), userLine(aliceAnna, "%")), rootapi.CodeExists},
		{"the cap of users on the database", grantsOnShop(dbrules.MaxUsersPerDatabase), rootapi.CodeTooMany},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, system := databaseSystem(t, &playedDatabaseServer{picture: test.picture})

			wantCode(t, job, rootapi.CreateDatabaseUser, annaFieldsOfShop(), test.wantCode)
			wantRuns(t, system, pictureRun)
		})
	}
	t.Run("one below the cap", func(t *testing.T) {
		job, _ := databaseSystem(t, &playedDatabaseServer{picture: grantsOnShop(dbrules.MaxUsersPerDatabase - 1)})
		ask(t, job, rootapi.CreateDatabaseUser, annaFieldsOfShop())
	})
}

func TestSetDatabasePasswordSetsTheHashAndEndsTheConnections(t *testing.T) {
	job, system := databaseSystem(t, &playedDatabaseServer{picture: asInstalled(userLine(aliceAnna, "localhost"))})

	ask(t, job, rootapi.SetDatabasePassword, rootapi.DatabasePasswordFields{Username: alice, User: aliceAnna, Password: databasePassword})

	wantRuns(t, system, pictureRun, "ALTER USER 'alice1_anna'@'localhost' IDENTIFIED VIA mysql_native_password USING '"+databaseHash+"';\n"+
		"KILL USER 'alice1_anna'@'localhost';\n")
}

func TestSetDatabasePasswordWantsTheUserAtLocalhost(t *testing.T) {
	for about, picture := range map[string][]string{
		"no such user":            asInstalled(),
		"the user elsewhere only": asInstalled(userLine(aliceAnna, "%")),
	} {
		t.Run(about, func(t *testing.T) {
			job, system := databaseSystem(t, &playedDatabaseServer{picture: picture})

			wantCode(t, job, rootapi.SetDatabasePassword, rootapi.DatabasePasswordFields{Username: alice, User: aliceAnna, Password: databasePassword}, rootapi.CodeMissing)
			wantRuns(t, system, pictureRun)
		})
	}
}

func TestRemoveDatabaseUsersDropsEachAndEndsItsConnections(t *testing.T) {
	job, system := databaseSystem(t, &playedDatabaseServer{})

	ask(t, job, rootapi.RemoveDatabaseUsers, rootapi.DatabaseUsersFields{Username: alice, Users: []string{aliceAnna, aliceShop}})

	wantRuns(t, system, run(
		"DROP USER IF EXISTS 'alice1_anna'@'localhost';", "KILL USER 'alice1_anna'@'localhost';",
		"DROP USER IF EXISTS 'alice1_shop'@'localhost';", "KILL USER 'alice1_shop'@'localhost';",
	))
}

func TestRemoveDatabaseDropsTheUsersWithAGrantAndThenTheDatabase(t *testing.T) {
	tests := []struct {
		about   string
		users   []string
		picture []string
		want    []string
	}{
		{"nothing there", nil, asInstalled(), []string{"DROP DATABASE IF EXISTS `alice1_shop`;"}},
		{
			"the users of the request",
			[]string{aliceShop},
			asInstalled(),
			[]string{"DROP USER IF EXISTS 'alice1_shop'@'localhost';", "KILL USER 'alice1_shop'@'localhost';", "DROP DATABASE IF EXISTS `alice1_shop`;"},
		},
		{
			"a user with a grant the request does not name",
			[]string{aliceShop},
			asInstalled(databaseLine(aliceShop), grantLine(`alice1\_shop`, aliceShop, "localhost"), grantLine(aliceShop, aliceAnna, "localhost")),
			[]string{
				"DROP USER IF EXISTS 'alice1_shop'@'localhost';", "KILL USER 'alice1_shop'@'localhost';",
				"DROP USER IF EXISTS 'alice1_anna'@'localhost';", "KILL USER 'alice1_anna'@'localhost';",
				"DROP DATABASE IF EXISTS `alice1_shop`;",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, system := databaseSystem(t, &playedDatabaseServer{picture: test.picture})

			ask(t, job, rootapi.RemoveDatabase, rootapi.RemoveDatabaseFields{Username: alice, Database: aliceShop, Users: test.users})

			wantRuns(t, system, pictureRun, run(test.want...))
		})
	}
}

func TestRemoveDatabaseRefusesAGrantThePanelDidNotMake(t *testing.T) {
	for about, grant := range map[string]string{
		"a user of another account":         grantLine(`alice1\_shop`, "bob12_shop", "localhost"),
		"a user at another host":            grantLine(`alice1\_shop`, aliceShop, "%"),
		"a user whose name breaks the rule": grantLine(aliceShop, "alice1_Shop", "localhost"),
	} {
		t.Run(about, func(t *testing.T) {
			job, system := databaseSystem(t, &playedDatabaseServer{picture: asInstalled(databaseLine(aliceShop), grant)})

			reason := wantCode(t, job, rootapi.RemoveDatabase, rootapi.RemoveDatabaseFields{Username: alice, Database: aliceShop}, rootapi.CodeNotPanelMade)
			wantRuns(t, system, pictureRun)
			if !strings.Contains(reason, `"`) {
				t.Errorf("the reason %q does not name the user", reason)
			}
		})
	}
}

func TestLockDatabaseUsersLocksOrUnlocksTheAccountsUsers(t *testing.T) {
	picture := asInstalled(
		userLine("alice1_a", "localhost"), userLine("alice1_b", "localhost"),
		userLine("bob12_c", "localhost"), userLine("alice12_d", "localhost"),
		userLine("alice1_E", "localhost"), userLine("alice1_f", "%"),
	)
	tests := []struct {
		locked bool
		want   string
	}{
		{true, run(
			"ALTER USER 'alice1_a'@'localhost' ACCOUNT LOCK;", "KILL USER 'alice1_a'@'localhost';",
			"ALTER USER 'alice1_b'@'localhost' ACCOUNT LOCK;", "KILL USER 'alice1_b'@'localhost';",
		)},
		{false, run("ALTER USER 'alice1_a'@'localhost' ACCOUNT UNLOCK;", "ALTER USER 'alice1_b'@'localhost' ACCOUNT UNLOCK;")},
	}
	for _, test := range tests {
		t.Run(fmt.Sprintf("locked %t", test.locked), func(t *testing.T) {
			job, system := databaseSystem(t, &playedDatabaseServer{picture: picture})

			ask(t, job, rootapi.LockDatabaseUsers, rootapi.LockDatabaseUsersFields{Username: alice, Locked: test.locked})

			wantRuns(t, system, pictureRun, test.want)
			output := strings.Join(job.output, "\n")
			for _, leftAlone := range []string{`"alice1_E" at "localhost"`, `"alice1_f" at "%"`} {
				if !strings.Contains(output, leftAlone) {
					t.Errorf("the output %q does not name %s", output, leftAlone)
				}
			}
			if strings.Contains(output, "bob12") || strings.Contains(output, "alice12") {
				t.Errorf("the output %q names a user of another account", output)
			}
		})
	}
}

func TestLockDatabaseUsersRunsNothingForAnAccountWithoutUsers(t *testing.T) {
	job, system := databaseSystem(t, &playedDatabaseServer{picture: asInstalled(userLine("bob12_c", "localhost"))})

	ask(t, job, rootapi.LockDatabaseUsers, rootapi.LockDatabaseUsersFields{Username: alice, Locked: true})

	wantRuns(t, system, pictureRun)
}

func TestReadDatabasesAnswersTheVersionAndTheSizes(t *testing.T) {
	server := &playedDatabaseServer{output: "version\t11.8.6-MariaDB-5ubuntu0.1 from Ubuntu\nsize\t" + hexOf(aliceShop) + "\t14\t192937984\n"}
	job, system := databaseSystem(t, server)
	asked := []string{aliceShop, "alice1_gone"}

	result := ask(t, job, rootapi.ReadDatabases, rootapi.DatabasesFields{Username: alice, Databases: asked})

	var sizes rootapi.DatabaseSizes
	if err := json.Unmarshal(result, &sizes); err != nil {
		t.Fatal(err)
	}
	want := rootapi.DatabaseSizes{Version: "11.8.6", Databases: []rootapi.DatabaseSize{{Name: aliceShop, Tables: 14, Bytes: 192937984}}}
	if !slices.Equal(sizes.Databases, want.Databases) || sizes.Version != want.Version {
		t.Errorf("answered %+v, want %+v", sizes, want)
	}
	wantRuns(t, system, run(mariadb.SizesStatements([]dbrules.DatabaseName{databaseName(t, aliceShop), databaseName(t, "alice1_gone")})))
}

func TestReadDatabasesFailsOnAnAnswerItDoesNotKnow(t *testing.T) {
	job, _ := databaseSystem(t, &playedDatabaseServer{output: "version\t11.8.6\nsize\t" + hexOf("bob12_shop") + "\t1\t2\n"})

	wantCode(t, job, rootapi.ReadDatabases, rootapi.DatabasesFields{Username: alice, Databases: []string{aliceShop}}, rootapi.CodeFailed)
}

// Every check of every database operation answers invalid before MariaDB is asked anything.
func TestDatabaseOperationsRefuseFieldsThatBreakARule(t *testing.T) {
	shop := func(change func(*rootapi.DatabaseUserFields)) rootapi.DatabaseUserFields {
		fields := shopFields()
		change(&fields)
		return fields
	}
	tooManyUsers := make([]string, dbrules.MaxUsersPerDatabase+1)
	for index := range tooManyUsers {
		tooManyUsers[index] = fmt.Sprintf("alice1_u%d", index)
	}
	tooManyDatabases := make([]string, dbrules.MaxDatabasesPerAccount+1)
	for index := range tooManyDatabases {
		tooManyDatabases[index] = fmt.Sprintf("alice1_d%d", index)
	}
	tests := []struct {
		about     string
		operation rootapi.Operation
		fields    any
	}{
		{"an account the system does not have", rootapi.CreateDatabase, shop(func(fields *rootapi.DatabaseUserFields) { fields.Username = "carol1" })},
		{"a username that breaks the rule", rootapi.CreateDatabase, shop(func(fields *rootapi.DatabaseUserFields) { fields.Username = "Alice1" })},
		{"a database of another account", rootapi.CreateDatabase, shop(func(fields *rootapi.DatabaseUserFields) { fields.Database = "bob12_shop" })},
		{"a database of the prefix alone", rootapi.CreateDatabase, shop(func(fields *rootapi.DatabaseUserFields) { fields.Database = "alice1_" })},
		{"a user with a quote", rootapi.CreateDatabase, shop(func(fields *rootapi.DatabaseUserFields) { fields.User = "alice1_x'" })},
		{"a password of 11 bytes", rootapi.CreateDatabase, shop(func(fields *rootapi.DatabaseUserFields) { fields.Password = "Corr3ct-hor" })},
		{"a password with a space", rootapi.CreateDatabase, shop(func(fields *rootapi.DatabaseUserFields) { fields.Password = "correct horse battery" })},
		{"a member of another operation", rootapi.CreateDatabase, fields{"username": alice, "database": aliceShop, "user": aliceShop, "password": databasePassword, "domain": aliceDomain}},
		{"a user's account the system does not have", rootapi.CreateDatabaseUser, rootapi.DatabaseUserFields{Username: "carol1", Database: "carol1_shop", User: "carol1_anna", Password: databasePassword}},
		{"a user of another account", rootapi.CreateDatabaseUser, rootapi.DatabaseUserFields{Username: alice, Database: aliceShop, User: "bob12_anna", Password: databasePassword}},
		{"a user's password of 129 bytes", rootapi.CreateDatabaseUser, rootapi.DatabaseUserFields{Username: alice, Database: aliceShop, User: aliceAnna, Password: strings.Repeat("x", 129)}},
		{"a new password for another account's user", rootapi.SetDatabasePassword, rootapi.DatabasePasswordFields{Username: alice, User: "bob12_anna", Password: databasePassword}},
		{"a new password of 11 bytes", rootapi.SetDatabasePassword, rootapi.DatabasePasswordFields{Username: alice, User: aliceAnna, Password: "Corr3ct-hor"}},
		{"a new password for an account the system does not have", rootapi.SetDatabasePassword, rootapi.DatabasePasswordFields{Username: "carol1", User: "carol1_anna", Password: databasePassword}},
		{"no user to remove", rootapi.RemoveDatabaseUsers, rootapi.DatabaseUsersFields{Username: alice}},
		{"more users to remove than the cap", rootapi.RemoveDatabaseUsers, rootapi.DatabaseUsersFields{Username: alice, Users: tooManyUsers}},
		{"a user to remove twice", rootapi.RemoveDatabaseUsers, rootapi.DatabaseUsersFields{Username: alice, Users: []string{aliceAnna, aliceAnna}}},
		{"a user to remove of another account", rootapi.RemoveDatabaseUsers, rootapi.DatabaseUsersFields{Username: alice, Users: []string{aliceAnna, "bob12_anna"}}},
		{"users to remove of a username that breaks the rule", rootapi.RemoveDatabaseUsers, rootapi.DatabaseUsersFields{Username: "a", Users: []string{"a_b"}}},
		{"a database to remove of another account", rootapi.RemoveDatabase, rootapi.RemoveDatabaseFields{Username: alice, Database: "bob12_shop"}},
		{"a user of a database to remove twice", rootapi.RemoveDatabase, rootapi.RemoveDatabaseFields{Username: alice, Database: aliceShop, Users: []string{aliceAnna, aliceAnna}}},
		{"a user of a database to remove of another account", rootapi.RemoveDatabase, rootapi.RemoveDatabaseFields{Username: alice, Database: aliceShop, Users: []string{"bob12_anna"}}},
		{"a lock for a username that breaks the rule", rootapi.LockDatabaseUsers, rootapi.LockDatabaseUsersFields{Username: "alice_1", Locked: true}},
		{"sizes for an account the system does not have", rootapi.ReadDatabases, rootapi.DatabasesFields{Username: "carol1", Databases: []string{"carol1_shop"}}},
		{"sizes of another account's database", rootapi.ReadDatabases, rootapi.DatabasesFields{Username: alice, Databases: []string{aliceShop, "bob12_shop"}}},
		{"sizes of a database twice", rootapi.ReadDatabases, rootapi.DatabasesFields{Username: alice, Databases: []string{aliceShop, aliceShop}}},
		{"sizes of more databases than the cap", rootapi.ReadDatabases, rootapi.DatabasesFields{Username: alice, Databases: tooManyDatabases}},
		{"sizes with a member of another operation", rootapi.ReadDatabases, fields{"username": alice, "databases": []string{}, "locked": true}},
		// A member left out or given as null would be read as false or as an empty list.
		{"a database to remove without its users", rootapi.RemoveDatabase, fields{"username": alice, "database": aliceShop}},
		{"a database to remove with null users", rootapi.RemoveDatabase, fields{"username": alice, "database": aliceShop, "users": nil}},
		{"a lock without locked", rootapi.LockDatabaseUsers, fields{"username": alice}},
		{"a lock with locked null", rootapi.LockDatabaseUsers, fields{"username": alice, "locked": nil}},
		{"sizes without databases", rootapi.ReadDatabases, fields{"username": alice}},
		{"users to remove without users", rootapi.RemoveDatabaseUsers, fields{"username": alice}},
		{"a new password without the password", rootapi.SetDatabasePassword, fields{"username": alice, "user": aliceAnna}},
		{"a database without a user", rootapi.CreateDatabase, fields{"username": alice, "database": aliceShop, "password": databasePassword}},
		{"a database user with a null username", rootapi.CreateDatabaseUser, fields{"username": nil, "database": aliceShop, "user": aliceAnna, "password": databasePassword}},
		{"leftovers of another account's database", rootapi.CheckDatabaseLeftovers, rootapi.DatabaseLeftoversFields{Username: alice, Databases: []string{"bob12_shop"}}},
		{"leftovers of another account's user", rootapi.CheckDatabaseLeftovers, rootapi.DatabaseLeftoversFields{Username: alice, Users: []string{"bob12_anna"}}},
		{"leftovers without users", rootapi.CheckDatabaseLeftovers, fields{"username": alice, "databases": []string{aliceShop}}},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, system := databaseSystem(t, &playedDatabaseServer{picture: asInstalled()})

			wantCode(t, job, test.operation, test.fields, rootapi.CodeInvalid)
			wantRuns(t, system)
		})
	}
}

func TestDatabaseOperationsAnswerUnreachableWhenThePictureCannotBeRead(t *testing.T) {
	answers := map[string]*playedDatabaseServer{
		"the server is not there": {pictureErr: exitedWith(1), picture: []string{"ERROR 2002 (HY000): Can't connect to local server through socket '/run/mysqld/mysqld.sock' (2)\n"}},
		"the client hangs":        {pictureErr: errors.New("/usr/bin/mariadb: stopped, it ran longer than 1m0s")},
		"a line of a fourth word": {picture: asInstalled("role\t" + hexOf("x") + "\n")},
		"an empty answer":         {},
	}
	requests := map[rootapi.Operation]any{
		rootapi.CreateDatabase:         shopFields(),
		rootapi.CreateDatabaseUser:     annaFieldsOfShop(),
		rootapi.SetDatabasePassword:    rootapi.DatabasePasswordFields{Username: alice, User: aliceAnna, Password: databasePassword},
		rootapi.RemoveDatabase:         rootapi.RemoveDatabaseFields{Username: alice, Database: aliceShop},
		rootapi.LockDatabaseUsers:      rootapi.LockDatabaseUsersFields{Username: alice, Locked: true},
		rootapi.DeleteUser:             rootapi.UserFields{Username: alice},
		rootapi.CheckDatabaseLeftovers: shopLeftovers(),
	}
	for about, server := range answers {
		for operation, fields := range requests {
			t.Run(about+", "+string(operation), func(t *testing.T) {
				job, system := databaseSystem(t, server)

				wantCode(t, job, operation, fields, rootapi.CodeUnreachable)
				wantRuns(t, system, pictureRun)
			})
		}
	}
}

// The client stops at the first statement that fails; whichever it was, the answer is failed with
// the error line alone.
func TestDatabaseOperationsAnswerFailedWhenTheClientFails(t *testing.T) {
	errorLines := []string{
		"ERROR 1007 (HY000) at line 1: Can't create database 'alice1_shop'; database exists",
		"ERROR 1396 (HY000) at line 2: Operation CREATE USER failed for 'alice1_shop'@'localhost'",
		"ERROR 1044 (42000) at line 3: Access denied for user 'root'@'localhost' to database 'alice1\\_shop'",
	}
	for _, errorLine := range errorLines {
		t.Run(errorLine, func(t *testing.T) {
			job, _ := databaseSystem(t, &playedDatabaseServer{picture: asInstalled(), output: errorLine + "\n", err: exitedWith(1)})

			reason := wantCode(t, job, rootapi.CreateDatabase, shopFields(), rootapi.CodeFailed)
			if !strings.Contains(reason, errorLine) {
				t.Errorf("the reason %q does not hold the error line", reason)
			}
		})
	}
	t.Run("the client hangs", func(t *testing.T) {
		job, _ := databaseSystem(t, &playedDatabaseServer{picture: asInstalled(), err: errors.New("/usr/bin/mariadb: stopped, it ran longer than 1m0s")})
		wantCode(t, job, rootapi.RemoveDatabase, rootapi.RemoveDatabaseFields{Username: alice, Database: aliceShop}, rootapi.CodeFailed)
	})
}

// A client that fails prints the failing statement, the hash in it, unless it is told not to;
// whatever it prints, neither the answer nor the log holds a hash, and nothing holds the password.
func TestDatabaseOperationsLeaveNoPasswordAndNoHash(t *testing.T) {
	password := jsonText(t, databasePassword)
	tests := []struct {
		request string
		picture []string
	}{
		{
			`{"operation":"create_database","fields":{"username":"alice1","database":"alice1_shop","user":"alice1_anna","password":` + password + `}}`,
			asInstalled(),
		},
		{
			`{"operation":"create_database_user","fields":{"username":"alice1","database":"alice1_shop","user":"alice1_anna","password":` + password + `}}`,
			asInstalled(databaseLine(aliceShop)),
		},
		{
			`{"operation":"set_database_password","fields":{"username":"alice1","user":"alice1_anna","password":` + password + `}}`,
			asInstalled(userLine(aliceAnna, "localhost")),
		},
	}
	for _, test := range tests {
		for _, clientFails := range []bool{true, false} {
			t.Run(fmt.Sprintf("%.40s, the client fails: %t", test.request, clientFails), func(t *testing.T) {
				played := &playedDatabaseServer{picture: test.picture}
				if clientFails {
					played.output, played.err = failingStatementOutput, exitedWith(1)
				}
				system := twoAccounts()
				system.callerUid = webUid
				system.paths = []string{databaseServerProgram, databaseDataFolder}
				system.answerCommand = played.answer
				server, logged := newTestServer(t, system)

				line := answerLine(t, server, write(test.request+"\n"))

				if clientFails && !strings.HasPrefix(line, `{"ok":false,"error":"failed","output":[`) {
					t.Errorf("answered %q, want the code failed and the output", line)
				}
				if !clientFails && !strings.HasPrefix(line, `{"ok":true`) {
					t.Errorf("answered %q, want ok", line)
				}
				for what, text := range map[string]string{"the answer": line, "the log": logged.String()} {
					if hashShape.MatchString(text) || strings.Contains(text, "Corr3ct") {
						t.Errorf("%s holds a hash or the password: %q", what, text)
					}
				}
				for _, input := range system.inputs {
					if strings.Contains(input, "Corr3ct") {
						t.Errorf("the client read the password: %q", input)
					}
				}
				if !strings.Contains(logged.String(), `user "alice1_anna"`) {
					t.Errorf("the log %q does not name the user", logged.String())
				}
			})
		}
	}
}

func jsonText(t *testing.T, text string) string {
	t.Helper()
	encoded, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func TestTheAnswerOfADatabaseOperationCarriesTheCodeAndTheReason(t *testing.T) {
	system := twoAccounts()
	system.callerUid = webUid
	server, logged := newTestServer(t, system)

	line := answerLine(t, server, write(`{"operation":"remove_database","fields":{"username":"alice1","database":"bob12_shop","users":[]}}`+"\n"))

	if want := `{"ok":false,"error":"invalid","output":["The name does not begin with alice1_."]}` + "\n"; line != want {
		t.Errorf("answered %q, want %q", line, want)
	}
	if want := `"remove_database" "alice1" "" database "bob12_shop": failed: "invalid: The name does not begin with alice1_."` + "\n"; logged.String() != want {
		t.Errorf("logged %q, want %q", logged.String(), want)
	}
}

func TestDeleteUserRefusesWhileTheDatabaseServerHoldsSomethingUnderThePrefix(t *testing.T) {
	for about, line := range map[string]string{
		"a database":                      databaseLine("alice1_x"),
		"a user at another host":          userLine("alice1_x", "%"),
		"a grant row with \\":             grantLine(`alice1\_x`, "root", "localhost"),
		"a grant row without \\":          grantLine("alice1_x", "root", "localhost"),
		"a name the panel would not make": databaseLine("alice1_Weird name"),
	} {
		t.Run(about, func(t *testing.T) {
			job, system := databaseSystem(t, &playedDatabaseServer{picture: asInstalled(line)})

			wantCode(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice}, rootapi.CodeExists)
			wantRuns(t, system, pictureRun)
		})
	}
}

func TestDeleteUserGoesOnWhenTheDatabaseServerHoldsNothingOfTheAccount(t *testing.T) {
	picture := asInstalled(databaseLine("alice12_x"), userLine("bob12_x", "localhost"), grantLine(`bob12\_x`, "bob12_x", "localhost"))
	job, system := databaseSystem(t, &playedDatabaseServer{picture: picture})

	ask(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice})

	if commands := system.commandsRun(); len(commands) != 2 || !slices.Equal(commands[1], userdelAlice) {
		t.Errorf("ran %q, want the client and then userdel", commands)
	}
}

// shopLeftovers asks about alice1's one database, alice1_shop, with its users alice1_shop and
// alice1_anna.
func shopLeftovers() rootapi.DatabaseLeftoversFields {
	return rootapi.DatabaseLeftoversFields{Username: alice, Databases: []string{aliceShop}, Users: []string{aliceShop, aliceAnna}}
}

// alicesShopAsMade is the picture of alice1_shop with its two users as the panel made them.
func alicesShopAsMade(lines ...string) []string {
	return asInstalled(append([]string{
		databaseLine(aliceShop),
		userLine(aliceShop, "localhost"), grantLine(`alice1\_shop`, aliceShop, "localhost"),
		userLine(aliceAnna, "localhost"), grantLine(`alice1\_shop`, aliceAnna, "localhost"),
	}, lines...)...)
}

// What the account's delete removes is no leftover, nor is what remove_database drops with it.
func TestCheckDatabaseLeftoversPassesWhatTheDeleteRemoves(t *testing.T) {
	for about, picture := range map[string][]string{
		"the panel's database and users":          alicesShopAsMade(),
		"another account's database and user":     alicesShopAsMade(databaseLine("bob12_x"), userLine("bob12_x", "localhost"), grantLine(`bob12\_x`, "bob12_x", "localhost")),
		"a user of the panel without its grant":   asInstalled(databaseLine(aliceShop), userLine(aliceShop, "localhost"), userLine(aliceAnna, "localhost")),
		"a user without a row that holds a grant": alicesShopAsMade(userLine("alice1_old", "localhost"), grantLine(`alice1\_shop`, "alice1_old", "localhost")),
		"a database its own user dropped":         asInstalled(userLine(aliceShop, "localhost"), grantLine(`alice1\_shop`, aliceShop, "localhost")),
		"nothing at all":                          asInstalled(),
	} {
		t.Run(about, func(t *testing.T) {
			job, system := databaseSystem(t, &playedDatabaseServer{picture: picture})

			ask(t, job, rootapi.CheckDatabaseLeftovers, shopLeftovers())
			wantRuns(t, system, pictureRun)
		})
	}
}

// What delete_user would find after the delete's steps, or what remove_database refuses, is named
// before the first step, and nothing else of the account's or of other accounts.
func TestCheckDatabaseLeftoversNamesWhatThePanelDidNotMake(t *testing.T) {
	for about, test := range map[string]struct {
		line     string
		wantName string
	}{
		"a database made by hand":                {databaseLine("alice1_hand"), `the database "alice1_hand"`},
		"a user made by hand":                    {userLine("alice1_hand", "localhost"), `the user "alice1_hand" at "localhost"`},
		"a user of the panel's name at %":        {userLine(aliceShop, "%"), `the user "alice1_shop" at "%"`},
		"a grant left on another name":           {grantLine(`alice1\_old`, aliceShop, "%"), `a grant on "alice1\\_old"`},
		"another account's user on the database": {grantLine(`alice1\_shop`, "bob12_x", "localhost"), `a grant on "alice1\\_shop"`},
		"a name the panel would not make":        {databaseLine("alice1_Weird name"), `the database "alice1_Weird name"`},
	} {
		t.Run(about, func(t *testing.T) {
			job, system := databaseSystem(t, &playedDatabaseServer{picture: alicesShopAsMade(test.line)})

			reason := wantCode(t, job, rootapi.CheckDatabaseLeftovers, shopLeftovers(), rootapi.CodeNotPanelMade)
			if !strings.Contains(reason, test.wantName) || strings.Contains(reason, "bob12") || strings.Contains(reason, `"alice1_anna"`) {
				t.Errorf("the reason %q does not name %s alone", reason, test.wantName)
			}
			wantRuns(t, system, pictureRun)
		})
	}
}

// On a machine without MariaDB what only takes away or locks is done, and the rest cannot be.
func TestDatabaseOperationsOnAMachineWithoutTheDatabaseServer(t *testing.T) {
	notInstalled := func(t *testing.T) (*job, *fakeSystem) {
		job, system := databaseSystem(t, &playedDatabaseServer{picture: asInstalled()})
		system.paths = nil
		return job, system
	}
	done := map[rootapi.Operation]any{
		rootapi.RemoveDatabase:         rootapi.RemoveDatabaseFields{Username: alice, Database: aliceShop, Users: []string{aliceShop}},
		rootapi.RemoveDatabaseUsers:    rootapi.DatabaseUsersFields{Username: alice, Users: []string{aliceShop}},
		rootapi.LockDatabaseUsers:      rootapi.LockDatabaseUsersFields{Username: alice, Locked: true},
		rootapi.CheckDatabaseLeftovers: shopLeftovers(),
	}
	for operation, fields := range done {
		t.Run(string(operation), func(t *testing.T) {
			job, system := notInstalled(t)
			ask(t, job, operation, fields)
			wantRuns(t, system)
		})
	}
	unreachable := map[rootapi.Operation]any{
		rootapi.CreateDatabase:      shopFields(),
		rootapi.CreateDatabaseUser:  annaFieldsOfShop(),
		rootapi.SetDatabasePassword: rootapi.DatabasePasswordFields{Username: alice, User: aliceAnna, Password: databasePassword},
		rootapi.ReadDatabases:       rootapi.DatabasesFields{Username: alice, Databases: []string{aliceShop}},
	}
	for operation, fields := range unreachable {
		t.Run(string(operation), func(t *testing.T) {
			job, system := notInstalled(t)
			wantCode(t, job, operation, fields, rootapi.CodeUnreachable)
			wantRuns(t, system)
		})
	}
	t.Run("delete_user", func(t *testing.T) {
		job, system := notInstalled(t)
		ask(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice})
		if commands := system.commandsRun(); len(commands) != 1 || !slices.Equal(commands[0], userdelAlice) {
			t.Errorf("ran %q, want userdel alone", commands)
		}
	})
}

// Removing the packages leaves the data folder with every database in it.
func TestDeleteUserAsksTheDatabaseServerWhenOnlyItsDataFolderIsThere(t *testing.T) {
	job, system := databaseSystem(t, &playedDatabaseServer{pictureErr: exitedWith(127)})
	system.paths = []string{databaseDataFolder}

	wantCode(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice}, rootapi.CodeUnreachable)
	wantRuns(t, system, pictureRun)
}
