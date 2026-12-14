package api

import (
	"encoding/json"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/usage"
)

// This file holds the limits of an account and what it uses, as the API writes and reads them.
// A number limit is null for unlimited. The names are those of the form fields of the pages.

// Limits is what an account may use. IPs, SSHForUsers, ShareServerIP and NameServers concern a
// reseller only and keep their zero values for a user.
type Limits struct {
	BandwidthMB    *int64 `json:"bandwidth"`
	DiskSpaceMB    *int64 `json:"disk_space"`
	Domains        *int64 `json:"domains"`
	Subdomains     *int64 `json:"subdomains"`
	EmailAccounts  *int64 `json:"email_accounts"`
	Forwarders     *int64 `json:"forwarders"`
	MailingLists   *int64 `json:"mailing_lists"`
	Autoresponders *int64 `json:"autoresponders"`
	MySQLDatabases *int64 `json:"mysql_databases"`
	DomainPointers *int64 `json:"domain_pointers"`
	FTPAccounts    *int64 `json:"ftp_accounts"`
	AnonymousFTP   bool   `json:"anonymous_ftp"`
	CGI            bool   `json:"cgi"`
	SSL            bool   `json:"ssl"`
	SSH            bool   `json:"ssh"`
	DNSControl     bool   `json:"dns_control"`
	IPs            *int64 `json:"ips"`
	SSHForUsers    bool   `json:"ssh_for_users"`
	ShareServerIP  bool   `json:"share_server_ip"`
	NameServers    string `json:"name_servers"`
	// leftOut is the first field, by name, that a body that sets limits left out.
	leftOut string
}

// UnmarshalJSON reads limits and keeps the first field the body left out: setting limits replaces
// every one of them, so none is left to a default that would read as unlimited or as off.
func (limits *Limits) UnmarshalJSON(data []byte) error {
	type withoutThisMethod Limits
	if err := json.Unmarshal(data, (*withoutThisMethod)(limits)); err != nil {
		return err
	}
	var given map[string]json.RawMessage
	if err := json.Unmarshal(data, &given); err != nil {
		return err
	}
	names := slices.Sorted(maps.Keys(fieldsByJSONName(reflect.TypeFor[Limits]())))
	for _, name := range names {
		if _, isGiven := given[name]; !isGiven {
			limits.leftOut = name
			return nil
		}
	}
	return nil
}

// answerUnfitLimits answers 422 and returns true when limits that set every limit left one out, or,
// for a user, give a limit only a reseller has another value than a user reads back: the service
// would drop it, and the limits would not read back as sent.
func answerUnfitLimits(w http.ResponseWriter, limits Limits, isForUser bool) bool {
	field, message := limits.leftOut, messageLimitLeftOut
	if field == "" && isForUser {
		field, message = limits.resellerOnlyGiven(), messageResellerOnlyLimit
	}
	if field == "" {
		return false
	}
	answer(w, http.StatusUnprocessableEntity, ErrorAnswer{Error: message, Field: field})
	return true
}

const messageResellerOnlyLimit = "Only a reseller has this limit: give it as a user reads it back."

// limitsOfUser returns stored limits of a user or a user package as the API writes them: the
// limits only a reseller has read as their zero values, whatever is stored, as a body must give them.
func limitsOfUser(stored accounts.Limits) Limits {
	limits := LimitsOf(stored)
	limits.IPs, limits.NameServers, limits.ShareServerIP, limits.SSHForUsers = new(int64(0)), "", false, false
	return limits
}

// resellerOnlyGiven returns the first limit, by name, that only a reseller has and that these
// limits give another value than a user reads back; "" when there is none.
func (limits Limits) resellerOnlyGiven() string {
	switch {
	case limits.IPs == nil || *limits.IPs != 0:
		return "ips"
	case limits.NameServers != "":
		return "name_servers"
	case limits.ShareServerIP:
		return "share_server_ip"
	case limits.SSHForUsers:
		return "ssh_for_users"
	}
	return ""
}

