package web

import (
	"net/http"

	"serverpanel/internal/accounts"
)

// This file holds the limit fields, which the Add package form and the Modify page share.

// limitsDescription stands above every form with limit fields.
const limitsDescription = "Leave a limit empty for unlimited."

// The names the tick boxes of the limit fields are posted under. The number fields carry the
// names the account service reports an error under (accounts.FieldBandwidth and the others).
const (
	tickAnonymousFTP  = "anonymous_ftp"
	tickCGI           = "cgi"
	tickSSL           = "ssl"
	tickSSH           = "ssh"
	tickDNSControl    = "dns_control"
	tickSSHForUsers   = "ssh_for_users"
	tickShareServerIP = "share_server_ip"
)

// fieldAllowed is the group the tick boxes stand in; nothing is posted under it.
const fieldAllowed = "allowed"

// limitFields builds the limit fields of a package or an account of this kind, holding what
// typed holds. A reseller has three fields and two tick boxes more than a user.
func limitFields(typed accounts.LimitsForm, kind accounts.PackageKind) []Field {
	fields := []Field{
		limitField(accounts.FieldBandwidth, "Bandwidth (MB)", typed.BandwidthMB),
		limitField(accounts.FieldDiskSpace, "Disk space (MB)", typed.DiskSpaceMB),
		limitField(accounts.FieldDomains, "Domains", typed.Domains),
		limitField(accounts.FieldSubdomains, "Subdomains", typed.Subdomains),
		limitField(accounts.FieldEmailAccounts, "E-mail accounts", typed.EmailAccounts),
		limitField(accounts.FieldForwarders, "E-mail forwarders", typed.Forwarders),
		limitField(accounts.FieldMailingLists, "Mailing lists", typed.MailingLists),
		limitField(accounts.FieldAutoresponders, "Autoresponders", typed.Autoresponders),
		limitField(accounts.FieldMySQLDatabases, "MySQL databases", typed.MySQLDatabases),
		limitField(accounts.FieldDomainPointers, "Domain pointers", typed.DomainPointers),
		limitField(accounts.FieldFTPAccounts, "FTP accounts", typed.FTPAccounts),
	}
	allowed := Field{Kind: Checkboxes, Name: fieldAllowed, Label: "Allowed", Wide: true, Ticks: []Tick{
		{Name: tickAnonymousFTP, Label: "Anonymous FTP accounts", Checked: typed.AnonymousFTP},
		{Name: tickCGI, Label: "CGI access", Checked: typed.CGI},
		{Name: tickSSL, Label: "SSL access", Checked: typed.SSL},
		{Name: tickSSH, Label: "SSH access", Checked: typed.SSH},
		{Name: tickDNSControl, Label: "DNS control", Checked: typed.DNSControl},
	}}
	if kind != accounts.KindReseller {
		return append(fields, allowed)
	}
	allowed.Ticks = append(allowed.Ticks,
		Tick{Name: tickSSHForUsers, Label: "SSH access for users", Checked: typed.SSHForUsers},
		Tick{Name: tickShareServerIP, Label: "Share server IP", Checked: typed.ShareServerIP},
	)
	nameServers := Field{Kind: Select, Name: accounts.FieldNameServers, Label: "Personal DNS's", Value: typed.NameServers, Wide: true, Options: []Option{
		{Value: string(accounts.NameServersNone), Label: "None"},
		{Value: string(accounts.NameServersTwoIPs), Label: "Uses 2 IPs, the domain uses one of them"},
		{Value: string(accounts.NameServersThreeIPs), Label: "Uses 3 IPs, the domain gets its own IP"},
	}}
	return append(fields, limitField(accounts.FieldIPs, "IPs", typed.IPs), allowed, nameServers)
}

func limitField(name, label, value string) Field {
	return Field{Kind: Text, Name: name, Label: label, Value: value}
}

// readLimits takes the limit fields from a posted form as they were typed. A tick box that is
// ticked is among the posted fields; one that is not ticked is not.
func readLimits(r *http.Request) accounts.LimitsForm {
	return accounts.LimitsForm{
		BandwidthMB:    r.PostFormValue(accounts.FieldBandwidth),
		DiskSpaceMB:    r.PostFormValue(accounts.FieldDiskSpace),
		Domains:        r.PostFormValue(accounts.FieldDomains),
		Subdomains:     r.PostFormValue(accounts.FieldSubdomains),
		EmailAccounts:  r.PostFormValue(accounts.FieldEmailAccounts),
		Forwarders:     r.PostFormValue(accounts.FieldForwarders),
		MailingLists:   r.PostFormValue(accounts.FieldMailingLists),
		Autoresponders: r.PostFormValue(accounts.FieldAutoresponders),
		MySQLDatabases: r.PostFormValue(accounts.FieldMySQLDatabases),
		DomainPointers: r.PostFormValue(accounts.FieldDomainPointers),
		FTPAccounts:    r.PostFormValue(accounts.FieldFTPAccounts),
		AnonymousFTP:   r.PostForm.Has(tickAnonymousFTP),
		CGI:            r.PostForm.Has(tickCGI),
		SSL:            r.PostForm.Has(tickSSL),
		SSH:            r.PostForm.Has(tickSSH),
		DNSControl:     r.PostForm.Has(tickDNSControl),
		IPs:            r.PostFormValue(accounts.FieldIPs),
		SSHForUsers:    r.PostForm.Has(tickSSHForUsers),
		ShareServerIP:  r.PostForm.Has(tickShareServerIP),
		NameServers:    r.PostFormValue(accounts.FieldNameServers),
	}
}

// limitsAsTyped turns stored limits into what the limit fields hold for them.
func limitsAsTyped(limits accounts.Limits) accounts.LimitsForm {
	return accounts.LimitsForm{
		BandwidthMB:    limits.BandwidthMB.String(),
		DiskSpaceMB:    limits.DiskSpaceMB.String(),
		Domains:        limits.Domains.String(),
		Subdomains:     limits.Subdomains.String(),
		EmailAccounts:  limits.EmailAccounts.String(),
		Forwarders:     limits.Forwarders.String(),
		MailingLists:   limits.MailingLists.String(),
		Autoresponders: limits.Autoresponders.String(),
		MySQLDatabases: limits.MySQLDatabases.String(),
		DomainPointers: limits.DomainPointers.String(),
		FTPAccounts:    limits.FTPAccounts.String(),
		AnonymousFTP:   limits.AnonymousFTP,
		CGI:            limits.CGI,
		SSL:            limits.SSL,
		SSH:            limits.SSH,
		DNSControl:     limits.DNSControl,
		IPs:            limits.IPs.String(),
		SSHForUsers:    limits.SSHForUsers,
		ShareServerIP:  limits.ShareServerIP,
		NameServers:    string(limits.NameServers),
	}
}
