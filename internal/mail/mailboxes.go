package mail

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/filerules"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds what E-mail accounts (113) lists, what Create mail account (114) and Modify
// mail account (116) do, and its delete. Each change is a job of its own under the one lock of
// sites, on a finished domain of the account. The rows are written first and the domain's mail
// sent after them; what is undone when the root service does not take it is said at each job.

// usageWait is how long E-mail accounts waits for what the mailboxes hold before it shows its
// rows without it.
const usageWait = 5 * time.Second

var (
	errNameTaken       = &accounts.FieldError{Field: FieldName, Message: "This domain has a mail account or forwarder of that name already."}
	errNamedByCatchAll = &accounts.FieldError{Message: "The catch-all sends to this address. Change the catch-all first."}
	errTooManyTicked   = &accounts.FieldError{Message: fmt.Sprintf("Tick at most %d rows at a time.", filerules.MaxTickedNames)}
)

// Mailbox is a mailbox as E-mail accounts lists it.
type Mailbox struct {
	// Name is the part of the address before "@": the username for the account's own mailbox.
	Name    string
	Address string
	// SizeMB is the mailbox's size limit, 0 for none. The account's own mailbox has none.
	SizeMB int
	// IsNotFinished says that its create stopped halfway: it cannot sign in, and can only be
	// deleted.
	IsNotFinished bool
	// IsAccountsOwn says that this is the account's own mailbox, which every domain lists and
	// which cannot be deleted.
	IsAccountsOwn bool
	// UsedBytes is what the mailbox holds by the mail server's count, while IsUsageKnown.
	UsedBytes    int64
	IsUsageKnown bool
	// LastSignIn is when Dovecot last logged its sign-in; the zero time: never.
	LastSignIn time.Time
}

// Listing is the mailboxes of a domain with what they hold.
type Listing struct {
	Mailboxes []Mailbox
	// IsNotInstalled says that the root service answered that the mail server is not installed.
	IsNotInstalled bool
}

// Mailboxes lists the mailboxes of a domain, the account's own first and then the domain's own by
// name, with what each holds as far as the root service answered within the wait.
func (service *Service) Mailboxes(ctx context.Context, domain sites.Domain) (Listing, error) {
	rows, err := service.mailboxesOf(ctx, domain.Name)
	if err != nil {
		return Listing{}, err
	}
	mainLastSignIn, err := service.mainLastSignIn(ctx, domain.Username)
	if err != nil {
		return Listing{}, err
	}
	listed := []Mailbox{{Name: domain.Username, Address: mailrules.SignInName(domain.Username, domain.Name), IsAccountsOwn: true, LastSignIn: mainLastSignIn}}
	for _, row := range rows {
		listed = append(listed, mailboxOf(domain.Name, row))
	}
	usage, isNotInstalled := service.usageOf(ctx, domain)
	for position := range listed {
		listed[position].UsedBytes, listed[position].IsUsageKnown = usage[listed[position].Name]
	}
	return Listing{Mailboxes: listed, IsNotInstalled: isNotInstalled}, nil
}

func mailboxOf(domain string, row mailboxRow) Mailbox {
	return Mailbox{
		Name: row.name, Address: mailrules.SignInName(row.name, domain), SizeMB: row.sizeMB, IsNotFinished: row.isNotFinished,
		LastSignIn: momentOrNever(row.lastSignIn),
	}
}

// usageOf asks the root service what the mailboxes of a domain hold, by name, and waits for the
// answer no longer than usageWait. Without an answer the map is empty; isNotInstalled says that
// the answer was that the mail server is not installed.
func (service *Service) usageOf(ctx context.Context, domain sites.Domain) (usage map[string]int64, isNotInstalled bool) {
	ctx, cancel := context.WithTimeout(ctx, service.usageWait)
	defer cancel()
	answer, err := service.rootService.ReadMailUsage(ctx, rootapi.DomainFields{Username: domain.Username, Domain: domain.Name})
	if refusalCode(err) == rootapi.CodeUnreachable {
		return nil, true
	}
	if err != nil {
		log.Printf("what the mailboxes of %s hold was not read: %v", domain.Name, err)
		return nil, false
	}
	return answer.Bytes, false
}

// Mailbox returns a finished mailbox of a domain by its name, for its page. A name that is not
// one, or one that is not finished, is refused like a domain of another account.
func (service *Service) Mailbox(ctx context.Context, domain sites.Domain, name string) (Mailbox, error) {
	row, err := service.finishedMailbox(ctx, domain.Name, name)
	if err != nil {
		return Mailbox{}, err
	}
	return mailboxOf(domain.Name, row), nil
}

