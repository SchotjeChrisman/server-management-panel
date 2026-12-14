package certificates

import (
	"context"
	"fmt"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
)

// This file holds the tries of Let's Encrypt the panel counts, and the two brakes on the tries
// people start. A try counts once request_certificate was sent and certbot could start; a request
// that ended before that sent Let's Encrypt nothing.

const (
	// maxPersonTriesPerDomain is Let's Encrypt's own bound of 5 certificates for the same names in
	// 7 days.
	maxPersonTriesPerDomain  = 5
	domainTriesCountedOver   = 7 * 24 * time.Hour
	maxPersonTriesPerAccount = 10
	accountTriesCountedOver  = time.Hour
	triesKept                = domainTriesCountedOver
	dayLayout                = "2 January 2006"
	timeLayout               = "15:04"
	personTriesOfDomain      = "domain = ? AND by_person = 1"
	personTriesOfAccount     = "username = ? AND by_person = 1"
	// serverTries is the domain the tries for the hostname are noted under: none.
	serverTries = ""
)

// noteSentTry counts a try for a domain under its account at the moment now; byPerson says a
// person started it.
func (service *Service) noteSentTry(ctx context.Context, domain sites.Domain, byPerson bool) error {
	_, err := service.database.ExecContext(ctx, "INSERT INTO certificate_tries (domain, username, tried, by_person) VALUES (?, ?, ?, ?)",
		domain.Name, domain.Username, service.now().Unix(), byPerson)
	return err
}

// checkPersonBrakes refuses a try a person starts for a domain when people had Let's Encrypt
// asked 5 times for it in the last 7 days, or 10 times for the domains of its account in the
// last hour. The second keeps one account with many domains from spending the root service's
// starts of certbot for everyone.
func (service *Service) checkPersonBrakes(ctx context.Context, domain sites.Domain) error {
	if err := service.checkWeekBrake(ctx, domain.Name, domain.Name); err != nil {
		return err
	}
	ofAccount, err := service.triesSince(ctx, personTriesOfAccount, domain.Username, service.now().Add(-accountTriesCountedOver))
	if err != nil {
		return err
	}
	if len(ofAccount) >= maxPersonTriesPerAccount {
		freed := ofAccount[len(ofAccount)-maxPersonTriesPerAccount].Add(accountTriesCountedOver)
		return &accounts.FieldError{Message: fmt.Sprintf("Let's Encrypt was asked %d times for this account in the last hour. Try again at %s.",
			maxPersonTriesPerAccount, freed.In(time.Local).Format(timeLayout))}
	}
	return nil
}

// checkWeekBrake refuses a try a person starts when people had Let's Encrypt asked 5 times in
// the last 7 days for the same certificate: of a domain, or of the server, whose tries are noted
// without a domain. shownName is what the refusal calls it.
func (service *Service) checkWeekBrake(ctx context.Context, domain, shownName string) error {
	tries, err := service.triesSince(ctx, personTriesOfDomain, domain, service.now().Add(-domainTriesCountedOver))
	if err != nil {
		return err
	}
	if len(tries) < maxPersonTriesPerDomain {
		return nil
	}
	freed := tries[len(tries)-maxPersonTriesPerDomain].Add(domainTriesCountedOver)
	return &accounts.FieldError{Message: fmt.Sprintf("Let's Encrypt was asked %d times for %s in the last 7 days. Try again on %s.",
		maxPersonTriesPerDomain, shownName, freed.In(time.Local).Format(dayLayout))}
}

// triesSince returns the moments of the tries that match condition, a constant of this file,
// after start, oldest first.
func (service *Service) triesSince(ctx context.Context, condition, value string, start time.Time) ([]time.Time, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT tried FROM certificate_tries WHERE "+condition+" AND tried > ? ORDER BY tried", value, start.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var moments []time.Time
	for rows.Next() {
		var tried int64
		if err := rows.Scan(&tried); err != nil {
			return nil, err
		}
		moments = append(moments, time.Unix(tried, 0))
	}
	return moments, rows.Err()
}

// RemoveOldTries forgets the tries that no brake counts any more. Call it once a day.
func (service *Service) RemoveOldTries(ctx context.Context) error {
	_, err := service.database.ExecContext(ctx, "DELETE FROM certificate_tries WHERE tried <= ?", service.now().Add(-triesKept).Unix())
	return err
}
