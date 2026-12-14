package accounts

import (
	"slices"
	"testing"
)

// The accounts the rule tests and the service tests share:
//
//	boss (first admin)
//	├── second (admin)
//	├── hostco (reseller) ── alice, bob (users)
//	└── dave (user, made by boss at Reseller level)
//	second
//	└── webco (reseller) ── carol (user)
var (
	boss   = Account{Username: "boss", Role: RoleAdmin, Creator: "boss"}
	second = Account{Username: "second", Role: RoleAdmin, Creator: "boss"}
	hostco = Account{Username: "hostco", Role: RoleReseller, Creator: "boss"}
	webco  = Account{Username: "webco", Role: RoleReseller, Creator: "second"}
	alice  = Account{Username: "alice", Role: RoleUser, Creator: "hostco"}
	bob    = Account{Username: "bob", Role: RoleUser, Creator: "hostco"}
	carol  = Account{Username: "carol", Role: RoleUser, Creator: "webco"}
	dave   = Account{Username: "dave", Role: RoleUser, Creator: "boss"}
)

var everyAction = []Action{ActionSee, ActionSuspend, ActionDelete, ActionModify, ActionSetPassword, ActionSignInAs, ActionSendMessage}

func TestLevels(t *testing.T) {
	tests := []struct {
		role Role
		want []Level
	}{
		{RoleAdmin, []Level{LevelAdmin, LevelReseller, LevelUser}},
		{RoleReseller, []Level{LevelReseller, LevelUser}},
		{RoleUser, []Level{LevelUser}},
		{Role("owner"), nil},
	}
	for _, test := range tests {
		if got := Levels(test.role); !slices.Equal(got, test.want) {
			t.Errorf("Levels(%s) = %v, want %v", test.role, got, test.want)
		}
	}
	if HasLevel(RoleReseller, LevelAdmin) {
		t.Error("a reseller has Admin level")
	}
	if !HasLevel(RoleReseller, LevelUser) {
		t.Error("a reseller has no User level")
	}
}

func TestMayCreate(t *testing.T) {
	tests := []struct {
		actor Account
		level Level
		role  Role
		want  bool
	}{
		{boss, LevelAdmin, RoleAdmin, true},
		{boss, LevelAdmin, RoleReseller, true},
		{boss, LevelAdmin, RoleUser, false},
		{boss, LevelReseller, RoleUser, true},
		{boss, LevelReseller, RoleReseller, false},
		{boss, LevelUser, RoleUser, false},
		{hostco, LevelAdmin, RoleReseller, false},
		{hostco, LevelAdmin, RoleAdmin, false},
		{hostco, LevelReseller, RoleUser, true},
		{hostco, LevelReseller, RoleReseller, false},
		{hostco, LevelReseller, RoleAdmin, false},
		{alice, LevelReseller, RoleUser, false},
		{alice, LevelUser, RoleUser, false},
	}
	for _, test := range tests {
		if got := MayCreate(test.actor, test.level, test.role); got != test.want {
			t.Errorf("MayCreate(%s at %s level, %s) = %v, want %v", test.actor.Username, test.level, test.role, got, test.want)
		}
	}
}

