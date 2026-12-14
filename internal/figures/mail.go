package figures

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"serverpanel/internal/mailqueue"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

// This file holds what the look writes of the mail: the queue's counts and the mail the accounts
// sent and that bounced in the server's row, each account's sent and bounced mail in its row of
// the day, the numbers of its messages so that a bounce later counts for it, and the place in
// Exim's log, all in the look's one transaction; then the accounts at the daily limit, which the
// mail queue holds; and what 055 reads back.

// mailSchema holds the numbers of the messages the accounts sent, kept 5 days, by which a bounce
// counts for the account whose message it was, whatever its envelope says.
const mailSchema = `
CREATE TABLE mail_arrivals (
	message  TEXT    PRIMARY KEY,
	username TEXT    NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	moment   INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
`

// mailLog is Exim's main log, under whose path log_positions keeps the place the looks stopped.
const mailLog = "/var/log/exim4/mainlog"

// mailWritten is what writing a look's mail found: the bounces that counted for an account, the
// accounts at the daily limit after the look, sorted by name, and those of them that reached it
// at this look.
type mailWritten struct {
	bounced   int64
	held      []string
	newlyHeld []string
}

// lookAtMail reads the mail from the place stored in Exim's log.
func (service *Service) lookAtMail(ctx context.Context) (mailqueue.Look, error) {
	var from rootapi.MailLogFields
	var inode int64
	err := service.database.QueryRowContext(ctx, "SELECT inode, position FROM log_positions WHERE log = ?", mailLog).Scan(&inode, &from.Offset)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return mailqueue.Look{}, fmt.Errorf("read the position in the mail log: %w", err)
	}
	from.Inode = uint64(inode)
	look, err := service.reach.LookAtMail(ctx, from)
	if err != nil {
		err = fmt.Errorf("read the mail: %w", err)
	}
	return look, err
}

// mailFigures are the server's figures of the mail a look read; the mail bounced follows when it
// is written.
func mailFigures(look mailqueue.Look, figures *Figures) {
	if look.IsQueueRead {
		figures[MailWaiting] = measured(int64(look.Waiting))
		figures[MailFrozen] = measured(int64(look.Frozen))
	}
	if look.IsLogRead {
		var sent int64
		for _, message := range look.Sent {
			sent += int64(message.Recipients)
		}
		figures[MailSent] = measured(sent)
	}
}

// writeMail adds what the accounts sent and what bounced to their days, keeps the messages'
// numbers and stores the place in the log, and answers the accounts at the daily limit of the
// look's day before and after. A day is that of the line's own moment; an account deleted since
// the read gets nothing.
func writeMail(ctx context.Context, database executor, moment time.Time, look mailqueue.Look) (mailWritten, error) {
	today := dayKey(moment)
	before, err := heldAccounts(ctx, database, today)
	if err != nil {
		return mailWritten{}, err
	}
	var written mailWritten
	if look.IsLogRead {
		if err := writeSent(ctx, database, moment.Location(), look.Sent); err != nil {
			return mailWritten{}, err
		}
		if written.bounced, err = writeBounces(ctx, database, moment.Location(), look.Bounces); err != nil {
			return mailWritten{}, err
		}
		const positionStatement = `INSERT INTO log_positions (log, inode, position) VALUES (?, ?, ?)
			ON CONFLICT (log) DO UPDATE SET inode = excluded.inode, position = excluded.position`
		if _, err := database.ExecContext(ctx, positionStatement, mailLog, int64(look.Position.Inode), look.Position.Offset); err != nil {
			return mailWritten{}, fmt.Errorf("store the position in the mail log: %w", err)
		}
	}
	if written.held, err = heldAccounts(ctx, database, today); err != nil {
		return mailWritten{}, err
	}
	for _, username := range written.held {
		if !slices.Contains(before, username) {
			written.newlyHeld = append(written.newlyHeld, username)
		}
	}
	return written, nil
}

// writeSent keeps each message's number with its account and adds its recipients to the
// account's mail sent of the day.
func writeSent(ctx context.Context, database executor, zone *time.Location, sent []mailqueue.Sent) error {
	const arrivalStatement = `INSERT INTO mail_arrivals (message, username, moment)
		SELECT ?, username, ? FROM accounts WHERE username = ?
		ON CONFLICT (message) DO NOTHING`
	const dayStatement = `INSERT INTO account_days (username, day, mail_sent)
		SELECT username, ?, ? FROM accounts WHERE username = ?
		ON CONFLICT (username, day) DO UPDATE SET mail_sent = mail_sent + excluded.mail_sent`
	for _, message := range sent {
		if _, err := database.ExecContext(ctx, arrivalStatement, message.Message, message.Moment.Unix(), message.Username); err != nil {
			return fmt.Errorf("keep the message %s of %s: %w", message.Message, message.Username, err)
		}
		if _, err := database.ExecContext(ctx, dayStatement, dayKey(message.Moment.In(zone)), message.Recipients, message.Username); err != nil {
			return fmt.Errorf("add the mail sent to the day of %s: %w", message.Username, err)
		}
	}
	return nil
}

