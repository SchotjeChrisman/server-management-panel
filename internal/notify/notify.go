// Package notify holds the notifications of admins: what each admin wants to be told and where,
// and the webhook that tells it. Only the webhook sends yet, and only two things: a test, and a
// sign-in to an admin account from a new device.
//
// Where what is:
//
//	notify.go         the table, an admin's settings, and what is sent when
//	address.go        what a webhook address must be
//	publicaddress.go  which addresses the webhook may connect to
//	sender.go         the one POST a notification is
package notify

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/netip"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
)

// Schema is the table of this package, for accounts.UpgradeSchema. Only admins have a row, and
// it goes with its admin.
const Schema = `
CREATE TABLE notification_settings (
	username            TEXT PRIMARY KEY REFERENCES accounts (username) ON DELETE CASCADE,
	email_on            INTEGER NOT NULL,
	webhook_on          INTEGER NOT NULL,
	webhook_address     TEXT NOT NULL,
	critical_alerts     INTEGER NOT NULL,
	warning_alerts      INTEGER NOT NULL,
	alert_over          INTEGER NOT NULL,
	security_updates    INTEGER NOT NULL,
	new_device_sign_ins INTEGER NOT NULL
) STRICT;
`

// FieldWebhookAddress is the form field of the webhook address, as accounts.FieldError.Field
// carries it.
const FieldWebhookAddress = "webhook_address"

// Settings is what one admin wants to be told, and where. All of it is stored; the e-mail switch
// and the ticks about alerts and updates do nothing yet.
type Settings struct {
	EmailOn        bool
	WebhookOn      bool
	WebhookAddress string

	CriticalAlerts   bool
	WarningAlerts    bool
	AlertOver        bool
	SecurityUpdates  bool
	NewDeviceSignIns bool
}

// settingsBeforeSaving is what an admin has who never saved the page: the drawn ticks, and no
// webhook, because there is no address to send to.
var settingsBeforeSaving = Settings{EmailOn: true, CriticalAlerts: true, WarningAlerts: true, AlertOver: true, NewDeviceSignIns: true}

// queueLength is how many notifications of sign-ins can wait to be sent.
const queueLength = 32

// ErrNotReached means a notification was sent and no answer came: the receiver could not be
// connected to, or did not answer in time.
var ErrNotReached = errors.New("the receiver of the webhook was not reached")

// notification is what one POST carries. Both texts are put together by the panel from fixed
// phrases, usernames and addresses.
type notification struct {
	title string
	line  string
}

// Service keeps the settings and sends the notifications.
type Service struct {
	database *sql.DB
	settings *settings.Store
	sender   *Sender
	// queue holds the notifications of sign-ins until Run sends them, so that no sign-in waits
	// for a webhook.
	queue chan notification
}

// New works on a database that holds the table of Schema. The panel's settings say which names
// are the panel's own, and sender does the sending.
func New(database *sql.DB, settingsStore *settings.Store, sender *Sender) *Service {
	return &Service{database: database, settings: settingsStore, sender: sender, queue: make(chan notification, queueLength)}
}

const settingsColumns = `email_on, webhook_on, webhook_address, critical_alerts, warning_alerts, alert_over,
	security_updates, new_device_sign_ins`

// Settings returns an admin's own settings.
func (service *Service) Settings(ctx context.Context, admin accounts.Account) (Settings, error) {
	if admin.Role != accounts.RoleAdmin {
		return Settings{}, accounts.ErrNotAllowed
	}
	var stored Settings
	const query = "SELECT " + settingsColumns + " FROM notification_settings WHERE username = ?"
	err := service.database.QueryRowContext(ctx, query, admin.Username).Scan(
		&stored.EmailOn, &stored.WebhookOn, &stored.WebhookAddress, &stored.CriticalAlerts, &stored.WarningAlerts,
		&stored.AlertOver, &stored.SecurityUpdates, &stored.NewDeviceSignIns)
	if errors.Is(err, sql.ErrNoRows) {
		return settingsBeforeSaving, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("read the notification settings of %s: %w", admin.Username, err)
	}
	return stored, nil
}

