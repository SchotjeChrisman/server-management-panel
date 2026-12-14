package alerts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/monitorrules"
)

// Alert is one alert with what its rule says of it.
type Alert struct {
	Number   int64
	Rule     int64
	Subject  string
	Title    string
	Severity monitorrules.Severity
	// About is the kind of what the alert is about, by its rule.
	About          string
	Began          time.Time
	Ended          time.Time
	AcknowledgedBy string
	AcknowledgedAt time.Time
	MutedUntil     time.Time
	LastNotified   time.Time
}

// The states of an alert.
const (
	StateOpen         = "Open"
	StateAcknowledged = "Acknowledged"
	StateResolved     = "Resolved"
)

func (alert Alert) IsResolved() bool {
	return !alert.Ended.IsZero()
}

func (alert Alert) IsAcknowledged() bool {
	return alert.AcknowledgedBy != ""
}

func (alert Alert) IsCritical() bool {
	return alert.Severity == monitorrules.SeverityCritical
}

// IsMutedAt says no notification of the alert goes out at the moment.
func (alert Alert) IsMutedAt(moment time.Time) bool {
	return moment.Before(alert.MutedUntil)
}

// State is Open, Acknowledged or Resolved.
func (alert Alert) State() string {
	switch {
	case alert.IsResolved():
		return StateResolved
	case alert.IsAcknowledged():
		return StateAcknowledged
	}
	return StateOpen
}

const alertColumns = `alerts.number, alerts.rule, alerts.subject, alerts.title, alerts.severity, alert_rules.watch, alerts.began,
	COALESCE(alerts.ended, 0), alerts.acknowledged_by, alerts.acknowledged_at, alerts.muted_until, alerts.last_notified`

const alertsWithRules = " FROM alerts JOIN alert_rules ON alert_rules.number = alerts.rule"

func scanAlert(row scanner) (Alert, error) {
	var alert Alert
	var severity, watch string
	var began, ended, acknowledgedAt, mutedUntil, lastNotified int64
	if err := row.Scan(&alert.Number, &alert.Rule, &alert.Subject, &alert.Title, &severity, &watch, &began, &ended,
		&alert.AcknowledgedBy, &acknowledgedAt, &mutedUntil, &lastNotified); err != nil {
		return Alert{}, err
	}
	alert.Severity = monitorrules.Severity(severity)
	alert.About = aboutTexts[monitorrules.Watch(watch)]
	alert.Began, alert.LastNotified = time.Unix(began, 0), time.Unix(lastNotified, 0)
	alert.Ended, alert.AcknowledgedAt, alert.MutedUntil = momentOrZero(ended), momentOrZero(acknowledgedAt), momentOrZero(mutedUntil)
	return alert, nil
}

func momentOrZero(unix int64) time.Time {
	if unix == 0 {
		return time.Time{}
	}
	return time.Unix(unix, 0)
}

func (service *Service) queryAlerts(ctx context.Context, where string, arguments ...any) ([]Alert, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT "+alertColumns+alertsWithRules+" "+where, arguments...)
	if err != nil {
		return nil, fmt.Errorf("read the alerts: %w", err)
	}
	defer rows.Close()
	var alerts []Alert
	for rows.Next() {
		alert, err := scanAlert(rows)
		if err != nil {
			return nil, fmt.Errorf("read the alerts: %w", err)
		}
		alerts = append(alerts, alert)
	}
	return alerts, rows.Err()
}

// All lists every alert, the open ones first, then the newest first.
func (service *Service) All(ctx context.Context) ([]Alert, error) {
	return service.queryAlerts(ctx, "ORDER BY alerts.ended IS NOT NULL, alerts.began DESC, alerts.number DESC")
}

// openAlerts are the open alerts by rule and subject.
func (service *Service) openAlerts(ctx context.Context) (map[int64]map[string]Alert, error) {
	alerts, err := service.queryAlerts(ctx, "WHERE alerts.ended IS NULL")
	if err != nil {
		return nil, err
	}
	open := map[int64]map[string]Alert{}
	for _, alert := range alerts {
		if open[alert.Rule] == nil {
			open[alert.Rule] = map[string]Alert{}
		}
		open[alert.Rule][alert.Subject] = alert
	}
	return open, nil
}

// OfSubject lists the alerts of the rules that watch one thing for one subject, such as a site
// check's number, the newest first.
func (service *Service) OfSubject(ctx context.Context, watch monitorrules.Watch, subject string) ([]Alert, error) {
	return service.queryAlerts(ctx, "WHERE alert_rules.watch = ? AND alerts.subject = ? ORDER BY alerts.began DESC, alerts.number DESC", string(watch), subject)
}

// Open lists the open alerts, the critical ones first, then the newest first.
func (service *Service) Open(ctx context.Context) ([]Alert, error) {
	return service.queryAlerts(ctx, "WHERE alerts.ended IS NULL ORDER BY alerts.severity = 'critical' DESC, alerts.began DESC, alerts.number DESC")
}

// AlertNumbered returns the alert with the number; accounts.ErrNotAllowed when there is none.
func (service *Service) AlertNumbered(ctx context.Context, number int64) (Alert, error) {
	alert, err := scanAlert(service.database.QueryRowContext(ctx, "SELECT "+alertColumns+alertsWithRules+" WHERE alerts.number = ?", number))
	if errors.Is(err, sql.ErrNoRows) {
		return Alert{}, accounts.ErrNotAllowed
	}
	if err != nil {
		return Alert{}, fmt.Errorf("read alert %d: %w", number, err)
	}
	return alert, nil
}

