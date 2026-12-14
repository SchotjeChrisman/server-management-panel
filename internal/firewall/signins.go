package firewall

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"
)

// This file holds the panel's sign-ins that succeeded and what Sign-in attempts (056) reads: the
// failures of today and of a usual day, the blocks made after failures, the sign-ins of today, each
// service's figures and the addresses with the most failures today.

const (
	// minWholeDaysForUsualDay is the fewest whole days "A usual day" is the median of.
	minWholeDaysForUsualDay = 7
	// MostFailingAddresses is how many addresses with the most failures 056 lists.
	MostFailingAddresses = 50
	// triedNamesShown is how many kept names a row's "Tried as" names.
	triedNamesShown = 3
)

// NotePanelSignIn stores a sign-in to the panel that succeeded, with whether the second step was
// asked. An account deleted since stores nothing.
func (service *Service) NotePanelSignIn(ctx context.Context, username string, moment time.Time, isSecondStepAsked bool) error {
	const statement = "INSERT INTO panel_sign_ins (moment, username, second_step) SELECT ?, username, ? FROM accounts WHERE username = ?"
	if _, err := service.database.ExecContext(ctx, statement, moment.Unix(), isSecondStepAsked, username); err != nil {
		return fmt.Errorf("store the sign-in of %s: %w", username, err)
	}
	return nil
}

// FailuresSince adds up the tries of every service's failed sign-ins from the moment on, for the
// alert rule "Failed sign-ins".
func (service *Service) FailuresSince(ctx context.Context, moment time.Time) (int64, error) {
	var tries int64
	if err := service.database.QueryRowContext(ctx, "SELECT COALESCE(sum(tries), 0) FROM sign_in_failures WHERE moment >= ?", moment.Unix()).Scan(&tries); err != nil {
		return 0, fmt.Errorf("count the failed sign-ins: %w", err)
	}
	return tries, nil
}

// SignInAttempts is what Sign-in attempts shows.
type SignInAttempts struct {
	// FailedToday adds up the tries of today on every service.
	FailedToday int
	// UsualDay is the median of the whole days the table holds, while HasUsualDay: it holds at
	// least minWholeDaysForUsualDay of them.
	UsualDay    int
	HasUsualDay bool
	// BlockedNow counts the blocks made after failed sign-ins that have not run out.
	BlockedNow int
	// SignedInToday counts the panel's sign-ins today, People the accounts that made them and
	// PeopleWithSecondStep those of them that were asked the second step.
	SignedInToday        int
	People               int
	PeopleWithSecondStep int
	// Services are the five in the order of ServiceKinds.
	Services []ServiceAttempts
	// Addresses are those with the most failures today on one service, the most first.
	Addresses []AddressAttempts
}

// ServiceAttempts is a service's failures today, the addresses they came from and the addresses
// blocked now after failures on it.
type ServiceAttempts struct {
	Kind        Kind
	FailedToday int
	Addresses   int
	Blocked     int
}

// AddressAttempts is an address's failures today on one service: the address as failures are
// counted under it, the kept names tried (at most triedNamesShown, by name) and whether names that
// were not kept were tried too, the tries, the last one, and the end of a block that holds the
// address; the zero time: none.
type AddressAttempts struct {
	Address        string
	Kind           Kind
	Names          []string
	HasUnkeptNames bool
	Failures       int
	LastTried      time.Time
	BlockedUntil   time.Time
}

// SignInAttempts reads what Sign-in attempts shows.
func (service *Service) SignInAttempts(ctx context.Context) (SignInAttempts, error) {
	today := service.startOfToday()
	var attempts SignInAttempts
	var err error
	if attempts.UsualDay, attempts.HasUsualDay, err = service.usualDay(ctx, today); err != nil {
		return SignInAttempts{}, err
	}
	const blockedQuery = "SELECT count(*) FROM blocked_addresses WHERE kind != ? AND until > ?"
	if err := service.database.QueryRowContext(ctx, blockedQuery, string(KindHand), service.now().Unix()).Scan(&attempts.BlockedNow); err != nil {
		return SignInAttempts{}, fmt.Errorf("count the blocks after failed sign-ins: %w", err)
	}
	const signedInQuery = `SELECT count(*), count(DISTINCT username), count(DISTINCT CASE WHEN second_step THEN username END)
		FROM panel_sign_ins WHERE moment >= ?`
	if err := service.database.QueryRowContext(ctx, signedInQuery, today.Unix()).Scan(&attempts.SignedInToday, &attempts.People, &attempts.PeopleWithSecondStep); err != nil {
		return SignInAttempts{}, fmt.Errorf("count the sign-ins of today: %w", err)
	}
	for _, kind := range ServiceKinds {
		serviceAttempts, err := service.serviceAttempts(ctx, kind, today)
		if err != nil {
			return SignInAttempts{}, err
		}
		attempts.FailedToday += serviceAttempts.FailedToday
		attempts.Services = append(attempts.Services, serviceAttempts)
	}
	if attempts.Addresses, err = service.mostFailingAddresses(ctx, today); err != nil {
		return SignInAttempts{}, err
	}
	return attempts, nil
}

