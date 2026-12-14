package usage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
)

// This file holds the network counters of 022: the look every minute reads /proc/net/dev and adds
// how much both counters of the server's interface grew to the running month's row. A counter
// that fell since the last reading was reset by a restart and counts from zero.

// networkDevicesFile is /proc/net/dev under the machine's root folder.
const networkDevicesFile = "proc/net/dev"

// Counters are the bytes an interface received and sent.
type Counters struct {
	Received int64
	Sent     int64
}

// networkMonth is a row of network_months: what the month counted, and the counters at the last
// reading.
type networkMonth struct {
	Counted Counters
	Last    Counters
}

// LookAtNetwork adds the growth of the interface's counters to the running month.
func (service *Service) LookAtNetwork(ctx context.Context) error {
	name, reading, err := service.InterfaceCounters(ctx)
	if err != nil || name == "" {
		return err
	}
	return service.addReading(ctx, name, reading)
}

// InterfaceCounters reads the counters of the interface whose bytes are counted, as the kernel
// counts them since the server started. name is empty when the server has no such interface.
// The monitoring's look reads them as well and works out its own growth.
func (service *Service) InterfaceCounters(ctx context.Context) (name string, reading Counters, err error) {
	name, err = service.reach.NetworkInterface(ctx)
	if err != nil || name == "" {
		return "", Counters{}, err
	}
	text, err := fs.ReadFile(service.reach.Machine, networkDevicesFile)
	if err != nil {
		return "", Counters{}, fmt.Errorf("read the network counters: %w", err)
	}
	reading, isThere := parseNetworkDevices(string(text))[name]
	if !isThere {
		return "", Counters{}, fmt.Errorf("the network counters have no interface %s", name)
	}
	return name, reading, nil
}

// addReading adds one reading to the running month's row of the interface. The month's first
// reading grows from the last one of the month before, so the turn of a month loses nothing;
// the very first reading only sets where the counting starts.
func (service *Service) addReading(ctx context.Context, name string, reading Counters) error {
	month := monthKey(service.now())
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("write the network counters: %w", err)
	}
	defer transaction.Rollback()
	row := networkMonth{Last: reading}
	const query = `SELECT month, received, sent, last_received, last_sent FROM network_months
		WHERE interface = ? AND month <= ? ORDER BY month DESC LIMIT 1`
	var rowMonth string
	var before networkMonth
	err = transaction.QueryRowContext(ctx, query, name, month).Scan(&rowMonth, &before.Counted.Received, &before.Counted.Sent, &before.Last.Received, &before.Last.Sent)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return fmt.Errorf("read the network counters of %s: %w", name, err)
	case rowMonth == month:
		row = grown(before, reading)
	default:
		row = grown(networkMonth{Last: before.Last}, reading)
	}
	const statement = `INSERT INTO network_months (month, interface, received, sent, last_received, last_sent)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (month, interface) DO UPDATE SET received = excluded.received, sent = excluded.sent,
			last_received = excluded.last_received, last_sent = excluded.last_sent`
	_, err = transaction.ExecContext(ctx, statement, month, name, row.Counted.Received, row.Counted.Sent, row.Last.Received, row.Last.Sent)
	if err != nil {
		return fmt.Errorf("write the network counters of %s: %w", name, err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("write the network counters of %s: %w", name, err)
	}
	return nil
}

// grown is the month after one more reading.
func grown(month networkMonth, reading Counters) networkMonth {
	return networkMonth{
		Counted: Counters{
			Received: month.Counted.Received + growth(month.Last.Received, reading.Received),
			Sent:     month.Counted.Sent + growth(month.Last.Sent, reading.Sent),
		},
		Last: reading,
	}
}

func growth(last, now int64) int64 {
	if now < last {
		return now
	}
	return now - last
}

// parseNetworkDevices reads /proc/net/dev: after two lines of titles, one line per interface,
// its name and a colon, then eight figures of what it received, the first of them bytes, and
// eight of what it sent, again bytes first. A line without that form is skipped.
func parseNetworkDevices(text string) map[string]Counters {
	const (
		receivedBytesField = 0
		sentBytesField     = 8
		titleLines         = 2
	)
	devices := map[string]Counters{}
	lines := strings.Split(text, "\n")
	for _, line := range lines[min(titleLines, len(lines)):] {
		name, figures, hasColon := strings.Cut(line, ":")
		fields := strings.Fields(figures)
		if !hasColon || len(fields) <= sentBytesField {
			continue
		}
		received, receivedErr := strconv.ParseInt(fields[receivedBytesField], 10, 64)
		sent, sentErr := strconv.ParseInt(fields[sentBytesField], 10, 64)
		if receivedErr != nil || sentErr != nil {
			continue
		}
		devices[strings.TrimSpace(name)] = Counters{Received: received, Sent: sent}
	}
	return devices
}

// NetworkThisMonth returns the interface whose bytes are counted and what it received and sent
// in the running month. name is empty when the server has no such interface.
func (service *Service) NetworkThisMonth(ctx context.Context) (name string, counted Counters, err error) {
	name, err = service.reach.NetworkInterface(ctx)
	if err != nil || name == "" {
		return "", Counters{}, err
	}
	const query = "SELECT received, sent FROM network_months WHERE month = ? AND interface = ?"
	err = service.database.QueryRowContext(ctx, query, monthKey(service.now()), name).Scan(&counted.Received, &counted.Sent)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", Counters{}, fmt.Errorf("read the network counters of %s: %w", name, err)
	}
	return name, counted, nil
}
