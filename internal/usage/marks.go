package usage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
)

// This file holds the warnings at the marks and the mark of an account over its disk space
// limit. Each warning is a message from "The server" to the account, at the last mark also to
// the account that created it, and the same text by e-mail to the account's address. A warning
// of bandwidth is sent once per mark and month; one of disk space again only after the figure
// was below the first mark at a count. An account at or over its disk space limit is marked
// until a count finds it below; while marked, the pages refuse what would add data.

// marks are what the count found of one account at its limits, as usage_marks keeps them.
type marks struct {
	// month is the month the bandwidth mark was reached in.
	month      string
	bandwidth  int
	disk       int
	isOverDisk bool
}

// fullMark is the last warning mark: the limit itself.
var fullMark = carerules.WarningMarks[len(carerules.WarningMarks)-1]

// markReached is the highest warning mark the bytes reach of a limit in megabytes, 0 below the
// first and for an unlimited limit.
func markReached(bytes int64, limit accounts.Limit) int {
	if limit.Unlimited {
		return 0
	}
	reached := 0
	for _, mark := range carerules.WarningMarks {
		if bytes*100 >= int64(mark)*limit.Value*carerules.BytesPerMegabyte {
			reached = mark
		}
	}
	return reached
}

// warning is what one kind of limit says at a mark.
type warning struct {
	// noun names the limit: "bandwidth" or "disk space".
	noun string
	// usedText is the text of the figure: "alice used 7.5 GB of 10 GB of bandwidth this month."
	usedText func(username, figureOfLimit string) string
}

var (
	bandwidthWarning = warning{noun: "bandwidth", usedText: func(username, figureOfLimit string) string {
		return "The account " + username + " used " + figureOfLimit + " of bandwidth this month."
	}}
	diskWarning = warning{noun: "disk space", usedText: func(username, figureOfLimit string) string {
		return "The account " + username + " uses " + figureOfLimit + " of disk space."
	}}
)

// subjects are the subject to the account and the one to its creator at the mark.
func (kind warning) subjects(username string, mark int) (own, creators string) {
	if mark == fullMark {
		return "Your " + kind.noun + " limit is reached", "The " + kind.noun + " limit of " + username + " is reached"
	}
	return "Your " + kind.noun + " is at " + strconv.Itoa(mark) + "%", ""
}

// warnAtMarks sends the warnings an account's figures call for and stores its marks. A warning
// that could not be stored leaves its mark as it was, so the next count sends it.
func (service *Service) warnAtMarks(ctx context.Context, account accounts.Account, used Usage, month string, stored marks) ([]string, error) {
	next := stored
	if next.month != month {
		next.month, next.bandwidth = month, 0
	}
	var output []string
	var failures []error
	// send sends one warning and says whether it was stored.
	send := func(kind warning, mark int, used Figure, limit accounts.Limit) bool {
		line, err := service.warn(ctx, account, kind, mark, used.OfLimitText(limit))
		if line != "" {
			output = append(output, line)
		}
		failures = append(failures, err)
		return err == nil
	}
	if reached := markReached(used.Bandwidth.Bytes, account.Limits.BandwidthMB); reached > next.bandwidth {
		if send(bandwidthWarning, reached, used.Bandwidth, account.Limits.BandwidthMB) {
			next.bandwidth = reached
		}
	}
	reachedDisk := markReached(used.Disk.Bytes, account.Limits.DiskSpaceMB)
	next.isOverDisk = reachedDisk == fullMark
	switch {
	case reachedDisk == 0:
		next.disk = 0
	case reachedDisk > next.disk:
		if send(diskWarning, reachedDisk, used.Disk, account.Limits.DiskSpaceMB) {
			next.disk = reachedDisk
		}
	}
	if next.isOverDisk != stored.isOverDisk {
		output = append(output, overDiskLine(account.Username, next.isOverDisk))
	}
	if next != stored {
		failures = append(failures, service.storeMarks(ctx, account.Username, next))
	}
	return output, errors.Join(failures...)
}

func overDiskLine(username string, isOverDisk bool) string {
	if isOverDisk {
		return username + " is at or over its disk space limit: the panel adds nothing to it until a count finds it below."
	}
	return username + " is below its disk space limit again."
}

// warn sends one warning: the message to the account and, at the last mark, to its creator, and
// the mail to the account's address. A mail that is not sent is said in the line and fails
// nothing: the message stands.
func (service *Service) warn(ctx context.Context, account accounts.Account, kind warning, mark int, figureOfLimit string) (string, error) {
	text := kind.usedText(account.Username, figureOfLimit)
	own, creators := kind.subjects(account.Username, mark)
	if err := service.reach.SendMessage(ctx, []string{account.Username}, own, text); err != nil {
		return "", err
	}
	line := "Sent " + account.Username + " \"" + own + "\"."
	if creators != "" && account.Creator != account.Username {
		if err := service.reach.SendMessage(ctx, []string{account.Creator}, creators, text); err != nil {
			return line, err
		}
		line += " Told " + account.Creator + "."
	}
	if err := service.reach.SendMail(ctx, account.Email, own, text); err != nil {
		line += " The mail to its address was not sent: " + err.Error()
	}
	return line, nil
}

func (service *Service) readMarks(ctx context.Context) (map[string]marks, error) {
	stored := map[string]marks{}
	err := service.eachRow(ctx, func(rows *sql.Rows) error {
		var username string
		var found marks
		if err := rows.Scan(&username, &found.month, &found.bandwidth, &found.disk, &found.isOverDisk); err != nil {
			return err
		}
		stored[username] = found
		return nil
	}, "SELECT username, month, bandwidth_mark, disk_mark, over_disk FROM usage_marks")
	if err != nil {
		return nil, fmt.Errorf("read the marks of the accounts: %w", err)
	}
	return stored, nil
}

func (service *Service) storeMarks(ctx context.Context, username string, next marks) error {
	const statement = `INSERT INTO usage_marks (username, month, bandwidth_mark, disk_mark, over_disk) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (username) DO UPDATE SET month = excluded.month, bandwidth_mark = excluded.bandwidth_mark,
			disk_mark = excluded.disk_mark, over_disk = excluded.over_disk`
	if _, err := service.database.ExecContext(ctx, statement, username, next.month, next.bandwidth, next.disk, next.isOverDisk); err != nil {
		return fmt.Errorf("write the marks of %s: %w", username, err)
	}
	return nil
}

// OverDiskLimitText is what a route that adds data answers an account the count marked over its
// disk space limit, on the pages and in the API alike.
const OverDiskLimitText = "This account is over its disk space limit. Delete something, or ask for more space."

// DiskBytesOf is the disk space of an account, home and databases, as the last count found it.
// An account not counted yet takes 0.
func (service *Service) DiskBytesOf(ctx context.Context, username string) (int64, error) {
	var bytes int64
	err := service.database.QueryRowContext(ctx, "SELECT home_bytes + database_bytes FROM disk_usage WHERE username = ?", username).Scan(&bytes)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("read the disk space of %s: %w", username, err)
	}
	return bytes, nil
}

// IsOverDiskLimit says whether the last count found the account at or over its disk space
// limit. An account not counted yet is not.
func (service *Service) IsOverDiskLimit(ctx context.Context, username string) (bool, error) {
	var isOver bool
	err := service.database.QueryRowContext(ctx, "SELECT over_disk FROM usage_marks WHERE username = ?", username).Scan(&isOver)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read whether %s is over its disk space limit: %w", username, err)
	}
	return isOver, nil
}
