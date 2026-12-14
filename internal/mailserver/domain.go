package mailserver

import (
	"fmt"
	"strings"

	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
)

// Domain is everything of a domain's mail that its lookup files hold. Every value must have
// passed its rule.
type Domain struct {
	Username string
	Name     string
	// Mailboxes are the domain's own; the account's mailbox is in every domain's file without
	// being listed here.
	Mailboxes      []Mailbox
	Forwarders     []Forwarder
	Autoresponders []Autoresponder
	Vacations      []Vacation
	// CatchAll is empty for "Fail", mailrules.DestinationBlackhole for "Ignore", or an address.
	CatchAll string
	// MaxKB is the domain's size block, 0 for none.
	MaxKB            int
	BlockedAddresses []string
	BlockedDomains   []string
	BlockedWords     []string
	IsAdultFilterOn  bool
}

type Mailbox struct {
	Name string
	// QuotaMB is the mailbox size, 0 for no limit.
	QuotaMB int
}

type Forwarder struct {
	Name string
	// Destination is as the panel stores it: mailrules.DestinationFail, DestinationBlackhole,
	// or addresses joined by commas.
	Destination string
}

type Autoresponder struct {
	Name string
	// CC is the address the reply also goes to, or empty.
	CC string
}

// Vacation is a vacation message's name and its start and end in Unix seconds.
type Vacation struct {
	Name  string
	Start int64
	End   int64
}

// File is one file of a domain's folder.
type File struct {
	Name    string
	Content []byte
}

// The names of the six lookup files in a domain's folder, which the Exim configuration opens. The
// root service reads the mailboxes file too: it says which mailboxes a domain has.
const (
	MailboxesFileName      = "mailboxes"
	forwardersFileName     = "forwarders"
	autorespondersFileName = "autoresponders"
	vacationsFileName      = "vacations"
	settingsFileName       = "settings"
	blockedSendersFileName = "blocked_senders"
)

const (
	// failMessage is what a sender reads when a forwarder returns the message: Exim's ":fail:"
	// alone would give no reason.
	failMessage = "No such person here"
	// destinationSeparator is what Exim's address list wants between the addresses.
	destinationSeparator = ", "
	// blockedDomainLocalPart makes a blocked domain an item of Exim's address list.
	blockedDomainLocalPart = "*@"
)

// LookupFiles returns the six lookup files of the domain, in the same order every time. A file
// with nothing to say is empty, and is there all the same: Exim stops at one that is missing.
func LookupFiles(domain Domain) []File {
	return []File{
		{MailboxesFileName, mailboxesFile(domain)},
		{forwardersFileName, joinLines(domain.Forwarders, forwarderLine)},
		{autorespondersFileName, joinLines(domain.Autoresponders, autoresponderLine)},
		{vacationsFileName, joinLines(domain.Vacations, vacationLine)},
		{settingsFileName, settingsFile(domain)},
		{blockedSendersFileName, blockedSendersFile(domain)},
	}
}

// TextFile returns the file of an autoresponder's or vacation message's text, which Exim sends as
// it is.
func TextFile(text string) []byte {
	return []byte(text + lineEnd)
}

// mailboxesFile starts with the account's own mailbox: it takes mail at every domain of the
// account, into the home, without a size of its own.
func mailboxesFile(domain Domain) []byte {
	own := mailboxLine(domain.Username, 0, mailrules.MainMailboxFolder(domain.Username))
	return append([]byte(own), joinLines(domain.Mailboxes, func(mailbox Mailbox) string {
		return mailboxLine(mailbox.Name, mailbox.QuotaMB, mailrules.MailboxFolder(domain.Username, domain.Name, mailbox.Name))
	})...)
}

func mailboxLine(name string, quotaMB int, folder string) string {
	return fmt.Sprintf("%s: quota=%d dir=%s\n", name, quotaMB, folder)
}

// ParseMailboxes reads the mailboxes file of an account's domain that LookupFiles wrote, and
// returns the domain's own mailboxes.
func ParseMailboxes(content []byte, username, domain string) ([]Mailbox, error) {
	texts, err := splitLines(content)
	if err != nil {
		return nil, err
	}
	if rootapi.ValidUsername(username) != nil || len(texts) == 0 || texts[0]+lineEnd != mailboxLine(username, 0, mailrules.MainMailboxFolder(username)) {
		return nil, errNotAsWritten
	}
	var mailboxes []Mailbox
	isListed := map[string]bool{}
	for _, text := range texts[1:] {
		mailbox, err := parseMailboxLine(text, username, domain)
		if err != nil || isListed[mailbox.Name] {
			return nil, errNotAsWritten
		}
		isListed[mailbox.Name] = true
		mailboxes = append(mailboxes, mailbox)
	}
	return mailboxes, nil
}

func parseMailboxLine(text, username, domain string) (Mailbox, error) {
	name, values, hasColon := strings.Cut(text, ": quota=")
	quota, _, hasFolder := strings.Cut(values, " ")
	if !hasColon || !hasFolder || mailrules.CheckMailboxOrForwarderName(name, username) != nil {
		return Mailbox{}, errNotAsWritten
	}
	quotaMB, err := parseNumber(quota, 31)
	if err != nil || mailrules.CheckMailboxSize(int(quotaMB)) != nil {
		return Mailbox{}, errNotAsWritten
	}
	mailbox := Mailbox{Name: name, QuotaMB: int(quotaMB)}
	// The folder is the one place the line names the account and the domain.
	if text+lineEnd != mailboxLine(name, mailbox.QuotaMB, mailrules.MailboxFolder(username, domain, name)) {
		return Mailbox{}, errNotAsWritten
	}
	return mailbox, nil
}

func forwarderLine(forwarder Forwarder) string {
	destination := forwarder.Destination
	switch destination {
	case mailrules.DestinationFail:
		destination += " " + failMessage
	case mailrules.DestinationBlackhole:
	default:
		destination = strings.ReplaceAll(destination, ",", destinationSeparator)
	}
	return forwarder.Name + ": " + destination + lineEnd
}

// autoresponderLine has nothing after its colon for an autoresponder without a CC; the lookup
// still finds the name.
func autoresponderLine(autoresponder Autoresponder) string {
	if autoresponder.CC == "" {
		return autoresponder.Name + ":" + lineEnd
	}
	return autoresponder.Name + ": " + autoresponder.CC + lineEnd
}

func vacationLine(vacation Vacation) string {
	return fmt.Sprintf("%s: start=%d end=%d\n", vacation.Name, vacation.Start, vacation.End)
}

// settingsFile has a line for each setting that is not at its start: "Fail" has no catch_all
// line, no size block no max_kb line, and no word blocks and no adult filter no blocked line.
func settingsFile(domain Domain) []byte {
	var content strings.Builder
	if domain.CatchAll != "" {
		content.WriteString("catch_all: " + domain.CatchAll + lineEnd)
	}
	if domain.MaxKB > 0 {
		fmt.Fprintf(&content, "max_kb: %d\n", domain.MaxKB)
	}
	if pattern := blockedPattern(domain.BlockedWords, domain.IsAdultFilterOn); pattern != "" {
		content.WriteString("blocked: " + pattern + lineEnd)
	}
	return []byte(content.String())
}

func blockedSendersFile(domain Domain) []byte {
	var content strings.Builder
	for _, address := range domain.BlockedAddresses {
		content.WriteString(address + lineEnd)
	}
	for _, blocked := range domain.BlockedDomains {
		content.WriteString(blockedDomainLocalPart + blocked + lineEnd)
	}
	return []byte(content.String())
}
