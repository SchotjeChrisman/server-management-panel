package databases

import (
	"fmt"
	"testing"
)

// Rule: a backup names the finished databases of the account by name, each with its finished
// users by name; another account's are not among them.
func TestABackupNamesTheFinishedDatabasesWithTheirUsers(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop", "alice_admin")
	fixture.addDatabase("alice", "alice_blog", false)
	fixture.addDatabase("alice", "alice_half", true, "alice_half")
	fixture.addDatabase("boss", "boss_tools", false, "boss_tools")
	fixture.exec("INSERT INTO database_users (name, database, not_finished) VALUES (?, ?, ?)", "alice_new", "alice_shop", true)

	got, err := fixture.service.FinishedWithUsers(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if text := fmt.Sprint(got); text != "[{alice_blog []} {alice_shop [alice_admin alice_shop]}]" {
		t.Errorf("the backup names %s", text)
	}
}
