package usage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
)

// This file holds the step "Apply the limits" of the count. It works on the running month, the
// month of the day after the counted day: the count at 00:10 on the 1st, which counts the old
// month's last day, compares nothing of the old month. It first lets in who was suspended for an
// earlier month, and every reseller it suspended while Administrator settings no longer
// suspends resellers, then suspends a user above its bandwidth limit, and a reseller above it (its
// users' bandwidth included) while Administrator settings says so, and then sends the warnings
// at the marks (marks.go). An admin has no limits, and an empty limit is unlimited.

// applyLimits is the step "Apply the limits" of the count of day. Every account is looked at
// also when one failed; the step fails at its end with what went wrong.
func (service *Service) applyLimits(ctx context.Context, day time.Time) ([]string, error) {
	month := startOfMonth(day.AddDate(0, 0, 1))
	output, err := service.letInAfterTheirMonth(ctx, monthKey(month))
	if err != nil {
		return output, err
	}
	if !service.reach.IsSuspendingResellers() {
		lines, err := service.LetInResellers(ctx)
		output = append(output, lines...)
		if err != nil {
			return output, err
		}
	}
	figures, err := service.figuresOfMonth(ctx, month)
	if err != nil {
		return output, err
	}
	all, err := service.accounts.All(ctx)
	if err != nil {
		return output, err
	}
	stored, err := service.readMarks(ctx)
	if err != nil {
		return output, err
	}
	var failures []error
	for _, account := range all {
		if account.Role == accounts.RoleAdmin || account.NotFinished {
			continue
		}
		used := figures.Of(account.Username)
		line, err := service.applyBandwidthLimit(ctx, account, used.Bandwidth, monthKey(month))
		if line != "" {
			output = append(output, line)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("the bandwidth limit of %s: %w", account.Username, err))
		}
		lines, err := service.warnAtMarks(ctx, account, used, monthKey(month), stored[account.Username])
		output = append(output, lines...)
		if err != nil {
			failures = append(failures, fmt.Errorf("the warnings of %s: %w", account.Username, err))
		}
	}
	return output, errors.Join(failures...)
}

// bandwidthSuspension is a row of bandwidth_suspensions: an account the count suspended for a
// month. isLifted says a person let it in since.
type bandwidthSuspension struct {
	username string
	month    string
	isLifted bool
}

// letInAfterTheirMonth lets in every account the count suspended in a month before month and
// removes its row.
func (service *Service) letInAfterTheirMonth(ctx context.Context, month string) ([]string, error) {
	suspensions, err := service.readSuspensions(ctx)
	if err != nil {
		return nil, err
	}
	var earlier []bandwidthSuspension
	for _, each := range suspensions {
		if each.month < month {
			earlier = append(earlier, each)
		}
	}
	return service.letIn(ctx, earlier, "a new month began", "after its month")
}

// LetInResellers lets in every reseller the count suspended and a person has not let in, and
// removes its row: while Administrator settings does not suspend resellers, the count keeps no
// such suspension. A save of the setting that turns it off calls it, and so does each count while
// it is off. A suspension a person made has no row and stays.
func (service *Service) LetInResellers(ctx context.Context) ([]string, error) {
	suspensions, err := service.readSuspensions(ctx)
	if err != nil {
		return nil, err
	}
	var resellers []bandwidthSuspension
	for _, each := range suspensions {
		if each.isLifted {
			// Its account is in already, and the row keeps the count away from it for the month.
			continue
		}
		account, found, err := service.accounts.Account(ctx, each.username)
		if err != nil {
			return nil, err
		}
		if found && account.Role == accounts.RoleReseller {
			resellers = append(resellers, each)
		}
	}
	return service.letIn(ctx, resellers, "resellers are no longer suspended for bandwidth", "while resellers are not suspended")
}

