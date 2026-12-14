package usage

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

const megabyte = 1 << 20

// limitsOf are unlimited limits but for bandwidth and disk space, in megabytes; 0 is unlimited.
func limitsOf(bandwidthMB, diskMB int64) accounts.Limits {
	limits := accounts.UnlimitedLimits()
	if bandwidthMB > 0 {
		limits.BandwidthMB = accounts.Limit{Value: bandwidthMB}
	}
	if diskMB > 0 {
		limits.DiskSpaceMB = accounts.Limit{Value: diskMB}
	}
	return limits
}

// countDayAt counts with the clock at 00:10 after the day, the logs of the day holding bytes
// for each domain.
func (fixture *fixture) countDayAt(day time.Time, bytesOf map[string]int64) {
	fixture.t.Helper()
	var entries []rootapi.BandwidthEntry
	for domain, bytes := range bytesOf {
		entries = append(entries, entry(rootapi.SourceWeb, "", domain, bytes))
	}
	fixture.root.lock.Lock()
	fixture.root.days[dayKey(day)] = entries
	fixture.root.lock.Unlock()
	fixture.clock.set(day.AddDate(0, 0, 1).Add(countTime))
	if _, err := fixture.count(); err != nil {
		fixture.t.Fatalf("the count of %s: %v", dayKey(day), err)
	}
}

func (fixture *fixture) isSuspended(username string) bool {
	fixture.t.Helper()
	account, found, err := fixture.service.accounts.Account(ctx, username)
	if err != nil || !found {
		fixture.t.Fatalf("there is no account %s: %v", username, err)
	}
	return account.Suspended
}

func (fixture *fixture) suspensions() []string {
	fixture.t.Helper()
	return fixture.rows("SELECT username || ' ' || month || ' ' || lifted FROM bandwidth_suspensions ORDER BY username")
}

func (fixture *fixture) wantSent(what string, messages, mails []string) {
	fixture.t.Helper()
	gotMessages, gotMails := fixture.told.sent()
	want(fixture.t, what+": messages", gotMessages, messages)
	want(fixture.t, what+": mails", gotMails, mails)
}

func (fixture *fixture) markedFirstCount() {
	fixture.exec("INSERT INTO usage_days (day, logs_read, counted) VALUES ('2026-12-09', 1, 1)")
}

// A user over its bandwidth limit is suspended once, with the message to it and its creator and
// the mail to it, stays suspended that month, and is let in by the first count of the next.
// Who goes over on a month's last day is not suspended, and a catch-up over the turn of a month
// applies the new month.
func TestAUserOverItsBandwidthLimitIsSuspendedUntilNextMonth(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.markedFirstCount()
	fixture.setLimits("alice", limitsOf(1, 0))
	fixture.setLimits("bob", limitsOf(1, 0))

	fixture.countDayAt(day(2026, 12, 10), map[string]int64{"alice.example": 2 * megabyte})
	want(t, "alice suspended", fixture.isSuspended("alice"), true)
	want(t, "the row", fixture.suspensions(), []string{"alice 2026-12 0"})
	want(t, "the list's label", fixture.figures().IsSuspendedForBandwidth("alice"), true)
	text := "The account alice used 2 MB of 1 MB of bandwidth this month."
	fixture.wantSent("at the limit",
		[]string{"alice: Your bandwidth limit is reached: " + text, "hostco: The bandwidth limit of alice is reached: " + text},
		[]string{"alice@example.com: Your bandwidth limit is reached: " + text})
	if entries := fixture.entries.all(); !strings.Contains(entries[0], "Suspended alice until next month: 2 MB of 1 MB of bandwidth.") {
		t.Errorf("the entry is %q", entries[0])
	}

	fixture.countDayAt(day(2026, 12, 11), map[string]int64{"alice.example": megabyte})
	want(t, "the row the day after", fixture.suspensions(), []string{"alice 2026-12 0"})
	fixture.wantSent("the day after", nil, nil)

	// The panel was off from the 12th: the catch-up counts the last 7 days of December, bob
	// going over on the 31st, and applies January.
	fixture.root.days["2026-12-31"] = []rootapi.BandwidthEntry{entry(rootapi.SourceWeb, "", "bob.example", 2*megabyte)}
	fixture.clock.set(time.Date(2027, 1, 1, 9, 0, 0, 0, zone))
	if _, err := fixture.count(); err != nil {
		t.Fatal(err)
	}
	want(t, "alice in January", fixture.isSuspended("alice"), false)
	want(t, "bob, over on the last day", fixture.isSuspended("bob"), false)
	want(t, "the rows in January", fixture.suspensions(), []string(nil))
	want(t, "the figures in January", fixture.figures().Of("alice").Bandwidth, Figure{})
	entries := fixture.entries.all()
	if newest := entries[len(entries)-1]; !strings.Contains(newest, "Let in alice: a new month began.") {
		t.Errorf("the newest entry is %q", newest)
	}
}