func (service *Service) finishedMailbox(ctx context.Context, domain, name string) (mailboxRow, error) {
	rows, err := service.mailboxesOf(ctx, domain)
	if err != nil {
		return mailboxRow{}, err
	}
	position := slices.IndexFunc(rows, func(row mailboxRow) bool { return row.name == name && !row.isNotFinished })
	if position < 0 {
		return mailboxRow{}, accounts.ErrNotAllowed
	}
	return rows[position], nil
}

// MailboxesNamed returns the ticked mailboxes of a domain, each named by its name and each once,
// by name. A name that is not one of the domain's mailboxes refuses them all.
func (service *Service) MailboxesNamed(ctx context.Context, domain sites.Domain, ticked []string) ([]Mailbox, error) {
	rows, err := service.rowsNamed(ctx, domain.Name, ticked)
	if err != nil {
		return nil, err
	}
	named := make([]Mailbox, len(rows))
	for position, row := range rows {
		named[position] = mailboxOf(domain.Name, row)
	}
	return named, nil
}

func (service *Service) rowsNamed(ctx context.Context, domain string, ticked []string) ([]mailboxRow, error) {
	rows, err := service.mailboxesOf(ctx, domain)
	if err != nil {
		return nil, err
	}
	return named(ticked, rows, func(row mailboxRow) string { return row.name })
}

// TypedMailbox is a mailbox as the form of Create mail account or Modify mail account carries
// it. Modify takes no name, and its password may be empty: then the password stays.
type TypedMailbox struct {
	Name     string
	Password string
	Size     string
}

// CreateMailbox adds a mailbox to a finished domain of the account and returns its address. The
// row is written marked not finished, a folder of its name that is in the home already goes, the
// domain's mail is sent with the row, the password is set, and then the mark goes. When the mail
// server is not installed the row goes again; when a step fails otherwise the row stays not
// finished.
func (service *Service) CreateMailbox(ctx context.Context, owner accounts.Account, domain sites.Domain, typed TypedMailbox, watcher steps.Watcher) (string, error) {
	if err := service.checkHasHostname(); err != nil {
		return "", err
	}
	name, err := mailrules.TypedName(typed.Name)
	if err != nil {
		return "", refusedAt(FieldName, err)
	}
	if err := mailrules.CheckMailboxOrForwarderName(name, owner.Username); err != nil {
		return "", refusedAt(FieldName, err)
	}
	if err := mailrules.CheckPassword(typed.Password); err != nil {
		return "", refusedAt(FieldPassword, err)
	}
	sizeMB, err := mailrules.ParseMailboxSize(typed.Size)
	if err != nil {
		return "", refusedAt(FieldSize, err)
	}
	address := mailrules.SignInName(name, domain.Name)
	return address, service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		if err := service.checkNameIsFree(ctx, domain.Name, name); err != nil {
			return err
		}
		if err := service.checkRoomFor(ctx, owner, domain.Name, mailboxesCounted); err != nil {
			return err
		}
		created := mailboxRow{name: name, sizeMB: sizeMB, isNotFinished: true, created: service.now().Unix()}
		if err := service.change(ctx, insertMailbox(domain.Name, created)); err != nil {
			return err
		}
		removeRow := func() error { return service.change(ctx, deleteMailbox(domain.Name, name)) }
		fields, err := service.domainFields(ctx, current)
		if err != nil {
			return errors.Join(err, removeRow())
		}
		if err := checkFits(fields); err != nil {
			return errors.Join(err, removeRow())
		}
		var isWritten bool
		// A folder of the name can only be an old mailbox's, left by a delete that did not finish:
		// the new mailbox must not read its mail.
		removeOldFolder := service.removeFoldersStep(current, []string{name})
		err = run(ctx, watcher, address, removeOldFolder, service.writeDomainStep(fields, &isWritten), service.setPasswordStep(owner.Username, address, typed.Password))
		if errors.Is(err, errNotInstalled) {
			return errors.Join(err, removeRow())
		}
		if err != nil {
			return err
		}
		return service.change(ctx, markMailboxFinished(domain.Name, name))
	})
}

