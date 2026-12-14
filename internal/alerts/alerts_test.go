package alerts

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/notify"
)

var ctx = context.Background()

// nine is a moment at the start of a minute, as the looks run.
var nine = time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

// world is what the handed-in functions answer: what a test puts in it.
type world struct {
	rows     []MinuteRow
	systems  []FileSystem
	disks    []Disk
	units    []Unit
	checks   []Check
	served   []Certificate
	failures int64
	backup   Backup
	since    time.Time
	// failing makes every read but the setting fail, as a read that answered busy does.
	failing  bool
	hostname string
	queued   []notify.AlertNotification
}

var errBusy = errors.New("busy")

func (world *world) answer() error {
	if world.failing {
		return errBusy
	}
	return nil
}

func (world *world) reach() Reach {
	return Reach{
		MinuteRows: func(_ context.Context, from time.Time) ([]MinuteRow, error) {
			var rows []MinuteRow
			for _, row := range world.rows {
				if !row.Moment.Before(from) {
					rows = append(rows, row)
				}
			}
			return rows, world.answer()
		},
		FileSystems:         func(context.Context) ([]FileSystem, error) { return world.systems, world.answer() },
		Disks:               func(context.Context) ([]Disk, error) { return world.disks, world.answer() },
		Units:               func(context.Context) ([]Unit, error) { return world.units, world.answer() },
		Checks:              func(context.Context) ([]Check, error) { return world.checks, world.answer() },
		Certificates:        func(context.Context) ([]Certificate, error) { return world.served, world.answer() },
		FailedSignInsSince:  func(context.Context, time.Time) (int64, error) { return world.failures, world.answer() },
		Backup:              func(context.Context) (Backup, error) { return world.backup, world.answer() },
		SecurityUpdateSince: func() time.Time { return world.since },
		QueueAlert:          func(sent notify.AlertNotification) { world.queued = append(world.queued, sent) },
		PanelAddress: func() (string, string) {
			if world.hostname == "" {
				return "", ""
			}
			return world.hostname, "https://" + world.hostname + ":2222"
		},
	}
}

type fixture struct {
	t        *testing.T
	database *sql.DB
	world    *world
	now      time.Time
	service  *Service
}

// newFixture is the alerts on a database of their own, with the seed on a server of 4 processors.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := database.Exec(Schema + SeedStatement(4)); err != nil {
		t.Fatal(err)
	}
	fixture := &fixture{t: t, database: database, world: &world{hostname: "panel.example.com"}, now: nine}
	fixture.restart()
	return fixture
}

// restart makes the service anew on the same database, as a restart of the panel does.
func (fixture *fixture) restart() {
	fixture.service = New(fixture.database, fixture.world.reach(), func() time.Time { return fixture.now })
}

// lookAt runs the look at the moment; while the reads fail, so may the look.
func (fixture *fixture) lookAt(moment time.Time) {
	fixture.t.Helper()
	fixture.now = moment
	if err := fixture.service.Look(ctx, moment); err != nil && !errors.Is(err, errBusy) {
		fixture.t.Fatal(err)
	}
}

// putRows adds a minute row for each of so many looks from the moment on, with the value.
func (fixture *fixture) putRows(watch monitorrules.Watch, from time.Time, looks int, value int64) {
	for look := range looks {
		moment := from.Add(time.Duration(look) * time.Minute)
		fixture.world.rows = append(fixture.world.rows, MinuteRow{Moment: moment, Values: map[monitorrules.Watch]int64{watch: value}})
	}
}

// rule returns the seeded rule with the key.
func (fixture *fixture) rule(seed string) Rule {
	fixture.t.Helper()
	rules, err := fixture.service.Rules(ctx)
	if err != nil {
		fixture.t.Fatal(err)
	}
	for _, rule := range rules {
		if rule.Seed == seed {
			return rule
		}
	}
	fixture.t.Fatalf("no seeded rule %s", seed)
	return Rule{}
}

func (fixture *fixture) switchOn(seed string) {
	fixture.t.Helper()
	if rule := fixture.rule(seed); !rule.IsOn {
		if _, err := fixture.service.Switch(ctx, rule); err != nil {
			fixture.t.Fatal(err)
		}
	}
}

// alerts lists every alert as "title state".
func (fixture *fixture) alerts() []string {
	fixture.t.Helper()
	all, err := fixture.service.All(ctx)
	if err != nil {
		fixture.t.Fatal(err)
	}
	var listed []string
	for _, alert := range all {
		listed = append(listed, alert.Title+" "+alert.State())
	}
	return listed
}

func (fixture *fixture) only(alerts ...string) {
	fixture.t.Helper()
	if got := fixture.alerts(); strings.Join(got, "|") != strings.Join(alerts, "|") {
		fixture.t.Errorf("the alerts are %q, want %q", got, alerts)
	}
}

// queued lists the notifications handed to notify as "kind title".
func (fixture *fixture) queued() []string {
	var listed []string
	for _, sent := range fixture.world.queued {
		listed = append(listed, strconv.Itoa(int(sent.Kind))+" "+sent.Title)
	}
	return listed
}

func (fixture *fixture) events(number int64) []string {
	fixture.t.Helper()
	events, err := fixture.service.Events(ctx, number)
	if err != nil {
		fixture.t.Fatal(err)
	}
	var texts []string
	for _, event := range events {
		texts = append(texts, event.Text)
	}
	return texts
}

func wantList(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("%s: %q, want %q", what, got, want)
	}
}
