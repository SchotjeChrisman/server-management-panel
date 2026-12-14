package messages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"serverpanel/internal/accounts"
)

const (
	// maxCopiesAnHour is how many copies one account is mailed within copiesCountedOver; past it a
	// copy is not sent.
	maxCopiesAnHour   = 60
	copiesCountedOver = time.Hour
)

// SendMail hands one message of the panel to the mail server.
type SendMail func(ctx context.Context, to, subject, text string) error

// PanelAddress returns the panel's hostname and where an account signs in, such as
// "https://panel.example.com:2222"; both are empty while the panel has no hostname.
type PanelAddress func() (hostname, address string)

// copyMailer mails the copies of what is stored for accounts with the copy tick.
type copyMailer struct {
	sendMail     SendMail
	panelAddress PanelAddress

	lock sync.Mutex
	// sent holds per account the moments its copies were handed to the mail server within the
	// last hour. It lives in memory and starts again with the panel.
	sent map[string][]time.Time
}

// CallToMailCopies gives the service the way the panel's own mail leaves. Until it is called no
// copy is mailed.
func (service *Service) CallToMailCopies(sendMail SendMail, panelAddress PanelAddress) {
	service.copies = &copyMailer{sendMail: sendMail, panelAddress: panelAddress, sent: map[string][]time.Time{}}
}

// mailCopies mails what was just stored, from its author, to each receiver whose copy tick is
// set. A copy that is not sent is logged and changes nothing about what was stored.
func (service *Service) mailCopies(ctx context.Context, receivers []string, author, subject, text string) {
	if service.copies == nil {
		return
	}
	hostname, address := service.copies.panelAddress()
	if hostname == "" {
		return
	}
	for _, receiver := range receivers {
		if err := service.mailCopy(ctx, receiver, "["+hostname+"] "+subject, copyText(author, text, address)); err != nil {
			log.Printf("the copy of a message to %s was not mailed: %v", receiver, err)
		}
	}
}

func copyText(author, text, address string) string {
	return "From " + author + " in the panel:\n\n" + text + "\n\n" + address + "\n"
}

var errTooManyCopies = errors.New("the account had its copies of the hour")

func (service *Service) mailCopy(ctx context.Context, receiver, subject, text string) error {
	copyTo, err := service.copyAddressOf(ctx, receiver)
	if err != nil || !copyTo.IsOn {
		return err
	}
	now := service.now()
	if !service.copies.hasRoom(receiver, now) {
		return errTooManyCopies
	}
	if err := service.copies.sendMail(ctx, copyTo.Address, subject, text); err != nil {
		return err
	}
	service.copies.note(receiver, now)
	return nil
}

// hasRoom says whether the account was mailed fewer copies than it may within the hour before now.
func (copies *copyMailer) hasRoom(username string, now time.Time) bool {
	copies.lock.Lock()
	defer copies.lock.Unlock()
	start := now.Add(-copiesCountedOver)
	moments := copies.sent[username]
	for len(moments) > 0 && !moments[0].After(start) {
		moments = moments[1:]
	}
	copies.sent[username] = moments
	return len(moments) < maxCopiesAnHour
}

func (copies *copyMailer) note(username string, now time.Time) {
	copies.lock.Lock()
	defer copies.lock.Unlock()
	copies.sent[username] = append(copies.sent[username], now)
}

// copyAddressOf returns an account's choice by its name; an account that never saved one has none.
func (service *Service) copyAddressOf(ctx context.Context, username string) (CopyAddress, error) {
	var copyTo CopyAddress
	const query = "SELECT is_on, address FROM message_copy_addresses WHERE username = ?"
	err := service.database.QueryRowContext(ctx, query, username).Scan(&copyTo.IsOn, &copyTo.Address)
	if errors.Is(err, sql.ErrNoRows) {
		return CopyAddress{}, nil
	}
	if err != nil {
		return CopyAddress{}, fmt.Errorf("read the copy address of %s: %w", username, err)
	}
	return copyTo, nil
}

// answerersOf names who answers the tickets of a sender: its creator, or every admin for the
// ticket of a reseller, which the admins answer together.
func (service *Service) answerersOf(ctx context.Context, answerer sql.NullString) ([]string, error) {
	if answerer.Valid {
		return []string{answerer.String}, nil
	}
	everyone, err := service.accounts.All(ctx)
	if err != nil {
		return nil, err
	}
	var admins []string
	for _, account := range everyone {
		if account.Role == accounts.RoleAdmin {
			admins = append(admins, account.Username)
		}
	}
	return admins, nil
}
