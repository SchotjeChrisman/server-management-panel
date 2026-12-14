package mail

import (
	"errors"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

// forwardersText is the forwarders of a domain as a text to compare: "name>destination ...".
func (fixture *fixture) forwardersText(domain string) string {
	fixture.t.Helper()
	forwarders, err := fixture.service.Forwarders(ctx, fixture.domain(domain))
	if err != nil {
		fixture.t.Fatal(err)
	}
	text := ""
	for _, forwarder := range forwarders {
		text += " " + forwarder.Name + ">" + forwarder.Destination
	}
	return text
}

// Rule: a created forwarder is stored and written with the domain's mail, its name made small and
// the hostnames of its destination too; a change gives it a new destination.
func TestCreateAndChangeForwarder(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	domain := fixture.domain(aliceDomain)
	watcher := newWatcher()
	address, err := fixture.service.CreateForwarder(ctx, fixture.account("alice"), domain, TypedForwarder{Name: "Sales", Destination: "Anna@Example.ORG,b@example.net"}, watcher)
	if err != nil {
		t.Fatal(err)
	}
	if address != "sales@"+aliceDomain {
		t.Errorf("the address is %q", address)
	}
	if got := fixture.forwardersText(aliceDomain); got != " sales>Anna@example.org,b@example.net" {
		t.Errorf("the forwarders are %q", got)
	}
	written := fixture.rootService.lastWritten(t).Forwarders
	if len(written) != 1 || written[0] != (rootapi.Forwarder{Name: "sales", Destination: "Anna@example.org,b@example.net"}) {
		t.Errorf("the forwarders written are %+v", written)
	}
	if want := "sales@" + aliceDomain + ": Write mail of " + aliceDomain; watcher.jobs() != want {
		t.Errorf("the job is %q, want %q", watcher.jobs(), want)
	}

	if err := fixture.service.ChangeForwarder(ctx, domain, "sales", TypedForwarder{Name: "ignored", Destination: ":fail:"}, newWatcher()); err != nil {
		t.Fatal(err)
	}
	if got := fixture.forwardersText(aliceDomain); got != " sales>:fail:" {
		t.Errorf("the forwarders are %q after the change", got)
	}
	if err := fixture.service.ChangeForwarder(ctx, domain, "nobody", TypedForwarder{Destination: ":fail:"}, newWatcher()); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("changing a forwarder that is not there answers %v", err)
	}
}

// Rule: a forwarder's name is free among the domain's mailboxes and forwarders and is not the
// username; the destination follows its rule; each refusal is at its field and changes nothing.
func TestCreateForwarderRefused(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addForwarder(aliceDomain, "sales", "a@example.net")
	fixture.forgetAsked()
	for _, test := range []struct {
		typed TypedForwarder
		field string
	}{
		{TypedForwarder{Name: "info", Destination: "a@example.net"}, FieldName},
		{TypedForwarder{Name: "sales", Destination: "a@example.net"}, FieldName},
		{TypedForwarder{Name: "alice", Destination: "a@example.net"}, FieldName},
		{TypedForwarder{Name: "delete", Destination: "a@example.net"}, FieldName},
		{TypedForwarder{Name: "bad name", Destination: "a@example.net"}, FieldName},
		{TypedForwarder{Name: "jobs", Destination: "|/bin/sh"}, FieldDestination},
		{TypedForwarder{Name: "jobs", Destination: "a@example.net, b@example.net"}, FieldDestination},
		{TypedForwarder{Name: "jobs", Destination: "a@example.net,a@example.net"}, FieldDestination},
		{TypedForwarder{Name: "jobs", Destination: ":fail:,a@example.net"}, FieldDestination},
	} {
		_, err := fixture.service.CreateForwarder(ctx, fixture.account("alice"), fixture.domain(aliceDomain), test.typed, newWatcher())
		if refusal := fieldErrorOf(err); refusal == nil || refusal.Field != test.field {
			t.Errorf("%+v answers %v, want a refusal at %q", test.typed, err, test.field)
		}
	}
	if got := fixture.forwardersText(aliceDomain); got != " sales>a@example.net" {
		t.Errorf("a refused forwarder left %q", got)
	}
	fixture.wantAsked()
}

// Rule: the limit of e-mail forwarders holds for the account and for its reseller.
func TestForwarderLimits(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addForwarder(alanDomain, "sales", "a@example.net")
	fixture.setLimits("alice", 10, 0, 10)
	create := func() error {
		_, err := fixture.service.CreateForwarder(ctx, fixture.account("alice"), fixture.domain(aliceDomain), TypedForwarder{Name: "jobs", Destination: "a@example.net"}, newWatcher())
		return err
	}
	wantRefusedAt(t, create(), FieldName, "This account has as many forwarders as its limit allows.")
	fixture.setLimits("alice", 10, 10, 10)
	fixture.setLimits("hostco", 10, 1, 10)
	wantRefusedAt(t, create(), FieldName, "The reseller of this account has as many forwarders as its limit allows.")
	fixture.setLimits("hostco", 10, 2, 10)
	if err := create(); err != nil {
		t.Errorf("a forwarder within the limits answers %v", err)
	}
}

// Rule: when the domain's mail is not written the rows are as they were: a new forwarder is gone,
// a changed one has its old destination, deleted ones are back.
func TestForwardersThatAreNotWritten(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addForwarder(aliceDomain, "sales", "a@example.net")
	fixture.rootService.failures[writeDomain] = refusedWith(rootapi.CodeTooMany)
	alice, domain := fixture.account("alice"), fixture.domain(aliceDomain)
	_, createErr := fixture.service.CreateForwarder(ctx, alice, domain, TypedForwarder{Name: "jobs", Destination: "b@example.net"}, newWatcher())
	for _, err := range []error{
		createErr,
		fixture.service.ChangeForwarder(ctx, domain, "sales", TypedForwarder{Destination: "c@example.net"}, newWatcher()),
		fixture.service.DeleteForwarders(ctx, domain, []string{"sales"}, newWatcher()),
	} {
		wantFailedWith(t, err, "The mail server holds as many of these as the panel allows.")
	}
	if got := fixture.forwardersText(aliceDomain); got != " sales>a@example.net" {
		t.Errorf("changes that were not written left %q", got)
	}
}

// Rule: a delete takes ticked forwarders of the domain only; one the catch-all names cannot be
// deleted; either refusal changes nothing.
func TestDeleteForwarders(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addForwarder(aliceDomain, "sales", "a@example.net")
	fixture.addForwarder(aliceDomain, "jobs", "b@example.net")
	fixture.addForwarder(alanDomain, "other", "c@example.net")
	fixture.setCatchAll(aliceDomain, CatchAllAddress, "jobs@"+aliceDomain)
	domain := fixture.domain(aliceDomain)
	if err := fixture.service.DeleteForwarders(ctx, domain, []string{"sales", "other"}, newWatcher()); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a delete with another domain's forwarder answers %v", err)
	}
	wantRefusedAt(t, fixture.service.DeleteForwarders(ctx, domain, []string{"jobs"}, newWatcher()), "", "The catch-all sends to this address. Change the catch-all first.")
	fixture.wantAsked()
	if err := fixture.service.DeleteForwarders(ctx, domain, []string{"sales", "sales"}, newWatcher()); err != nil {
		t.Fatal(err)
	}
	if got := fixture.forwardersText(aliceDomain); got != " jobs>b@example.net" {
		t.Errorf("the forwarders after the delete are %q", got)
	}
}
