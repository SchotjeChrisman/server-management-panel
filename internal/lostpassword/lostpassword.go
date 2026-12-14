// Package lostpassword holds "Forgot your password?": the brakes on asking, the link that is mailed
// to the account's address, and the new password chosen through it.
//
// The answer to the form is the same whatever the username, and it does not wait for the account
// to be read: Ask does the same work for every request, and everything that depends on the
// account runs later, in Run, one request after the other.
//
// Where what is:
//
//	lostpassword.go  the tables, the service, the numbers and the request of the form
//	link.go          making, mailing and keeping a link
//	reset.go         the link opened and the new password
package lostpassword

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/netip"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
)

// Schema holds the tables of this package, for accounts.UpgradeSchemaTo. A link is kept as the
// SHA-256 hash of its token. A request row is under the client's address for every request, and
// under the username for every mail handed to the mail server; ends and moment are Unix seconds.
const Schema = `
CREATE TABLE password_resets (
	token_hash BLOB PRIMARY KEY,
	username   TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	ends       INTEGER NOT NULL
) STRICT;
CREATE TABLE password_reset_requests (
	kind   TEXT NOT NULL CHECK (kind IN ('client', 'account')),
	name   TEXT NOT NULL,
	moment INTEGER NOT NULL
) STRICT;
CREATE INDEX password_reset_requests_by_name ON password_reset_requests (kind, name, moment);
`

const (
	// LinkWorks is how long a link works after it was mailed.
	LinkWorks = time.Hour
	// countedOver is the time over which every brake counts.
	countedOver = time.Hour
	// maxClientRequests is how often one client may ask within countedOver.
	maxClientRequests = 5
	// maxAccountMails is how many links one account is mailed within countedOver. It lasts no
	// longer than a link, so somebody else's asking cannot keep an account from its own link.
	maxAccountMails = 3
	// maxServerMails is how many links the server mails within countedOver, well below the 300
	// messages an hour of send_mail.
	maxServerMails = 60
	// queueLength is how many requests can wait for Run; one that finds the queue full is dropped.
	queueLength = 100
	// ipv6ClientBits is how much of an IPv6 address is one client: a /64 is commonly one line.
	ipv6ClientBits = 64
)

// The kinds of request row.
const (
	kindClient  = "client"
	kindAccount = "account"
)

// SendMail hands one message of the panel to the mail server.
type SendMail func(ctx context.Context, to, subject, text string) error

// SetPassword gives an account a new password, as accounts.Service.ResetPassword does.
type SetPassword func(ctx context.Context, username string, password accounts.NewPassword) error

// request is a request of the form that passed the client's brake.
type request struct {
	username string
	// panelAddress is where the account signs in, such as "https://panel.example.com:2222";
	// empty while the panel has no hostname, and then nothing is sent.
	panelAddress string
}

// Service keeps the links and the brakes.
type Service struct {
	database    *sql.DB
	accounts    *accounts.Store
	settings    *settings.Store
	setPassword SetPassword
	sendMail    SendMail
	now         func() time.Time
	queue       chan request
}

// New works on a database that holds the tables of Schema beside those of accounts.
func New(database *sql.DB, store *accounts.Store, settingsStore *settings.Store, setPassword SetPassword, sendMail SendMail, now func() time.Time) *Service {
	return &Service{
		database: database, accounts: store, settings: settingsStore, setPassword: setPassword, sendMail: sendMail, now: now,
		queue: make(chan request, queueLength),
	}
}

// IsOn says whether "Automatic lost password recovery" is on. While it is off the pages of this
// package are not there.
func (service *Service) IsOn() bool {
	return service.settings.Current().IsOn(settings.LostPasswordRecovery)
}

// Ask is the form's request: a row under the client, and unless the client asked too often within
// the hour, the request waits for Run. The username is not looked at here, so every request
// costs the same until the answer is written.
func (service *Service) Ask(ctx context.Context, username string, client netip.Addr, panelAddress string) error {
	count, err := service.noteRequest(ctx, kindClient, clientName(client))
	if err != nil {
		return err
	}
	if count > maxClientRequests {
		return nil
	}
	select {
	case service.queue <- request{username: username, panelAddress: panelAddress}:
	default:
		log.Printf("a request of a lost password was dropped: %d requests wait already", queueLength)
	}
	return nil
}

// clientName is the name a client's requests are counted under: its IPv4 address, or the /64 of
// its IPv6 address.
func clientName(client netip.Addr) string {
	client = client.Unmap()
	if client.Is4() {
		return client.String()
	}
	prefix, err := client.Prefix(ipv6ClientBits)
	if err != nil {
		return client.String()
	}
	return prefix.String()
}

// noteRequest writes a request row and returns how many rows of this name the hour holds now,
// this one among them. Rows older than the hour go.
func (service *Service) noteRequest(ctx context.Context, kind, name string) (int, error) {
	now := service.now()
	var count int
	err := service.inTransaction(ctx, func(transaction *sql.Tx) error {
		if err := writeRequest(ctx, transaction, kind, name, now); err != nil {
			return err
		}
		return transaction.QueryRowContext(ctx, countQuery+" AND name = ?", kind, hourBefore(now), name).Scan(&count)
	})
	if err != nil {
		return 0, fmt.Errorf("note a request of a lost password: %w", err)
	}
	return count, nil
}

const countQuery = "SELECT COUNT(*) FROM password_reset_requests WHERE kind = ? AND moment > ?"

func writeRequest(ctx context.Context, transaction *sql.Tx, kind, name string, now time.Time) error {
	if _, err := transaction.ExecContext(ctx, "DELETE FROM password_reset_requests WHERE moment <= ?", hourBefore(now)); err != nil {
		return err
	}
	const insert = "INSERT INTO password_reset_requests (kind, name, moment) VALUES (?, ?, ?)"
	_, err := transaction.ExecContext(ctx, insert, kind, name, now.Unix())
	return err
}

func hourBefore(now time.Time) int64 {
	return now.Add(-countedOver).Unix()
}

// Run takes the requests one after the other until ctx ends. The program starts it once, as a
// goroutine.
func (service *Service) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case waiting := <-service.queue:
			if ctx.Err() != nil {
				return
			}
			if err := service.mailLink(ctx, waiting); err != nil {
				log.Printf("the link of a lost password was not mailed: %v", err)
			}
		}
	}
}

func (service *Service) inTransaction(ctx context.Context, write func(transaction *sql.Tx) error) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	if err := write(transaction); err != nil {
		return err
	}
	return transaction.Commit()
}
