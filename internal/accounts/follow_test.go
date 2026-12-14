package accounts

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// This file tests what the accounts offer the domains: a change that is followed by the rest of
// the panel, the dry runs of create and delete, and the word of the typed confirmation.

// Rule: every account whose suspended mark or limits change is handed to the rest of the panel
// after its row is written: each ticked account of a suspension, the account of a new package
// or of own limits, and every account on an edited package.
func TestAChangeIsFollowed(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)
	var followed []string
	service.CallAfterChange(func(ctx context.Context, username string) error {
		account := get(t, store, username)
		state := username
		if account.Suspended {
			state += " suspended"
		}
		if !account.Limits.Domains.Unlimited {
			state += " with " + account.Limits.Domains.String() + " domains"
		}
		followed = append(followed, state)
		return nil
	})
	wantFollowed := func(change string, want ...string) {
		t.Helper()
		if !slices.Equal(followed, want) {
			t.Errorf("after %s the panel followed %v, want %v", change, followed, want)
		}
		followed = nil
	}
	limits := LimitsForm{Domains: "5", NameServers: string(NameServersNone)}
	if _, err := service.AddPackage(ctx, boss, KindReseller, PackageForm{Name: "Gold", Limits: limits}); err != nil {
		t.Fatal(err)
	}

	if err := service.Suspend(ctx, boss, LevelAdmin, []string{"hostco", "webco"}); err != nil {
		t.Fatal(err)
	}
	wantFollowed("a suspension", "hostco suspended with 0 domains", "webco suspended with 0 domains")
	if err := service.SetSuspended(ctx, boss, LevelAdmin, "hostco", false); err != nil {
		t.Fatal(err)
	}
	wantFollowed("an unsuspension", "hostco with 0 domains")
	if err := service.SetSuspended(ctx, boss, LevelAdmin, "hostco", false); err != nil {
		t.Fatal(err)
	}
	wantFollowed("a suspension that changed nothing")

	if err := service.GivePackage(ctx, boss, LevelAdmin, "hostco", "Gold"); err != nil {
		t.Fatal(err)
	}
	wantFollowed("a package", "hostco with 5 domains")
	if err := service.SetLimits(ctx, boss, LevelAdmin, "webco", LimitsForm{Domains: "7", NameServers: string(NameServersNone)}); err != nil {
		t.Fatal(err)
	}
	wantFollowed("own limits", "webco suspended with 7 domains")
	if err := service.EditPackage(ctx, boss, KindReseller, "Gold", LimitsForm{Domains: "9", NameServers: string(NameServersNone)}); err != nil {
		t.Fatal(err)
	}
	wantFollowed("an edited package", "hostco with 9 domains")

	// A refused change is followed by nothing.
	if err := service.Suspend(ctx, hostco, LevelReseller, []string{"alice", "carol"}); err == nil {
		t.Fatal("hostco suspended the user of another reseller")
	}
	wantFollowed("a refused suspension")
}

// Rule: an account about to be suspended, by a person or by the panel, is handed to the rest of
// the panel before its mark is stored, so that a panel cut off between the two has closed the
// door already; when that fails nothing is marked. Letting an account in hands on nothing.
func TestAnAccountIsKeptOutBeforeItsMarkIsStored(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)
	var keptOut []string
	failure := errors.New("the root service did not answer")
	service.CallBeforeKeepingOut(func(ctx context.Context, username string) error {
		if get(t, store, username).Suspended {
			t.Errorf("%s was marked suspended before it was kept out", username)
		}
		keptOut = append(keptOut, username)
		if username == "carol" {
			return failure
		}
		return nil
	})

	if err := service.Suspend(ctx, boss, LevelAdmin, []string{"hostco"}); err != nil {
		t.Fatal(err)
	}
	if err := service.SetSuspended(ctx, boss, LevelAdmin, "hostco", false); err != nil {
		t.Fatal(err)
	}
	if err := service.SetSuspended(ctx, boss, LevelAdmin, "webco", true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetSuspendedByPanel(ctx, "alice", true); err != nil {
		t.Fatal(err)
	}
	if want := []string{"hostco", "webco", "alice"}; !slices.Equal(keptOut, want) {
		t.Errorf("kept out before the mark: %v, want %v", keptOut, want)
	}
	if _, err := service.SetSuspendedByPanel(ctx, "carol", true); !errors.Is(err, failure) {
		t.Errorf("a suspension whose keeping out failed answered %v", err)
	}
	if get(t, store, "carol").Suspended {
		t.Error("carol is marked suspended although she was not kept out")
	}
}

// Rule: a change the rest of the panel could not follow is stored all the same, every account is
// still handed on, and the answer says that the change is stored.
func TestAChangeThatIsNotFollowedIsStored(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)
	cause := errors.New("the web server did not accept the change")
	var followed []string
	service.CallAfterChange(func(ctx context.Context, username string) error {
		followed = append(followed, username)
		if username == "alice" {
			return cause
		}
		return nil
	})

	err := service.Suspend(ctx, hostco, LevelReseller, []string{"alice", "bob"})
	if !errors.Is(err, ErrChangeNotFollowed) || !errors.Is(err, cause) {
		t.Errorf("the answer is %v, want the stored change that was not followed, with its cause", err)
	}
	if !get(t, store, "alice").Suspended || !get(t, store, "bob").Suspended {
		t.Error("the suspension that was not followed is not stored")
	}
	if want := []string{"alice", "bob"}; !slices.Equal(followed, want) {
		t.Errorf("the panel followed %v, want %v", followed, want)
	}
}