func TestMay(t *testing.T) {
	all := everyAction
	none := []Action{}
	tests := []struct {
		name    string
		actor   Account
		level   Level
		target  Account
		allowed []Action
	}{
		{"an admin and itself", boss, LevelAdmin, boss, []Action{ActionSee}},
		{"an admin and another admin", boss, LevelAdmin, second, []Action{ActionSee, ActionSuspend, ActionDelete, ActionSetPassword, ActionSendMessage}},
		{"an admin and the admin that made it", second, LevelAdmin, boss, []Action{ActionSee, ActionSuspend, ActionDelete, ActionSetPassword, ActionSendMessage}},
		{"an admin and a reseller it made", boss, LevelAdmin, hostco, all},
		{"an admin and a reseller another admin made", boss, LevelAdmin, webco, all},
		{"an admin and a reseller's user", boss, LevelAdmin, alice, []Action{ActionSee, ActionSuspend, ActionDelete, ActionSetPassword, ActionSignInAs, ActionSendMessage}},
		{"an admin at Reseller level and a user it made", boss, LevelReseller, dave, all},
		{"an admin at Reseller level and a reseller's user", boss, LevelReseller, alice, none},
		{"an admin at Reseller level and a reseller it made", boss, LevelReseller, hostco, none},
		{"an admin at Reseller level and itself", boss, LevelReseller, boss, none},
		{"an admin at User level", boss, LevelUser, dave, none},
		{"a reseller and a user it made", hostco, LevelReseller, alice, all},
		{"a reseller and another reseller's user", hostco, LevelReseller, carol, none},
		{"a reseller and an admin's user", hostco, LevelReseller, dave, none},
		{"a reseller and itself", hostco, LevelReseller, hostco, none},
		{"a reseller and another reseller", hostco, LevelReseller, webco, none},
		{"a reseller and the admin that made it", hostco, LevelReseller, boss, none},
		{"a reseller at Admin level and a user it made", hostco, LevelAdmin, alice, none},
		{"a reseller at User level and a user it made", hostco, LevelUser, alice, none},
		{"a user and itself", alice, LevelUser, alice, none},
		{"a user and another user", alice, LevelUser, bob, none},
		{"a user at Reseller level and another user", alice, LevelReseller, bob, none},
		{"a user at Admin level and its reseller", alice, LevelAdmin, hostco, none},
	}
	for _, test := range tests {
		for _, action := range everyAction {
			want := slices.Contains(test.allowed, action)
			if got := May(test.actor, test.level, action, test.target); got != want {
				t.Errorf("%s: %s = %v, want %v", test.name, action, got, want)
			}
		}
	}
}

func TestKeptOut(t *testing.T) {
	suspended := func(account Account) Account {
		account.Suspended = true
		return account
	}
	tests := []struct {
		name    string
		account Account
		creator Account
		want    bool
	}{
		{"nobody is suspended", alice, hostco, false},
		{"a suspended user", suspended(alice), hostco, true},
		{"a user made by a suspended reseller", alice, suspended(hostco), true},
		{"a user suspended on its own after its reseller is unsuspended", suspended(alice), hostco, true},
		{"a user made by a suspended admin", dave, suspended(boss), true},
		{"a reseller made by a suspended admin", hostco, suspended(boss), false},
		{"a suspended reseller", suspended(hostco), boss, true},
		{"an admin made by a suspended admin", second, suspended(boss), false},
		{"a suspended admin", suspended(second), boss, true},
		{"the first admin, its own creator", boss, boss, false},
		{"the first admin, suspended", suspended(boss), suspended(boss), true},
	}
	for _, test := range tests {
		if got := KeptOut(test.account, test.creator); got != test.want {
			t.Errorf("%s: KeptOut = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestHasActiveAdmin(t *testing.T) {
	suspendedBoss := boss
	suspendedBoss.Suspended = true
	unfinishedSecond := second
	unfinishedSecond.NotFinished = true
	tests := []struct {
		name     string
		accounts []Account
		want     bool
	}{
		{"no accounts", nil, false},
		{"one admin", []Account{boss}, true},
		{"the last admin that is not suspended, now suspended", []Account{suspendedBoss}, false},
		{"one admin suspended, one not", []Account{suspendedBoss, second}, true},
		{"the only other admin is not finished", []Account{suspendedBoss, unfinishedSecond}, false},
		{"resellers and users are no admins", []Account{suspendedBoss, hostco, alice}, false},
	}
	for _, test := range tests {
		if got := HasActiveAdmin(test.accounts); got != test.want {
			t.Errorf("%s: HasActiveAdmin = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestPackageRules(t *testing.T) {
	kinds := []struct {
		role Role
		want PackageKind
	}{
		{RoleAdmin, ""},
		{RoleReseller, KindReseller},
		{RoleUser, KindUser},
	}
	for _, test := range kinds {
		if got := PackageKindFor(test.role); got != test.want {
			t.Errorf("PackageKindFor(%s) = %q, want %q", test.role, got, test.want)
		}
	}

	owners := []struct {
		role Role
		kind PackageKind
		want bool
	}{
		{RoleAdmin, KindReseller, true},
		{RoleAdmin, KindUser, true},
		{RoleReseller, KindReseller, false},
		{RoleReseller, KindUser, true},
		{RoleUser, KindReseller, false},
		{RoleUser, KindUser, false},
		{RoleAdmin, PackageKind("admin"), false},
	}
	for _, test := range owners {
		if got := MayOwnPackages(test.role, test.kind); got != test.want {
			t.Errorf("MayOwnPackages(%s, %s) = %v, want %v", test.role, test.kind, got, test.want)
		}
	}
}
