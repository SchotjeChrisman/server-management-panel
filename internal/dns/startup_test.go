package dns

import (
	"errors"
	"testing"
	"time"
)

// Rule: at start every finished domain without a zone gets its default records, the zones of
// every finished domain are sent again, pointers included, and the name server reloads once. A
// domain that is not finished is left as it is, and a zone that exists keeps its records and
// serial.
func TestBringInStep(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDomain("hostco", "hostco.example")
	fixture.addPointerRow("hostco.example", "hostco.example.net")
	made := fixture.serial("hostco.example")
	fixture.addDomainRow("alice", "alice.example.org")
	fixture.addDomainRow("alice", "unfinished.example.org")
	fixture.exec("UPDATE domains SET not_finished = 1 WHERE name = 'unfinished.example.org'")
	fixture.setClock(fixture.clock().Add(time.Hour))

	if err := fixture.service.BringInStep(ctx, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantRecords("alice.example.org", aliceZone...)
	if serial := fixture.serial("alice.example.org"); serial != fixture.clock().Unix() {
		t.Errorf("the zone given at start has the serial %d, want %d", serial, fixture.clock().Unix())
	}
	if serial := fixture.serial("hostco.example"); serial != made {
		t.Errorf("the zone that existed has the serial %d, want %d", serial, made)
	}
	if _, hasZone, err := fixture.service.readZone(ctx, "unfinished.example.org"); hasZone || err != nil {
		t.Errorf("the domain that is not finished got a zone: %v", err)
	}
	fixture.wantAsked(
		"write alice.example.org of alice pointers= records=10",
		"write hostco.example of hostco pointers=hostco.example.net records=10",
		"reload",
	)

	// A run whose reload fails says so, and the zones it gave stay for the next run.
	fixture.rootService.failures[reloadNameServer] = refusal
	if err := fixture.service.BringInStep(ctx, nil); !errors.Is(err, refusal) {
		t.Errorf("a run whose reload failed answered %v", err)
	}
	fixture.wantRecords("alice.example.org", aliceZone...)
}
