package lostpassword

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
)

const (
	// tokenBytes is how much randomness a link carries.
	tokenBytes = 32
	// ResetPath is where a link leads, with the token behind it.
	ResetPath = "/reset-password/"
)

// mailLink mails a new link to the account a request names, when it has one coming: the username
// passes its rule, the account exists, is finished and not kept out, its address is one the mail
// server takes, the panel has a hostname, and neither the account nor the server has had its links
// of the hour. Only once the mail server took the message does the new link replace the account's
// older one and count for the account and the server; a request that sends nothing changes
// nothing.
func (service *Service) mailLink(ctx context.Context, waiting request) error {
	account, hasLinkComing, err := service.receiverOf(ctx, waiting)
	if err != nil || !hasLinkComing {
		return err
	}
	isBraked, err := service.isBraked(ctx, account.Username)
	if err != nil || isBraked {
		return err
	}
	token := newToken()
	subject, text := linkMessage(account.Username, waiting.panelAddress+ResetPath+token)
	if err := service.sendMail(ctx, account.Email, subject, text); err != nil {
		return fmt.Errorf("the link of %s: %w", account.Username, err)
	}
	return service.keepLink(ctx, account.Username, token)
}

// receiverOf returns the account a request names and whether a link may go to it.
func (service *Service) receiverOf(ctx context.Context, waiting request) (accounts.Account, bool, error) {
	if waiting.panelAddress == "" || rootapi.ValidUsername(waiting.username) != nil {
		return accounts.Account{}, false, nil
	}
	account, found, err := service.accounts.Account(ctx, waiting.username)
	if err != nil || !found || account.NotFinished {
		return accounts.Account{}, false, err
	}
	creator, err := service.accounts.Creator(ctx, account)
	if err != nil || accounts.KeptOut(account, creator) {
		return accounts.Account{}, false, err
	}
	return account, mailrules.CheckOutsideAddress(account.Email) == nil, nil
}

// isBraked says whether the account or the server has had all its links of the hour.
func (service *Service) isBraked(ctx context.Context, username string) (bool, error) {
	since := hourBefore(service.now())
	var ofAccount, ofServer int
	if err := service.database.QueryRowContext(ctx, countQuery+" AND name = ?", kindAccount, since, username).Scan(&ofAccount); err != nil {
		return false, fmt.Errorf("count the links of %s: %w", username, err)
	}
	if err := service.database.QueryRowContext(ctx, countQuery, kindAccount, since).Scan(&ofServer); err != nil {
		return false, fmt.Errorf("count the links of the server: %w", err)
	}
	return ofAccount >= maxAccountMails || ofServer >= maxServerMails, nil
}

func newToken() string {
	random := make([]byte, tokenBytes)
	// crypto/rand.Read never returns an error; it crashes the program instead.
	rand.Read(random)
	return base64.RawURLEncoding.EncodeToString(random)
}

func hashOf(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}

// linkMessage is the mail of a link.
func linkMessage(username, link string) (subject, text string) {
	subject = "Choose a new password"
	text = "Somebody asked for a new password for the account " + username + " of the panel.\n\n" +
		"To choose one, open this link within 1 hour:\n\n" + link + "\n\n" +
		"If that was not you, nothing needs to be done: the password stays as it is.\n"
	return subject, text
}

// keepLink stores a mailed link in place of the account's older one, and counts it for the
// account and the server.
func (service *Service) keepLink(ctx context.Context, username, token string) error {
	now := service.now()
	err := service.inTransaction(ctx, func(transaction *sql.Tx) error {
		if _, err := transaction.ExecContext(ctx, "DELETE FROM password_resets WHERE username = ?", username); err != nil {
			return err
		}
		const insert = "INSERT INTO password_resets (token_hash, username, ends) VALUES (?, ?, ?)"
		if _, err := transaction.ExecContext(ctx, insert, hashOf(token), username, now.Add(LinkWorks).Unix()); err != nil {
			return err
		}
		return writeRequest(ctx, transaction, kindAccount, username, now)
	})
	if err != nil {
		return fmt.Errorf("keep the link of %s: %w", username, err)
	}
	return nil
}
