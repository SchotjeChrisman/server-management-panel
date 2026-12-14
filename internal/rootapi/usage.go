package rootapi

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"
)

// The usage operations count what the accounts used: the bytes of one day in the logs of the
// web, FTP and mail, the disk space of an account's home, and the file systems of the server. One
// of them that is not done answers with a code alone in Error and the reason in Output:
// CodeInvalid, CodeBusy when one runs already, and CodeFailed.
//
// read_bandwidth is a conversation: the request; {"ok":true} once its day passed the checks, or a
// refusal; then {"bandwidth":[...]} lines of at most MaxBandwidthEntriesPerLine entries; last
// {"ok":true,"end":true,"result":<BandwidthEnd>}, or a refusal.

// BandwidthAnswerWait and DiskUsageAnswerWait are how long the web part waits for the lines of
// read_bandwidth and the answer of count_disk_usage: the root service gives them 1800 and 600
// seconds.
const (
	BandwidthAnswerWait = 1810 * time.Second
	DiskUsageAnswerWait = 610 * time.Second
)

// MaxBandwidthEntriesPerLine bounds one line of read_bandwidth.
const MaxBandwidthEntriesPerLine = 500

// The sources of bandwidth.
const (
	SourceWeb  = "web"
	SourceFTP  = "ftp"
	SourceMail = "mail"
)

// BandwidthFields are the fields of read_bandwidth: a day as 2026-12-10 in the server's time zone.
type BandwidthFields struct {
	Day string `json:"day"`
}

// BandwidthEntry is the bytes of one source and one key on the day: a domain (web and mail), a
// username (FTP and mail), or both (FTP in a domain's folder).
type BandwidthEntry struct {
	Source   string `json:"source"`
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Bytes    int64  `json:"bytes"`
}

// BandwidthEnd is the result that ends read_bandwidth: the lines of the day that did not fit
// their form, and the bytes of the keys past each source's cap.
type BandwidthEnd struct {
	SkippedLines int64 `json:"skipped_lines"`
	DroppedBytes int64 `json:"dropped_bytes"`
}

// Bandwidth is what ReadBandwidth counted.
type Bandwidth struct {
	Entries []BandwidthEntry
	BandwidthEnd
}

// ReadBandwidth counts the bytes of the day in the logs, per source and key.
func (client Client) ReadBandwidth(ctx context.Context, fields BandwidthFields) (Bandwidth, error) {
	talk, _, err := client.waiting(BandwidthAnswerWait).converse(ctx, ReadBandwidth, fields)
	if err != nil {
		return Bandwidth{}, err
	}
	defer talk.close()
	var bandwidth Bandwidth
	for {
		line, err := talk.read(ctx)
		if err != nil {
			return Bandwidth{}, err
		}
		if line.IsBandwidth() {
			bandwidth.Entries = append(bandwidth.Entries, line.Bandwidth...)
			continue
		}
		if err := endOfConversation(line); err != nil {
			return Bandwidth{}, err
		}
		if err := json.Unmarshal(line.Result, &bandwidth.BandwidthEnd); err != nil {
			return Bandwidth{}, fmt.Errorf("read the root service's result: %w", err)
		}
		return bandwidth, nil
	}
}

// DiskUsage is the result of count_disk_usage: the bytes the home takes, of them those of the
// mail folders and of each domain's folder, and whether the walk stopped at a bound, which makes
// every figure the least the home takes.
type DiskUsage struct {
	HomeBytes int64         `json:"home_bytes"`
	MailBytes int64         `json:"mail_bytes"`
	Domains   []DomainUsage `json:"domains"`
	IsPartial bool          `json:"is_partial"`
}

// DomainUsage is the bytes a domain's folder takes.
type DomainUsage struct {
	Domain string `json:"domain"`
	Bytes  int64  `json:"bytes"`
}

// CountDiskUsage counts the blocks every file and folder of the account's home takes.
func (client Client) CountDiskUsage(ctx context.Context, fields UserFields) (DiskUsage, error) {
	return read[DiskUsage](ctx, client.waiting(DiskUsageAnswerWait), CountDiskUsage, fields)
}

// FileSystems is the result of read_file_systems.
type FileSystems struct {
	Rows []FileSystem `json:"rows"`
}

// FileSystem is a mounted file system on a disk, in bytes, with its inodes; a file system that
// counts no inodes has 0 of both.
type FileSystem struct {
	Source         string `json:"source"`
	Type           string `json:"type"`
	SizeBytes      uint64 `json:"size_bytes"`
	UsedBytes      uint64 `json:"used_bytes"`
	AvailableBytes uint64 `json:"available_bytes"`
	Inodes         uint64 `json:"inodes"`
	InodesUsed     uint64 `json:"inodes_used"`
	MountPoint     string `json:"mount_point"`
}

// ReadFileSystems asks df for the file systems on disks.
func (client Client) ReadFileSystems(ctx context.Context) (FileSystems, error) {
	return read[FileSystems](ctx, client, ReadFileSystems, NoFields{})
}
