package alerts

import (
	"context"
	"log"
	"strconv"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/notify"
)

// AlertPath is the address of an alert's own page (049) on the panel.
func AlertPath(number int64) string {
	return "/admin/monitoring/alerts/" + strconv.FormatInt(number, 10)
}

// noHostname is what the notifications call the server while the panel has no hostname.
const noHostname = "The server"

// sinceLayout is how a notification writes when the alert opened.
const sinceLayout = "2 January 2006 15:04"

// tell hands a notification of the alert to notify, for the channels the rule names; its outcomes
// become the alert's events. Nothing goes out for a rule that notifies nobody.
func (service *Service) tell(rule Rule, alert Alert, kind notify.AlertKind) {
	if !rule.ByMail && !rule.ByWebhook {
		return
	}
	title := notificationTitle(alert, kind)
	hostname, panelAddress := service.reach.PanelAddress()
	line := hostname + ", since " + alert.Began.Format(sinceLayout)
	if hostname == "" {
		line = noHostname + ", since " + alert.Began.Format(sinceLayout)
	}
	if panelAddress != "" {
		line += " " + panelAddress + AlertPath(alert.Number)
	}
	subject := title
	if hostname != "" {
		subject = "[" + hostname + "] " + title
	}
	service.reach.QueueAlert(notify.AlertNotification{
		Alert: alert.Number, Kind: kind, IsCritical: alert.IsCritical(), ByMail: rule.ByMail, ByWebhook: rule.ByWebhook,
		Title: title, Line: line, Subject: subject,
		Report: func(outcome notify.AlertOutcome) { service.noteOutcome(alert.Number, outcome) },
	})
}

// notificationTitle is "<Severity>: <title>", and "Resolved: <title>" when it is over.
func notificationTitle(alert Alert, kind notify.AlertKind) string {
	if kind == notify.AlertOver {
		return StateResolved + ": " + alert.Title
	}
	return SeverityText(alert.Severity) + ": " + alert.Title
}

// noteOutcome writes what became of a notification as an event of its alert. It runs in notify's
// goroutine, after the look that sent it has ended.
func (service *Service) noteOutcome(alert int64, outcome notify.AlertOutcome) {
	if err := service.addEvent(context.Background(), alert, service.now(), OutcomeText(outcome)); err != nil {
		log.Print(err)
	}
}

// OutcomeText is the event an outcome writes, from fixed phrases, a username, a mail address and
// a status.
func OutcomeText(outcome notify.AlertOutcome) string {
	switch outcome.Outcome {
	case notify.MailTaken:
		return "Mail sent to " + outcome.Address
	case notify.MailRefusedForHour:
		return "Mail to " + outcome.Admin + " refused: the panel has sent its mails for this hour"
	case notify.MailFailed:
		return "Mail to " + outcome.Admin + " was not taken"
	case notify.WebhookAnswered:
		return "Webhook of " + outcome.Admin + " called, answered " + strconv.Itoa(outcome.Status)
	case notify.WebhookNotReached:
		return "Webhook of " + outcome.Admin + " did not answer"
	case notify.HeldBack:
		channel := "Webhook of "
		if outcome.ByMail {
			channel = "Mail to "
		}
		return channel + outcome.Admin + " held back: " + strconv.Itoa(monitorrules.MaxNotificationsPerHour) +
			" notifications went out in the last hour"
	case notify.Dropped:
		return "Not sent: " + strconv.Itoa(monitorrules.MaxWaitingAlertNotifications) + " notifications were waiting"
	}
	return "Unknown outcome"
}
