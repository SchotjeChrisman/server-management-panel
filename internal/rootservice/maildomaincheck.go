package rootservice

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/mailrules"
	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// checkMailDomain checks every field of a write_mail_domain request but the username, which is
// checked against the system, and returns the domain as package mailserver writes it.
func checkMailDomain(fields rootapi.MailDomainFields) (mailserver.Domain, error) {
	if err := siterules.CheckDomain(fields.Domain); err != nil {
		return mailserver.Domain{}, err
	}
	// The root unit sees no network interface, so the form of the address is all it checks.
	if err := siterules.CheckAddress(fields.Address); err != nil {
		return mailserver.Domain{}, err
	}
	if err := checkMailPointers(fields); err != nil {
		return mailserver.Domain{}, err
	}
	domain := mailserver.Domain{Username: fields.Username, Name: fields.Domain, CatchAll: fields.CatchAll, MaxKB: fields.MaxKB, IsAdultFilterOn: fields.Adult}
	var err error
	if domain.Mailboxes, err = checkMailboxes(fields); err != nil {
		return mailserver.Domain{}, err
	}
	if domain.Forwarders, err = checkForwarders(fields); err != nil {
		return mailserver.Domain{}, err
	}
	if domain.Autoresponders, err = checkAutoresponders(fields.Autoresponders); err != nil {
		return mailserver.Domain{}, err
	}
	if domain.Vacations, err = checkVacations(fields); err != nil {
		return mailserver.Domain{}, err
	}
	if err := mailrules.CheckCatchAll(fields.CatchAll); err != nil {
		return mailserver.Domain{}, err
	}
	if err := checkLocalCatchAll(fields); err != nil {
		return mailserver.Domain{}, err
	}
	if err := checkBlocks(fields); err != nil {
		return mailserver.Domain{}, err
	}
	domain.BlockedAddresses, domain.BlockedDomains, domain.BlockedWords = fields.BlockedAddresses, fields.BlockedDomains, fields.BlockedWords
	return domain, nil
}

// checkLocalCatchAll refuses a catch-all at the domain or one of its pointers that names neither a
// mailbox or forwarder of the request nor the account's own mailbox: the domain's unknown mail
// would go to an address that is unknown too.
func checkLocalCatchAll(fields rootapi.MailDomainFields) error {
	local, domain, _ := strings.Cut(fields.CatchAll, "@")
	if !slices.Contains(append([]string{fields.Domain}, fields.Pointers...), domain) {
		return nil
	}
	names := append(mailboxNames(fields), fields.Username)
	for _, forwarder := range fields.Forwarders {
		names = append(names, forwarder.Name)
	}
	// Exim reads the part before "@" in small letters; the address rule leaves it ASCII alone.
	if !slices.Contains(names, strings.ToLower(local)) {
		return errNoLocalCatchAll
	}
	return nil
}

func checkMailPointers(fields rootapi.MailDomainFields) error {
	if len(fields.Pointers) > siterules.MaxPointers {
		return withCode(rootapi.CodeTooMany, errTooManyPointers)
	}
	for _, pointer := range fields.Pointers {
		if err := siterules.CheckDomain(pointer); err != nil {
			return err
		}
	}
	return checkOnce("name", append([]string{fields.Domain}, fields.Pointers...))
}

// checkWithinCap refuses a list longer than its cap with the code too_many.
func checkWithinCap(what string, length, maxLength int) error {
	if length > maxLength {
		return withCode(rootapi.CodeTooMany, fmt.Errorf("A domain has at most %d %s.", maxLength, what))
	}
	return nil
}

func checkMailboxes(fields rootapi.MailDomainFields) ([]mailserver.Mailbox, error) {
	if err := checkWithinCap("mailboxes", len(fields.Mailboxes), mailrules.MaxMailboxesPerDomain); err != nil {
		return nil, err
	}
	mailboxes := make([]mailserver.Mailbox, 0, len(fields.Mailboxes))
	for _, mailbox := range fields.Mailboxes {
		if err := mailrules.CheckMailboxOrForwarderName(mailbox.Name, fields.Username); err != nil {
			return nil, fmt.Errorf("%q: %w", mailbox.Name, err)
		}
		if err := mailrules.CheckMailboxSize(mailbox.SizeMB); err != nil {
			return nil, fmt.Errorf("%q: %w", mailbox.Name, err)
		}
		mailboxes = append(mailboxes, mailserver.Mailbox{Name: mailbox.Name, QuotaMB: mailbox.SizeMB})
	}
	return mailboxes, nil
}

