package accounts

import (
	"fmt"
	"strconv"
)

// MaxLimit is the highest number a limit can be set to.
const MaxLimit = 2147483647

// Limit is a whole number from 0 to MaxLimit, or unlimited.
type Limit struct {
	Unlimited bool
	Value     int64
}

// String is the limit as a form field holds it: digits, or nothing for unlimited.
func (limit Limit) String() string {
	if limit.Unlimited {
		return ""
	}
	return strconv.FormatInt(limit.Value, 10)
}

// ParseLimit reads a limit as it was typed into a form. The text is not trimmed.
func ParseLimit(text string) (Limit, error) {
	if text == "" {
		return Limit{Unlimited: true}, nil
	}
	// 31 bits is exactly the range 0 to MaxLimit, and ParseUint takes no sign.
	value, err := strconv.ParseUint(text, 10, 31)
	if err != nil {
		return Limit{}, fmt.Errorf("Give a whole number from 0 to %d, or leave it empty for unlimited.", MaxLimit)
	}
	return Limit{Value: int64(value)}, nil
}

// NameServers says whether a reseller gets name servers of its own.
type NameServers string

const (
	NameServersNone     NameServers = "none"
	NameServersTwoIPs   NameServers = "2-ips"
	NameServersThreeIPs NameServers = "3-ips"
)

// IPsNeeded is how many new addresses a reseller needs for the choice: the name servers stand on
// the last two of them, so with three the domain has the first to itself. 0 for none.
func (choice NameServers) IPsNeeded() int {
	switch choice {
	case NameServersTwoIPs:
		return 2
	case NameServersThreeIPs:
		return 3
	}
	return 0
}

// Limits is what an account may use. Milestone 1 stores and shows them; nothing enforces them yet.
type Limits struct {
	BandwidthMB    Limit
	DiskSpaceMB    Limit
	Domains        Limit
	Subdomains     Limit
	EmailAccounts  Limit
	Forwarders     Limit
	MailingLists   Limit
	Autoresponders Limit
	MySQLDatabases Limit
	DomainPointers Limit
	FTPAccounts    Limit

	AnonymousFTP bool
	CGI          bool
	SSL          bool
	SSH          bool
	DNSControl   bool

	// The rest exists for resellers only and keeps its zero value for a user.
	IPs           Limit
	SSHForUsers   bool
	ShareServerIP bool
	NameServers   NameServers
}

// UnlimitedLimits is what an admin has: no package applies to it.
func UnlimitedLimits() Limits {
	unlimited := Limit{Unlimited: true}
	return Limits{
		BandwidthMB:    unlimited,
		DiskSpaceMB:    unlimited,
		Domains:        unlimited,
		Subdomains:     unlimited,
		EmailAccounts:  unlimited,
		Forwarders:     unlimited,
		MailingLists:   unlimited,
		Autoresponders: unlimited,
		MySQLDatabases: unlimited,
		DomainPointers: unlimited,
		FTPAccounts:    unlimited,
		AnonymousFTP:   true,
		CGI:            true,
		SSL:            true,
		SSH:            true,
		DNSControl:     true,
		IPs:            unlimited,
		SSHForUsers:    true,
		ShareServerIP:  true,
		NameServers:    NameServersNone,
	}
}

// LimitsForm is the limits part of a form as it was sent: a number is still text, empty for unlimited.
type LimitsForm struct {
	BandwidthMB    string
	DiskSpaceMB    string
	Domains        string
	Subdomains     string
	EmailAccounts  string
	Forwarders     string
	MailingLists   string
	Autoresponders string
	MySQLDatabases string
	DomainPointers string
	FTPAccounts    string

	AnonymousFTP bool
	CGI          bool
	SSL          bool
	SSH          bool
	DNSControl   bool

	// The rest is read for a reseller only.
	IPs           string
	SSHForUsers   bool
	ShareServerIP bool
	NameServers   string
}

// Names of the limit fields, as FieldError.Field carries them.
const (
	FieldBandwidth      = "bandwidth"
	FieldDiskSpace      = "disk_space"
	FieldDomains        = "domains"
	FieldSubdomains     = "subdomains"
	FieldEmailAccounts  = "email_accounts"
	FieldForwarders     = "forwarders"
	FieldMailingLists   = "mailing_lists"
	FieldAutoresponders = "autoresponders"
	FieldMySQLDatabases = "mysql_databases"
	FieldDomainPointers = "domain_pointers"
	FieldFTPAccounts    = "ftp_accounts"
	FieldIPs            = "ips"
	FieldNameServers    = "name_servers"
)

// ParseLimits checks the limits of a form for a reseller or for a user (kind says which)
// and returns the first field that is wrong as a FieldError.
func ParseLimits(form LimitsForm, kind PackageKind) (Limits, error) {
	var numbers limitFields
	limits := Limits{
		BandwidthMB:    numbers.parse(FieldBandwidth, form.BandwidthMB),
		DiskSpaceMB:    numbers.parse(FieldDiskSpace, form.DiskSpaceMB),
		Domains:        numbers.parse(FieldDomains, form.Domains),
		Subdomains:     numbers.parse(FieldSubdomains, form.Subdomains),
		EmailAccounts:  numbers.parse(FieldEmailAccounts, form.EmailAccounts),
		Forwarders:     numbers.parse(FieldForwarders, form.Forwarders),
		MailingLists:   numbers.parse(FieldMailingLists, form.MailingLists),
		Autoresponders: numbers.parse(FieldAutoresponders, form.Autoresponders),
		MySQLDatabases: numbers.parse(FieldMySQLDatabases, form.MySQLDatabases),
		DomainPointers: numbers.parse(FieldDomainPointers, form.DomainPointers),
		FTPAccounts:    numbers.parse(FieldFTPAccounts, form.FTPAccounts),
		AnonymousFTP:   form.AnonymousFTP,
		CGI:            form.CGI,
		SSL:            form.SSL,
		SSH:            form.SSH,
		DNSControl:     form.DNSControl,
	}
	if kind == KindReseller {
		limits.IPs = numbers.parse(FieldIPs, form.IPs)
		limits.SSHForUsers = form.SSHForUsers
		limits.ShareServerIP = form.ShareServerIP
		limits.NameServers = NameServers(form.NameServers)
	}
	if numbers.firstError != nil {
		return Limits{}, numbers.firstError
	}
	if kind == KindReseller && !isNameServersChoice(limits.NameServers) {
		return Limits{}, &FieldError{Field: FieldNameServers, Message: "Choose none, 2 IPs or 3 IPs."}
	}
	if needed := limits.NameServers.IPsNeeded(); !limits.IPs.Unlimited && limits.IPs.Value < int64(needed) {
		return Limits{}, &FieldError{Field: FieldNameServers, Message: fmt.Sprintf("This choice needs an IPs limit of %d or more, or unlimited.", needed)}
	}
	return limits, nil
}

// limitFields remembers the first number field that is wrong, so ParseLimits can read the fields
// one after the other without an error check after each.
type limitFields struct {
	firstError *FieldError
}

func (fields *limitFields) parse(field, text string) Limit {
	limit, err := ParseLimit(text)
	if err != nil && fields.firstError == nil {
		fields.firstError = &FieldError{Field: field, Message: err.Error()}
	}
	return limit
}

func isNameServersChoice(choice NameServers) bool {
	return choice == NameServersNone || choice == NameServersTwoIPs || choice == NameServersThreeIPs
}
