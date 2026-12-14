package web

import (
	"log"
	"net/http"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/notify"
)

// This file holds Notifications of Admin level: where the admin wants to be told, and of what.
// What is stored and what is sent is in the package notify.

var notificationsPage = Link{Name: "Notifications", Path: "/admin/notifications"}

const testNotificationPath = "/admin/notifications/test"

// The names the switches and ticks are posted under. The webhook address has the name notify
// reports an error under.
const (
	fieldEmailOn          = "email_on"
	fieldWebhookOn        = "webhook_on"
	fieldCriticalAlerts   = "critical_alerts"
	fieldWarningAlerts    = "warning_alerts"
	fieldAlertOver        = "alert_over"
	fieldSecurityUpdates  = "security_updates"
	fieldNewDeviceSignIns = "new_device_sign_ins"
)

// addNotificationRoutes registers the page:
//
//	GET  /admin/notifications        the admin's own settings
//	POST /admin/notifications        save them
//	POST /admin/notifications/test   send a test to the saved webhook
func (site *site) addNotificationRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+notificationsPage.Path, site.at(accounts.LevelAdmin, site.showNotifications))
	mux.Handle("POST "+notificationsPage.Path, site.at(accounts.LevelAdmin, site.saveNotifications))
	mux.Handle("POST "+testNotificationPath, site.at(accounts.LevelAdmin, site.sendTestNotification))
}

// Notifications is the data of the page "notifications": one form over two cards.
type Notifications struct {
	Action   string
	TestPath string  // where the button "Send a test" posts
	Error    string  // a failure that belongs to no single field; empty: none
	Where    []Field // the card "Where to send them"
	What     []Field // the card "What to send"
	// RulesPage is Alert rules, which the helper line under the ticks leads to.
	RulesPage Link
}

// ErrorAlert turns the form's own error into the alert shown above its cards.
func (page Notifications) ErrorAlert() Alert {
	return Alert{Kind: Failure, Title: page.Error}
}

// notificationsOf builds the page's form, holding these settings.
func notificationsOf(admin accounts.Account, shown notify.Settings, canSendMail bool) Notifications {
	tick := func(name, label string, isTicked bool) Field {
		return Field{Kind: Checkbox, Name: name, Label: label, Checked: isTicked}
	}
	return Notifications{
		Action:   notificationsPage.Path,
		TestPath: testNotificationPath,
		Where: []Field{
			{Kind: Switch, Name: fieldEmailOn, Label: "Email to " + admin.Email, Checked: shown.EmailOn, Help: mailHelp(admin.Email, canSendMail, "The server cannot send e-mail yet.")},
			{Kind: Switch, Name: fieldWebhookOn, Label: "Webhook", Checked: shown.WebhookOn},
			{
				Kind: Text, Name: notify.FieldWebhookAddress, Label: "Webhook address", Value: shown.WebhookAddress, Autocomplete: "off",
				Help: "An https address that takes a POST, such as a topic of ntfy.",
			},
		},
		What: []Field{
			tick(fieldCriticalAlerts, "Critical alerts", shown.CriticalAlerts),
			tick(fieldWarningAlerts, "Warning alerts", shown.WarningAlerts),
			tick(fieldAlertOver, "An alert is over", shown.AlertOver),
			tick(fieldSecurityUpdates, "Security updates are waiting", shown.SecurityUpdates),
			tick(fieldNewDeviceSignIns, "Someone signs in from a new device", shown.NewDeviceSignIns),
		},
	}
}

// withError returns the page with the error under the field it names, or above the cards.
func (page Notifications) withError(fieldError *accounts.FieldError) Notifications {
	if !showErrorUnder(page.Where, fieldError) {
		page.Error = fieldError.Message
	}
	return page
}

func (site *site) showNotifications(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showStoredNotifications(w, r, actor, http.StatusOK, nil, Alert{})
}

// showStoredNotifications shows the page with the admin's stored settings. After a test,
// message says how it went, or refusal why it was not sent.
func (site *site) showStoredNotifications(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, refusal *accounts.FieldError, message Alert) {
	stored, err := site.notifications.Settings(r.Context(), actor)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	page := notificationsOf(actor, stored, site.mail.HasHostname())
	if refusal != nil {
		page = page.withError(refusal)
	}
	site.showNotificationsPage(w, r, actor, status, page, message)
}

func (site *site) showNotificationsPage(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, page Notifications, message Alert) {
	page.RulesPage = alertRulesPage
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "notifications", Page{
		Title:      notificationsPage.Name,
		Breadcrumb: []Link{AdminLevel},
		Message:    message,
		Content:    page,
	})
}

func (site *site) saveNotifications(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := notify.Settings{
		EmailOn:          r.PostForm.Has(fieldEmailOn),
		WebhookOn:        r.PostForm.Has(fieldWebhookOn),
		WebhookAddress:   r.PostFormValue(notify.FieldWebhookAddress),
		CriticalAlerts:   r.PostForm.Has(fieldCriticalAlerts),
		WarningAlerts:    r.PostForm.Has(fieldWarningAlerts),
		AlertOver:        r.PostForm.Has(fieldAlertOver),
		SecurityUpdates:  r.PostForm.Has(fieldSecurityUpdates),
		NewDeviceSignIns: r.PostForm.Has(fieldNewDeviceSignIns),
	}
	if err := site.notifications.Save(r.Context(), actor, typed); err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			site.showNotificationsPage(w, r, actor, statusRefusedForm, notificationsOf(actor, typed, site.mail.HasHostname()).withError(fieldError), Alert{})
		}
		return
	}
	sendOnWithNotice(w, r, notificationsPage.Path, noticeNotificationsSaved)
}

// sendTestNotification sends a test the ways the admin has saved, waits for their answers and
// shows the page with how it went in the corner.
func (site *site) sendTestNotification(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	outcome, err := site.notifications.SendTest(r.Context(), actor)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			site.showStoredNotifications(w, r, actor, statusRefusedForm, fieldError, Alert{})
		}
		return
	}
	site.showStoredNotifications(w, r, actor, http.StatusOK, nil, testMessage(actor, outcome))
}

// testMessage says how a test went: the webhook's answer first, then the mail's.
func testMessage(actor accounts.Account, outcome notify.TestOutcome) Alert {
	var sentences []string
	isDelivered := true
	if outcome.WentToWebhook {
		switch {
		case outcome.WebhookErr != nil:
			log.Printf("the test notification of %s: %v", actor.Username, outcome.WebhookErr)
			sentences = append(sentences, "The receiver gave no answer. The log on the server says why.")
			isDelivered = false
		default:
			sentences = append(sentences, "The receiver answered "+strconv.Itoa(outcome.Status)+".")
			isDelivered = notify.IsDelivered(outcome.Status)
		}
	}
	if outcome.WentByMail {
		if outcome.MailErr != nil {
			log.Printf("the test notification of %s was not mailed: %v", actor.Username, outcome.MailErr)
			sentences = append(sentences, "The mail server did not take the e-mail.")
			isDelivered = false
		} else {
			sentences = append(sentences, "E-mail handed to the mail server.")
		}
	}
	text := strings.Join(sentences, " ")
	if !isDelivered {
		return Alert{Kind: Failure, Title: "Test not delivered", Text: text}
	}
	return Alert{Kind: Success, Title: "Test delivered", Text: text}
}
