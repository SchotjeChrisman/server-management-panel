package usage

import (
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
)

// This file holds overselling: while Administrator settings does not allow it, a reseller may
// not hand its users more of a numeric limit than it has itself. The accounts ask this check
// under their lock for every change at Reseller level that gives users other limits.

// handedOutLimit is one of the eleven numeric limits a reseller hands out.
type handedOutLimit struct {
	field  string
	noun   string
	isSize bool
	of     func(accounts.Limits) accounts.Limit
}

var handedOutLimits = []handedOutLimit{
	{field: accounts.FieldBandwidth, noun: "bandwidth", isSize: true, of: func(limits accounts.Limits) accounts.Limit { return limits.BandwidthMB }},
	{field: accounts.FieldDiskSpace, noun: "disk space", isSize: true, of: func(limits accounts.Limits) accounts.Limit { return limits.DiskSpaceMB }},
	{field: accounts.FieldDomains, noun: "domains", of: func(limits accounts.Limits) accounts.Limit { return limits.Domains }},
	{field: accounts.FieldSubdomains, noun: "subdomains", of: func(limits accounts.Limits) accounts.Limit { return limits.Subdomains }},
	{field: accounts.FieldEmailAccounts, noun: "e-mail accounts", of: func(limits accounts.Limits) accounts.Limit { return limits.EmailAccounts }},
	{field: accounts.FieldForwarders, noun: "forwarders", of: func(limits accounts.Limits) accounts.Limit { return limits.Forwarders }},
	{field: accounts.FieldMailingLists, noun: "mailing lists", of: func(limits accounts.Limits) accounts.Limit { return limits.MailingLists }},
	{field: accounts.FieldAutoresponders, noun: "autoresponders", of: func(limits accounts.Limits) accounts.Limit { return limits.Autoresponders }},
	{field: accounts.FieldMySQLDatabases, noun: "databases", of: func(limits accounts.Limits) accounts.Limit { return limits.MySQLDatabases }},
	{field: accounts.FieldDomainPointers, noun: "domain pointers", of: func(limits accounts.Limits) accounts.Limit { return limits.DomainPointers }},
	{field: accounts.FieldFTPAccounts, noun: "FTP accounts", of: func(limits accounts.Limits) accounts.Limit { return limits.FTPAccounts }},
}

// CheckHandingOut is the overselling check the accounts ask: usersLimits are the limits all the
// reseller's users would have after the change. While overselling is off it refuses, at the
// field of the first limit the users would have more of than the reseller, naming both figures.
func (service *Service) CheckHandingOut(reseller accounts.Account, usersLimits []accounts.Limits) error {
	if service.reach.IsOverselling() {
		return nil
	}
	return checkHandingOut(reseller.Limits, usersLimits)
}

// checkHandingOut refuses users' limits whose sum is above the reseller's own for a limit the
// reseller does not have unlimited. A user with that limit unlimited has more than any number.
func checkHandingOut(own accounts.Limits, usersLimits []accounts.Limits) error {
	for _, limit := range handedOutLimits {
		ownLimit := limit.of(own)
		if ownLimit.Unlimited {
			continue
		}
		var sum int64
		isUnlimited := false
		for _, user := range usersLimits {
			userLimit := limit.of(user)
			isUnlimited = isUnlimited || userLimit.Unlimited
			sum += userLimit.Value
		}
		if isUnlimited || sum > ownLimit.Value {
			message := "Your users would have " + limit.amountText(sum, isUnlimited) + " together, more than your " +
				limit.amountText(ownLimit.Value, false) + ", and overselling is off."
			return &accounts.FieldError{Field: limit.field, Message: message}
		}
	}
	return nil
}

// amountText writes an amount of the limit: "60 GB of disk space", "12 domains", "unlimited domains".
func (limit handedOutLimit) amountText(value int64, isUnlimited bool) string {
	switch {
	case isUnlimited:
		return "unlimited " + limit.noun
	case limit.isSize:
		return carerules.SizeText(value*carerules.BytesPerMegabyte) + " of " + limit.noun
	}
	return strconv.FormatInt(value, 10) + " " + limit.noun
}
