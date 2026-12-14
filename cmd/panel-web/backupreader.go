package main

import (
	"context"
	"slices"
	"strconv"
	"time"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/certificates"
	"serverpanel/internal/databases"
	"serverpanel/internal/ftp"
	"serverpanel/internal/mail"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/sites"
)

// backupReader reads what a backup's manifest holds of an account from the packages that keep
// it, so that backups imports none of them.
type backupReader struct {
	sites        *sites.Service
	certificates *certificates.Service
	databases    *databases.Service
	mail         *mail.Service
	ftp          *ftp.Service
}

func (reader backupReader) Domains(ctx context.Context, username string) (domains, pasted []string, err error) {
	finished, err := reader.finishedDomains(ctx, username)
	if err != nil {
		return nil, nil, err
	}
	for _, domain := range finished {
		domains = append(domains, domain.Name)
		row, err := reader.certificates.RowOf(ctx, domain.Name)
		if err != nil {
			return nil, nil, err
		}
		if row.Source == certificates.SourcePasted {
			pasted = append(pasted, domain.Name)
		}
	}
	return domains, pasted, nil
}

func (reader backupReader) finishedDomains(ctx context.Context, username string) ([]sites.Domain, error) {
	all, err := reader.sites.Of(ctx, username)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(domain sites.Domain) bool { return domain.NotFinished }), nil
}

func (reader backupReader) Databases(ctx context.Context, username string) ([]backupfile.Database, error) {
	return reader.databases.FinishedWithUsers(ctx, username)
}

// Rows fills, per finished domain, the members of the ticked parts that are made of rows.
func (reader backupReader) Rows(ctx context.Context, manifest *backupfile.Manifest) error {
	domains, err := reader.finishedDomains(ctx, manifest.Username)
	if err != nil {
		return err
	}
	for _, part := range manifest.Parts {
		fill, isMadeOfRows := reader.partFillers()[part]
		if !isMadeOfRows {
			continue
		}
		for _, domain := range domains {
			if err := fill(ctx, manifest, domain); err != nil {
				return err
			}
		}
	}
	return nil
}

type partFiller func(ctx context.Context, manifest *backupfile.Manifest, domain sites.Domain) error

func (reader backupReader) partFillers() map[string]partFiller {
	return map[string]partFiller{
		backupfile.PartSubdomainLists:   reader.fillSubdomains,
		backupfile.PartPOPAccounts:      reader.fillMailboxes,
		backupfile.PartForwarders:       reader.fillForwarders,
		backupfile.PartAutoresponders:   reader.fillAutoresponders,
		backupfile.PartVacationMessages: reader.fillVacations,
		backupfile.PartEmailSettings:    reader.fillEmailSettings,
		backupfile.PartFTPAccounts:      reader.fillFTPAccounts,
		backupfile.PartFTPSettings:      reader.fillFTPSettings,
	}
}

func (reader backupReader) fillSubdomains(ctx context.Context, manifest *backupfile.Manifest, domain sites.Domain) error {
	labels, err := reader.sites.Subdomains(ctx, domain.Name)
	if err != nil {
		return err
	}
	setRow(&manifest.Subdomains, domain.Name, labels)
	return nil
}

// fillMailboxes leaves out the account's own mailbox, which every domain lists and no form
// creates, and one whose create stopped halfway.
func (reader backupReader) fillMailboxes(ctx context.Context, manifest *backupfile.Manifest, domain sites.Domain) error {
	listing, err := reader.mail.Mailboxes(ctx, domain)
	if err != nil {
		return err
	}
	var mailboxes []backupfile.Mailbox
	for _, mailbox := range listing.Mailboxes {
		if mailbox.IsAccountsOwn || mailbox.IsNotFinished {
			continue
		}
		mailboxes = append(mailboxes, manifestMailbox(mailbox))
	}
	setRow(&manifest.Mailboxes, domain.Name, mailboxes)
	return nil
}

// manifestMailbox is the mailbox as Create mail account takes it, where a size of 0 is none.
func manifestMailbox(mailbox mail.Mailbox) backupfile.Mailbox {
	return backupfile.Mailbox{Name: mailbox.Name, Size: strconv.Itoa(mailbox.SizeMB)}
}

