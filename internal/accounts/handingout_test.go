package accounts

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// handingOutCheck stands in for the usage count's check: it keeps the domains each call would
// give the users and refuses while refusing is set.
type handingOutCheck struct {
	asked      [][]int64
	isRefusing bool
}

var errTooMuch = errors.New("too much")

func (check *handingOutCheck) check(reseller Account, usersLimits []Limits) error {
	var domains []int64
	for _, limits := range usersLimits {
		domains = append(domains, limits.Domains.Value)
	}
	slices.Sort(domains)
	check.asked = append(check.asked, domains)
	if check.isRefusing {
		return errTooMuch
	}
	return nil
}

func (check *handingOutCheck) wantAsked(t *testing.T, what string, want ...[]int64) {
	t.Helper()
	if !slices.EqualFunc(check.asked, want, slices.Equal) {
		t.Errorf("%s asked %v, want %v", what, check.asked, want)
	}
	check.asked = nil
}

// Rule: every change at Reseller level that gives a reseller's users limits is checked with the
// limits all its users would have, inside the lock, and a refused change stores nothing; an admin
// at Reseller level and a reseller package are not checked.
func TestHandingOutIsCheckedOnEveryChangeOfAUsersLimits(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)
	check := &handingOutCheck{}
	service.CallToCheckHandingOut(check.check)
	form := func(domains string) LimitsForm {
		return LimitsForm{Domains: domains, NameServers: string(NameServersNone)}
	}
	if _, err := service.AddPackage(ctx, hostco, KindUser, PackageForm{Name: "Three", Limits: form("3")}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AddPackage(ctx, hostco, KindUser, PackageForm{Name: "Spare", Limits: form("7")}); err != nil {
		t.Fatal(err)
	}

	newUser := NewAccount{Username: "erin", Email: "erin@example.com", Password: "a long and good password 42", PackageName: "Three"}
	if _, err := service.CreateUser(ctx, hostco, newUser); err != nil {
		t.Fatal(err)
	}
	check.wantAsked(t, "a new user", []int64{0, 0, 3})

	if err := service.SetLimits(ctx, hostco, LevelReseller, "alice", form("2")); err != nil {
		t.Fatal(err)
	}
	check.wantAsked(t, "set limits", []int64{0, 2, 3})

	if err := service.GivePackage(ctx, hostco, LevelReseller, "bob", "Three"); err != nil {
		t.Fatal(err)
	}
	check.wantAsked(t, "give a package", []int64{2, 3, 3})

	if err := service.EditPackage(ctx, hostco, KindUser, "Three", form("4")); err != nil {
		t.Fatal(err)
	}
	check.wantAsked(t, "edit a package in use", []int64{2, 4, 4})

	check.isRefusing = true
	wantRefused := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, errTooMuch) {
			t.Errorf("%s answered %v, want the check's refusal", what, err)
		}
	}
	_, err := service.CreateUser(ctx, hostco, NewAccount{Username: "fred", Email: "fred@example.com", Password: "a long and good password 42", PackageName: "Three"})
	wantRefused("a new user", err)
	wantRefused("set limits", service.SetLimits(ctx, hostco, LevelReseller, "alice", form("9")))
	wantRefused("give a package", service.GivePackage(ctx, hostco, LevelReseller, "alice", "Spare"))
	wantRefused("edit a package", service.EditPackage(ctx, hostco, KindUser, "Three", form("9")))
	if exists(t, store, "fred") {
		t.Error("a refused user was created")
	}
	if alice, _, _ := store.Account(ctx, "alice"); alice.Limits.Domains.Value != 2 {
		t.Errorf("after refused changes alice has %d domains, want 2", alice.Limits.Domains.Value)
	}
	if bob, _, _ := store.Account(ctx, "bob"); bob.Limits.Domains.Value != 4 {
		t.Errorf("after a refused package edit bob has %d domains, want 4", bob.Limits.Domains.Value)
	}
	check.asked = nil

	if err := service.SetLimits(ctx, boss, LevelReseller, "dave", form("9")); err != nil {
		t.Fatal(err)
	}
	if err := service.SetLimits(ctx, boss, LevelAdmin, "hostco", form("9")); err != nil {
		t.Fatal(err)
	}
	check.wantAsked(t, "an admin")
}

// Rule: the panel's own suspension changes only an account that does not have the mark yet and
// says whether it changed it; a person's suspension is told to the hook, the panel's is not.
func TestSuspensionsByThePanelAndByAPerson(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)
	var told []string
	service.CallOnSuspensionByPerson(func(_ context.Context, username string, suspended bool) error {
		if suspended {
			told = append(told, "suspended "+username)
		} else {
			told = append(told, "let in "+username)
		}
		return nil
	})

	for _, step := range []struct {
		username      string
		suspended     bool
		isChangedWant bool
	}{
		{"alice", true, true},
		{"alice", true, false},
		{"alice", false, true},
		{"nobody", true, false},
	} {
		isChanged, err := service.SetSuspendedByPanel(ctx, step.username, step.suspended)
		if err != nil {
			t.Fatal(err)
		}
		if isChanged != step.isChangedWant {
			t.Errorf("SetSuspendedByPanel(%s, %v) changed: %v, want %v", step.username, step.suspended, isChanged, step.isChangedWant)
		}
	}
	if told != nil {
		t.Errorf("the panel's suspensions were told as %v", told)
	}

	if err := service.Suspend(ctx, hostco, LevelReseller, []string{"alice", "bob"}); err != nil {
		t.Fatal(err)
	}
	if err := service.SetSuspended(ctx, hostco, LevelReseller, "bob", false); err != nil {
		t.Fatal(err)
	}
	if want := []string{"suspended alice", "suspended bob", "let in bob"}; !slices.Equal(told, want) {
		t.Errorf("a person's suspensions were told as %v, want %v", told, want)
	}
	if alice, _, _ := store.Account(ctx, "alice"); !alice.Suspended {
		t.Error("alice is not suspended")
	}
}
