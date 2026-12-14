package rootapi

import "context"

// The mail operations keep the files Exim and Dovecot read. One of them that is not done answers
// with a code alone in Error and the reason in Output, as a database operation does. There
// CodeUnreachable means that the mail server is not installed, CodeMissing that a file the
// operation needs is not there, CodeExists that the mail server has the name for someone else and
// CodeTooMany that a list is longer than its cap. Every rule is package mailrules'.

// MailServerFields are the fields of write_mail_server.
type MailServerFields struct {
	Hostname string `json:"hostname"`
}

// MailDomainFields are the fields of write_mail_domain: everything of a domain's mail.
type MailDomainFields struct {
	Username string `json:"username"`
	Domain   string `json:"domain"`
	// Address is the account's address, which the domain's mail leaves from.
	Address   string   `json:"address"`
	Pointers  []string `json:"pointers"`
	Suspended bool     `json:"suspended"`
	// Local says whether this server takes the domain's mail from other servers.
	Local          bool            `json:"local"`
	Mailboxes      []Mailbox       `json:"mailboxes"`
	Forwarders     []Forwarder     `json:"forwarders"`
	Autoresponders []Autoresponder `json:"autoresponders"`
	Vacations      []Vacation      `json:"vacations"`
	// CatchAll is empty for "Fail", ":blackhole:" for "Ignore", or an address.
	CatchAll         string   `json:"catch_all"`
	BlockedAddresses []string `json:"blocked_addresses"`
	BlockedDomains   []string `json:"blocked_domains"`
	BlockedWords     []string `json:"blocked_words"`
	// MaxKB is the domain's size block, 0 for none.
	MaxKB int  `json:"max_kb"`
	Adult bool `json:"adult"`
}

// Mailbox is a mailbox of a domain. The account's own mailbox is in every domain without being
// listed.
type Mailbox struct {
	Name string `json:"name"`
	// SizeMB is 0 for no limit.
	SizeMB int `json:"size_mb"`
}

// Forwarder is a forwarder of a domain. Destination is ":fail:", ":blackhole:", or addresses
// joined by commas.
type Forwarder struct {
	Name        string `json:"name"`
	Destination string `json:"destination"`
}

// Autoresponder is an autoresponder of a domain; CC is empty for none. Its text is set with
// set_mail_text before it is listed.
type Autoresponder struct {
	Name string `json:"name"`
	CC   string `json:"cc"`
}

// Vacation is the vacation message of a mailbox, from Start to End in Unix seconds. Its text is set
// with set_mail_text before it is listed.
type Vacation struct {
	Name  string `json:"name"`
	Start int64  `json:"start"`
	End   int64  `json:"end"`
}

// The kinds of text set_mail_text writes.
const (
	MailTextAutoresponder = "autoresponder"
	MailTextVacation      = "vacation"
)

// MailTextFields are the fields of set_mail_text.
type MailTextFields struct {
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Text     string `json:"text"`
}

// MailPasswordFields are the fields of set_mail_password. Mailbox is the username for the
// account's own mailbox, or a mailbox's name, "@" and its domain.
type MailPasswordFields struct {
	Username string `json:"username"`
	Mailbox  string `json:"mailbox"`
	Password string `json:"password"`
}

// LockMainMailboxFields are the fields of lock_main_mailbox.
type LockMainMailboxFields struct {
	Username string `json:"username"`
	Locked   bool   `json:"locked"`
}

// MailFoldersFields are the fields of remove_mail_folders: mailboxes of a domain, by name.
type MailFoldersFields struct {
	Username string   `json:"username"`
	Domain   string   `json:"domain"`
	Names    []string `json:"names"`
}

// MailMessageFields are the fields of send_mail: one plain text message of the panel to one
// receiver.
type MailMessageFields struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

// MailUsage is the result of read_mail_usage.
type MailUsage struct {
	// Bytes holds per mailbox, the account's own under the username, what its maildirsize file
	// counts: 0 when there is no such file, and no entry when the file is not as Exim writes it.
	// The account can write that file, so the number is for showing only.
	Bytes map[string]int64 `json:"bytes"`
}

// WriteMailServer writes the whole configuration of Exim and Dovecot for the server's hostname,
// tests both configurations and reloads both servers, or starts them. When a test fails the
// configuration and the hostname the mail servers know stay as they were. Their certificate is
// the server's pair, which KeepServerCertificate hands them; until it has, the answer is
// CodeMissing.
func (client Client) WriteMailServer(ctx context.Context, fields MailServerFields) ([]string, error) {
	return client.change(ctx, WriteMailServer, fields)
}

// WriteMailDomain writes the lookup files of a domain, matches Dovecot's passwd and locked files
// to its mailboxes, gives the domain and its pointers their lines in names and local, and ends
// the sessions of mailboxes that are gone or locked now. Sent twice it changes nothing the
// second time.
func (client Client) WriteMailDomain(ctx context.Context, fields MailDomainFields) ([]string, error) {
	return client.change(ctx, WriteMailDomain, fields)
}

// SetMailText writes the text of an autoresponder or vacation message.
func (client Client) SetMailText(ctx context.Context, fields MailTextFields) ([]string, error) {
	return client.change(ctx, SetMailText, fields)
}

// SetMailPassword gives a mailbox a new password and ends its open sessions.
func (client Client) SetMailPassword(ctx context.Context, fields MailPasswordFields) ([]string, error) {
	return client.change(ctx, SetMailPassword, fields)
}

// LockMainMailbox keeps the account's own mailbox from signing in and ends its sessions, or lets
// it sign in again. Without the mail server it does nothing.
func (client Client) LockMainMailbox(ctx context.Context, fields LockMainMailboxFields) ([]string, error) {
	return client.change(ctx, LockMainMailbox, fields)
}

// RemoveMailFolders removes the folders of mailboxes that write_mail_domain no longer lists, with
// all mail in them.
func (client Client) RemoveMailFolders(ctx context.Context, fields MailFoldersFields) ([]string, error) {
	return client.change(ctx, RemoveMailFolders, fields)
}

// RemoveMailDomain takes a domain out of the mail servers: its lines, its mailboxes' passwords
// and sessions, and its files. Without the mail server it does nothing.
func (client Client) RemoveMailDomain(ctx context.Context, fields DomainFields) ([]string, error) {
	return client.change(ctx, RemoveMailDomain, fields)
}

// ReadMailUsage reads how much mail each mailbox of a domain holds.
func (client Client) ReadMailUsage(ctx context.Context, fields DomainFields) (MailUsage, error) {
	return read[MailUsage](ctx, client, ReadMailUsage, fields)
}

// SendMail puts one message of the panel into Exim's queue, from noreply at the hostname. Without
// the mail server or a hostname it answers CodeUnreachable, and past the panel's messages of an
// hour CodeTooMany.
func (client Client) SendMail(ctx context.Context, fields MailMessageFields) ([]string, error) {
	return client.change(ctx, SendMail, fields)
}