// A person who lets the account in lifts the suspension, and the count leaves it alone for the
// rest of the month; a person who suspends it again keeps it suspended into the next month.
func TestAPersonDecidesOverTheCountsSuspension(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.markedFirstCount()
	fixture.setLimits("alice", limitsOf(1, 0))
	fixture.setLimits("carol", limitsOf(1, 0))
	fixture.owners["carol.example"] = Owner{Username: "carol", Domain: "carol.example"}
	boss, _, err := fixture.service.accounts.Account(ctx, "boss")
	if err != nil {
		t.Fatal(err)
	}
	fixture.countDayAt(day(2026, 12, 10), map[string]int64{"alice.example": 2 * megabyte, "carol.example": 2 * megabyte})

	if err := fixture.accounts.Suspend(ctx, boss, accounts.LevelAdmin, []string{"alice", "carol"}); err != nil {
		t.Fatal(err)
	}
	want(t, "lifted", fixture.suspensions(), []string{"alice 2026-12 1", "carol 2026-12 1"})
	want(t, "no label once lifted", fixture.figures().IsSuspendedForBandwidth("alice"), false)
	if err := fixture.accounts.Suspend(ctx, boss, accounts.LevelAdmin, []string{"carol"}); err != nil {
		t.Fatal(err)
	}
	want(t, "carol's row gone", fixture.suspensions(), []string{"alice 2026-12 1"})

	fixture.countDayAt(day(2026, 12, 11), map[string]int64{"alice.example": megabyte})
	want(t, "alice left alone", fixture.isSuspended("alice"), false)

	fixture.countDayAt(day(2026, 12, 31), nil)
	want(t, "carol into January", fixture.isSuspended("carol"), true)
	want(t, "alice in January", fixture.isSuspended("alice"), false)
	want(t, "the rows in January", fixture.suspensions(), []string(nil))
}

// A reseller over its limit, its users' bandwidth counted with its own, is told; it is suspended
// only while Administrator settings says so. An account suspended already gets no row.
func TestAResellerAndAnAccountSuspendedAlready(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.markedFirstCount()
	fixture.setLimits("hostco", limitsOf(1, 0))
	fixture.setLimits("bob", limitsOf(1, 0))
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'bob'")

	fixture.countDayAt(day(2026, 12, 10), map[string]int64{"alice.example": megabyte, "bob.example": 2 * megabyte})
	want(t, "hostco with the setting off", fixture.isSuspended("hostco"), false)
	want(t, "no rows", fixture.suspensions(), []string(nil))
	messages, _ := fixture.told.sent()
	want(t, "the messages", messages, []string{
		"bob: Your bandwidth limit is reached: The account bob used 2 MB of 1 MB of bandwidth this month.",
		"hostco: The bandwidth limit of bob is reached: The account bob used 2 MB of 1 MB of bandwidth this month.",
		"hostco: Your bandwidth limit is reached: The account hostco used 3 MB of 1 MB of bandwidth this month.",
		"boss: The bandwidth limit of hostco is reached: The account hostco used 3 MB of 1 MB of bandwidth this month.",
	})

	fixture.isSuspendingResellers = true
	fixture.countDayAt(day(2026, 12, 11), nil)
	want(t, "hostco with the setting on", fixture.isSuspended("hostco"), true)
	want(t, "hostco's row", fixture.suspensions(), []string{"hostco 2026-12 0"})
	want(t, "bob stays as he was", fixture.isSuspended("bob"), true)
}

