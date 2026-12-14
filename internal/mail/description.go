package mail

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
)

// errMailFull refuses a change after which the domain's description would not fit in one
// request to the root service.
var errMailFull = &accounts.FieldError{Message: "This domain's mail settings are full."}

// domainFields is the whole description of a domain's mail as the root service writes it: from
// the address its account has at this moment, suspended when the domain is or its account is kept
// out of the panel, local unless its MX records name another server, and with the rows as they
// stand now. Every mailbox row is in it, a not finished one too, so that what such a row's create
// wrote is not undone by the next change of the domain.
func (service *Service) domainFields(ctx context.Context, domain sites.Domain) (rootapi.MailDomainFields, error) {
	owner, found, err := service.accounts.Account(ctx, domain.Username)
	if err != nil {
		return rootapi.MailDomainFields{}, err
	}
	if !found {
		return rootapi.MailDomainFields{}, fmt.Errorf("the domain %s has no account %s", domain.Name, domain.Username)
	}
	creator, err := service.accounts.Creator(ctx, owner)
	if err != nil {
		return rootapi.MailDomainFields{}, err
	}
	address, hasAddress, err := service.addresses.AddressOf(ctx, owner)
	if err != nil {
		return rootapi.MailDomainFields{}, err
	}
	if !hasAddress {
		return rootapi.MailDomainFields{}, fmt.Errorf("the account %s of the domain %s has no IP address", owner.Username, domain.Name)
	}
	isTakenHere, err := service.isTakenHere(ctx, domain.Name)
	if err != nil {
		return rootapi.MailDomainFields{}, err
	}
	fields := rootapi.MailDomainFields{
		Username:  owner.Username,
		Domain:    domain.Name,
		Address:   address,
		Suspended: domain.Suspended || accounts.KeptOut(owner, creator),
		Local:     isTakenHere,
	}
	pointers, err := service.sites.Pointers(ctx, domain.Name)
	if err != nil {
		return rootapi.MailDomainFields{}, err
	}
	for _, pointer := range pointers {
		fields.Pointers = append(fields.Pointers, pointer.Name)
	}
	if err := service.addRows(ctx, &fields); err != nil {
		return rootapi.MailDomainFields{}, err
	}
	return fields, nil
}

// addRows puts the rows of the domain the fields are for into them.
func (service *Service) addRows(ctx context.Context, fields *rootapi.MailDomainFields) error {
	mailboxes, err := service.mailboxesOf(ctx, fields.Domain)
	if err != nil {
		return err
	}
	for _, mailbox := range mailboxes {
		fields.Mailboxes = append(fields.Mailboxes, rootapi.Mailbox{Name: mailbox.name, SizeMB: mailbox.sizeMB})
	}
	forwarders, err := service.forwardersOf(ctx, fields.Domain)
	if err != nil {
		return err
	}
	for _, forwarder := range forwarders {
		fields.Forwarders = append(fields.Forwarders, rootapi.Forwarder{Name: forwarder.name, Destination: forwarder.destination})
	}
	autoresponders, err := service.autorespondersOf(ctx, fields.Domain)
	if err != nil {
		return err
	}
	for _, autoresponder := range autoresponders {
		fields.Autoresponders = append(fields.Autoresponders, rootapi.Autoresponder{Name: autoresponder.name, CC: autoresponder.cc})
	}
	vacations, err := service.vacationsOf(ctx, fields.Domain)
	if err != nil {
		return err
	}
	for _, vacation := range vacations {
		fields.Vacations = append(fields.Vacations, rootapi.Vacation{Name: vacation.name, Start: vacation.start, End: vacation.end})
	}
	stored, err := service.settingsOf(ctx, fields.Domain)
	if err != nil {
		return err
	}
	fields.CatchAll = catchAllToWrite(stored)
	fields.Adult = stored.isAdultFiltered
	blocks, err := service.blocksOf(ctx, fields.Domain)
	if err != nil {
		return err
	}
	return addBlocks(fields, blocks)
}

// catchAllToWrite is the catch-all as the root service takes it: empty for "Fail".
func catchAllToWrite(stored domainSettings) string {
	switch stored.catchAllKind {
	case CatchAllIgnore:
		return mailrules.DestinationBlackhole
	case CatchAllAddress:
		return stored.catchAllAddress
	}
	return ""
}

// addBlocks sorts the blocks of a domain into the lists the root service takes them in.
func addBlocks(fields *rootapi.MailDomainFields, blocks []blockRow) error {
	for _, block := range blocks {
		switch mailrules.BlockKind(block.kind) {
		case mailrules.BlockAddress:
			fields.BlockedAddresses = append(fields.BlockedAddresses, block.value)
		case mailrules.BlockDomain:
			fields.BlockedDomains = append(fields.BlockedDomains, block.value)
		case mailrules.BlockWord:
			fields.BlockedWords = append(fields.BlockedWords, block.value)
		case mailrules.BlockSize:
			kilobytes, err := strconv.Atoi(block.value)
			if err != nil {
				return fmt.Errorf("the size block of %s: %w", fields.Domain, err)
			}
			fields.MaxKB = kilobytes
		default:
			return fmt.Errorf("the domain %s has a block of the kind %q", fields.Domain, block.kind)
		}
	}
	return nil
}

// checkFits refuses a description that would not fit in one request to the root service.
func checkFits(fields rootapi.MailDomainFields) error {
	requestBytes, err := rootapi.RequestBytes(rootapi.WriteMailDomain, fields)
	if err != nil {
		return err
	}
	if requestBytes > rootapi.MaxRequestBytes {
		return errMailFull
	}
	return nil
}

// GoesElsewhere says whether the domain's mail goes to another server: its MX records do not
// name this one.
func (service *Service) GoesElsewhere(ctx context.Context, domain sites.Domain) (bool, error) {
	isTakenHere, err := service.isTakenHere(ctx, domain.Name)
	return !isTakenHere, err
}

// isTakenHere says whether this server takes the mail of a domain from other servers.
func (service *Service) isTakenHere(ctx context.Context, domain string) (bool, error) {
	records, err := service.zones.MXRecords(ctx, domain)
	if err != nil {
		return false, err
	}
	mailServers := make([]string, len(records))
	for position, record := range records {
		mailServers[position] = record.Value
	}
	return takesMailOf(domain, service.settings.Current().Text(settings.Hostname), mailServers), nil
}

// takesMailOf is the rule of whose mail this server takes: a domain's, unless its zone has MX
// records and none of them names mail.<domain>, the domain itself or the panel's hostname. A
// domain without a zone has no MX records. Each mail server is a full name without its period.
func takesMailOf(domain, hostname string, mailServers []string) bool {
	if len(mailServers) == 0 {
		return true
	}
	ownNames := []string{"mail." + domain, domain}
	if hostname != "" {
		ownNames = append(ownNames, hostname)
	}
	return slices.ContainsFunc(mailServers, func(mailServer string) bool { return slices.Contains(ownNames, mailServer) })
}