func (reader backupReader) fillForwarders(ctx context.Context, manifest *backupfile.Manifest, domain sites.Domain) error {
	forwarders, err := reader.mail.Forwarders(ctx, domain)
	if err != nil {
		return err
	}
	var rows []backupfile.Forwarder
	for _, forwarder := range forwarders {
		rows = append(rows, backupfile.Forwarder{Name: forwarder.Name, Destination: forwarder.Destination})
	}
	setRow(&manifest.Forwarders, domain.Name, rows)
	return nil
}

func (reader backupReader) fillAutoresponders(ctx context.Context, manifest *backupfile.Manifest, domain sites.Domain) error {
	autoresponders, err := reader.mail.Autoresponders(ctx, domain)
	if err != nil {
		return err
	}
	var rows []backupfile.Autoresponder
	for _, autoresponder := range autoresponders {
		rows = append(rows, backupfile.Autoresponder{Name: autoresponder.Name, Text: autoresponder.Text, CC: autoresponder.CC})
	}
	setRow(&manifest.Autoresponders, domain.Name, rows)
	return nil
}

// fillVacations writes each start and end as the form takes them, in the server's time zone.
func (reader backupReader) fillVacations(ctx context.Context, manifest *backupfile.Manifest, domain sites.Domain) error {
	vacations, err := reader.mail.Vacations(ctx, domain)
	if err != nil {
		return err
	}
	var rows []backupfile.Vacation
	for _, vacation := range vacations {
		start, end := vacation.Start.In(time.Local), vacation.End.In(time.Local)
		rows = append(rows, backupfile.Vacation{
			Mailbox: vacation.Name, Text: vacation.Text,
			StartPart: string(mailrules.PartOfDayAt(start)), StartDate: start.Format(mailrules.VacationDateLayout),
			EndPart: string(mailrules.PartOfDayAt(end)), EndDate: end.Format(mailrules.VacationDateLayout),
		})
	}
	setRow(&manifest.Vacations, domain.Name, rows)
	return nil
}

func (reader backupReader) fillEmailSettings(ctx context.Context, manifest *backupfile.Manifest, domain sites.Domain) error {
	catchAll, err := reader.mail.CatchAll(ctx, domain)
	if err != nil {
		return err
	}
	filters, err := reader.mail.SpamFilters(ctx, domain)
	if err != nil {
		return err
	}
	settings := backupfile.EmailSettings{
		CatchAllKind: catchAll.Kind, CatchAllAddress: catchAll.Address, Blocks: []backupfile.SpamBlock{}, IsAdultFiltered: filters.IsAdultFiltered,
	}
	for _, block := range filters.Blocks {
		settings.Blocks = append(settings.Blocks, backupfile.SpamBlock{Kind: string(block.Kind), Value: block.Value})
	}
	setRow(&manifest.EmailSettings, domain.Name, settings)
	return nil
}

// fillFTPAccounts leaves out the account named after the user, which no form creates.
func (reader backupReader) fillFTPAccounts(ctx context.Context, manifest *backupfile.Manifest, domain sites.Domain) error {
	ftpAccounts, err := reader.ftp.Accounts(ctx, domain)
	if err != nil {
		return err
	}
	var rows []backupfile.FTPAccount
	for _, account := range ftpAccounts {
		if account.Local != "" {
			rows = append(rows, backupfile.FTPAccount{Local: account.Local, Access: string(account.Access)})
		}
	}
	setRow(&manifest.FTPAccounts, domain.Name, rows)
	return nil
}

func (reader backupReader) fillFTPSettings(ctx context.Context, manifest *backupfile.Manifest, domain sites.Domain) error {
	anonymous, err := reader.ftp.AnonymousOf(ctx, domain)
	if err != nil {
		return err
	}
	setRow(&manifest.FTPSettings, domain.Name, backupfile.FTPSettings{IsOn: anonymous.IsOn, Upload: anonymous.Upload, Welcome: anonymous.Welcome})
	return nil
}

// setRow puts a domain's value into a member of the manifest, made on its first value.
func setRow[Value any](member *map[string]Value, domain string, value Value) {
	if *member == nil {
		*member = map[string]Value{}
	}
	(*member)[domain] = value
}
