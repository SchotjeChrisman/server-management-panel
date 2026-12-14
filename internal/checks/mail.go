package checks

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/monitorrules"
)

// mailWindow is the time the brake on users' check mails counts over.
const mailWindow = time.Hour

// mailCounts counts users' check mails in memory: those of all users together over the last
// hour, held to monitorrules.MaxUserCheckMailsPerHour so that the root service's brake on the
// panel's mails keeps room for everything else, and those of each check over its day.
type mailCounts struct {
	lock  sync.Mutex
	sent  []time.Time
	ofDay map[int64]dayCount
}

type dayCount struct {
	day   string
	count int
}

// What the counts let a mail do.
type mailRoom int

const (
	mayBeSent mailRoom = iota
	// overDay: the check has sent its mails of the day; the mail is dropped.
	overDay
	// overHour: all users' checks have sent their mails of the hour; the mail is held back,
	// which its check shows.
	overHour
)

func newMailCounts() *mailCounts {
	return &mailCounts{ofDay: map[int64]dayCount{}}
}

// take counts a mail of the check at the moment when there is room for it.
func (counts *mailCounts) take(check int64, moment time.Time) mailRoom {
	counts.lock.Lock()
	defer counts.lock.Unlock()
	day := moment.Format(time.DateOnly)
	ofDay := counts.ofDay[check]
	if ofDay.day != day {
		ofDay = dayCount{day: day}
	}
	if ofDay.count >= monitorrules.MaxCheckMailsPerDay {
		return overDay
	}
	for len(counts.sent) > 0 && moment.Sub(counts.sent[0]) >= mailWindow {
		counts.sent = counts.sent[1:]
	}
	if len(counts.sent) >= monitorrules.MaxUserCheckMailsPerHour {
		return overHour
	}
	counts.sent = append(counts.sent, moment)
	ofDay.count++
	counts.ofDay[check] = ofDay
	return mayBeSent
}

// checkMail is one mail about a check. isAboutDown and isAboutUp say what a mail held back was
// about; the certificate's mail is about neither.
type checkMail struct {
	subject, text          string
	isAboutDown, isAboutUp bool
}

// tellOwner mails the owner of a user's check what the run changed, to the account's own
// address, unless the account turned that off. A user's check opens no alert.
func (service *Service) tellOwner(ctx context.Context, check Check, changed change, moment time.Time) error {
	mails := mailsOf(check, changed, moment)
	if !check.Owner.IsUser() || len(mails) == 0 {
		return nil
	}
	isOn, err := service.IsMailOn(ctx, check.Owner.Username)
	if err != nil || !isOn {
		return err
	}
	var failures []error
	for _, mail := range mails {
		failures = append(failures, service.send(ctx, check, mail, moment))
	}
	return errors.Join(failures...)
}

// send sends one mail when the counts have room for it. A mail the brake holds back is not sent
// later; its moment stays on the check until a later mail of it is sent.
func (service *Service) send(ctx context.Context, check Check, mail checkMail, moment time.Time) error {
	switch service.mails.take(check.Number, moment) {
	case overDay:
		return nil
	case overHour:
		if !mail.isAboutDown && !mail.isAboutUp {
			return nil
		}
		_, err := service.database.ExecContext(ctx, "UPDATE checks SET mail_held_at = ?, mail_held_was_down = ? WHERE number = ?", moment.Unix(), mail.isAboutDown, check.Number)
		return err
	}
	if err := service.reach.SendMail(ctx, check.Owner.Username, mail.subject, mail.text); err != nil {
		return fmt.Errorf("mail %s about check %s: %w", check.Owner.Username, check.Name, err)
	}
	_, err := service.database.ExecContext(ctx, "UPDATE checks SET mail_held_at = 0 WHERE number = ?", check.Number)
	return err
}

// mailsOf are the mails a run's change makes, from fixed sentences, the check's name and figures
// of the panel's own.
func mailsOf(check Check, changed change, moment time.Time) []checkMail {
	asks := check.Name + " asks " + check.Watches() + ". "
	var mails []checkMail
	if changed.isDown {
		mails = append(mails, checkMail{
			subject:     check.Name + " is down",
			text:        asks + "It counts as down since " + moment.Format(clockLayout) + ": " + check.State.LastResult.Failure.Text(check.Address.Host) + ".\n\nYou get another mail when it answers again.",
			isAboutDown: true,
		})
	}
	if changed.isUpAgain {
		mails = append(mails, checkMail{
			subject:   check.Name + " answers again",
			text:      asks + "It answers again since " + moment.Format(clockLayout) + ", after " + carerules.DurationText(changed.downFor) + " down.",
			isAboutUp: true,
		})
	}
	if changed.isCertificateShort && check.WarnsOfCertificate {
		ends := check.State.CertificateEnds
		mails = append(mails, checkMail{
			subject: "The certificate of " + check.Address.Host + " has " + DaysLeftText(ends, moment),
			text:    asks + "The certificate the site gave ends on " + ends.Format(dateLayout) + ".",
		})
	}
	return mails
}

// How the mails and the pages write a moment.
const (
	clockLayout = "15:04"
	dateLayout  = "2 January"
)

// DaysLeftText is how long a certificate that ends then has at the moment: "12 days left", "1
// day left", "Ran out".
func DaysLeftText(ends, moment time.Time) string {
	days := int(ends.Sub(moment) / (24 * time.Hour))
	switch {
	case ends.Before(moment):
		return "Ran out"
	case days == 1:
		return "1 day left"
	}
	return strconv.Itoa(days) + " days left"
}
