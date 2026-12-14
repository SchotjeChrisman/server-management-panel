package firewall

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

var ctx = context.Background()

const panelPort = 2222

// standIn stands in for the root service: it keeps every firewall written, answers with failWrite
// when set, reports sshPorts, and hands out the FTP failures queued in ftp.
type standIn struct {
	lock      sync.Mutex
	written   []rootapi.FirewallFields
	failWrite error
	sshPorts  []int
	failSSH   error
	ftp       []rootapi.FTPSignInFailure
	sinces    []int64
}

func (fake *standIn) WriteFirewall(_ context.Context, fields rootapi.FirewallFields) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	if fake.failWrite != nil {
		return []string{"ruleset.nft:20:1-5: Error: syntax error"}, fake.failWrite
	}
	fake.written = append(fake.written, fields)
	return nil, nil
}

func (fake *standIn) ReadFTPSignInFailures(_ context.Context, fields rootapi.FTPSignInFailuresFields) (rootapi.FTPSignInFailures, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.sinces = append(fake.sinces, fields.Since)
	var read rootapi.FTPSignInFailures
	for _, failure := range fake.ftp {
		if failure.MomentUnix <= fields.Since {
			continue
		}
		if len(read.Failures) == 2 {
			read.HasMore = true
			break
		}
		read.Failures = append(read.Failures, failure)
	}
	return read, nil
}

func (fake *standIn) ReadSSH(context.Context) (rootapi.SSHServer, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return rootapi.SSHServer{Ports: fake.sshPorts}, fake.failSSH
}

func (fake *standIn) last() rootapi.FirewallFields {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	if len(fake.written) == 0 {
		return rootapi.FirewallFields{}
	}
	return fake.written[len(fake.written)-1]
}

func (fake *standIn) writes() int {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return len(fake.written)
}

// clock is a clock a test moves on.
type clock struct {
	lock   sync.Mutex
	moment time.Time
}

func (clock *clock) now() time.Time {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	return clock.moment
}

func (clock *clock) passes(length time.Duration) {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	clock.moment = clock.moment.Add(length)
}

// watched keeps the phrases of the jobs the panel started by itself.
type watched struct {
	lock    sync.Mutex
	phrases []string
}

func (watched *watched) watch(what string) steps.Watcher {
	watched.lock.Lock()
	defer watched.lock.Unlock()
	watched.phrases = append(watched.phrases, what)
	return nil
}

// serverNames are the names of the server's accounts, FTP accounts and mailboxes in the tests.
var serverNames = []string{"chris", "example", "web@example.com", "info@example.com"}

// The address the requests of the tests come from, and the one the server carries.
var (
	requester     = netip.MustParseAddr("198.51.100.7")
	serverAddress = netip.MustParseAddr("203.0.113.10")
	serverIPv6    = netip.MustParseAddr("2001:db8:aa::10")
)

type fixture struct {
	service   *Service
	root      *standIn
	clock     *clock
	settings  *settings.Store
	forgotten []netip.Addr
	watched   *watched
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := accounts.NewStore(ctx, database); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, settings.Schema, Schema, MonitoringSchema); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	fixture := &fixture{
		root: &standIn{sshPorts: []int{22}}, clock: &clock{moment: time.Date(2026, 12, 13, 9, 0, 0, 0, time.Local)},
		settings: settingsStore, watched: &watched{},
	}
	serverAddresses := func(context.Context) ([]netip.Addr, error) { return []netip.Addr{serverAddress, serverIPv6}, nil }
	forget := func(address netip.Addr) { fixture.forgotten = append(fixture.forgotten, address) }
	isServerName := func(_ context.Context, name string) (bool, error) { return slices.Contains(serverNames, name), nil }
	fixture.service = New(database, fixture.root, settingsStore, panelPort, serverAddresses, forget, isServerName, fixture.clock.now)
	fixture.service.lockWait = 50 * time.Millisecond
	return fixture
}