// checkNameIsFree refuses a name a mailbox or forwarder of the domain has already.
func (service *Service) checkNameIsFree(ctx context.Context, domain, name string) error {
	mailboxes, err := service.mailboxesOf(ctx, domain)
	if err != nil {
		return err
	}
	forwarders, err := service.forwardersOf(ctx, domain)
	if err != nil {
		return err
	}
	isMailbox := slices.ContainsFunc(mailboxes, func(row mailboxRow) bool { return row.name == name })
	isForwarder := slices.ContainsFunc(forwarders, func(row forwarderRow) bool { return row.name == name })
	if isMailbox || isForwarder {
		return errNameTaken
	}
	return nil
}

// ChangeMailbox gives a finished mailbox of a finished domain the typed size and, when one is
// typed, a new password, which also ends its open sessions. A new size is stored and the domain's
// mail sent; when that is not written, the old size is stored again.
func (service *Service) ChangeMailbox(ctx context.Context, owner accounts.Account, domain sites.Domain, name string, typed TypedMailbox, watcher steps.Watcher) error {
	if err := service.checkHasHostname(); err != nil {
		return err
	}
	sizeMB, err := mailrules.ParseMailboxSize(typed.Size)
	if err != nil {
		return refusedAt(FieldSize, err)
	}
	isNewPassword := typed.Password != ""
	if isNewPassword {
		if err := mailrules.CheckPassword(typed.Password); err != nil {
			return refusedAt(FieldPassword, err)
		}
	}
	address := mailrules.SignInName(name, domain.Name)
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		before, err := service.finishedMailbox(ctx, domain.Name, name)
		if err != nil {
			return err
		}
		var list []steps.Step
		var isWritten bool
		isNewSize := sizeMB != before.sizeMB
		if isNewSize {
			write, err := service.storeSize(ctx, current, name, sizeMB, before.sizeMB, &isWritten)
			if err != nil {
				return err
			}
			list = append(list, write)
		}
		if isNewPassword {
			list = append(list, service.setPasswordStep(owner.Username, address, typed.Password))
		}
		if len(list) == 0 {
			return nil
		}
		err = run(ctx, watcher, address, list...)
		if err != nil && isNewSize && !isWritten {
			return errors.Join(err, service.change(ctx, setMailboxSize(domain.Name, name, before.sizeMB)))
		}
		return err
	})
}

// storeSize stores the new size of a mailbox and returns the step that sends the domain's mail
// with it. When the mail no longer fits in a request the old size is stored again.
func (service *Service) storeSize(ctx context.Context, domain sites.Domain, name string, sizeMB, oldSizeMB int, isWritten *bool) (steps.Step, error) {
	if err := service.change(ctx, setMailboxSize(domain.Name, name, sizeMB)); err != nil {
		return steps.Step{}, err
	}
	fields, err := service.domainFields(ctx, domain)
	if err == nil {
		err = checkFits(fields)
	}
	if err != nil {
		return steps.Step{}, errors.Join(err, service.change(ctx, setMailboxSize(domain.Name, name, oldSizeMB)))
	}
	return service.writeDomainStep(fields, isWritten), nil
}

// SetMainPassword gives the account's own mailbox the typed password and ends its open sessions.
// Until it has one it cannot sign in.
func (service *Service) SetMainPassword(ctx context.Context, owner accounts.Account, password string, watcher steps.Watcher) error {
	if err := service.checkHasHostname(); err != nil {
		return err
	}
	if err := mailrules.CheckPassword(password); err != nil {
		return refusedAt(FieldPassword, err)
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		return run(ctx, watcher, owner.Username, service.setPasswordStep(owner.Username, owner.Username, password))
	})
}

