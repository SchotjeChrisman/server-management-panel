package alerts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/notify"
)

// Look runs the rules against what the minute look at the moment found: it opens an alert where a
// rule's condition holds and none is open, closes one where the condition is gone, its rule is off
// or its subject no longer exists, and sends the reminders that are due. A rule whose read failed
// changes nothing. The program runs it after each minute look.
func (service *Service) Look(ctx context.Context, moment time.Time) error {
	service.lookLock.Lock()
	defer service.lookLock.Unlock()
	rules, err := service.Rules(ctx)
	if err != nil {
		return err
	}
	open, err := service.openAlerts(ctx)
	if err != nil {
		return err
	}
	reads := &lookReads{service: service, moment: moment}
	var failures []error
	for _, rule := range rules {
		failures = append(failures, service.lookAtRule(ctx, reads, rule, open[rule.Number]))
	}
	return errors.Join(failures...)
}

// lookAtRule runs one rule; open are its open alerts by subject.
func (service *Service) lookAtRule(ctx context.Context, reads *lookReads, rule Rule, open map[string]Alert) error {
	moment := reads.moment
	if !rule.IsOn {
		service.forgetHeld(rule.Number, nil)
		return service.closeAll(ctx, rule, open, moment)
	}
	findings, err := reads.findingsOf(ctx, rule)
	if err != nil {
		service.forgetHeld(rule.Number, nil)
		return fmt.Errorf("alert rule %d: %w", rule.Number, err)
	}
	var failures []error
	found := map[string]bool{}
	for _, seen := range findings {
		found[seen.subject] = true
		alert, isOpen := open[seen.subject]
		switch answer := service.answerOf(rule, seen, moment); {
		case answer == Holds && !isOpen:
			failures = append(failures, service.open(ctx, rule, seen, moment))
		case answer == Gone && isOpen:
			failures = append(failures, service.close(ctx, rule, alert, moment))
		case isOpen:
			failures = append(failures, service.remindIfDue(ctx, rule, alert, moment))
		}
	}
	service.forgetHeld(rule.Number, found)
	for subject, alert := range open {
		if !found[subject] {
			failures = append(failures, service.close(ctx, rule, alert, moment))
		}
	}
	return errors.Join(failures...)
}

// answerOf is the answer of a finding once the time its state has lasted is counted: a state that
// holds counts as holding only once it has been so at every look of the rule's "for at least".
func (service *Service) answerOf(rule Rule, seen finding, moment time.Time) Answer {
	if seen.isTimeCounted {
		return seen.answer
	}
	service.heldLock.Lock()
	defer service.heldLock.Unlock()
	key := subjectKey{rule: rule.Number, subject: seen.subject}
	if seen.answer != Holds {
		delete(service.heldSince, key)
		return seen.answer
	}
	since, isHeld := service.heldSince[key]
	if !isHeld {
		since = moment
		service.heldSince[key] = since
	}
	// A state seen at the first look holds at once for "at once" and after 10 looks, the first
	// one included, for 10 minutes: the same looks a figure's minute rows count.
	if moment.Sub(since) >= time.Duration(max(rule.Minutes, 1)-1)*time.Minute {
		return Holds
	}
	return Unknown
}

// forgetHeld drops the held states of a rule whose subjects are not in kept; nil keeps none.
func (service *Service) forgetHeld(rule int64, kept map[string]bool) {
	service.heldLock.Lock()
	defer service.heldLock.Unlock()
	for key := range service.heldSince {
		if key.rule == rule && !kept[key.subject] {
			delete(service.heldSince, key)
		}
	}
}

// open opens an alert for a finding that holds, with what the look saw as its first event, and
// tells of it.
func (service *Service) open(ctx context.Context, rule Rule, seen finding, moment time.Time) error {
	const statement = `INSERT OR IGNORE INTO alerts (rule, subject, title, severity, began, last_notified) VALUES (?, ?, ?, ?, ?, ?)`
	result, err := service.database.ExecContext(ctx, statement, rule.Number, seen.subject, seen.title, string(rule.Severity), moment.Unix(), moment.Unix())
	if err != nil {
		return fmt.Errorf("open an alert of rule %d: %w", rule.Number, err)
	}
	if opened, err := result.RowsAffected(); err != nil || opened == 0 {
		return err
	}
	number, err := result.LastInsertId()
	if err != nil {
		return err
	}
	if seen.saw != "" {
		if err := service.addEvent(ctx, number, moment, seen.saw); err != nil {
			return err
		}
	}
	opening := "The alert opened"
	if seen.seen != "" {
		opening = seen.seen + ": the alert opened"
	}
	if err := service.addEvent(ctx, number, moment, opening); err != nil {
		return err
	}
	alert := Alert{Number: number, Title: seen.title, Severity: rule.Severity, Began: moment}
	service.tell(rule, alert, notify.AlertOpened)
	return nil
}

// closeAll closes every open alert of a rule.
func (service *Service) closeAll(ctx context.Context, rule Rule, open map[string]Alert, moment time.Time) error {
	var failures []error
	for _, alert := range open {
		failures = append(failures, service.close(ctx, rule, alert, moment))
	}
	return errors.Join(failures...)
}

// close resolves an alert and, for a rule that tells when it is over, tells of it unless the
// alert is muted.
func (service *Service) close(ctx context.Context, rule Rule, alert Alert, moment time.Time) error {
	if _, err := service.database.ExecContext(ctx, "UPDATE alerts SET ended = ? WHERE number = ? AND ended IS NULL", moment.Unix(), alert.Number); err != nil {
		return fmt.Errorf("close alert %d: %w", alert.Number, err)
	}
	if _, err := service.database.ExecContext(ctx, "INSERT INTO alert_events (alert, moment, text) VALUES (?, ?, ?)", alert.Number, moment.Unix(), closingEvent); err != nil {
		return fmt.Errorf("note the closing of alert %d: %w", alert.Number, err)
	}
	if rule.TellsWhenOver && !alert.IsMutedAt(moment) {
		service.tell(rule, alert, notify.AlertOver)
	}
	return nil
}

const closingEvent = "The alert closed"

// remindIfDue sends a reminder of an open alert that is neither acknowledged nor muted, once the
// rule's reminder time has passed since its last notification.
func (service *Service) remindIfDue(ctx context.Context, rule Rule, alert Alert, moment time.Time) error {
	reminder := time.Duration(rule.RemindSeconds) * time.Second
	if reminder == 0 || alert.IsAcknowledged() || alert.IsMutedAt(moment) || moment.Sub(alert.LastNotified) < reminder {
		return nil
	}
	if _, err := service.database.ExecContext(ctx, "UPDATE alerts SET last_notified = ? WHERE number = ?", moment.Unix(), alert.Number); err != nil {
		return fmt.Errorf("note the reminder of alert %d: %w", alert.Number, err)
	}
	service.tell(rule, alert, notify.AlertReminder)
	return nil
}
