package databases

import (
	"testing"

	"serverpanel/internal/rootapi"
)

// Rule: the count of disk space adds what MariaDB reports of the account's finished databases,
// read anew; an account without one asks nothing, and a failed read is an error, not 0.
func TestTheBytesOfAnAccountsDatabases(t *testing.T) {
	fixture := newFixture(t)
	if bytes, err := fixture.service.BytesOf(ctx, "alice"); bytes != 0 || err != nil || fixture.rootService.readCount() != 0 {
		t.Errorf("an account without databases has %d bytes (%v) after %d reads", bytes, err, fixture.rootService.readCount())
	}
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.addDatabase("alice", "alice_blog", false, "alice_blog")
	fixture.addDatabase("alice", "alice_half", true, "alice_half")
	fixture.addDatabase("alan", "alan_shop", false, "alan_shop")
	fixture.rootService.setSize(rootapi.DatabaseSize{Name: "alice_shop", Bytes: 3000})
	fixture.rootService.setSize(rootapi.DatabaseSize{Name: "alice_blog", Bytes: 400})
	fixture.rootService.setSize(rootapi.DatabaseSize{Name: "alice_half", Bytes: 50})
	fixture.rootService.setSize(rootapi.DatabaseSize{Name: "alan_shop", Bytes: 6})
	if bytes, err := fixture.service.BytesOf(ctx, "alice"); bytes != 3400 || err != nil {
		t.Errorf("alice's databases have %d bytes (%v), want 3400", bytes, err)
	}
	fixture.rootService.failures[readDatabases] = refusedWith(rootapi.CodeUnreachable)
	if _, err := fixture.service.BytesOf(ctx, "alice"); err == nil {
		t.Error("a failed read gave no error")
	}
}