// checkForwarders also refuses a name that is a mailbox's: Exim would deliver to one of the two.
func checkForwarders(fields rootapi.MailDomainFields) ([]mailserver.Forwarder, error) {
	if err := checkWithinCap("forwarders", len(fields.Forwarders), mailrules.MaxForwardersPerDomain); err != nil {
		return nil, err
	}
	names := mailboxNames(fields)
	forwarders := make([]mailserver.Forwarder, 0, len(fields.Forwarders))
	for _, forwarder := range fields.Forwarders {
		if err := mailrules.CheckMailboxOrForwarderName(forwarder.Name, fields.Username); err != nil {
			return nil, fmt.Errorf("%q: %w", forwarder.Name, err)
		}
		if err := mailrules.CheckDestination(forwarder.Destination); err != nil {
			return nil, fmt.Errorf("%q: %w", forwarder.Name, err)
		}
		names = append(names, forwarder.Name)
		forwarders = append(forwarders, mailserver.Forwarder{Name: forwarder.Name, Destination: forwarder.Destination})
	}
	return forwarders, checkOnce("mailbox or forwarder", names)
}

func checkAutoresponders(autoresponders []rootapi.Autoresponder) ([]mailserver.Autoresponder, error) {
	if err := checkWithinCap("autoresponders", len(autoresponders), mailrules.MaxAutorespondersPerDomain); err != nil {
		return nil, err
	}
	checked := make([]mailserver.Autoresponder, 0, len(autoresponders))
	names := make([]string, 0, len(autoresponders))
	for _, autoresponder := range autoresponders {
		if err := mailrules.CheckName(autoresponder.Name); err != nil {
			return nil, fmt.Errorf("%q: %w", autoresponder.Name, err)
		}
		if autoresponder.CC != "" {
			if err := mailrules.CheckOutsideAddress(autoresponder.CC); err != nil {
				return nil, fmt.Errorf("%q: %w", autoresponder.Name, err)
			}
		}
		names = append(names, autoresponder.Name)
		checked = append(checked, mailserver.Autoresponder{Name: autoresponder.Name, CC: autoresponder.CC})
	}
	return checked, checkOnce("autoresponder", names)
}

// checkVacations wants each vacation message for a mailbox of the request or the account's own,
// none twice, so there are never more than mailboxes.
func checkVacations(fields rootapi.MailDomainFields) ([]mailserver.Vacation, error) {
	owners := append(mailboxNames(fields), fields.Username)
	vacations := make([]mailserver.Vacation, 0, len(fields.Vacations))
	names := make([]string, 0, len(fields.Vacations))
	for _, vacation := range fields.Vacations {
		if !slices.Contains(owners, vacation.Name) {
			return nil, fmt.Errorf("%q: %w", vacation.Name, errNotMailboxOrOwn)
		}
		if err := mailrules.CheckVacationSeconds(vacation.Start, vacation.End); err != nil {
			return nil, fmt.Errorf("%q: %w", vacation.Name, err)
		}
		names = append(names, vacation.Name)
		vacations = append(vacations, mailserver.Vacation{Name: vacation.Name, Start: vacation.Start, End: vacation.End})
	}
	return vacations, checkOnce("vacation message", names)
}

// checkBlocks checks every block by the rule of its kind, none twice and one size block at most,
// within the cap.
func checkBlocks(fields rootapi.MailDomainFields) error {
	var blocks []mailrules.Block
	for _, address := range fields.BlockedAddresses {
		blocks = append(blocks, mailrules.Block{Kind: mailrules.BlockAddress, Value: address})
	}
	for _, domain := range fields.BlockedDomains {
		blocks = append(blocks, mailrules.Block{Kind: mailrules.BlockDomain, Value: domain})
	}
	for _, word := range fields.BlockedWords {
		blocks = append(blocks, mailrules.Block{Kind: mailrules.BlockWord, Value: word})
	}
	if fields.MaxKB != 0 {
		blocks = append(blocks, mailrules.Block{Kind: mailrules.BlockSize, Value: strconv.Itoa(fields.MaxKB)})
	}
	if err := checkWithinCap("blocks", len(blocks), mailrules.MaxBlocksPerDomain); err != nil {
		return err
	}
	for index, block := range blocks {
		if err := mailrules.CheckBlock(block); err != nil {
			return fmt.Errorf("%q: %w", block.Value, err)
		}
		if err := mailrules.CheckNewBlock(blocks[:index], block); err != nil {
			return fmt.Errorf("%q: %w", block.Value, err)
		}
	}
	return nil
}

func mailboxNames(fields rootapi.MailDomainFields) []string {
	names := make([]string, 0, len(fields.Mailboxes))
	for _, mailbox := range fields.Mailboxes {
		names = append(names, mailbox.Name)
	}
	return names
}
