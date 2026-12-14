package web

import (
	"cmp"
	"context"
	"log"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/carerules"
	"serverpanel/internal/usage"
)

// This file holds what the pages share of usage: the Bandwidth and Disk columns of the account
// lists, the figures with their bars on the homes, a size limit as the pages write it, and the
// counts the limits count of several accounts together.

// usageColumns are the Bandwidth and Disk columns of a list of accounts, each figure against the
// account's limit.
func usageColumns() []listColumn[api.ManagedAccount] {
	bandwidthOf := func(account api.ManagedAccount) (usage.Figure, accounts.Limit) {
		return account.Usage.Bandwidth.Counted(), account.Limits.AccountLimits().BandwidthMB
	}
	diskOf := func(account api.ManagedAccount) (usage.Figure, accounts.Limit) {
		return account.Usage.Disk.Counted(), account.Limits.AccountLimits().DiskSpaceMB
	}
	return []listColumn[api.ManagedAccount]{
		figureColumn("bandwidth", "Bandwidth", bandwidthOf),
		figureColumn("disk", "Disk", diskOf),
	}
}

// figureColumn shows an account's figure against its limit, sorted by the figure.
func figureColumn(key, title string, figureOf func(api.ManagedAccount) (usage.Figure, accounts.Limit)) listColumn[api.ManagedAccount] {
	bytesOf := func(account api.ManagedAccount) int64 {
		used, _ := figureOf(account)
		return used.Bytes
	}
	return listColumn[api.ManagedAccount]{
		Key: key, Title: title,
		Cell: func(account api.ManagedAccount) Cell {
			used, limit := figureOf(account)
			return Cell{Text: used.OfLimitText(limit)}
		},
		Compare: func(a, b api.ManagedAccount) int { return cmp.Compare(bytesOf(a), bytesOf(b)) },
	}
}

// usageFigure is a figure of a home page against its limit, with a bar while the limit is a
// number.
func usageFigure(term string, used usage.Figure, limit accounts.Limit) Detail {
	if limit.Unlimited {
		return figure(term, used.Text())
	}
	return barFigure(term, used.OfLimitText(limit), float64(used.Bytes), float64(limit.Value*carerules.BytesPerMegabyte))
}

// sizeLimitText is a limit in megabytes as the pages write a size: "50 GB", or Unlimited.
func sizeLimitText(limit accounts.Limit) string {
	if limit.Unlimited {
		return unlimitedText
	}
	return carerules.SizeText(limit.Value * carerules.BytesPerMegabyte)
}

// limitCounts are how many of each thing the limits count some accounts have together.
type limitCounts struct {
	Domains, Subdomains, EmailAccounts, Forwarders, Autoresponders, Databases, Pointers, FTPAccounts int
}

// limitCountsOf adds up what the limits count of these accounts, each counted as its own pages
// count it.
// ponytail: some queries per account, which holds for hundreds of accounts; a count of the whole
// server per package if a server holds many thousands.
func (site *site) limitCountsOf(ctx context.Context, usernames []string) (limitCounts, error) {
	domainCounts, err := site.sites.Counts(ctx)
	if err != nil {
		return limitCounts{}, err
	}
	var counts limitCounts
	for _, username := range usernames {
		counts.Domains += domainCounts[username]
		subdomains, err := site.sites.SubdomainCounts(ctx, username)
		if err != nil {
			return limitCounts{}, err
		}
		pointers, err := site.sites.PointerCounts(ctx, username)
		if err != nil {
			return limitCounts{}, err
		}
		mailCounts, err := site.mail.CountsOf(ctx, username)
		if err != nil {
			return limitCounts{}, err
		}
		ftpCounts, err := site.ftp.CountsOf(ctx, username)
		if err != nil {
			return limitCounts{}, err
		}
		databaseCount, err := site.databases.Count(ctx, username)
		if err != nil {
			return limitCounts{}, err
		}
		counts.Subdomains += total(subdomains)
		counts.Pointers += total(pointers)
		counts.EmailAccounts += mailCounts.Mailboxes.Whole()
		counts.Forwarders += mailCounts.Forwarders.Whole()
		counts.Autoresponders += mailCounts.Autoresponders.Whole()
		counts.FTPAccounts += ftpCounts.Whole()
		counts.Databases += databaseCount
	}
	return counts, nil
}

// usernamesOf returns the usernames of accounts, for limitCountsOf.
func usernamesOf(listed []accounts.Account) []string {
	usernames := make([]string, len(listed))
	for position, account := range listed {
		usernames[position] = account.Username
	}
	return usernames
}

// diskFigure is the Disk of the admin home: what the server's file systems hold of their size
// together. isKnown is false when the root service did not say; the home is shown without it.
func (site *site) diskFigure(r *http.Request) (detail Detail, isKnown bool) {
	fileSystems, err := site.usage.FileSystems(r.Context())
	if err != nil {
		log.Printf("the admin home shows no disk: %v", err)
		return Detail{}, false
	}
	var used, size uint64
	for _, fileSystem := range fileSystems {
		used += fileSystem.UsedBytes
		size += fileSystem.SizeBytes
	}
	text := carerules.SizeText(int64(used)) + " of " + carerules.SizeText(int64(size))
	return barFigure("Disk", text, float64(used), float64(size)), true
}
