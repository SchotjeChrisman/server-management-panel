package firewall

import (
	"context"
	"database/sql"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

var failureWindow = carerules.FailureWindowSeconds * time.Second

// NotePanelFailure stores a failed sign-in on the panel that the sign-in brake counted, from
// the address it is counted under, and blocks that address until blockedUntil when the brake
// refuses it from now on; the zero time: the brake does not. watch gives the block's Activity
// entry.
func (service *Service) NotePanelFailure(ctx context.Context, address netip.Addr, moment, blockedUntil time.Time, watch Watch) error {
	key := carerules.AddressKey(address)
	if err := service.storeFailures(ctx, KindPanel, []failure{{address: key, moment: moment}}); err != nil {
		return err
	}
	if blockedUntil.IsZero() {
		return nil
	}
	return service.blockAutomatically(ctx, watch, KindPanel, key, blockedUntil)
}

// Look is the firewall's part of the look every minute: the rows of blocks that ran out go, the
// failed FTP sign-ins since the last one known are read and stored, and an address that reaches
// Administrator settings' number of them within carerules.FailureWindowSeconds is blocked for
// carerules.AutomaticBlockSeconds. watch gives the Activity entry of each block.
func (service *Service) Look(ctx context.Context, watch Watch) error {
	if err := service.removeEnded(ctx); err != nil {
		return err
	}
	since, err := service.lastFailure(ctx, KindFTP)
	if err != nil {
		return err
	}
	for {
		read, err := service.rootService.ReadFTPSignInFailures(ctx, rootapi.FTPSignInFailuresFields{Since: since.Unix()})
		if err != nil {
			return fmt.Errorf("read the failed FTP sign-ins: %w", err)
		}
		failures := failuresOf(read.Failures)
		if err := service.storeFailures(ctx, KindFTP, failures); err != nil {
			return err
		}
		if err := service.blockAfterFTPFailures(ctx, watch, failures); err != nil {
			return err
		}
		if !read.HasMore || len(failures) == 0 {
			return nil
		}
		// The root service answers failures after since only, so each read moves on.
		since = failures[len(failures)-1].moment
	}
}

// failure is a failed sign-in from the address it is counted under.
type failure struct {
	address netip.Addr
	moment  time.Time
}

// failuresOf takes the failures the root service read. An address it could not have parsed is
// left out.
func failuresOf(read []rootapi.FTPSignInFailure) []failure {
	var failures []failure
	for _, each := range read {
		address, err := netip.ParseAddr(each.Address)
		if err != nil {
			continue
		}
		failures = append(failures, failure{address: carerules.AddressKey(address), moment: time.Unix(each.MomentUnix, 0)})
	}
	return failures
}

// lastFailure is the moment of the newest failed sign-in of a service the panel knows, and when
// it knows none, the start of the window that counts.
func (service *Service) lastFailure(ctx context.Context, kind Kind) (time.Time, error) {
	var newest sql.NullInt64
	if err := service.database.QueryRowContext(ctx, "SELECT max(moment) FROM sign_in_failures WHERE service = ?", string(kind)).Scan(&newest); err != nil {
		return time.Time{}, fmt.Errorf("read the newest failed sign-in: %w", err)
	}
	if !newest.Valid {
		return service.now().Add(-failureWindow), nil
	}
	return time.Unix(newest.Int64, 0), nil
}

// blockAfterFTPFailures blocks each address of the failures that has as many within the window
// as Administrator settings allows.
func (service *Service) blockAfterFTPFailures(ctx context.Context, watch Watch, failures []failure) error {
	var looked []netip.Addr
	limit := service.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	now := service.now()
	for _, failure := range failures {
		if slices.Contains(looked, failure.address) {
			continue
		}
		looked = append(looked, failure.address)
		count, err := service.countFailures(ctx, KindFTP, failure.address, now.Add(-failureWindow))
		if err != nil {
			return err
		}
		if count < limit {
			continue
		}
		until := now.Add(carerules.AutomaticBlockSeconds * time.Second)
		if err := service.blockAutomatically(ctx, watch, KindFTP, failure.address, until); err != nil {
			return err
		}
	}
	return nil
}

// storeFailures stores failed sign-ins of a service, and lets the oldest rows go past
// carerules.MaxSignInFailures.
func (service *Service) storeFailures(ctx context.Context, kind Kind, failures []failure) error {
	if len(failures) == 0 {
		return nil
	}
	return inTransaction(ctx, service.database, "store the failed sign-ins", func(transaction *sql.Tx) error {
		for _, failure := range failures {
			const statement = "INSERT INTO sign_in_failures (service, address, moment) VALUES (?, ?, ?)"
			if _, err := transaction.ExecContext(ctx, statement, string(kind), failure.address.String(), failure.moment.Unix()); err != nil {
				return err
			}
		}
		const statement = `DELETE FROM sign_in_failures WHERE rowid IN (
			SELECT rowid FROM sign_in_failures ORDER BY moment, rowid
			LIMIT max(0, (SELECT count(*) FROM sign_in_failures) - ?))`
		_, err := transaction.ExecContext(ctx, statement, carerules.MaxSignInFailures)
		return err
	})
}

// countFailures counts the failed sign-ins of a service from an address after a moment.
func (service *Service) countFailures(ctx context.Context, kind Kind, address netip.Addr, after time.Time) (int, error) {
	const query = "SELECT count(*) FROM sign_in_failures WHERE address = ? AND service = ? AND moment > ?"
	var count int
	if err := service.database.QueryRowContext(ctx, query, address.String(), string(kind), after.Unix()).Scan(&count); err != nil {
		return 0, fmt.Errorf("count the failed sign-ins from %s: %w", address, err)
	}
	return count, nil
}

// failuresToday counts the failed sign-ins of a block's kind from its address today, for its
// reason; a block by hand has none.
func (service *Service) failuresToday(ctx context.Context, block Block) (int, error) {
	if block.Kind == KindHand {
		return 0, nil
	}
	now := service.now()
	year, month, day := now.Date()
	startOfToday := time.Date(year, month, day, 0, 0, 0, 0, now.Location())
	return service.countFailures(ctx, block.Kind, netip.MustParseAddr(block.Address), startOfToday.Add(-time.Second))
}

// RemoveOldFailures removes the failed sign-ins older than they are kept; the count of usage at
// 00:10 calls it.
func (service *Service) RemoveOldFailures(ctx context.Context) error {
	oldestKept := service.now().AddDate(0, 0, -carerules.SignInFailuresKeptDays)
	if _, err := service.database.ExecContext(ctx, "DELETE FROM sign_in_failures WHERE moment < ?", oldestKept.Unix()); err != nil {
		return fmt.Errorf("remove the old failed sign-ins: %w", err)
	}
	return nil
}