// Turning 023's setting off lets in at once each reseller the count suspended, and the count
// keeps none while it is off; a reseller a person suspended and a user the count suspended stay.
func TestResellersAreLetInWhileTheSettingIsOff(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.markedFirstCount()
	fixture.setLimits("hostco", limitsOf(1, 0))
	fixture.setLimits("bob", limitsOf(1, 0))
	fixture.isSuspendingResellers = true
	fixture.countDayAt(day(2026, 12, 10), map[string]int64{"alice.example": 2 * megabyte, "bob.example": 2 * megabyte})
	want(t, "the count's suspensions", fixture.suspensions(), []string{"bob 2026-12 0", "hostco 2026-12 0"})

	fixture.isSuspendingResellers = false
	lines, err := fixture.service.LetInResellers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the lines", lines, []string{"Let in hostco: resellers are no longer suspended for bandwidth."})
	want(t, "hostco after the setting went off", fixture.isSuspended("hostco"), false)
	want(t, "bob after the setting went off", fixture.isSuspended("bob"), true)
	want(t, "the rows after the setting went off", fixture.suspensions(), []string{"bob 2026-12 0"})

	boss, _, err := fixture.service.accounts.Account(ctx, "boss")
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.accounts.Suspend(ctx, boss, accounts.LevelAdmin, []string{"hostco"}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.LetInResellers(ctx); err != nil {
		t.Fatal(err)
	}
	want(t, "hostco suspended by a person", fixture.isSuspended("hostco"), true)
	if err := fixture.accounts.Suspend(ctx, boss, accounts.LevelAdmin, []string{"hostco"}); err != nil {
		t.Fatal(err)
	}

	// The setting goes on, the count suspends hostco again, and the setting goes off without
	// the save letting it in: the next count does.
	fixture.isSuspendingResellers = true
	fixture.countDayAt(day(2026, 12, 11), nil)
	want(t, "hostco suspended again", fixture.isSuspended("hostco"), true)
	fixture.isSuspendingResellers = false
	fixture.countDayAt(day(2026, 12, 12), nil)
	want(t, "hostco after a count with the setting off", fixture.isSuspended("hostco"), false)
	want(t, "the rows after that count", fixture.suspensions(), []string{"bob 2026-12 0"})
}

// The warnings go once at each mark: bandwidth once a month, disk space again only after the
// figure was below the first mark at a count.
func TestTheWarningsAtTheMarks(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.markedFirstCount()
	fixture.setLimits("bob", limitsOf(100, 10))
	bandwidth := "The account bob used 80 MB of 100 MB of bandwidth this month."
	disk := "The account bob uses 8 MB of 10 MB of disk space."

	fixture.root.homes["bob"] = rootapi.DiskUsage{HomeBytes: 8 * megabyte}
	fixture.countDayAt(day(2026, 12, 10), map[string]int64{"bob.example": 80 * megabyte})
	fixture.wantSent("at 75 %",
		[]string{"bob: Your bandwidth is at 75%: " + bandwidth, "bob: Your disk space is at 75%: " + disk},
		[]string{"bob@example.com: Your bandwidth is at 75%: " + bandwidth, "bob@example.com: Your disk space is at 75%: " + disk})

	fixture.root.homes["bob"] = rootapi.DiskUsage{HomeBytes: 9 * megabyte}
	fixture.countDayAt(day(2026, 12, 11), map[string]int64{"bob.example": 5 * megabyte})
	fixture.wantSent("above 75 % again", nil, nil)

	fixture.root.homes["bob"] = rootapi.DiskUsage{HomeBytes: 5 * megabyte}
	fixture.countDayAt(day(2026, 12, 12), nil)
	fixture.wantSent("disk space below 75 %", nil, nil)

	fixture.root.homes["bob"] = rootapi.DiskUsage{HomeBytes: 8 * megabyte}
	fixture.countDayAt(day(2026, 12, 13), nil)
	fixture.wantSent("disk space at 75 % once more", []string{"bob: Your disk space is at 75%: " + disk}, []string{"bob@example.com: Your disk space is at 75%: " + disk})

	fixture.countDayAt(day(2027, 1, 1), map[string]int64{"bob.example": 80 * megabyte})
	text := "The account bob used 80 MB of 100 MB of bandwidth this month."
	fixture.wantSent("bandwidth at 75 % in the new month", []string{"bob: Your bandwidth is at 75%: " + text}, []string{"bob@example.com: Your bandwidth is at 75%: " + text})
}

// An account at or over its disk space limit is marked, an "at least" figure included, until a
// count finds it below; an account without a limit or not counted yet is not.
func TestTheMarkOfAnAccountOverItsDiskLimit(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.markedFirstCount()
	fixture.setLimits("alice", limitsOf(0, 10))
	isOver := func(username string) bool {
		t.Helper()
		isOver, err := fixture.service.IsOverDiskLimit(ctx, username)
		if err != nil {
			t.Fatal(err)
		}
		return isOver
	}
	want(t, "before a count", isOver("alice"), false)

	fixture.root.homes["alice"] = rootapi.DiskUsage{HomeBytes: 20 * megabyte, IsPartial: true}
	fixture.root.homes["bob"] = rootapi.DiskUsage{HomeBytes: 20 * megabyte}
	fixture.clock.set(time.Date(2026, 12, 11, 0, 10, 0, 0, zone))
	if _, err := fixture.count(); err == nil {
		t.Fatal("a walk that stopped at a bound failed no step")
	}
	want(t, "at least over the limit", isOver("alice"), true)
	want(t, "bob without a limit", isOver("bob"), false)

	fixture.root.homes["alice"] = rootapi.DiskUsage{HomeBytes: 5 * megabyte}
	fixture.countDayAt(day(2026, 12, 11), nil)
	want(t, "below the limit", isOver("alice"), false)
}

// While overselling is off a reseller's users may together have no more of a limit than the
// reseller; an unlimited limit of a user is more than any number, one of the reseller nothing
// is checked against.
func TestOverselling(t *testing.T) {
	t.Parallel()
	own := accounts.UnlimitedLimits()
	own.Domains = accounts.Limit{Value: 10}
	own.DiskSpaceMB = accounts.Limit{Value: 50 * 1024}
	user := func(domains, diskMB accounts.Limit) accounts.Limits {
		limits := accounts.UnlimitedLimits()
		limits.Domains, limits.DiskSpaceMB = domains, diskMB
		return limits
	}
	five, six := accounts.Limit{Value: 5}, accounts.Limit{Value: 6}
	unlimited := accounts.Limit{Unlimited: true}
	half := accounts.Limit{Value: 25 * 1024}
	for _, row := range []struct {
		name  string
		users []accounts.Limits
		want  string
	}{
		{"no users", nil, ""},
		{"exactly the reseller's", []accounts.Limits{user(five, half), user(five, half)}, ""},
		{"one domain more", []accounts.Limits{user(five, half), user(six, half)},
			"domains: Your users would have 11 domains together, more than your 10 domains, and overselling is off."},
		{"a user with unlimited domains", []accounts.Limits{user(unlimited, half)},
			"domains: Your users would have unlimited domains together, more than your 10 domains, and overselling is off."},
		{"more disk space", []accounts.Limits{user(five, half), user(five, accounts.Limit{Value: 25*1024 + 1})},
			"disk_space: Your users would have 50 GB of disk space together, more than your 50 GB of disk space, and overselling is off."},
	} {
		got := ""
		if err := checkHandingOut(own, row.users); err != nil {
			fieldError := err.(*accounts.FieldError)
			got = fieldError.Field + ": " + fieldError.Message
		}
		want(t, row.name, got, row.want)
	}
	want(t, "an unlimited reseller", checkHandingOut(accounts.UnlimitedLimits(), []accounts.Limits{user(unlimited, unlimited)}), nil)
}

// The check runs inside the accounts' lock: of two users created at one moment at the
// reseller's limit, one is refused. A change that stays within the limit, an admin at Reseller
// level and overselling on are never refused.
func TestOversellingWhenUsersAreCreatedAndChanged(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	limits := accounts.UnlimitedLimits()
	limits.Domains = accounts.Limit{Value: 1}
	fixture.setLimits("hostco", limits)
	limits.Domains = accounts.Limit{Value: 0}
	fixture.setLimits("alice", limits)
	fixture.setLimits("bob", limits)
	packageLimits := accounts.UnlimitedLimits()
	packageLimits.Domains = accounts.Limit{Value: 1}
	fixture.addPackage("hostco", "One domain", packageLimits)
	hostco, _, err := fixture.service.accounts.Account(ctx, "hostco")
	if err != nil {
		t.Fatal(err)
	}

	var wait sync.WaitGroup
	failures := make([]error, 2)
	for position, username := range []string{"dave", "erin"} {
		wait.Go(func() {
			_, failures[position] = fixture.accounts.CreateUser(ctx, hostco, accounts.NewAccount{
				Username: username, Email: username + "@example.com", Password: "a long and good password 42", PackageName: "One domain",
			})
		})
	}
	wait.Wait()
	if (failures[0] == nil) == (failures[1] == nil) {
		t.Fatalf("two users created at the limit answered %v and %v, want one refused", failures[0], failures[1])
	}

	if err := fixture.accounts.SetLimits(ctx, hostco, accounts.LevelReseller, "alice", accounts.LimitsForm{Domains: "1"}); err == nil {
		t.Error("a user given a domain over the reseller's limit was not refused")
	}
	if err := fixture.accounts.SetLimits(ctx, hostco, accounts.LevelReseller, "alice", accounts.LimitsForm{Domains: "0"}); err != nil {
		t.Errorf("a change within the limit was refused: %v", err)
	}
	fixture.isOverselling = true
	if err := fixture.accounts.SetLimits(ctx, hostco, accounts.LevelReseller, "alice", accounts.LimitsForm{Domains: "5"}); err != nil {
		t.Errorf("with overselling on a change was refused: %v", err)
	}
}

func (fixture *fixture) addPackage(owner, name string, limits accounts.Limits) {
	fixture.t.Helper()
	stored, err := json.Marshal(limits)
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.exec("INSERT INTO packages (owner, kind, name, limits) VALUES (?, 'user', ?, ?)", owner, name, string(stored))
}

// A partition at the per cent or above is warned of once, when the period has passed since the
// last check, and again only after a check found it below.
func TestThePartitionWarnings(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fill := func(used uint64) {
		fixture.root.lock.Lock()
		defer fixture.root.lock.Unlock()
		fixture.root.fileSystems = []rootapi.FileSystem{
			{MountPoint: "/", UsedBytes: used, AvailableBytes: 100 - used, SizeBytes: 100},
			{MountPoint: "/home", UsedBytes: 10, AvailableBytes: 90, SizeBytes: 100},
		}
	}
	check := func(at time.Time) {
		t.Helper()
		fixture.clock.set(at)
		if err := fixture.service.CheckPartitionsWhenDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Date(2026, 12, 11, 8, 0, 0, 0, zone)
	fill(95)
	check(start)
	fixture.wantSent("at 95 %", []string{"every admin: Partition / is 95 % full: Partition / is 95 % full."}, nil)
	fill(10)
	check(start.Add(30 * time.Minute))
	fill(95)
	check(start.Add(time.Hour))
	fixture.wantSent("an hour later, not below at a check", nil, nil)
	fill(89)
	check(start.Add(2 * time.Hour))
	fill(90)
	check(start.Add(3 * time.Hour))
	fixture.wantSent("at 90 % after 89 %", []string{"every admin: Partition / is 90 % full: Partition / is 90 % full."}, nil)
}

// Never at or below the limit: exactly the limit is not suspended, one byte above is.
func TestTheBandwidthLimitSuspendsOnlyAboveIt(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.markedFirstCount()
	fixture.setLimits("alice", limitsOf(1, 0))
	fixture.setLimits("bob", limitsOf(1, 0))

	fixture.countDayAt(day(2026, 12, 10), map[string]int64{"alice.example": megabyte, "bob.example": megabyte + 1})

	want(t, "alice, exactly at the limit", fixture.isSuspended("alice"), false)
	want(t, "bob, one byte above", fixture.isSuspended("bob"), true)
}

func TestMarkReachedAtTheExactMarks(t *testing.T) {
	t.Parallel()
	limit := accounts.Limit{Value: 4}
	for bytes, wantMark := range map[int64]int{
		3*megabyte - 1: 0, 3 * megabyte: 75, 4*megabyte - 1: 75, 4 * megabyte: 100, 4*megabyte + 1: 100,
	} {
		if got := markReached(bytes, limit); got != wantMark {
			t.Errorf("markReached(%d bytes of 4 MB) = %d, want %d", bytes, got, wantMark)
		}
	}
}