// LimitsOf returns stored limits as the API writes them.
func LimitsOf(stored accounts.Limits) Limits {
	return Limits{
		BandwidthMB: numberOf(stored.BandwidthMB), DiskSpaceMB: numberOf(stored.DiskSpaceMB),
		Domains: numberOf(stored.Domains), Subdomains: numberOf(stored.Subdomains),
		EmailAccounts: numberOf(stored.EmailAccounts), Forwarders: numberOf(stored.Forwarders),
		MailingLists: numberOf(stored.MailingLists), Autoresponders: numberOf(stored.Autoresponders),
		MySQLDatabases: numberOf(stored.MySQLDatabases), DomainPointers: numberOf(stored.DomainPointers),
		FTPAccounts:  numberOf(stored.FTPAccounts),
		AnonymousFTP: stored.AnonymousFTP, CGI: stored.CGI, SSL: stored.SSL, SSH: stored.SSH, DNSControl: stored.DNSControl,
		IPs: numberOf(stored.IPs), SSHForUsers: stored.SSHForUsers, ShareServerIP: stored.ShareServerIP,
		NameServers: string(stored.NameServers),
	}
}

// AccountLimits returns the limits as the account service holds them.
func (limits Limits) AccountLimits() accounts.Limits {
	return accounts.Limits{
		BandwidthMB: limitOf(limits.BandwidthMB), DiskSpaceMB: limitOf(limits.DiskSpaceMB),
		Domains: limitOf(limits.Domains), Subdomains: limitOf(limits.Subdomains),
		EmailAccounts: limitOf(limits.EmailAccounts), Forwarders: limitOf(limits.Forwarders),
		MailingLists: limitOf(limits.MailingLists), Autoresponders: limitOf(limits.Autoresponders),
		MySQLDatabases: limitOf(limits.MySQLDatabases), DomainPointers: limitOf(limits.DomainPointers),
		FTPAccounts:  limitOf(limits.FTPAccounts),
		AnonymousFTP: limits.AnonymousFTP, CGI: limits.CGI, SSL: limits.SSL, SSH: limits.SSH, DNSControl: limits.DNSControl,
		IPs: limitOf(limits.IPs), SSHForUsers: limits.SSHForUsers, ShareServerIP: limits.ShareServerIP,
		NameServers: accounts.NameServers(limits.NameServers),
	}
}

// form returns the limits as the account service checks a form, so a number out of range is
// refused by the same rule and with the same sentence as on the pages.
func (limits Limits) form() accounts.LimitsForm {
	return accounts.LimitsForm{
		BandwidthMB: textOf(limits.BandwidthMB), DiskSpaceMB: textOf(limits.DiskSpaceMB),
		Domains: textOf(limits.Domains), Subdomains: textOf(limits.Subdomains),
		EmailAccounts: textOf(limits.EmailAccounts), Forwarders: textOf(limits.Forwarders),
		MailingLists: textOf(limits.MailingLists), Autoresponders: textOf(limits.Autoresponders),
		MySQLDatabases: textOf(limits.MySQLDatabases), DomainPointers: textOf(limits.DomainPointers),
		FTPAccounts:  textOf(limits.FTPAccounts),
		AnonymousFTP: limits.AnonymousFTP, CGI: limits.CGI, SSL: limits.SSL, SSH: limits.SSH, DNSControl: limits.DNSControl,
		IPs: textOf(limits.IPs), SSHForUsers: limits.SSHForUsers, ShareServerIP: limits.ShareServerIP,
		NameServers: limits.NameServers,
	}
}

func numberOf(limit accounts.Limit) *int64 {
	if limit.Unlimited {
		return nil
	}
	return &limit.Value
}

func limitOf(number *int64) accounts.Limit {
	if number == nil {
		return accounts.Limit{Unlimited: true}
	}
	return accounts.Limit{Value: *number}
}

func textOf(number *int64) string {
	if number == nil {
		return ""
	}
	return strconv.FormatInt(*number, 10)
}

// Usage is the bandwidth of the running month and the disk space of an account; a reseller's
// with that of the users it created.
type Usage struct {
	Bandwidth Figure `json:"bandwidth"`
	Disk      Figure `json:"disk"`
}

// Figure is a number of bytes. IsAtLeast says that the count stopped at one of its bounds, so the
// figure is the least it takes.
type Figure struct {
	Bytes     int64 `json:"bytes"`
	IsAtLeast bool  `json:"is_at_least"`
}

func usageOf(counted usage.Usage) Usage {
	return Usage{Bandwidth: figureOf(counted.Bandwidth), Disk: figureOf(counted.Disk)}
}

func figureOf(counted usage.Figure) Figure {
	return Figure{Bytes: counted.Bytes, IsAtLeast: counted.IsAtLeast}
}

// Counted returns the figure as the usage package holds it, which writes it as the pages show it.
func (figure Figure) Counted() usage.Figure {
	return usage.Figure{Bytes: figure.Bytes, IsAtLeast: figure.IsAtLeast}
}