// Rule: when the rest of the panel does not let go of an account, the account is what it was
// again: its row stays without the not finished mark, so it can sign in and be deleted again.
func TestADeleteThatIsNotLetGoLeavesTheAccountAsItWas(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	service.CallBeforeDelete(func(ctx context.Context, username string) error {
		return errors.New("the server is busy with another change")
	})
	if err := service.Delete(ctx, hostco, LevelReseller, []string{"alice"}); err == nil {
		t.Fatal("the delete went on although the rest of the panel did not let go")
	}
	if alice := get(t, store, "alice"); alice.NotFinished {
		t.Error("the account that was not deleted is left not finished")
	}
	wantAsked(t, systemUsers)

	// An account that was not finished before stays so: the panel clears it away at its start.
	if err := store.markNotFinished(ctx, "bob"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ClearNotFinished(ctx); err == nil {
		t.Fatal("clearing away went on although the rest of the panel did not let go")
	}
	if bob := get(t, store, "bob"); !bob.NotFinished {
		t.Error("an account that was not finished lost its mark without being cleared away")
	}
}

// Rule: the create forms learn whether an account would be created, and with which limits,
// without anything being made; the answers are those of the create itself.
func TestCheckNew(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	if _, err := service.AddPackage(ctx, hostco, KindUser, PackageForm{Name: "Standard", Limits: LimitsForm{Domains: "2"}}); err != nil {
		t.Fatal(err)
	}
	form := validForm
	form.PackageName = "Standard"

	limits, err := service.CheckNew(ctx, hostco, LevelReseller, RoleUser, form)
	if err != nil || limits.Domains != (Limit{Value: 2}) {
		t.Errorf("the check answers %+v and %v, want the limits of the package", limits.Domains, err)
	}
	if limits, err := service.CheckNew(ctx, boss, LevelAdmin, RoleAdmin, validForm); err != nil || !limits.Domains.Unlimited {
		t.Errorf("the check of an admin answers %+v and %v, want no limits", limits.Domains, err)
	}

	taken := form
	taken.Username = "alice"
	_, err = service.CheckNew(ctx, hostco, LevelReseller, RoleUser, taken)
	wantFieldError(t, err, FieldUsername)
	withoutPackage := form
	withoutPackage.PackageName = "Nothing"
	_, err = service.CheckNew(ctx, hostco, LevelReseller, RoleUser, withoutPackage)
	wantFieldError(t, err, FieldPackage)
	if _, err := service.CheckNew(ctx, hostco, LevelReseller, RoleReseller, form); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("a reseller checks a new reseller: %v, want not allowed", err)
	}

	if exists(t, store, "erin") {
		t.Error("the check created the account")
	}
	wantAsked(t, systemUsers)
}

// Rule: the list learns which accounts a delete would remove, the users of a reseller before
// the reseller, with the checks of the delete and without changing anything.
func TestToDelete(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)

	goes, err := service.ToDelete(ctx, boss, LevelAdmin, []string{"hostco"})
	if err != nil || !slices.Equal(usernames(goes), []string{"alice", "bob", "hostco"}) {
		t.Errorf("deleting hostco would remove %v (%v), want its users and then itself", usernames(goes), err)
	}
	if _, err := service.ToDelete(ctx, hostco, LevelReseller, []string{"alice", "carol"}); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("hostco asks about the user of another reseller: %v, want not allowed", err)
	}
	var refused *FieldError
	if _, err := service.ToDelete(ctx, second, LevelAdmin, []string{"boss"}); !errors.As(err, &refused) {
		t.Errorf("second asks about boss, which still has accounts: %v, want a refusal", err)
	}

	for _, username := range []string{"alice", "bob", "hostco"} {
		if account := get(t, store, username); account.NotFinished {
			t.Errorf("asking marked %s not finished", username)
		}
	}
	wantAsked(t, systemUsers)
}

// Rule: one name is typed as it is, several are confirmed with the word delete; a name ticked
// twice is one name.
func TestConfirmationWord(t *testing.T) {
	tests := []struct {
		names []string
		want  string
	}{
		{[]string{"hostco"}, "hostco"},
		{[]string{"hostco", "hostco"}, "hostco"},
		{[]string{"hostco", "webco"}, "delete"},
		{[]string{"example.org", "example.com", "example.org"}, "delete"},
		{[]string{"delete"}, "delete"},
		{nil, "delete"},
	}
	for _, test := range tests {
		if got := ConfirmationWord(test.names); got != test.want {
			t.Errorf("the word for %q is %q, want %q", test.names, got, test.want)
		}
	}
}

// Rule: the users of an account are the users it created, and nobody else.
func TestUsersOf(t *testing.T) {
	ctx := context.Background()
	_, store, _ := newPopulatedService(t)
	for creator, want := range map[string][]string{"hostco": {"alice", "bob"}, "boss": {"dave"}, "second": nil, "alice": nil} {
		users, err := store.UsersOf(ctx, creator)
		if err != nil || !slices.Equal(usernames(users), want) {
			t.Errorf("the users of %s are %v (%v), want %v", creator, usernames(users), err, want)
		}
	}
}