// DeleteMailboxes deletes ticked mailboxes of a finished domain, each named by its name and each
// once, with the vacation messages for them. A name that is not one of the domain's mailboxes, or
// that the catch-all sends to, refuses the whole request before anything changes. The rows are
// marked not finished and the domain's mail is sent without them, so nothing is delivered to them
// and nobody signs in; then their folders are removed, and only then the rows. When the mail is
// not written the rows are put back as they were; when the delete stops after that, the rows stay
// not finished until a delete removes their folders, so the name is not taken anew over the old
// mail.
func (service *Service) DeleteMailboxes(ctx context.Context, owner accounts.Account, domain sites.Domain, ticked []string, watcher steps.Watcher) error {
	if err := service.checkHasHostname(); err != nil {
		return err
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		going, err := service.rowsNamed(ctx, domain.Name, ticked)
		if err != nil {
			return err
		}
		names := make([]string, len(going))
		for position, row := range going {
			names[position] = row.name
		}
		if err := service.checkNotNamedByCatchAll(ctx, current, names); err != nil {
			return err
		}
		removal, putBack, err := service.removalOf(ctx, domain.Name, going)
		if err != nil {
			return err
		}
		if err := service.change(ctx, removal...); err != nil {
			return err
		}
		fields, err := service.domainFields(ctx, current)
		if err != nil {
			return errors.Join(err, service.change(ctx, putBack...))
		}
		fields.Mailboxes = slices.DeleteFunc(fields.Mailboxes, func(mailbox rootapi.Mailbox) bool { return slices.Contains(names, mailbox.Name) })
		var isWritten bool
		removeFolders := service.removeFoldersStep(current, names)
		err = run(ctx, watcher, domain.Name, service.writeDomainStep(fields, &isWritten), removeFolders)
		if err != nil && !isWritten {
			return errors.Join(err, service.change(ctx, putBack...))
		}
		var failed *sites.FailedError
		if errors.As(err, &failed) {
			failed.Reason = "The mail accounts no longer sign in, but their folders are still in the home: " + strings.Join(foldersOf(current, names), ", ") + ". Delete them again."
		}
		if err != nil {
			return err
		}
		return service.change(ctx, deletionOf(domain.Name, names)...)
	})
}

// checkNotNamedByCatchAll refuses to delete a mailbox or forwarder of these names that the
// domain's catch-all sends to.
func (service *Service) checkNotNamedByCatchAll(ctx context.Context, domain sites.Domain, names []string) error {
	stored, err := service.settingsOf(ctx, domain.Name)
	if err != nil || stored.catchAllKind != CatchAllAddress {
		return err
	}
	local, isAtDomain, err := service.localPartAtDomain(ctx, domain, stored.catchAllAddress)
	if err != nil {
		return err
	}
	if isAtDomain && slices.Contains(names, local) {
		return errNamedByCatchAll
	}
	return nil
}

// localPartAtDomain returns the part before "@" of an address at the domain itself or at one of
// its pointers; isAtDomain is false for an address elsewhere.
func (service *Service) localPartAtDomain(ctx context.Context, domain sites.Domain, address string) (local string, isAtDomain bool, err error) {
	local, addressDomain, _ := strings.Cut(address, "@")
	if addressDomain == domain.Name {
		return local, true, nil
	}
	pointers, err := service.sites.Pointers(ctx, domain.Name)
	if err != nil {
		return "", false, err
	}
	return local, slices.ContainsFunc(pointers, func(pointer sites.Pointer) bool { return pointer.Name == addressDomain }), nil
}

// removalOf returns the statements that mark the rows of mailboxes not finished and remove the
// rows of their vacation messages, and those that put them back as they are now.
func (service *Service) removalOf(ctx context.Context, domain string, going []mailboxRow) (removal, putBack []statement, err error) {
	vacations, err := service.vacationsOf(ctx, domain)
	if err != nil {
		return nil, nil, err
	}
	for _, row := range going {
		if !row.isNotFinished {
			removal = append(removal, markMailboxNotFinished(domain, row.name))
			putBack = append(putBack, markMailboxFinished(domain, row.name))
		}
		position := slices.IndexFunc(vacations, func(vacation vacationRow) bool { return vacation.name == row.name })
		if position >= 0 {
			removal = append(removal, deleteVacation(domain, row.name))
			putBack = append(putBack, insertVacation(domain, vacations[position]))
		}
	}
	return removal, putBack, nil
}

// deletionOf returns the statements that remove the rows of mailboxes whose folders are gone.
func deletionOf(domain string, names []string) []statement {
	deletion := make([]statement, len(names))
	for position, name := range names {
		deletion[position] = deleteMailbox(domain, name)
	}
	return deletion
}

// removeFoldersStep has the root service remove the folders of mailboxes, with all mail in them.
func (service *Service) removeFoldersStep(domain sites.Domain, names []string) steps.Step {
	fields := rootapi.MailFoldersFields{Username: domain.Username, Domain: domain.Name, Names: names}
	return steps.Step{Phrase: "Remove folders " + strings.Join(foldersOf(domain, names), ", "), Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.RemoveMailFolders(ctx, fields)
	}}
}

func foldersOf(domain sites.Domain, names []string) []string {
	folders := make([]string, len(names))
	for position, name := range names {
		folders[position] = mailrules.MailboxFolder(domain.Username, domain.Name, name)
	}
	return folders
}