func (fixture *fixture) turnOn(t *testing.T) {
	t.Helper()
	if err := fixture.service.Switch(ctx, true, false, nil); err != nil {
		t.Fatal(err)
	}
}

func (fixture *fixture) overview(t *testing.T) Overview {
	t.Helper()
	overview, err := fixture.service.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return overview
}

func (fixture *fixture) blockedAddresses(t *testing.T) []string {
	t.Helper()
	var addresses []string
	for _, block := range fixture.overview(t).Blocks {
		addresses = append(addresses, block.Address)
	}
	return addresses
}

func portsOfRules(rules []Rule) []string {
	var ports []string
	for _, rule := range rules {
		ports = append(ports, rule.Ports)
	}
	return ports
}

func wantFieldError(t *testing.T, err error, field string) *accounts.FieldError {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != field {
		t.Fatalf("got %v, want a refusal at field %q", err, field)
	}
	return fieldError
}

// Rule: the schema step adds the five rows the earlier milestones' services need, and the
// firewall is off after it; 028 lists the rows by their lowest port.
func TestTheSeededRulesAndTheFirewallOff(t *testing.T) {
	fixture := newFixture(t)
	overview := fixture.overview(t)
	if overview.IsOn {
		t.Error("the firewall is on after the schema step")
	}
	want := []string{"21, 49152-65534", "22", "25, 587, 143, 993, 110, 995", "53", "80, 443"}
	if got := portsOfRules(overview.Rules); !reflect.DeepEqual(got, want) {
		t.Errorf("the rules are %q, want %q", got, want)
	}
	if overview.Rules[3].Protocol != carerules.ProtocolBoth || overview.Rules[3].Note != "DNS" {
		t.Errorf("the DNS rule is %+v", overview.Rules[3])
	}
}

// Rule: the description sends the rules and the blocks only while the firewall is on, with the
// panel's port, and a block with the seconds it has left.
func TestTheDescription(t *testing.T) {
	fixture := newFixture(t)
	if err := fixture.service.BringInStep(ctx, nil); err != nil {
		t.Fatal(err)
	}
	off := fixture.root.last()
	if off.Enabled || off.PanelPort != panelPort || len(off.Rules) != 0 || len(off.Blocked) != 0 {
		t.Errorf("the firewall off is described as %+v", off)
	}
	fixture.turnOn(t)
	if err := fixture.service.BlockByHand(ctx, "chris", "192.0.2.150", 3600, requester, nil); err != nil {
		t.Fatal(err)
	}
	fixture.clock.passes(100 * time.Second)
	if err := fixture.service.BringInStep(ctx, nil); err != nil {
		t.Fatal(err)
	}
	on := fixture.root.last()
	if !on.Enabled || len(on.Rules) != 5 || on.Rules[0] != (rootapi.FirewallRule{Ports: "21, 49152-65534", Protocol: "tcp"}) {
		t.Errorf("the firewall on is described as %+v", on)
	}
	if want := []rootapi.BlockedAddress{{Address: "192.0.2.150", Seconds: 3500}}; !reflect.DeepEqual(on.Blocked, want) {
		t.Errorf("the blocks are %+v, want %+v", on.Blocked, want)
	}
}

