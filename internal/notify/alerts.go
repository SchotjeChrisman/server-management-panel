package notify

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"serverpanel/internal/monitorrules"
)

// AlertKind is which of an alert's notifications one is.
type AlertKind int

const (
	AlertOpened AlertKind = iota + 1
	AlertReminder
	AlertOver
)

// AlertNotification is one notification of an alert as package alerts hands it over: what it is,
// the channels its rule names, the texts, and where each outcome goes.
type AlertNotification struct {
	Alert      int64
	Kind       AlertKind
	IsCritical bool
	ByMail     bool
	ByWebhook  bool
	// Title and Line are what the webhook posts; Subject is the mail's subject, with Line as its
	// text.
	Title   string
	Line    string
	Subject string
	// Report takes each outcome, from the goroutine that sends; it must not wait long.
	Report func(AlertOutcome)
}

// isCriticalOpening says the notification is the opening of a critical alert, which is never
// dropped and has a count of its own in the brake.
func (notification AlertNotification) isCriticalOpening() bool {
	return notification.Kind == AlertOpened && notification.IsCritical
}

// Outcome is what became of a notification for one admin and one channel.
type Outcome int

const (
	// MailTaken: the mail server took the mail to Address.
	MailTaken Outcome = iota + 1
	// MailRefusedForHour: the panel had sent as many mails as it may in an hour.
	MailRefusedForHour
	// MailFailed: the mail was not taken for another reason.
	MailFailed
	// WebhookAnswered: the admin's webhook answered with Status.
	WebhookAnswered
	// WebhookNotReached: the admin's webhook gave no answer.
	WebhookNotReached
	// HeldBack: the brake held it back, by mail when ByMail and else by webhook.
	HeldBack
	// Dropped: it was not sent at all, since MaxWaitingAlertNotifications waited already.
	Dropped
)

// AlertOutcome is one outcome of a notification.
type AlertOutcome struct {
	Outcome Outcome
	// Admin is the admin it was for; empty for Dropped.
	Admin string
	// Address is the mail address of MailTaken.
	Address string
	// Status is the answer of WebhookAnswered.
	Status int
	// ByMail says which channel HeldBack is about.
	ByMail bool
}

// ErrMailsOfHourSent is what the mail the panel sends answers when the root service has handed
// as many of the panel's messages to the mail server as it may in an hour.
var ErrMailsOfHourSent = errors.New("the panel has sent its mails for this hour")

// alertQueue holds the alert notifications until the goroutine sends them: the openings of
// critical alerts, which are at most one per rule and subject, and the others, at most
// MaxWaitingAlertNotifications of them.
type alertQueue struct {
	lock             sync.Mutex
	criticalOpenings []AlertNotification
	others           []AlertNotification
	// ready wakes the goroutine; one waiting wake is enough.
	ready chan struct{}
}

func newAlertQueue() *alertQueue {
	return &alertQueue{ready: make(chan struct{}, 1)}
}

// QueueAlert hands a notification of an alert to the goroutine that sends them, without waiting.
// When MaxWaitingAlertNotifications that are not the opening of a critical alert wait already, the
// oldest of them is dropped and says so through its Report.
func (service *Service) QueueAlert(notification AlertNotification) {
	queue := service.alerts
	queue.lock.Lock()
	var dropped *AlertNotification
	if notification.isCriticalOpening() {
		queue.criticalOpenings = append(queue.criticalOpenings, notification)
	} else {
		if len(queue.others) == monitorrules.MaxWaitingAlertNotifications {
			dropped = &queue.others[0]
			queue.others = queue.others[1:]
		}
		queue.others = append(queue.others, notification)
	}
	queue.lock.Unlock()
	if dropped != nil {
		log.Printf("a notification of alert %d was not sent: %d notifications were waiting", dropped.Alert, monitorrules.MaxWaitingAlertNotifications)
		dropped.Report(AlertOutcome{Outcome: Dropped})
	}
	select {
	case queue.ready <- struct{}{}:
	default:
	}
}

// next takes the notification to send next, the openings of critical alerts first.
func (queue *alertQueue) next() (AlertNotification, bool) {
	queue.lock.Lock()
	defer queue.lock.Unlock()
	if len(queue.criticalOpenings) > 0 {
		next := queue.criticalOpenings[0]
		queue.criticalOpenings = queue.criticalOpenings[1:]
		return next, true
	}
	if len(queue.others) > 0 {
		next := queue.others[0]
		queue.others = queue.others[1:]
		return next, true
	}
	return AlertNotification{}, false
}

// RunAlerts sends the alert notifications that wait, until ctx ends. The program starts it once,
// as a goroutine.
func (service *Service) RunAlerts(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-service.alerts.ready:
		}
		for ctx.Err() == nil && service.sendNextAlert(ctx) {
		}
	}
}

// sendNextAlert sends the notification that is next, and says whether there was one.
func (service *Service) sendNextAlert(ctx context.Context) bool {
	notification, isWaiting := service.alerts.next()
	if !isWaiting {
		return false
	}
	receivers, err := service.alertReceivers(ctx, alertTickOf(notification))
	if err != nil {
		log.Printf("a notification of alert %d was not sent: %v", notification.Alert, err)
		return true
	}
	for _, admin := range receivers {
		if notification.ByMail && admin.isEmailOn && service.sendMail != nil {
			notification.Report(service.mailAlert(ctx, notification, admin))
		}
		if notification.ByWebhook && admin.isWebhookOn {
			notification.Report(service.postAlert(ctx, notification, admin))
		}
	}
	return true
}

