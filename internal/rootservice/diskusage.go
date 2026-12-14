package rootservice

import (
	"encoding/json/jsontext"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// This file holds count_disk_usage, which counts the blocks every file and folder of an account's
// home takes, as root, and read_file_systems. The walk goes through a root of the home, so a link
// the account made leads nowhere outside it, and follows no link at all.

const (
	diskWalkLimit      = 600 * time.Second
	maxDiskWalkEntries = 5000000
	// blockBytes is the size of the blocks stat counts.
	blockBytes        = 512
	maxCountedDomains = 1000
	domainsFolderName = "domains"
	// A domain's mail lies in domains/<domain>/mail, the account's main mailbox in Maildir.
	domainMailFolderName = "mail"
	mainMailboxName      = "Maildir"

	dfProgram      = "/usr/bin/df"
	dfLimit        = 10 * time.Second
	maxFileSystems = 50
	diskDevices    = "/dev/"
	rootMountPoint = "/"
)

var errHomeNotAccounts = errors.New("the home folder is not a folder of the account")

// prepareDiskCount checks the account and its home, and returns the walk.
func (job *job) prepareDiskCount(fields rootapi.UserFields) (func() (jsontext.Value, error), error) {
	account, err := job.panelAccount(fields.Username)
	if err != nil {
		return nil, err
	}
	home := job.path(homeFolders + fields.Username)
	info, err := os.Lstat(home)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != account.Uid {
		return nil, errHomeNotAccounts
	}
	return func() (jsontext.Value, error) {
		usage, err := countHome(home, maxDiskWalkEntries, time.Now().Add(diskWalkLimit))
		if err != nil {
			return nil, withCode(rootapi.CodeFailed, err)
		}
		return marshalResult(usage)
	}, nil
}

// countHome walks the home without following links and adds the blocks of every entry, an inode
// with several names once. At the entry cap or the deadline, or past a folder it cannot read, it
// answers what it counted, marked partial: at least what the home takes.
func countHome(home string, maxEntries int, deadline time.Time) (rootapi.DiskUsage, error) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return rootapi.DiskUsage{}, err
	}
	defer root.Close()
	usage := rootapi.DiskUsage{Domains: []rootapi.DomainUsage{}}
	domains := map[string]int64{}
	isCounted := map[[2]uint64]bool{}
	entries := 0
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			usage.IsPartial = true
			return nil
		}
		entries++
		if entries > maxEntries || time.Now().After(deadline) {
			usage.IsPartial = true
			return fs.SkipAll
		}
		info, err := entry.Info()
		if err != nil {
			usage.IsPartial = true
			return nil
		}
		status := info.Sys().(*syscall.Stat_t)
		inode := [2]uint64{status.Dev, status.Ino}
		if !entry.IsDir() && status.Nlink > 1 {
			if isCounted[inode] {
				return nil
			}
			isCounted[inode] = true
		}
		bytes := status.Blocks * blockBytes
		usage.HomeBytes += bytes
		if isMailPath(path) {
			usage.MailBytes += bytes
		}
		if domain, isInDomain := domainOfPath(path); isInDomain {
			if _, isListed := domains[domain]; isListed || len(domains) < maxCountedDomains {
				domains[domain] += bytes
			}
		}
		return nil
	})
	for domain, bytes := range domains {
		usage.Domains = append(usage.Domains, rootapi.DomainUsage{Domain: domain, Bytes: bytes})
	}
	slices.SortFunc(usage.Domains, func(one, other rootapi.DomainUsage) int { return strings.Compare(one.Domain, other.Domain) })
	return usage, err
}

// domainOfPath returns the domain whose folder under domains holds the path, by the domain rule.
func domainOfPath(path string) (string, bool) {
	parts := strings.SplitN(path, "/", 3)
	if len(parts) < 2 || parts[0] != domainsFolderName || siterules.CheckDomain(parts[1]) != nil {
		return "", false
	}
	return parts[1], true
}

// isMailPath says whether the path is in a domain's mail folder or the main mailbox.
func isMailPath(path string) bool {
	parts := strings.SplitN(path, "/", 4)
	if parts[0] == mainMailboxName {
		return true
	}
	return len(parts) >= 3 && parts[0] == domainsFolderName && parts[2] == domainMailFolderName
}

// readFileSystems answers the file systems on a disk, and the root file system whatever it is on.
func (job *job) readFileSystems(rootapi.NoFields) (jsontext.Value, error) {
	output, err := job.system.Run(Command{Program: dfProgram, Arguments: []string{
		"--local", "--block-size=1", "--output=source,fstype,size,used,avail,itotal,iused,target",
	}, Timeout: dfLimit})
	if err != nil {
		job.sayOutputOf(output)
		return nil, withCode(rootapi.CodeFailed, err)
	}
	systems := rootapi.FileSystems{Rows: []rootapi.FileSystem{}}
	for line := range strings.Lines(string(output)) {
		row, isRow := logparse.ParseDFRow(strings.TrimSuffix(line, "\n"))
		if !isRow || !(strings.HasPrefix(row.Source, diskDevices) || row.MountPoint == rootMountPoint) {
			continue
		}
		if len(systems.Rows) == maxFileSystems {
			break
		}
		systems.Rows = append(systems.Rows, rootapi.FileSystem{
			Source: strings.ToValidUTF8(row.Source, "?"), Type: strings.ToValidUTF8(row.Type, "?"),
			SizeBytes: row.Size, UsedBytes: row.Used, AvailableBytes: row.Available, Inodes: row.Inodes, InodesUsed: row.InodesUsed,
			MountPoint: strings.ToValidUTF8(row.MountPoint, "?"),
		})
	}
	return marshalResult(systems)
}