// Rule: adding a rule is refused when a field breaks its rule, when it is there already and at
// the cap; a rule the root service does not take is not stored, nor is a deleted rule removed.
func TestAddAndDeleteRules(t *testing.T) {
	fixture := newFixture(t)
	for _, typed := range []struct {
		rule  TypedRule
		field string
	}{
		{TypedRule{Ports: "80;drop", Protocol: "tcp"}, FieldPorts},
		{TypedRule{Ports: "8080", Protocol: "icmp"}, FieldProtocol},
		{TypedRule{Ports: "8080", Protocol: "tcp", Source: "10.0.0.1/8"}, FieldSource},
		{TypedRule{Ports: "8080", Protocol: "tcp", Note: "a\nb"}, FieldNote},
		{TypedRule{Ports: "80,443", Protocol: "tcp"}, ""},
	} {
		wantFieldError(t, fixture.service.AddRule(ctx, typed.rule, nil), typed.field)
	}

	added := TypedRule{Ports: "8080,9000-9010", Protocol: "udp", Source: "10.0.0.1", Note: "Reporting"}
	fixture.root.failWrite = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	var failed *steps.FailedError
	if err := fixture.service.AddRule(ctx, added, nil); !errors.As(err, &failed) {
		t.Fatalf("a rule the firewall did not take: %v, want a *steps.FailedError", err)
	}
	if got := len(fixture.overview(t).Rules); got != 5 {
		t.Fatalf("after a rule the firewall did not take there are %d rules", got)
	}
	fixture.root.failWrite = nil
	if err := fixture.service.AddRule(ctx, added, nil); err != nil {
		t.Fatal(err)
	}
	rules := fixture.overview(t).Rules
	stored := rules[len(rules)-1]
	if stored.Ports != "8080, 9000-9010" || stored.Source != "10.0.0.1/32" || stored.Note != "Reporting" {
		t.Errorf("the rule is stored as %+v", stored)
	}

	number := fmt.Sprint(stored.Number)
	if err := fixture.service.DeleteRules(ctx, []string{number, "999"}, false, nil); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a delete that names a rule that does not exist: %v", err)
	}
	fixture.root.failWrite = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	if err := fixture.service.DeleteRules(ctx, []string{number}, false, nil); !errors.As(err, &failed) {
		t.Fatalf("a delete the firewall did not take: %v", err)
	}
	if got := len(fixture.overview(t).Rules); got != 6 {
		t.Fatalf("after a delete the firewall did not take there are %d rules", got)
	}
	fixture.root.failWrite = nil
	if err := fixture.service.DeleteRules(ctx, []string{number}, false, nil); err != nil {
		t.Fatal(err)
	}
	if got := len(fixture.overview(t).Rules); got != 5 {
		t.Errorf("after the delete there are %d rules", got)
	}
}