func (service *Service) mailAlert(ctx context.Context, notification AlertNotification, admin alertReceiver) AlertOutcome {
	if !service.brake.take(brakeKey{admin: admin.username, isByMail: true, isCriticalOpening: notification.isCriticalOpening()}, service.now()) {
		log.Printf("the mail about alert %d to %s was held back: it had its notifications of the hour", notification.Alert, admin.username)
		return AlertOutcome{Outcome: HeldBack, Admin: admin.username, ByMail: true}
	}
	err := service.sendMail(ctx, admin.email, notification.Subject, notification.Line+"\n")
	switch {
	case errors.Is(err, ErrMailsOfHourSent):
		return AlertOutcome{Outcome: MailRefusedForHour, Admin: admin.username}
	case err != nil:
		log.Printf("the mail about alert %d to %s was not taken: %v", notification.Alert, admin.username, err)
		return AlertOutcome{Outcome: MailFailed, Admin: admin.username}
	}
	return AlertOutcome{Outcome: MailTaken, Admin: admin.username, Address: admin.email}
}

func (service *Service) postAlert(ctx context.Context, sent AlertNotification, admin alertReceiver) AlertOutcome {
	if !service.brake.take(brakeKey{admin: admin.username, isCriticalOpening: sent.isCriticalOpening()}, service.now()) {
		log.Printf("the webhook call about alert %d to %s was held back: it had its notifications of the hour", sent.Alert, admin.username)
		return AlertOutcome{Outcome: HeldBack, Admin: admin.username}
	}
	status, err := service.sender.send(ctx, admin.webhookAddress, notification{title: sent.Title, line: sent.Line})
	if err != nil {
		log.Printf("the notification of alert %d did not reach the webhook of %s: %v", sent.Alert, admin.username, err)
		return AlertOutcome{Outcome: WebhookNotReached, Admin: admin.username}
	}
	return AlertOutcome{Outcome: WebhookAnswered, Admin: admin.username, Status: status}
}

// alertTickOf is the tick an admin must have for a notification: "An alert is over" for one that
// says so, else the tick of the alert's severity.
func alertTickOf(notification AlertNotification) tick {
	switch {
	case notification.Kind == AlertOver:
		return tick{column: "alert_over", beforeSaving: settingsBeforeSaving.AlertOver}
	case notification.IsCritical:
		return tick{column: "critical_alerts", beforeSaving: settingsBeforeSaving.CriticalAlerts}
	}
	return tick{column: "warning_alerts", beforeSaving: settingsBeforeSaving.WarningAlerts}
}

// alertReceiver is an admin with the tick, and the channels it switched on.
type alertReceiver struct {
	username       string
	email          string
	isEmailOn      bool
	isWebhookOn    bool
	webhookAddress string
}

// alertReceivers lists the admins that can sign in and have the tick, with their channels; an
// admin who never saved Notifications has the settings that page would show.
func (service *Service) alertReceivers(ctx context.Context, about tick) ([]alertReceiver, error) {
	query := `SELECT accounts.username, accounts.email, COALESCE(notification_settings.email_on, ?),
			COALESCE(notification_settings.webhook_on, 0), COALESCE(notification_settings.webhook_address, '')
		FROM accounts LEFT JOIN notification_settings ON notification_settings.username = accounts.username
		WHERE accounts.role = 'admin' AND accounts.suspended = 0 AND accounts.not_finished = 0
			AND COALESCE(notification_settings.` + about.column + `, ?) = 1
		ORDER BY accounts.username`
	rows, err := service.database.QueryContext(ctx, query, settingsBeforeSaving.EmailOn, about.beforeSaving)
	if err != nil {
		return nil, fmt.Errorf("read who hears of an alert: %w", err)
	}
	defer rows.Close()
	var receivers []alertReceiver
	for rows.Next() {
		var admin alertReceiver
		if err := rows.Scan(&admin.username, &admin.email, &admin.isEmailOn, &admin.isWebhookOn, &admin.webhookAddress); err != nil {
			return nil, fmt.Errorf("read who hears of an alert: %w", err)
		}
		admin.isWebhookOn = admin.isWebhookOn && admin.webhookAddress != ""
		receivers = append(receivers, admin)
	}
	return receivers, rows.Err()
}

// brakeKey is one of the two counts of an admin and a channel.
type brakeKey struct {
	admin             string
	isByMail          bool
	isCriticalOpening bool
}

// alertBrake counts in memory what each admin was sent through each channel in the last hour:
// the openings of critical alerts apart from everything else, so that reminders cannot use up
// what an opening needs. A restart empties it.
type alertBrake struct {
	lock sync.Mutex
	sent map[brakeKey][]time.Time
}

func newAlertBrake() *alertBrake {
	return &alertBrake{sent: map[brakeKey][]time.Time{}}
}

// take counts one more notification at the moment, and says whether there was room for it.
func (brake *alertBrake) take(key brakeKey, moment time.Time) bool {
	brake.lock.Lock()
	defer brake.lock.Unlock()
	hourAgo := moment.Add(-time.Hour)
	var recent []time.Time
	for _, sent := range brake.sent[key] {
		if sent.After(hourAgo) {
			recent = append(recent, sent)
		}
	}
	limit := monitorrules.MaxNotificationsPerHour
	if key.isCriticalOpening {
		limit = monitorrules.MaxCriticalOpeningsPerHour
	}
	if len(recent) >= limit {
		brake.sent[key] = recent
		return false
	}
	brake.sent[key] = append(recent, moment)
	return true
}