func (service *Service) serviceAttempts(ctx context.Context, kind Kind, today time.Time) (ServiceAttempts, error) {
	attempts := ServiceAttempts{Kind: kind}
	const failuresQuery = "SELECT coalesce(sum(tries), 0), count(DISTINCT address) FROM sign_in_failures WHERE service = ? AND moment >= ?"
	if err := service.database.QueryRowContext(ctx, failuresQuery, string(kind), today.Unix()).Scan(&attempts.FailedToday, &attempts.Addresses); err != nil {
		return ServiceAttempts{}, fmt.Errorf("count the failed %s sign-ins of today: %w", kind, err)
	}
	const blockedQuery = "SELECT count(*) FROM blocked_addresses WHERE kind = ? AND until > ?"
	if err := service.database.QueryRowContext(ctx, blockedQuery, string(kind), service.now().Unix()).Scan(&attempts.Blocked); err != nil {
		return ServiceAttempts{}, fmt.Errorf("count the blocks after failed %s sign-ins: %w", kind, err)
	}
	return attempts, nil
}

// usualDay is the median of the tries of each whole day the table holds: the days after the day
// of its oldest row up to yesterday, a day without failures counting 0. With fewer than
// minWholeDaysForUsualDay of them there is none. Of an even number of days the median is the
// average of the two in the middle, rounded down.
func (service *Service) usualDay(ctx context.Context, today time.Time) (int, bool, error) {
	var oldest sql.NullInt64
	if err := service.database.QueryRowContext(ctx, "SELECT min(moment) FROM sign_in_failures").Scan(&oldest); err != nil {
		return 0, false, fmt.Errorf("read the oldest failed sign-in: %w", err)
	}
	if !oldest.Valid {
		return 0, false, nil
	}
	oldestDay := time.Unix(oldest.Int64, 0).In(today.Location())
	year, month, day := oldestDay.Date()
	var tries []int
	for start := time.Date(year, month, day+1, 0, 0, 0, 0, today.Location()); start.Before(today); start = start.AddDate(0, 0, 1) {
		var count int
		const query = "SELECT coalesce(sum(tries), 0) FROM sign_in_failures WHERE moment >= ? AND moment < ?"
		if err := service.database.QueryRowContext(ctx, query, start.Unix(), start.AddDate(0, 0, 1).Unix()).Scan(&count); err != nil {
			return 0, false, fmt.Errorf("count the failed sign-ins of %s: %w", start.Format(time.DateOnly), err)
		}
		tries = append(tries, count)
	}
	if len(tries) < minWholeDaysForUsualDay {
		return 0, false, nil
	}
	slices.Sort(tries)
	middle := len(tries) / 2
	if len(tries)%2 == 1 {
		return tries[middle], true, nil
	}
	return (tries[middle-1] + tries[middle]) / 2, true, nil
}

// mostFailingAddresses are the addresses with the most tries today on one service, each with the
// names tried and the block that holds it.
func (service *Service) mostFailingAddresses(ctx context.Context, today time.Time) ([]AddressAttempts, error) {
	const query = `SELECT failures.address, failures.service, sum(failures.tries) AS tries, max(failures.moment), coalesce(blocks.until, 0)
		FROM sign_in_failures AS failures LEFT JOIN blocked_addresses AS blocks ON blocks.address = failures.address AND blocks.until > ?
		WHERE failures.moment >= ?
		GROUP BY failures.address, failures.service
		ORDER BY tries DESC, max(failures.moment) DESC, failures.address
		LIMIT ?`
	rows, err := service.database.QueryContext(ctx, query, service.now().Unix(), today.Unix(), MostFailingAddresses)
	if err != nil {
		return nil, fmt.Errorf("read the addresses with the most failed sign-ins: %w", err)
	}
	defer rows.Close()
	var addresses []AddressAttempts
	for rows.Next() {
		var address AddressAttempts
		var lastTried, blockedUntil int64
		if err := rows.Scan(&address.Address, &address.Kind, &address.Failures, &lastTried, &blockedUntil); err != nil {
			return nil, fmt.Errorf("read the addresses with the most failed sign-ins: %w", err)
		}
		address.LastTried = time.Unix(lastTried, 0)
		if blockedUntil > 0 {
			address.BlockedUntil = time.Unix(blockedUntil, 0)
		}
		addresses = append(addresses, address)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the addresses with the most failed sign-ins: %w", err)
	}
	rows.Close()
	for index := range addresses {
		if err := service.readTriedNames(ctx, &addresses[index], today); err != nil {
			return nil, err
		}
	}
	return addresses, nil
}

// readTriedNames reads the kept names an address tried today on its service and whether it tried
// names that were not kept.
func (service *Service) readTriedNames(ctx context.Context, address *AddressAttempts, today time.Time) error {
	const query = `SELECT DISTINCT name FROM sign_in_failures WHERE address = ? AND service = ? AND moment >= ? ORDER BY name`
	rows, err := service.database.QueryContext(ctx, query, address.Address, string(address.Kind), today.Unix())
	if err != nil {
		return fmt.Errorf("read the names tried from %s: %w", address.Address, err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return fmt.Errorf("read the names tried from %s: %w", address.Address, err)
		}
		switch {
		case name == "":
			address.HasUnkeptNames = true
		case len(address.Names) < triedNamesShown:
			address.Names = append(address.Names, name)
		}
	}
	return rows.Err()
}