func TestTheRulesHaveACap(t *testing.T) {
	fixture := newFixture(t)
	for port := range carerules.MaxFirewallRules - 5 {
		if err := fixture.service.AddRule(ctx, TypedRule{Ports: fmt.Sprint(1000 + port), Protocol: "tcp"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	err := fixture.service.AddRule(ctx, TypedRule{Ports: "5000", Protocol: "tcp"}, nil)
	if wantFieldError(t, err, "").Message != carerules.ErrTooManyRules.Error() {
		t.Errorf("rule 101: %v", err)
	}
}

// Rule: turning the firewall on is refused while an SSH port is in no rule without a source,
// unless the tick is given; turning it off ends the blocks.
func TestTheSwitch(t *testing.T) {
	fixture := newFixture(t)
	fixture.root.sshPorts = []int{22, 2200}
	err := fixture.service.Switch(ctx, true, false, nil)
	if message := wantFieldError(t, err, FieldSSHClosed).Message; !strings.Contains(message, "port 2200,") {
		t.Errorf("the refusal names the wrong ports: %s", message)
	}
	if fixture.overview(t).IsOn || fixture.root.writes() != 0 {
		t.Fatal("a refused switch turned the firewall on")
	}
	// A rule with a source, or for UDP only, does not open SSH to all.
	for _, rule := range []TypedRule{{Ports: "2200", Protocol: "tcp", Source: "198.51.100.0/24"}, {Ports: "2000-2300", Protocol: "udp"}} {
		if err := fixture.service.AddRule(ctx, rule, nil); err != nil {
			t.Fatal(err)
		}
	}
	wantFieldError(t, fixture.service.Switch(ctx, true, false, nil), FieldSSHClosed)
	if err := fixture.service.Switch(ctx, true, true, nil); err != nil {
		t.Fatalf("the switch with the tick: %v", err)
	}
	if !fixture.overview(t).IsOn || !fixture.root.last().Enabled {
		t.Fatal("the switch with the tick did not turn the firewall on")
	}

	if err := fixture.service.BlockByHand(ctx, "chris", "192.0.2.150", 3600, requester, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Switch(ctx, false, false, nil); err != nil {
		t.Fatal(err)
	}
	if fixture.overview(t).IsOn || fixture.root.last().Enabled {
		t.Fatal("the firewall is still on")
	}
	if fixture.service.Switch(ctx, true, false, nil) == nil || len(fixture.blockedAddresses(t)) != 0 {
		t.Error("the block outlived the firewall that was turned off")
	}

	if err := fixture.service.AddRule(ctx, TypedRule{Ports: "2000-2300", Protocol: "both"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Switch(ctx, true, false, nil); err != nil {
		t.Errorf("the switch with both SSH ports open: %v", err)
	}
}

// Rule: while the firewall is on, a delete that leaves an SSH port in no rule without a source
// is refused as the switch is, unless the same tick is given; while it is off, it is not.
func TestADeleteThatClosesSSHWhileOnNeedsTheTick(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	writes := fixture.root.writes()
	wantFieldError(t, fixture.service.DeleteRules(ctx, []string{"1"}, false, nil), FieldSSHClosed)
	if len(fixture.overview(t).Rules) != 5 || fixture.root.writes() != writes {
		t.Fatal("a refused delete changed the firewall")
	}
	if err := fixture.service.DeleteRules(ctx, []string{"1"}, true, nil); err != nil {
		t.Fatalf("the delete with the tick: %v", err)
	}

	fixture = newFixture(t)
	if err := fixture.service.DeleteRules(ctx, []string{"1"}, false, nil); err != nil {
		t.Errorf("the delete while the firewall is off: %v", err)
	}
}

func TestTheSwitchWithoutAnSSHServer(t *testing.T) {
	fixture := newFixture(t)
	fixture.root.failSSH = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	if err := fixture.service.DeleteRules(ctx, []string{"1"}, false, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Switch(ctx, true, false, nil); err != nil {
		t.Errorf("turning on without an SSH server: %v", err)
	}
}

// Rule: a block by hand is refused for a bad address or length, the requester's own address or
// /64, the server's, one blocked already, and while the firewall is off.
func TestBlocksByHand(t *testing.T) {
	fixture := newFixture(t)
	wantFieldError(t, fixture.service.BlockByHand(ctx, "chris", "192.0.2.150", 3600, requester, nil), "")
	fixture.turnOn(t)
	for _, refused := range []struct {
		address string
		seconds int
		field   string
	}{
		{"192.0.2.150%eth0", 3600, FieldAddress},
		{"127.0.0.1", 3600, FieldAddress},
		{"192.0.2.150", 60, FieldSeconds},
		{requester.String(), 3600, FieldAddress},
		{serverAddress.String(), 3600, FieldAddress},
		{"::ffff:" + serverAddress.String(), 3600, FieldAddress},
		{"2001:db8:aa::99", 3600, FieldAddress},
	} {
		wantFieldError(t, fixture.service.BlockByHand(ctx, "chris", refused.address, refused.seconds, requester, nil), refused.field)
	}
	ipv6Requester := netip.MustParseAddr("2001:db8:1:2::abcd")
	wantFieldError(t, fixture.service.BlockByHand(ctx, "chris", "2001:db8:1:2::1", 3600, ipv6Requester, nil), FieldAddress)

	if err := fixture.service.BlockByHand(ctx, "chris", "2001:db8:5:6::1", 86400, requester, nil); err != nil {
		t.Fatal(err)
	}
	wantFieldError(t, fixture.service.BlockByHand(ctx, "chris", "2001:db8:5:6::ffff", 3600, requester, nil), FieldAddress)
	block := fixture.overview(t).Blocks[0]
	if block.Address != "2001:db8:5:6::" || block.Kind != KindHand || block.By != "chris" || !block.Until.Equal(fixture.clock.now().Add(24*time.Hour)) {
		t.Errorf("the block is %+v", block)
	}
}

// Rule: a block the root service does not take is not stored.
func TestABlockTheFirewallDoesNotTakeIsNotStored(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	fixture.root.failWrite = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	if err := fixture.service.BlockByHand(ctx, "chris", "192.0.2.150", 3600, requester, nil); err == nil {
		t.Fatal("the block was taken")
	}
	if got := fixture.blockedAddresses(t); len(got) != 0 {
		t.Errorf("the blocks are %q", got)
	}
}

// Rule: N failed FTP sign-ins within the 600 seconds block the address for an hour; fewer, or
// N spread wider, do not. The look reads on from the newest failure it knows.
func TestFTPFailuresBlock(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	limit := fixture.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	now := fixture.clock.now().Unix()
	for count := range limit {
		// Inside the window: one address; spread over twice the window: another.
		fixture.root.ftp = append(fixture.root.ftp,
			rootapi.FTPSignInFailure{MomentUnix: now - int64(count), Address: "192.0.2.61"},
			rootapi.FTPSignInFailure{MomentUnix: now - 1200 + int64(count)*120, Address: "192.0.2.62"},
		)
	}
	slices.SortFunc(fixture.root.ftp, func(a, b rootapi.FTPSignInFailure) int { return cmp.Compare(a.MomentUnix, b.MomentUnix) })
	if err := fixture.service.Look(ctx, fixture.watched.watch); err != nil {
		t.Fatal(err)
	}
	if got := fixture.blockedAddresses(t); !reflect.DeepEqual(got, []string{"192.0.2.61"}) {
		t.Fatalf("the blocks are %q", got)
	}
	block := fixture.overview(t).Blocks[0]
	if block.Kind != KindFTP || !block.Until.Equal(fixture.clock.now().Add(time.Hour)) || block.FailuresToday != limit {
		t.Errorf("the block is %+v", block)
	}
	if want := []string{"Block 192.0.2.61"}; !reflect.DeepEqual(fixture.watched.phrases, want) {
		t.Errorf("the panel's jobs are %q, want %q", fixture.watched.phrases, want)
	}
	// The next look asks from the newest failure on and finds nothing new.
	fixture.root.sinces = nil
	if err := fixture.service.Look(ctx, fixture.watched.watch); err != nil {
		t.Fatal(err)
	}
	if want := []int64{now}; !reflect.DeepEqual(fixture.root.sinces, want) {
		t.Errorf("the next look asked from %v, want %v", fixture.root.sinces, want)
	}
}

// Rule: no block is made after failed sign-ins while the firewall is off; the failures are
// stored all the same.
func TestNoBlockWhileTheFirewallIsOff(t *testing.T) {
	fixture := newFixture(t)
	limit := fixture.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	for count := range limit {
		fixture.root.ftp = append(fixture.root.ftp, rootapi.FTPSignInFailure{MomentUnix: fixture.clock.now().Unix() - int64(limit-count), Address: "192.0.2.61"})
	}
	if err := fixture.service.Look(ctx, fixture.watched.watch); err != nil {
		t.Fatal(err)
	}
	until := fixture.clock.now().Add(time.Hour)
	if err := fixture.service.NotePanelFailure(ctx, netip.MustParseAddr("192.0.2.70"), "chris", fixture.clock.now(), until, fixture.watched.watch); err != nil {
		t.Fatal(err)
	}
	if fixture.root.writes() != 0 || len(fixture.watched.phrases) != 0 {
		t.Error("a block was written while the firewall is off")
	}
	count, err := fixture.service.countFailures(ctx, KindFTP, netip.MustParseAddr("192.0.2.61"), time.Time{})
	if err != nil || count != limit {
		t.Errorf("%d failures are stored (%v), want %d", count, err, limit)
	}
}

// Rule: N failures from N addresses of one /64 block that /64.
func TestFailuresFromOneIPv6NetworkBlockIt(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	limit := fixture.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	for count := range limit {
		fixture.root.ftp = append(fixture.root.ftp, rootapi.FTPSignInFailure{
			MomentUnix: fixture.clock.now().Unix() - int64(limit-count), Address: fmt.Sprintf("2001:db8:7:8::%x", count+1),
		})
	}
	if err := fixture.service.Look(ctx, fixture.watched.watch); err != nil {
		t.Fatal(err)
	}
	if got := fixture.blockedAddresses(t); !reflect.DeepEqual(got, []string{"2001:db8:7:8::"}) {
		t.Errorf("the blocks are %q", got)
	}
	if want := []string{"Block 2001:db8:7:8::/64"}; !reflect.DeepEqual(fixture.watched.phrases, want) {
		t.Errorf("the panel's jobs are %q, want %q", fixture.watched.phrases, want)
	}
}

// Rule: when the sign-in brake refuses an address, the firewall blocks it until the same moment;
// each failure is stored for the reason; unblocking a panel block has the brake forget it.
func TestPanelFailuresBlockAndUnblockingForgets(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	address := netip.MustParseAddr("192.0.2.80")
	for range 2 {
		if err := fixture.service.NotePanelFailure(ctx, address, "chris", fixture.clock.now(), time.Time{}, fixture.watched.watch); err != nil {
			t.Fatal(err)
		}
	}
	if len(fixture.blockedAddresses(t)) != 0 {
		t.Fatal("a failure the brake did not refuse made a block")
	}
	until := fixture.clock.now().Add(time.Hour)
	if err := fixture.service.NotePanelFailure(ctx, address, "chris", fixture.clock.now(), until, fixture.watched.watch); err != nil {
		t.Fatal(err)
	}
	blocks := fixture.overview(t).Blocks
	if len(blocks) != 1 || blocks[0].Kind != KindPanel || !blocks[0].Until.Equal(until) || blocks[0].FailuresToday != 3 {
		t.Fatalf("the blocks are %+v", blocks)
	}
	if err := fixture.service.Unblock(ctx, []string{"192.0.2.81"}, nil); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("unblocking an address that is not blocked: %v", err)
	}
	if err := fixture.service.Unblock(ctx, []string{"192.0.2.80"}, nil); err != nil {
		t.Fatal(err)
	}
	if len(fixture.blockedAddresses(t)) != 0 || len(fixture.root.last().Blocked) != 0 {
		t.Error("the block is still there")
	}
	if !reflect.DeepEqual(fixture.forgotten, []netip.Addr{address}) {
		t.Errorf("the brake forgot %v", fixture.forgotten)
	}
}

// Rule: failed sign-ins never block an address the server carries, one in its /64, or a
// loopback address; the failures are stored all the same.
func TestFailuresNeverBlockTheServersOwnAddresses(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	until := fixture.clock.now().Add(time.Hour)
	for _, address := range []string{serverAddress.String(), "::ffff:" + serverAddress.String(), "2001:db8:aa::99", "127.0.0.1", "::1"} {
		if err := fixture.service.NotePanelFailure(ctx, netip.MustParseAddr(address), "chris", fixture.clock.now(), until, fixture.watched.watch); err != nil {
			t.Fatal(err)
		}
	}
	if got := fixture.blockedAddresses(t); len(got) != 0 {
		t.Errorf("the blocks are %q", got)
	}
	count, err := fixture.service.countFailures(ctx, KindPanel, serverAddress, time.Time{})
	if err != nil || count != 2 {
		t.Errorf("%d failures from the server's address are stored (%v), want 2", count, err)
	}
}

// Rule: at the cap a new block takes the place of the automatic one that runs out soonest; with
// 1000 blocks by hand the next block by hand is refused and no automatic one is made.
func TestTheCapOfBlocks(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	now := fixture.clock.now()
	fillBlocks(t, fixture, func(number int) (Kind, time.Time) {
		if number < 2 {
			// The first two are automatic; the second runs out sooner.
			return KindFTP, now.Add(time.Duration(50-number*10) * time.Minute)
		}
		return KindHand, now.Add(time.Duration(number) * time.Hour)
	})
	if err := fixture.service.BlockByHand(ctx, "chris", "192.0.2.150", 3600, requester, nil); err != nil {
		t.Fatal(err)
	}
	blocked := fixture.blockedAddresses(t)
	if len(blocked) != carerules.MaxBlockedAddresses || slices.Contains(blocked, fillAddress(1)) || !slices.Contains(blocked, fillAddress(0)) || !slices.Contains(blocked, "192.0.2.150") {
		t.Fatalf("after a block at the cap %d are blocked; 10.0.0.1 there: %v", len(blocked), slices.Contains(blocked, fillAddress(1)))
	}
	if err := fixture.service.NotePanelFailure(ctx, netip.MustParseAddr("192.0.2.151"), "chris", now, now.Add(time.Hour), fixture.watched.watch); err != nil {
		t.Fatal(err)
	}
	if blocked := fixture.blockedAddresses(t); slices.Contains(blocked, fillAddress(0)) || !slices.Contains(blocked, "192.0.2.151") {
		t.Fatal("the automatic block did not take the place of the last automatic one")
	}

	// Now all are by hand but one; make that one by hand too.
	if err := fixture.service.Unblock(ctx, []string{"192.0.2.151"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.BlockByHand(ctx, "chris", "192.0.2.152", 3600, requester, nil); err != nil {
		t.Fatal(err)
	}
	err := fixture.service.BlockByHand(ctx, "chris", "192.0.2.153", 3600, requester, nil)
	if wantFieldError(t, err, "").Message != carerules.ErrTooManyBlocks.Error() {
		t.Errorf("block 1001 by hand: %v", err)
	}
	writes := fixture.root.writes()
	if err := fixture.service.NotePanelFailure(ctx, netip.MustParseAddr("192.0.2.154"), "chris", now, now.Add(time.Hour), fixture.watched.watch); err != nil {
		t.Fatal(err)
	}
	if fixture.root.writes() != writes || slices.Contains(fixture.blockedAddresses(t), "192.0.2.154") {
		t.Error("an automatic block was made among 1000 blocks by hand")
	}
}

// fillBlocks stores the firewall full of blocks of the kind and moment given for each number.
func fillBlocks(t *testing.T, fixture *fixture, blockOf func(number int) (Kind, time.Time)) {
	t.Helper()
	transaction, err := fixture.service.database.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer transaction.Rollback()
	for number := range carerules.MaxBlockedAddresses {
		kind, until := blockOf(number)
		const statement = "INSERT INTO blocked_addresses (address, kind, blocked_by, until) VALUES (?, ?, '', ?)"
		if _, err := transaction.Exec(statement, fillAddress(number), string(kind), until.Unix()); err != nil {
			t.Fatal(err)
		}
	}
	if err := transaction.Commit(); err != nil {
		t.Fatal(err)
	}
}

func fillAddress(number int) string {
	return fmt.Sprintf("10.0.%d.%d", number/256, number%256)
}

// Rule: the 100001st failed sign-in makes the oldest row go.
func TestTheOldestFailureGoesPastTheCap(t *testing.T) {
	fixture := newFixture(t)
	const fill = `WITH RECURSIVE moments (moment) AS (SELECT 1 UNION ALL SELECT moment + 1 FROM moments WHERE moment < ?)
		INSERT INTO sign_in_failures (service, address, moment, name, tries) SELECT 'ftp', '192.0.2.1', moment, '', 1 FROM moments`
	if _, err := fixture.service.database.Exec(fill, carerules.MaxSignInFailures); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.NotePanelFailure(ctx, netip.MustParseAddr("192.0.2.2"), "chris", fixture.clock.now(), time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	var count, oldest int64
	if err := fixture.service.database.QueryRow("SELECT count(*), min(moment) FROM sign_in_failures").Scan(&count, &oldest); err != nil {
		t.Fatal(err)
	}
	if count != carerules.MaxSignInFailures || oldest != 2 {
		t.Errorf("%d rows are kept, the oldest at %d; want %d from 2", count, oldest, carerules.MaxSignInFailures)
	}
}

// Rule: failed sign-ins older than 30 days go when the count of usage asks.
func TestOldFailuresGo(t *testing.T) {
	fixture := newFixture(t)
	oldestKept := fixture.clock.now().AddDate(0, 0, -carerules.SignInFailuresKeptDays)
	const statement = "INSERT INTO sign_in_failures (service, address, moment, name, tries) VALUES ('ftp', '192.0.2.1', ?, '', 1), ('panel', '192.0.2.2', ?, '', 1)"
	if _, err := fixture.service.database.Exec(statement, oldestKept.Unix()-1, oldestKept.Unix()); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.RemoveOldFailures(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	var kept string
	if err := fixture.service.database.QueryRow("SELECT count(*), max(address) FROM sign_in_failures").Scan(&count, &kept); err != nil {
		t.Fatal(err)
	}
	if count != 1 || kept != "192.0.2.2" {
		t.Errorf("%d rows are kept, the newest from %s; want the one of 192.0.2.2", count, kept)
	}
}

// Rule: rows past their moment go with the look, and a block's address may be blocked again.
func TestBlocksThatRanOutGo(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	if err := fixture.service.BlockByHand(ctx, "chris", "192.0.2.150", 3600, requester, nil); err != nil {
		t.Fatal(err)
	}
	fixture.clock.passes(time.Hour)
	if len(fixture.blockedAddresses(t)) != 0 {
		t.Fatal("a block that ran out is shown")
	}
	if err := fixture.service.Look(ctx, fixture.watched.watch); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := fixture.service.database.QueryRow("SELECT count(*) FROM blocked_addresses").Scan(&rows); err != nil || rows != 0 {
		t.Errorf("%d rows are left (%v)", rows, err)
	}
	if err := fixture.service.BlockByHand(ctx, "chris", "192.0.2.150", 3600, requester, nil); err != nil {
		t.Errorf("blocking again after the block ran out: %v", err)
	}
}

// Rule: a write the root service answers unreachable marks the firewall as not installed, and
// one that works marks it installed again.
func TestNotInstalled(t *testing.T) {
	fixture := newFixture(t)
	if !fixture.overview(t).IsInstalled {
		t.Fatal("the firewall is taken as not installed before the first write")
	}
	fixture.root.failWrite = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	if err := fixture.service.BringInStep(ctx, nil); err == nil {
		t.Fatal("the write worked")
	}
	if fixture.overview(t).IsInstalled {
		t.Fatal("the firewall is taken as installed after an unreachable answer")
	}
	fixture.root.failWrite = nil
	if err := fixture.service.BringInStep(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if !fixture.overview(t).IsInstalled {
		t.Error("the firewall is taken as not installed after a write that worked")
	}
}

// Rule: a change an admin makes waits for the lock as long as the wait allows, then answers busy.
func TestAChangeWaitsForTheLock(t *testing.T) {
	fixture := newFixture(t)
	fixture.service.running <- struct{}{}
	err := fixture.service.AddRule(ctx, TypedRule{Ports: "8080", Protocol: "tcp"}, nil)
	<-fixture.service.running
	if !errors.Is(err, sites.ErrBusy) {
		t.Errorf("a change while the lock is held: %v, want sites.ErrBusy", err)
	}
}

func TestTheSwitchExemptsThePanelPortFromTheSSHCheck(t *testing.T) {
	fixture := newFixture(t)
	fixture.root.sshPorts = []int{22, panelPort}
	if err := fixture.service.Switch(ctx, true, false, nil); err != nil {
		t.Errorf("the panel's own port is held open by the panel, but the switch refused: %v", err)
	}
}
