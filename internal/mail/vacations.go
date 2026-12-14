package mail

import (
	"context"
	"slices"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds what Vacation messages (122) lists, what Set new vacation message and Modify
// vacation message (123) do, and its delete. A vacation message belongs to one mailbox of the
// domain, the account's own among them, and each mailbox has at most one. Each job stores the
// row, has the root service write the text and then the domain's mail; when a step is refused or
// fails the rows are put back.

var errNoVacationMailbox = &accounts.FieldError{Field: FieldMailbox, Message: "Choose a mail account of this domain that has no vacation message."}

// Vacation is a vacation message as Vacation messages lists it and its page shows it. It answers
// mail from Start until End.
type Vacation struct {
	// Name is the name of the mailbox it belongs to: the username for the account's own.
	Name       string
	Address    string
	Text       string
	Start, End time.Time
}

func vacationOf(domain string, row vacationRow) Vacation {
	return Vacation{
		Name: row.name, Address: mailrules.SignInName(row.name, domain), Text: row.text,
		Start: time.Unix(row.start, 0), End: time.Unix(row.end, 0),
	}
}

// Vacations lists the vacation messages of a domain by the name of their mailbox.
func (service *Service) Vacations(ctx context.Context, domain sites.Domain) ([]Vacation, error) {
	rows, err := service.vacationsOf(ctx, domain.Name)
	if err != nil {
		return nil, err
	}
	listed := make([]Vacation, len(rows))
	for position, row := range rows {
		listed[position] = vacationOf(domain.Name, row)
	}
	return listed, nil
}

// Vacation returns the vacation message of a domain's mailbox by its name, for its page. A name
// that has none is refused like a domain of another account.
func (service *Service) Vacation(ctx context.Context, domain sites.Domain, name string) (Vacation, error) {
	row, err := service.vacationNamed(ctx, domain.Name, name)
	if err != nil {
		return Vacation{}, err
	}
	return vacationOf(domain.Name, row), nil
}

func (service *Service) vacationNamed(ctx context.Context, domain, name string) (vacationRow, error) {
	rows, err := service.vacationsOf(ctx, domain)
	if err != nil {
		return vacationRow{}, err
	}
	position := slices.IndexFunc(rows, func(row vacationRow) bool { return row.name == name })
	if position < 0 {
		return vacationRow{}, accounts.ErrNotAllowed
	}
	return rows[position], nil
}

// MailboxesWithoutVacation are the mailboxes Set new vacation message offers: the account's own
// first and then the domain's finished ones by name, each without a vacation message.
func (service *Service) MailboxesWithoutVacation(ctx context.Context, domain sites.Domain) ([]Mailbox, error) {
	rows, err := service.mailboxesOf(ctx, domain.Name)
	if err != nil {
		return nil, err
	}
	vacations, err := service.vacationsOf(ctx, domain.Name)
	if err != nil {
		return nil, err
	}
	hasVacation := func(name string) bool {
		return slices.ContainsFunc(vacations, func(vacation vacationRow) bool { return vacation.name == name })
	}
	var offered []Mailbox
	if !hasVacation(domain.Username) {
		offered = append(offered, Mailbox{Name: domain.Username, Address: mailrules.SignInName(domain.Username, domain.Name), IsAccountsOwn: true})
	}
	for _, row := range rows {
		if !row.isNotFinished && !hasVacation(row.name) {
			offered = append(offered, mailboxOf(domain.Name, row))
		}
	}
	return offered, nil
}

// TypedVacation is a vacation message as the form of Set new vacation message or Modify vacation
// message carries it. Modify takes no mailbox. A part of the day is a mailrules.PartOfDay, a date
// is written as mailrules.VacationDateLayout.
type TypedVacation struct {
	Mailbox              string
	Text                 string
	StartPart, StartDate string
	EndPart, EndDate     string
}

// typedVacation checks the text and the period of a typed vacation message and returns its row,
// without a name. The period is read in the server's time zone and must end after now.
func (service *Service) typedVacation(typed TypedVacation) (vacationRow, error) {
	text, err := mailrules.CheckReplyText(typed.Text)
	if err != nil {
		return vacationRow{}, refusedAt(FieldText, err)
	}
	start, err := mailrules.VacationMoment(typed.StartDate, mailrules.PartOfDay(typed.StartPart), time.Local)
	if err != nil {
		return vacationRow{}, refusedAt(FieldStartDate, err)
	}
	end, err := mailrules.VacationMoment(typed.EndDate, mailrules.PartOfDay(typed.EndPart), time.Local)
	if err != nil {
		return vacationRow{}, refusedAt(FieldEndDate, err)
	}
	if err := mailrules.CheckVacationPeriod(start, end, service.now()); err != nil {
		return vacationRow{}, refusedAt(FieldEndDate, err)
	}
	return vacationRow{text: text, start: start.Unix(), end: end.Unix()}, nil
}

// CreateVacation gives a mailbox of a finished domain without one a vacation message and returns
// the mailbox's address.
func (service *Service) CreateVacation(ctx context.Context, domain sites.Domain, typed TypedVacation, watcher steps.Watcher) (string, error) {
	if err := service.checkHasHostname(); err != nil {
		return "", err
	}
	created, err := service.typedVacation(typed)
	if err != nil {
		return "", err
	}
	created.name = typed.Mailbox
	address := mailrules.SignInName(created.name, domain.Name)
	return address, service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		offered, err := service.MailboxesWithoutVacation(ctx, current)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(offered, func(mailbox Mailbox) bool { return mailbox.Name == created.name }) {
			return errNoVacationMailbox
		}
		return service.writeChange(ctx, watcher, address, current,
			[]statement{insertVacation(domain.Name, created)}, []statement{deleteVacation(domain.Name, created.name)},
			service.setTextStep(current, rootapi.MailTextVacation, created.name, created.text))
	})
}

// ChangeVacation gives the vacation message of a mailbox of a finished domain the typed text,
// start and end.
func (service *Service) ChangeVacation(ctx context.Context, domain sites.Domain, name string, typed TypedVacation, watcher steps.Watcher) error {
	if err := service.checkHasHostname(); err != nil {
		return err
	}
	after, err := service.typedVacation(typed)
	if err != nil {
		return err
	}
	after.name = name
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		before, err := service.vacationNamed(ctx, domain.Name, name)
		if err != nil {
			return err
		}
		return service.writeChange(ctx, watcher, mailrules.SignInName(name, domain.Name), current,
			[]statement{setVacation(domain.Name, after)}, []statement{setVacation(domain.Name, before)},
			service.setTextStep(current, rootapi.MailTextVacation, name, after.text))
	})
}

// DeleteVacations deletes the vacation messages of ticked mailboxes of a finished domain, each
// named by its name and each once. A name without one refuses the whole request before anything
// changes.
func (service *Service) DeleteVacations(ctx context.Context, domain sites.Domain, ticked []string, watcher steps.Watcher) error {
	if err := service.checkHasHostname(); err != nil {
		return err
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		rows, err := service.vacationsOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		going, err := named(ticked, rows, func(row vacationRow) string { return row.name })
		if err != nil {
			return err
		}
		var removal, putBack []statement
		for _, row := range going {
			removal = append(removal, deleteVacation(domain.Name, row.name))
			putBack = append(putBack, insertVacation(domain.Name, row))
		}
		return service.writeChange(ctx, watcher, domain.Name, current, removal, putBack)
	})
}
