package dns

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/dnsrules"
)

// storedRecord is a record of a zone as its row holds it.
type storedRecord struct {
	// number is the row's number, which keeps the order the records were added in; 0 for a
	// record that has no row yet.
	number int64
	dnsrules.Record
	// isSubdomains marks the record that a subdomain added and that goes with it.
	isSubdomains bool
}

// zoneRows are the rows of one domain's zone.
type zoneRows struct {
	serial  int64
	records []storedRecord
}

// recordsOf returns the records alone, in their order.
func (rows zoneRows) recordsOf() []dnsrules.Record {
	records := make([]dnsrules.Record, len(rows.records))
	for position, record := range rows.records {
		records[position] = record.Record
	}
	return records
}

// changedRecords returns the rows with these records and the serial a change of records gets.
func (rows zoneRows) changedRecords(records []storedRecord, now time.Time) zoneRows {
	return zoneRows{serial: nextSerial(rows.serial, now), records: records}
}

// nextSerial is the serial of a zone whose records change: the time of the change, or one more
// than the stored serial when that is higher, so that it always grows, also within one second
// and under a clock that was set back.
func nextSerial(stored int64, now time.Time) int64 {
	return max(now.Unix(), stored+1)
}

// readZone returns the rows of a domain's zone; hasZone is false when it has none.
func (service *Service) readZone(ctx context.Context, domain string) (rows zoneRows, hasZone bool, err error) {
	err = service.database.QueryRowContext(ctx, "SELECT serial FROM dns_zones WHERE domain = ?", domain).Scan(&rows.serial)
	if errors.Is(err, sql.ErrNoRows) {
		return zoneRows{}, false, nil
	}
	if err != nil {
		return zoneRows{}, false, fmt.Errorf("read the zone of %s: %w", domain, err)
	}
	rows.records, err = service.readRecords(ctx, domain)
	return rows, err == nil, err
}

func (service *Service) readRecords(ctx context.Context, domain string) ([]storedRecord, error) {
	const query = "SELECT number, name, type, value, priority, subdomain FROM dns_records WHERE domain = ? ORDER BY number"
	rows, err := service.database.QueryContext(ctx, query, domain)
	if err != nil {
		return nil, fmt.Errorf("read the records of %s: %w", domain, err)
	}
	defer rows.Close()

	var records []storedRecord
	for rows.Next() {
		var record storedRecord
		if err := rows.Scan(&record.number, &record.Name, &record.Type, &record.Value, &record.Priority, &record.isSubdomains); err != nil {
			return nil, fmt.Errorf("read a record of %s: %w", domain, err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the records of %s: %w", domain, err)
	}
	return records, nil
}

// writeZone makes the rows of a domain's zone what rows holds, in one transaction: the zone is
// made when it has none, and its records are replaced. A record keeps its number; one without a
// number gets the next.
func (service *Service) writeZone(ctx context.Context, domain string, rows zoneRows) error {
	return service.writeZoneWith(ctx, domain, rows, nil)
}

// writeZoneWith is writeZone with more statements in the same transaction, such as those of a
// pair of name servers that goes with the records; nil: none.
func (service *Service) writeZoneWith(ctx context.Context, domain string, rows zoneRows, alsoWrite func(transaction *sql.Tx) error) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("write the zone of %s: %w", domain, err)
	}
	// Does nothing once the transaction is committed.
	defer transaction.Rollback()

	const writeSerial = "INSERT INTO dns_zones (domain, serial) VALUES (?, ?) ON CONFLICT (domain) DO UPDATE SET serial = excluded.serial"
	if _, err := transaction.ExecContext(ctx, writeSerial, domain, rows.serial); err != nil {
		return fmt.Errorf("write the zone of %s: %w", domain, err)
	}
	if _, err := transaction.ExecContext(ctx, "DELETE FROM dns_records WHERE domain = ?", domain); err != nil {
		return fmt.Errorf("write the zone of %s: %w", domain, err)
	}
	const insertRecord = "INSERT INTO dns_records (number, domain, name, type, value, priority, subdomain) VALUES (?, ?, ?, ?, ?, ?, ?)"
	for _, record := range rows.records {
		number := sql.NullInt64{Int64: record.number, Valid: record.number != 0}
		_, err := transaction.ExecContext(ctx, insertRecord, number, domain, record.Name, string(record.Type), record.Value, record.Priority, record.isSubdomains)
		if err != nil {
			return fmt.Errorf("write a record of %s: %w", domain, err)
		}
	}
	if alsoWrite != nil {
		if err := alsoWrite(transaction); err != nil {
			return err
		}
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("write the zone of %s: %w", domain, err)
	}
	return nil
}