func (service *Service) readSuspensions(ctx context.Context) ([]bandwidthSuspension, error) {
	var suspensions []bandwidthSuspension
	err := service.eachRow(ctx, func(rows *sql.Rows) error {
		var found bandwidthSuspension
		if err := rows.Scan(&found.username, &found.month, &found.isLifted); err != nil {
			return err
		}
		suspensions = append(suspensions, found)
		return nil
	}, "SELECT username, month, lifted FROM bandwidth_suspensions ORDER BY username")
	if err != nil {
		return nil, fmt.Errorf("read the suspensions for bandwidth: %w", err)
	}
	return suspensions, nil
}

// letIn lets in the account of each suspension and removes its row; why ends the line of each
// account let in, and when names the moment in an error. A row a person lifted goes without
// more: the account is in already. A row whose account could not be let in stays, so the next
// count tries again.
func (service *Service) letIn(ctx context.Context, suspensions []bandwidthSuspension, why, when string) ([]string, error) {
	var output []string
	var failures []error
	for _, each := range suspensions {
		if !each.isLifted {
			hasChanged, err := service.reach.SetSuspended(ctx, each.username, false)
			if err != nil {
				failures = append(failures, fmt.Errorf("let in %s %s: %w", each.username, when, err))
				continue
			}
			if hasChanged {
				output = append(output, "Let in "+each.username+": "+why+".")
			}
		}
		if err := service.removeSuspension(ctx, each.username); err != nil {
			failures = append(failures, err)
		}
	}
	return output, errors.Join(failures...)
}

// applyBandwidthLimit suspends an account whose bandwidth of the month is above its limit, with
// a row that remembers the month. It leaves alone a reseller while resellers are not
// suspended, an account suspended already, and one that has a row of this month: it was
// suspended for it before, or a person let it in.
func (service *Service) applyBandwidthLimit(ctx context.Context, account accounts.Account, used Figure, month string) (string, error) {
	limit := account.Limits.BandwidthMB
	if limit.Unlimited || used.Bytes <= limit.Value*carerules.BytesPerMegabyte {
		return "", nil
	}
	if account.Suspended || (account.Role == accounts.RoleReseller && !service.reach.IsSuspendingResellers()) {
		return "", nil
	}
	isNew, err := service.addSuspension(ctx, account.Username, month)
	if err != nil || !isNew {
		return "", err
	}
	// The row is there before the mark, so that a person who lets the account in at once
	// finds it to lift.
	hasChanged, err := service.reach.SetSuspended(ctx, account.Username, true)
	if !hasChanged {
		return "", errors.Join(err, service.removeSuspension(ctx, account.Username))
	}
	return "Suspended " + account.Username + " until next month: " + used.OfLimitText(limit) + " of bandwidth.", err
}

// addSuspension writes the row of a suspension for bandwidth; isNew is false when the account
// has one already.
func (service *Service) addSuspension(ctx context.Context, username, month string) (isNew bool, err error) {
	const statement = `INSERT INTO bandwidth_suspensions (username, month, lifted) VALUES (?, ?, 0)
		ON CONFLICT (username) DO NOTHING`
	result, err := service.database.ExecContext(ctx, statement, username, month)
	if err != nil {
		return false, fmt.Errorf("write the suspension of %s for bandwidth: %w", username, err)
	}
	added, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("write the suspension of %s for bandwidth: %w", username, err)
	}
	return added > 0, nil
}

func (service *Service) removeSuspension(ctx context.Context, username string) error {
	if _, err := service.database.ExecContext(ctx, "DELETE FROM bandwidth_suspensions WHERE username = ?", username); err != nil {
		return fmt.Errorf("remove the suspension of %s for bandwidth: %w", username, err)
	}
	return nil
}

// NoteSuspensionByPerson is told that a person suspends or unsuspends an account. A person who
// suspends it takes over the count's suspension, which then lasts into the next month; one who
// lets it in lifts it, and the count leaves the account alone for the rest of that month.
func (service *Service) NoteSuspensionByPerson(ctx context.Context, username string, suspended bool) error {
	if suspended {
		return service.removeSuspension(ctx, username)
	}
	if _, err := service.database.ExecContext(ctx, "UPDATE bandwidth_suspensions SET lifted = 1 WHERE username = ?", username); err != nil {
		return fmt.Errorf("lift the suspension of %s for bandwidth: %w", username, err)
	}
	return nil
}
