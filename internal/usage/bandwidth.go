package usage

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
)

// This file holds the step "Read the logs": the root service counts the day's bytes per source
// and raw key, a domain or a username, and each key goes to the account that has that domain,
// pointer or username at this moment. What matches nothing is dropped and said in the step's
// output. A day's rows are written once, in one transaction with its mark logs_read, so a count
// done again never replaces rows that stand from logs that were rotated away since.

// rowKey is what a bandwidth row is kept under beside its day.
type rowKey struct {
	Username string
	Domain   string
	Source   string
}

// readLogs is the step "Read the logs" of a day.
func (service *Service) readLogs(ctx context.Context, day time.Time) ([]string, error) {
	isRead, err := service.areLogsRead(ctx, day)
	if err != nil {
		return nil, err
	}
	if isRead {
		return []string{"The logs of " + dayKey(day) + " were read by an earlier count."}, nil
	}
	read, err := service.rootService.ReadBandwidth(ctx, rootapi.BandwidthFields{Day: dayKey(day)})
	if err != nil {
		return nil, err
	}
	owners, err := service.reach.NameOwners(ctx)
	if err != nil {
		return nil, err
	}
	all, err := service.accounts.All(ctx)
	if err != nil {
		return nil, err
	}
	isAccount := map[string]bool{}
	for _, account := range all {
		isAccount[account.Username] = true
	}
	rows, droppedBytes := assignBandwidth(read.Entries, owners, isAccount)
	if err := service.storeBandwidth(ctx, day, rows); err != nil {
		return nil, err
	}
	return bandwidthOutput(rows, droppedBytes, read.BandwidthEnd), nil
}

// assignBandwidth gives each entry to its account and adds up the entries per row. An entry with
// a username counts for that account, and for its domain only when the account has that domain;
// one with a domain alone counts for the account that has the domain or the pointer, and for the
// site's domain. droppedBytes is the sum of the entries that match no account.
func assignBandwidth(entries []rootapi.BandwidthEntry, owners map[string]Owner, isAccount map[string]bool) (rows map[rowKey]int64, droppedBytes int64) {
	rows = map[rowKey]int64{}
	for _, entry := range entries {
		key, isAssigned := rowOf(entry, owners, isAccount)
		if !isAssigned {
			droppedBytes += entry.Bytes
			continue
		}
		rows[key] += entry.Bytes
	}
	return rows, droppedBytes
}

func rowOf(entry rootapi.BandwidthEntry, owners map[string]Owner, isAccount map[string]bool) (rowKey, bool) {
	if entry.Username != "" {
		if !isAccount[entry.Username] {
			return rowKey{}, false
		}
		key := rowKey{Username: entry.Username, Source: entry.Source}
		if owner, isOwned := owners[entry.Domain]; isOwned && owner.Username == entry.Username {
			key.Domain = owner.Domain
		}
		return key, true
	}
	owner, isOwned := owners[entry.Domain]
	if !isOwned {
		return rowKey{}, false
	}
	return rowKey{Username: owner.Username, Domain: owner.Domain, Source: entry.Source}, true
}

func (service *Service) areLogsRead(ctx context.Context, day time.Time) (bool, error) {
	var count int
	err := service.database.QueryRowContext(ctx, "SELECT COUNT(*) FROM usage_days WHERE day = ? AND logs_read = 1", dayKey(day)).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("read whether the logs of %s were read: %w", dayKey(day), err)
	}
	return count > 0, nil
}

// storeBandwidth writes the rows of a day together with its mark logs_read.
func (service *Service) storeBandwidth(ctx context.Context, day time.Time, rows map[rowKey]int64) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("write the bandwidth of %s: %w", dayKey(day), err)
	}
	defer transaction.Rollback()
	for key, bytes := range rows {
		const statement = "INSERT INTO bandwidth_days (username, domain, source, day, bytes) VALUES (?, ?, ?, ?, ?)"
		if _, err := transaction.ExecContext(ctx, statement, key.Username, key.Domain, key.Source, dayKey(day), bytes); err != nil {
			return fmt.Errorf("write the bandwidth of %s on %s: %w", key.Username, dayKey(day), err)
		}
	}
	const mark = `INSERT INTO usage_days (day, logs_read, counted) VALUES (?, 1, 0)
		ON CONFLICT (day) DO UPDATE SET logs_read = 1`
	if _, err := transaction.ExecContext(ctx, mark, dayKey(day)); err != nil {
		return fmt.Errorf("mark the logs of %s read: %w", dayKey(day), err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("write the bandwidth of %s: %w", dayKey(day), err)
	}
	return nil
}

// bandwidthOutput is what the step says it counted and what it left out.
func bandwidthOutput(rows map[rowKey]int64, droppedBytes int64, end rootapi.BandwidthEnd) []string {
	var total int64
	counted := map[string]bool{}
	for key, bytes := range rows {
		total += bytes
		counted[key.Username] = true
	}
	output := []string{"Counted " + carerules.SizeText(total) + " for " + accountsText(len(counted)) + "."}
	if droppedBytes > 0 {
		output = append(output, carerules.SizeText(droppedBytes)+" ("+strconv.FormatInt(droppedBytes, 10)+" bytes) matched no account and was left out.")
	}
	if end.DroppedBytes > 0 {
		output = append(output, carerules.SizeText(end.DroppedBytes)+" ("+strconv.FormatInt(end.DroppedBytes, 10)+" bytes) were of more keys than the root service counts and were left out.")
	}
	if end.SkippedLines > 0 {
		output = append(output, strconv.FormatInt(end.SkippedLines, 10)+" lines of the logs did not have their form and were skipped.")
	}
	return output
}

func accountsText(count int) string {
	if count == 1 {
		return "1 account"
	}
	return strconv.Itoa(count) + " accounts"
}
