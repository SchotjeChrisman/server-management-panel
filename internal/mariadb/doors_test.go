package mariadb

import (
	"regexp"
	"slices"
	"testing"
)

func TestDoorStatementsAgainstGoldenText(t *testing.T) {
	user := userNamed(t, "abcd_web")
	hash, isHash := ParseHash(knownHash)
	if !isHash {
		t.Fatalf("%s is no hash", knownHash)
	}
	checkGolden(t, "doors.sql", inputOf(t, HashStatements, OpenDoor(user, hash), CloseDoor(user, hash)))
}

func TestADoorOfAnyTakenNameKeepsItsShape(t *testing.T) {
	pattern := regexp.MustCompile(`^ALTER USER '[a-z0-9_]{6,41}'@'localhost' IDENTIFIED VIA mysql_native_password USING '\*[0-9A-F]{40}' OR unix_socket AS 'abcd';$`)
	for _, name := range nastiestNames {
		if statement := OpenDoor(userNamed(t, name), HashPassword("x")); !pattern.MatchString(statement) {
			t.Errorf("the door of %q is %s", name, statement)
		}
	}
}

func TestOnlyAHashOfThePanelsFormIsTaken(t *testing.T) {
	for _, text := range []string{
		"", "*", knownHash[1:], knownHash + "0", "*36bbae2ae3da079ba8257a5fa9fa4aa66887d1d6", "*36BBAE2AE3DA079BA8257A5FA9FA4AA66887D1DG",
		"*36BBAE2AE3DA079BA8257A5FA9FA4AA66887D1'", "x36BBAE2AE3DA079BA8257A5FA9FA4AA66887D1D6",
	} {
		if _, isHash := ParseHash(text); isHash {
			t.Errorf("%q is taken as a hash", text)
		}
	}
	other := UserHash{Plugin: "ed25519", AuthenticationString: knownHash}
	if _, isHash := other.Hash(); isHash {
		t.Error("the hash of a user of another plugin is taken")
	}
	native := UserHash{Plugin: NativePlugin, AuthenticationString: knownHash}
	if hash, isHash := native.Hash(); !isHash || hash.String() != knownHash {
		t.Errorf("the hash of a native user: %v, %t", hash, isHash)
	}
}

func TestReadHashes(t *testing.T) {
	output := answer(
		"hash\t"+hexOf("abcd_web")+"\t"+hexOf("localhost")+"\t"+hexOf(NativePlugin)+"\t"+hexOf(knownHash),
		"hash\t"+hexOf("root")+"\t"+hexOf("localhost")+"\t"+hexOf("unix_socket")+"\t",
	)
	users, err := ReadHashes(output)
	if err != nil {
		t.Fatal(err)
	}
	want := []UserHash{
		{Account: Account{"abcd_web", "localhost"}, Plugin: NativePlugin, AuthenticationString: knownHash},
		{Account: Account{"root", "localhost"}, Plugin: "unix_socket"},
	}
	if !slices.Equal(users, want) {
		t.Errorf("ReadHashes = %+v, want %+v", users, want)
	}
	for _, broken := range []string{"user\t41\t41\t41\t41\n", "hash\t41\t41\t41\n", "hash\t41\t41\t41\tzz\n"} {
		if _, err := ReadHashes(broken); err == nil {
			t.Errorf("ReadHashes(%q) took it", broken)
		}
	}
}