// writeBounces adds each bounce of a kept number to its account's mail bounced of the day and
// answers how many counted.
func writeBounces(ctx context.Context, database executor, zone *time.Location, bounces []mailqueue.Bounce) (int64, error) {
	const statement = `INSERT INTO account_days (username, day, mail_bounced)
		SELECT username, ?, 1 FROM mail_arrivals WHERE message = ?
		ON CONFLICT (username, day) DO UPDATE SET mail_bounced = mail_bounced + 1`
	var counted int64
	for _, bounce := range bounces {
		result, err := database.ExecContext(ctx, statement, dayKey(bounce.Moment.In(zone)), bounce.Message)
		if err != nil {
			return 0, fmt.Errorf("count the bounce of %s: %w", bounce.Message, err)
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("count the bounce of %s: %w", bounce.Message, err)
		}
		counted += changed
	}
	return counted, nil
}

// heldAccounts are the accounts that sent monitorrules.MaxMailsPerDay mails or more on the day,
// by name.
func heldAccounts(ctx context.Context, database executor, day string) ([]string, error) {
	rows, err := database.QueryContext(ctx, "SELECT username FROM account_days WHERE day = ? AND mail_sent >= ? ORDER BY username", day, monitorrules.MaxMailsPerDay)
	if err != nil {
		return nil, fmt.Errorf("read the accounts at the daily limit of mail: %w", err)
	}
	defer rows.Close()
	held := []string{}
	for rows.Next() {
		var username string
		if err := rows.Scan(&username); err != nil {
			return nil, fmt.Errorf("read the accounts at the daily limit of mail: %w", err)
		}
		held = append(held, username)
	}
	return held, rows.Err()
}

// AccountMail is what an account sent on a day, in recipients, and how many addresses of its
// messages bounced that day.
type AccountMail struct {
	Username string
	Sent     int64
	Bounced  int64
}

// MailOfDay reads the accounts that sent or had a bounce on the day, the most sent first.
func (service *Service) MailOfDay(ctx context.Context, day time.Time) ([]AccountMail, error) {
	const query = `SELECT username, mail_sent, mail_bounced FROM account_days
		WHERE day = ? AND (mail_sent > 0 OR mail_bounced > 0) ORDER BY mail_sent DESC, username`
	rows, err := service.database.QueryContext(ctx, query, dayKey(day))
	if err != nil {
		return nil, fmt.Errorf("read the mail of the accounts: %w", err)
	}
	defer rows.Close()
	var mail []AccountMail
	for rows.Next() {
		var account AccountMail
		if err := rows.Scan(&account.Username, &account.Sent, &account.Bounced); err != nil {
			return nil, fmt.Errorf("read the mail of the accounts: %w", err)
		}
		mail = append(mail, account)
	}
	return mail, rows.Err()
}

// MailHour is an hour of the clock with the mail the accounts sent in it.
type MailHour struct {
	Start time.Time
	Sent  int64
}

// BusiestMailHour is the hour of the day, from its minute rows, in which the accounts sent the
// most; the earliest of equal ones. isThere is false when nothing was sent that day.
func (service *Service) BusiestMailHour(ctx context.Context, day time.Time) (busiest MailHour, isThere bool, err error) {
	year, month, date := day.Date()
	start := time.Date(year, month, date, 0, 0, 0, 0, day.Location())
	end := start.AddDate(0, 0, 1)
	rows, err := service.database.QueryContext(ctx, "SELECT moment, mail_sent FROM server_minutes WHERE moment >= ? AND moment < ? AND mail_sent > 0 ORDER BY moment", start.Unix(), end.Unix())
	if err != nil {
		return MailHour{}, false, fmt.Errorf("read the mail sent per hour: %w", err)
	}
	defer rows.Close()
	var hours []MailHour
	for rows.Next() {
		var moment, sent int64
		if err := rows.Scan(&moment, &sent); err != nil {
			return MailHour{}, false, fmt.Errorf("read the mail sent per hour: %w", err)
		}
		local := time.Unix(moment, 0).In(day.Location())
		hourStart := time.Date(year, month, date, local.Hour(), 0, 0, 0, day.Location())
		if len(hours) == 0 || !hours[len(hours)-1].Start.Equal(hourStart) {
			hours = append(hours, MailHour{Start: hourStart})
		}
		hours[len(hours)-1].Sent += sent
	}
	if err := rows.Err(); err != nil {
		return MailHour{}, false, fmt.Errorf("read the mail sent per hour: %w", err)
	}
	for _, hour := range hours {
		if !isThere || hour.Sent > busiest.Sent {
			busiest, isThere = hour, true
		}
	}
	return busiest, isThere, nil
}
