package mariadb

import (
	"encoding/hex"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/dbrules"
)

func hexOf(name string) string {
	return strings.ToUpper(hex.EncodeToString([]byte(name)))
}

func answer(lines ...string) string {
	return strings.Join(lines, "\n") + "\n"
}

func TestReadPicture(t *testing.T) {
	const nasty = "we ird\ttab'quote\nline"
	output := answer(
		"database\t"+hexOf("information_schema"),
		"database\t"+hexOf("abcd_x_y"),
		"database\t"+hexOf(nasty),
		"user\t"+hexOf("root")+"\t"+hexOf("localhost"),
		"user\t"+hexOf(`od'd"`)+"\t"+hexOf("%"),
		"user\t\t"+hexOf("localhost"),
		"grant\t"+hexOf(`abcd\_x\_y`)+"\t"+hexOf("abcd_web")+"\t"+hexOf("localhost"),
	)
	picture, err := ReadPicture(output)
	if err != nil {
		t.Fatal(err)
	}
	wantDatabases := []string{"information_schema", "abcd_x_y", nasty}
	wantUsers := []Account{{"root", "localhost"}, {`od'd"`, "%"}, {"", "localhost"}}
	wantGrants := []Grant{{Database: `abcd\_x\_y`, Account: Account{"abcd_web", "localhost"}}}
	if !slices.Equal(picture.Databases, wantDatabases) || !slices.Equal(picture.Users, wantUsers) || !slices.Equal(picture.Grants, wantGrants) {
		t.Errorf("ReadPicture = %+v, want %v, %v and %v", picture, wantDatabases, wantUsers, wantGrants)
	}
}

func TestReadPictureRefuses(t *testing.T) {
	database := "database\t" + hexOf("information_schema")
	tests := []struct {
		name   string
		output string
	}{
		{"an empty answer", ""},
		{"an answer of a line feed", "\n"},
		{"no database", answer("user\t" + hexOf("root") + "\t" + hexOf("localhost"))},
		{"a fourth word", answer(database, "role\t"+hexOf("x"))},
		{"a word in upper case", answer(database, "USER\t"+hexOf("root")+"\t"+hexOf("localhost"))},
		{"a field in lower-case hexadecimal", answer(database, "database\t"+strings.ToLower(hexOf("abcd_x")))},
		{"a field that is no hexadecimal", answer(database, "database\tabcd_x")},
		{"a field of an odd number of digits", answer(database, "database\t616")},
		{"NULL", answer(database, "grant\tNULL\t"+hexOf("root")+"\t"+hexOf("localhost"))},
		{"too few fields", answer(database, "user\t"+hexOf("root"))},
		{"too many fields", answer(database, "database\t"+hexOf("a")+"\t"+hexOf("b"))},
		{"a word alone", answer(database, "grant")},
		{"an empty line between", database + "\n\n" + database + "\n"},
		{"a carriage return", answer(database + "\r")},
	}
	for _, test := range tests {
		if picture, err := ReadPicture(test.output); err == nil {
			t.Errorf("%s: ReadPicture = %+v, want it refused", test.name, picture)
		}
	}
}

func TestReadSizes(t *testing.T) {
	full := databaseNamed(t, "abcd_shop")
	empty := databaseNamed(t, "abcd_x_y")
	missing := databaseNamed(t, "abcd_gone")
	asked := []dbrules.DatabaseName{full, empty, missing}
	output := answer(
		"version\t11.8.6-MariaDB-5ubuntu0.1 from Ubuntu",
		"size\t"+hexOf("abcd_shop")+"\t14\t192937984",
		"size\t"+hexOf("abcd_x_y")+"\t0\t0",
	)
	sizes, err := ReadSizes(output, asked)
	if err != nil {
		t.Fatal(err)
	}
	want := Sizes{Version: "11.8.6", Databases: []DatabaseSize{{Name: full, Tables: 14, Bytes: 192937984}, {Name: empty}}}
	if sizes.Version != want.Version || !slices.Equal(sizes.Databases, want.Databases) {
		t.Errorf("ReadSizes = %+v, want %+v", sizes, want)
	}
}

func TestReadSizesOfTheVersion(t *testing.T) {
	tests := []struct {
		text string
		want string
	}{
		{"11.8.6-MariaDB-5ubuntu0.1 from Ubuntu", "11.8.6"},
		{"11.8.6", "11.8.6"},
		{"MariaDB 11.8.6", ""},
		{"", ""},
	}
	for _, test := range tests {
		sizes, err := ReadSizes(answer("version\t"+test.text), nil)
		if err != nil || sizes.Version != test.want || sizes.Databases != nil {
			t.Errorf("ReadSizes of the version %q = %+v, %v, want %q alone", test.text, sizes, err, test.want)
		}
	}
}

func TestReadSizesRefuses(t *testing.T) {
	asked := []dbrules.DatabaseName{databaseNamed(t, "abcd_x_y")}
	version := "version\t11.8.6-MariaDB"
	size := func(name, tables, bytes string) string {
		return "size\t" + hexOf(name) + "\t" + tables + "\t" + bytes
	}
	tests := []struct {
		name   string
		output string
	}{
		{"an empty answer", ""},
		{"no version", answer(size("abcd_x_y", "1", "16384"))},
		{"two versions", answer(version, version)},
		{"a name that was not asked for", answer(version, size("abcd_other", "1", "16384"))},
		{"another account's database", answer(version, size("efgh_x_y", "1", "16384"))},
		{"one database twice", answer(version, size("abcd_x_y", "1", "16384"), size("abcd_x_y", "1", "16384"))},
		{"a negative number", answer(version, size("abcd_x_y", "-1", "16384"))},
		{"a number with a sign", answer(version, size("abcd_x_y", "1", "+16384"))},
		{"a number with a point", answer(version, size("abcd_x_y", "1", "16384.0"))},
		{"a number of letters", answer(version, size("abcd_x_y", "NULL", "16384"))},
		{"an empty number", answer(version, size("abcd_x_y", "1", ""))},
		{"a number too large", answer(version, size("abcd_x_y", "1", "99999999999999999999"))},
		{"a name that is no hexadecimal", answer(version, "size\tabcd_x_y\t1\t16384")},
		{"too few fields", answer(version, "size\t"+hexOf("abcd_x_y")+"\t1")},
		{"another word", answer(version, "database\t"+hexOf("abcd_x_y"))},
	}
	for _, test := range tests {
		if sizes, err := ReadSizes(test.output, asked); err == nil {
			t.Errorf("%s: ReadSizes = %+v, want it refused", test.name, sizes)
		}
	}
}
