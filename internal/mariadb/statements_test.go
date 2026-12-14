package mariadb

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"serverpanel/internal/dbrules"
)

const (
	username = "abcd"
	// knownPassword is what MariaDB 11.8's PASSWORD() answered *36BB... for.
	knownPassword = `Corr3ct-horse"battery\staple;x`
	knownHash     = "*36BBAE2AE3DA079BA8257A5FA9FA4AA66887D1D6"
)

func databaseNamed(t *testing.T, name string) dbrules.DatabaseName {
	t.Helper()
	database, err := dbrules.CheckDatabaseName(username, name)
	if err != nil {
		t.Fatalf("the database name %q: %v", name, err)
	}
	return database
}

func userNamed(t *testing.T, name string) dbrules.UserName {
	t.Helper()
	user, err := dbrules.CheckUserName(username, name)
	if err != nil {
		t.Fatalf("the user name %q: %v", name, err)
	}
	return user
}

// checkGolden compares the input the client got with a golden file. The golden files were written
// by hand from the plan's statement forms, so there is no way to write them anew from the code.
func checkGolden(t *testing.T, name, input string) {
	t.Helper()
	want, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if input != string(want) {
		t.Errorf("the client got\n%s\nwant what testdata/%s holds:\n%s", input, name, want)
	}
}

// inputOf runs the statements against a stand-in that answers nothing and returns the client's input.
func inputOf(t *testing.T, statements ...string) string {
	t.Helper()
	runner := &standInClient{}
	if _, err := Run(runner, statements...); err != nil {
		t.Fatal(err)
	}
	return runner.input
}

func TestStatementFormsAgainstGoldenText(t *testing.T) {
	database := databaseNamed(t, "abcd_x_y")
	user := userNamed(t, "abcd_web")
	hash := HashPassword(knownPassword)
	input := inputOf(t,
		CreateDatabase(database),
		CreateUser(user, hash),
		GrantAllOnDatabase(database, user),
		SetPassword(user, hash),
		LockUser(user),
		UnlockUser(user),
		KillUser(user),
		DropUser(user),
		DropDatabase(database),
	)
	checkGolden(t, "statements.sql", input)
}

func TestPictureStatementsAgainstGoldenText(t *testing.T) {
	checkGolden(t, "picture.sql", inputOf(t, PictureStatements))
}

func TestSizesStatementsAgainstGoldenText(t *testing.T) {
	databases := []dbrules.DatabaseName{databaseNamed(t, "abcd_x_y"), databaseNamed(t, "abcd_shop")}
	checkGolden(t, "sizes.sql", inputOf(t, SizesStatements(databases)))
	checkGolden(t, "sizes-of-none.sql", inputOf(t, SizesStatements(nil)))
}

func TestEscapedDatabaseName(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"abcd_x", `abcd\_x`},
		{"abcd_x_y", `abcd\_x\_y`},
		{"abcd__x", `abcd\_\_x`},
		{"abcd_x__y_", `abcd\_x\_\_y\_`},
	}
	for _, test := range tests {
		if got := EscapedDatabaseName(databaseNamed(t, test.name)); got != test.want {
			t.Errorf("EscapedDatabaseName(%s) = %s, want %s", test.name, got, test.want)
		}
	}
}

// The nastiest names the rule takes: all "_", the most characters, digits only, "_" at both ends.
var nastiestNames = []string{
	"abcd_a",
	"abcd__",
	"abcd_0",
	"abcd_" + strings.Repeat("_", 32),
	"abcd_" + strings.Repeat("z", 32),
	"abcd_" + strings.Repeat("9", 32),
	"abcd_" + strings.Repeat("_9", 16),
	"abcd_x__y_",
}

func TestStatementsOfAnyTakenNameKeepTheirShape(t *testing.T) {
	const (
		quotedName   = `[a-z0-9_]{6,41}`
		escapedName  = `(?:[a-z0-9]|\\_){6,41}`
		account      = `'` + quotedName + `'@'localhost'`
		hash         = `\*[0-9A-F]{40}`
		identifiedBy = ` IDENTIFIED VIA mysql_native_password USING '` + hash + `'`
	)
	shapes := []struct {
		form    string
		pattern string
		make    func(dbrules.DatabaseName, dbrules.UserName) string
	}{
		{"CREATE DATABASE", "CREATE DATABASE `" + quotedName + "`;",
			func(database dbrules.DatabaseName, _ dbrules.UserName) string { return CreateDatabase(database) }},
		{"CREATE USER", "CREATE USER " + account + identifiedBy + " WITH MAX_USER_CONNECTIONS 30;",
			func(_ dbrules.DatabaseName, user dbrules.UserName) string { return CreateUser(user, HashPassword("x")) }},
		{"GRANT", "GRANT ALL PRIVILEGES ON `" + escapedName + "`\\.\\* TO " + account + ";", GrantAllOnDatabase},
		{"ALTER USER IDENTIFIED", "ALTER USER " + account + identifiedBy + ";",
			func(_ dbrules.DatabaseName, user dbrules.UserName) string {
				return SetPassword(user, HashPassword("x"))
			}},
		{"ACCOUNT LOCK", "ALTER USER " + account + " ACCOUNT LOCK;",
			func(_ dbrules.DatabaseName, user dbrules.UserName) string { return LockUser(user) }},
		{"ACCOUNT UNLOCK", "ALTER USER " + account + " ACCOUNT UNLOCK;",
			func(_ dbrules.DatabaseName, user dbrules.UserName) string { return UnlockUser(user) }},
		{"KILL USER", "KILL USER " + account + ";",
			func(_ dbrules.DatabaseName, user dbrules.UserName) string { return KillUser(user) }},
		{"DROP USER", "DROP USER IF EXISTS " + account + ";",
			func(_ dbrules.DatabaseName, user dbrules.UserName) string { return DropUser(user) }},
		{"DROP DATABASE", "DROP DATABASE IF EXISTS `" + quotedName + "`;",
			func(database dbrules.DatabaseName, _ dbrules.UserName) string { return DropDatabase(database) }},
	}
	for _, shape := range shapes {
		pattern := regexp.MustCompile(`^` + shape.pattern + `$`)
		for _, name := range nastiestNames {
			statement := shape.make(databaseNamed(t, name), userNamed(t, name))
			if !pattern.MatchString(statement) {
				t.Errorf("%s for %q is %s, which is not of its form", shape.form, name, statement)
			}
		}
	}
}

func TestHashPassword(t *testing.T) {
	if got := HashPassword(knownPassword).String(); got != knownHash {
		t.Errorf("HashPassword(%q) = %s, want %s", knownPassword, got, knownHash)
	}
}