// Save stores an admin's own settings. A webhook address that is not taken comes back as a
// *accounts.FieldError; the address may be left out while the webhook is off.
func (service *Service) Save(ctx context.Context, admin accounts.Account, typed Settings) error {
	if admin.Role != accounts.RoleAdmin {
		return accounts.ErrNotAllowed
	}
	if typed.WebhookOn || typed.WebhookAddress != "" {
		if err := CheckWebhookAddress(typed.WebhookAddress, service.settings.Current().Hostnames()); err != nil {
			return &accounts.FieldError{Field: FieldWebhookAddress, Message: err.Error()}
		}
	}
	const statement = `INSERT INTO notification_settings (username, ` + settingsColumns + `)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (username) DO UPDATE SET email_on = excluded.email_on, webhook_on = excluded.webhook_on,
			webhook_address = excluded.webhook_address, critical_alerts = excluded.critical_alerts,
			warning_alerts = excluded.warning_alerts, alert_over = excluded.alert_over,
			security_updates = excluded.security_updates, new_device_sign_ins = excluded.new_device_sign_ins`
	_, err := service.database.ExecContext(ctx, statement, admin.Username,
		typed.EmailOn, typed.WebhookOn, typed.WebhookAddress, typed.CriticalAlerts, typed.WarningAlerts,
		typed.AlertOver, typed.SecurityUpdates, typed.NewDeviceSignIns)
	if err != nil {
		return fmt.Errorf("store the notification settings of %s: %w", admin.Username, err)
	}
	return nil
}

// SendTest sends a test to the webhook an admin has saved and returns the status the receiver
// answered with. It waits for that answer, inside the request that asked for the test. Without
// a saved webhook that is on it answers with a *accounts.FieldError; a receiver that gives no
// answer is ErrNotReached.
func (service *Service) SendTest(ctx context.Context, admin accounts.Account) (status int, err error) {
	saved, err := service.Settings(ctx, admin)
	if err != nil {
		return 0, err
	}
	if !saved.WebhookOn {
		return 0, &accounts.FieldError{Message: "Turn the webhook on and save its address first: a test goes to the saved settings."}
	}
	test := notification{title: "Test from the panel", line: "This is a test of the notifications of " + admin.Username + "."}
	return service.sender.send(ctx, saved.WebhookAddress, test)
}

// SignedInFromNewDevice is told that an admin signed in from a browser that never signed in to
// that account before. Every admin who asked for it is told by its webhook, later: the sign-in
// does not wait. remoteAddr is http.Request.RemoteAddr of the sign-in.
func (service *Service) SignedInFromNewDevice(username, remoteAddr string) {
	from := "an unknown address"
	if parsed, err := netip.ParseAddrPort(remoteAddr); err == nil {
		from = parsed.Addr().Unmap().String()
	}
	waiting := notification{
		title: "Sign-in from a new device",
		line:  "The admin " + username + " signed in to the panel from a new device, from " + from + ".",
	}
	select {
	case service.queue <- waiting:
	default:
		log.Printf("the notification that %s signed in from a new device was dropped: %d notifications wait to be sent already", username, queueLength)
	}
}

// Run sends the notifications of sign-ins one after the other, until ctx ends. The program
// starts it once, as a goroutine.
func (service *Service) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case waiting := <-service.queue:
			// select takes either case when both are ready: what waits when the program ends
			// is not sent.
			if ctx.Err() != nil {
				return
			}
			service.tellAdminsOfSignIn(ctx, waiting)
		}
	}
}

// tellAdminsOfSignIn sends one notification to every admin with that tick and the webhook on.
// What is not delivered is written to the log, with the admin's name and not the address: the
// address of a topic can be all that guards it.
func (service *Service) tellAdminsOfSignIn(ctx context.Context, waiting notification) {
	receivers, err := service.signInReceivers(ctx)
	if err != nil {
		log.Printf("a notification was not sent: %v", err)
		return
	}
	for _, receiver := range receivers {
		status, err := service.sender.send(ctx, receiver.address, waiting)
		switch {
		case err != nil:
			log.Printf("the notification %q did not reach the webhook of %s: %v", waiting.title, receiver.username, err)
		case !IsDelivered(status):
			log.Printf("the notification %q was not taken by the webhook of %s: it answered %d", waiting.title, receiver.username, status)
		}
	}
}

// receiver is an admin's webhook.
type receiver struct {
	username string
	address  string
}

// signInReceivers lists the webhooks of the admins who want to be told of sign-ins from new devices.
func (service *Service) signInReceivers(ctx context.Context) ([]receiver, error) {
	const query = "SELECT username, webhook_address FROM notification_settings WHERE webhook_on = 1 AND new_device_sign_ins = 1 ORDER BY username"
	rows, err := service.database.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("read who is told of sign-ins: %w", err)
	}
	defer rows.Close()

	var receivers []receiver
	for rows.Next() {
		var found receiver
		if err := rows.Scan(&found.username, &found.address); err != nil {
			return nil, fmt.Errorf("read who is told of sign-ins: %w", err)
		}
		receivers = append(receivers, found)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read who is told of sign-ins: %w", err)
	}
	return receivers, nil
}