// BellShown is how many alerts the bell's list names.
const BellShown = 5

// Bell is what the bell shows: how many alerts are open and the newest of them.
type Bell struct {
	OpenCount int
	Newest    []Alert
}

// Bell reads the bell's count and list in one query: the window count is taken before the LIMIT.
func (service *Service) Bell(ctx context.Context) (Bell, error) {
	query := "SELECT count(*) OVER (), " + alertColumns + alertsWithRules +
		" WHERE alerts.ended IS NULL ORDER BY alerts.began DESC, alerts.number DESC LIMIT ?"
	rows, err := service.database.QueryContext(ctx, query, BellShown)
	if err != nil {
		return Bell{}, fmt.Errorf("read the bell: %w", err)
	}
	defer rows.Close()
	var bell Bell
	for rows.Next() {
		alert, err := scanAlert(countedRow{rows: rows, count: &bell.OpenCount})
		if err != nil {
			return Bell{}, fmt.Errorf("read the bell: %w", err)
		}
		bell.Newest = append(bell.Newest, alert)
	}
	return bell, rows.Err()
}

// countedRow scans a row whose first column is a count before the columns of an alert.
type countedRow struct {
	rows  *sql.Rows
	count *int
}

func (row countedRow) Scan(targets ...any) error {
	return row.rows.Scan(append([]any{row.count}, targets...)...)
}

// Event is one line of what happened to an alert.
type Event struct {
	Moment time.Time
	Text   string
}

// Events lists what happened to an alert, the oldest first.
func (service *Service) Events(ctx context.Context, number int64) ([]Event, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT moment, text FROM alert_events WHERE alert = ? ORDER BY moment, rowid", number)
	if err != nil {
		return nil, fmt.Errorf("read the events of alert %d: %w", number, err)
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		var moment int64
		var event Event
		if err := rows.Scan(&moment, &event.Text); err != nil {
			return nil, fmt.Errorf("read the events of alert %d: %w", number, err)
		}
		event.Moment = time.Unix(moment, 0)
		events = append(events, event)
	}
	return events, rows.Err()
}

// MaxEvents is how many events an alert keeps; after that only its closing is added.
const MaxEvents = 200

// addEvent adds a line to what happened to an alert while it has fewer than MaxEvents.
func (service *Service) addEvent(ctx context.Context, alert int64, moment time.Time, text string) error {
	const statement = `INSERT INTO alert_events (alert, moment, text)
		SELECT ?, ?, ? WHERE (SELECT count(*) FROM alert_events WHERE alert = ?) < ?`
	if _, err := service.database.ExecContext(ctx, statement, alert, moment.Unix(), text, alert, MaxEvents); err != nil {
		return fmt.Errorf("add an event to alert %d: %w", alert, err)
	}
	return nil
}

// Acknowledge marks the open alerts among the numbered ones that are not acknowledged yet with the
// admin and the moment, and returns how many it marked.
func (service *Service) Acknowledge(ctx context.Context, numbers []int64, admin string) (int, error) {
	moment := service.now()
	marked := 0
	for _, number := range numbers {
		const statement = "UPDATE alerts SET acknowledged_by = ?, acknowledged_at = ? WHERE number = ? AND ended IS NULL AND acknowledged_by = ''"
		result, err := service.database.ExecContext(ctx, statement, admin, moment.Unix(), number)
		if err != nil {
			return marked, fmt.Errorf("acknowledge alert %d: %w", number, err)
		}
		if changed, err := result.RowsAffected(); err != nil || changed == 0 {
			continue
		}
		marked++
		if err := service.addEvent(ctx, number, moment, "Acknowledged by "+admin); err != nil {
			return marked, err
		}
	}
	return marked, nil
}

// MuteSeconds is how long "Mute for a day" stops the notifications of an alert.
const MuteSeconds = 86400

// Mute stops every notification of an open alert for MuteSeconds; a resolved alert is
// accounts.ErrNotAllowed.
func (service *Service) Mute(ctx context.Context, alert Alert, admin string) error {
	if alert.IsResolved() {
		return accounts.ErrNotAllowed
	}
	moment := service.now()
	if _, err := service.database.ExecContext(ctx, "UPDATE alerts SET muted_until = ? WHERE number = ?", moment.Unix()+MuteSeconds, alert.Number); err != nil {
		return fmt.Errorf("mute alert %d: %w", alert.Number, err)
	}
	return service.addEvent(ctx, alert.Number, moment, "Muted for a day by "+admin)
}

// LooksSince is how many minute looks have run since the alert opened, for "Still open after".
func LooksSince(alert Alert, moment time.Time) int64 {
	return int64(moment.Sub(alert.Began) / (time.Duration(monitorrules.LookSeconds) * time.Second))
}

// NextReminder is when the next reminder of an open alert goes out under its rule; false when
// none will.
func NextReminder(alert Alert, rule Rule, moment time.Time) (time.Time, bool) {
	if alert.IsResolved() || alert.IsAcknowledged() || rule.RemindSeconds == 0 || !rule.IsOn {
		return time.Time{}, false
	}
	next := alert.LastNotified.Add(time.Duration(rule.RemindSeconds) * time.Second)
	if alert.IsMutedAt(moment) && next.Before(alert.MutedUntil) {
		next = alert.MutedUntil
	}
	return next, true
}

// StillOpenText is the worked-out line "Still open after 14 looks".
func StillOpenText(looks int64) string {
	if looks == 1 {
		return "Still open after 1 look"
	}
	return "Still open after " + strconv.FormatInt(looks, 10) + " looks"
}
