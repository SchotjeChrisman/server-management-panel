package sites

import (
	"reflect"
	"testing"
)

// Rule: every domain belongs to its account and counts for itself; a pointer belongs to the
// account of its domain and counts for that domain.
func TestTheOwnersOfDomainsAndPointers(t *testing.T) {
	fixture := rowsFixture(t)
	if err := fixture.addPointer("alice", "two.example.org", "two.example.net", true); err != nil {
		t.Fatal(err)
	}
	owners, err := fixture.service.NameOwners(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]NameOwner{
		"hostco.example.org": {Username: "hostco", Domain: "hostco.example.org"},
		"one.example.org":    {Username: "alice", Domain: "one.example.org"},
		"two.example.org":    {Username: "alice", Domain: "two.example.org"},
		"two.example.net":    {Username: "alice", Domain: "two.example.org"},
		"alan.example.org":   {Username: "alan", Domain: "alan.example.org"},
	}
	if !reflect.DeepEqual(owners, want) {
		t.Errorf("the owners are %v, want %v", owners, want)
	}
}
