package web

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/databases"
	"serverpanel/internal/dbrules"
	"serverpanel/internal/ftp"
	"serverpanel/internal/mail"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// restoreSettings is backups.Settings for the session's account: each row of a backup goes
// through the function the page of its feature calls, and each change writes the Activity entry
// that page writes, started by the session that started the restore.
type restoreSettings struct {
	site      *site
	actor     accounts.Account
	startedBy string
}

// errNameOfAnotherAccount refuses a database or database user of the backup whose name lacks the
// account's prefix: the page would put the prefix in front and make another name.
var errNameOfAnotherAccount = &accounts.FieldError{Message: "The name does not begin with this account's prefix."}

// errRowNotAllowed is the sentence of a row the panel does not let the account have.
var errRowNotAllowed = &accounts.FieldError{Message: "The panel does not let this account have it."}

func (site *site) restoreSettingsFor(r *http.Request, actor accounts.Account) restoreSettings {
	return restoreSettings{site: site, actor: actor, startedBy: startedBy(sessionOf(r))}
}

// watch is the watcher of the jobs of one kind of change, named as its page names them. Unlike
// watchJobs it is not one of the request's: the restore changes rows after the page answered.
func (restore restoreSettings) watch(what func(subject string) string) steps.Watcher {
	return restore.site.activity.Watch(func(subject string) activity.Entry {
		return activity.Entry{What: what(subject), For: restore.actor.Username, StartedBy: restore.startedBy}
	})
}

func (restore restoreSettings) domain(ctx context.Context, name string) (sites.Domain, error) {
	domain, err := restore.site.sites.Finished(ctx, restore.actor, name)
	return domain, asRefusal(err)
}

// asRefusal gives a refusal of a feature the page's sentence, as backups counts it.
func asRefusal(err error) error {
	var failed *sites.FailedError
	switch {
	case errors.As(err, &failed):
		return &accounts.FieldError{Message: failed.Reason}
	case errors.Is(err, accounts.ErrNotAllowed):
		return errRowNotAllowed
	}
	return err
}

// changeOrCreate changes the row when look finds it and creates it when look says there is none.
func changeOrCreate(look func() error, change, create func() error) (created bool, err error) {
	err = look()
	if err == nil {
		return false, asRefusal(change())
	}
	if !errors.Is(err, accounts.ErrNotAllowed) {
		return false, err
	}
	return true, asRefusal(create())
}

func (restore restoreSettings) Subdomain(ctx context.Context, domain, label string) (bool, error) {
	labels, err := restore.site.sites.Subdomains(ctx, domain)
	if err != nil || slices.Contains(labels, label) {
		return false, err
	}
	what := func(domain string) string { return "Create subdomain " + sites.SubdomainName(label, domain) }
	_, err = restore.site.sites.CreateSubdomain(ctx, restore.actor, domain, label, restore.watch(what))
	return true, asRefusal(err)
}

func (restore restoreSettings) Mailbox(ctx context.Context, name string, mailbox backupfile.Mailbox, password string) (bool, error) {
	domain, err := restore.domain(ctx, name)
	if err != nil {
		return false, err
	}
	service := restore.site.mail
	return changeOrCreate(
		func() error { _, err := service.Mailbox(ctx, domain, mailbox.Name); return err },
		func() error {
			typed := mail.TypedMailbox{Size: mailbox.Size}
			return service.ChangeMailbox(ctx, restore.actor, domain, mailbox.Name, typed, restore.watch(whatModifiesMailAccount))
		},
		func() error {
			typed := mail.TypedMailbox{Name: mailbox.Name, Password: password, Size: mailbox.Size}
			_, err := service.CreateMailbox(ctx, restore.actor, domain, typed, restore.watch(whatCreatesMailAccount))
			return err
		})
}

func (restore restoreSettings) Forwarder(ctx context.Context, name string, forwarder backupfile.Forwarder) (bool, error) {
	domain, err := restore.domain(ctx, name)
	if err != nil {
		return false, err
	}
	service := restore.site.mail
	typed := mail.TypedForwarder{Name: forwarder.Name, Destination: forwarder.Destination}
	return changeOrCreate(
		func() error { _, err := service.Forwarder(ctx, domain, forwarder.Name); return err },
		func() error {
			return service.ChangeForwarder(ctx, domain, forwarder.Name, typed, restore.watch(whatModifiesForwarder))
		},
		func() error {
			_, err := service.CreateForwarder(ctx, restore.actor, domain, typed, restore.watch(whatCreatesForwarder))
			return err
		})
}

func (restore restoreSettings) Autoresponder(ctx context.Context, name string, autoresponder backupfile.Autoresponder) (bool, error) {
	domain, err := restore.domain(ctx, name)
	if err != nil {
		return false, err
	}
	service := restore.site.mail
	typed := mail.TypedAutoresponder{Name: autoresponder.Name, Text: autoresponder.Text, HasCC: autoresponder.CC != "", CC: autoresponder.CC}
	return changeOrCreate(
		func() error { _, err := service.Autoresponder(ctx, domain, autoresponder.Name); return err },
		func() error {
			return service.ChangeAutoresponder(ctx, domain, autoresponder.Name, typed, restore.watch(whatModifiesAutoresponder))
		},
		func() error {
			_, err := service.CreateAutoresponder(ctx, restore.actor, domain, typed, restore.watch(whatCreatesAutoresponder))
			return err
		})
}

func (restore restoreSettings) Vacation(ctx context.Context, name string, vacation backupfile.Vacation) (bool, error) {
	domain, err := restore.domain(ctx, name)
	if err != nil {
		return false, err
	}
	service := restore.site.mail
	typed := mail.TypedVacation{
		Mailbox: vacation.Mailbox, Text: vacation.Text,
		StartPart: vacation.StartPart, StartDate: vacation.StartDate, EndPart: vacation.EndPart, EndDate: vacation.EndDate,
	}
	return changeOrCreate(
		func() error { _, err := service.Vacation(ctx, domain, vacation.Mailbox); return err },
		func() error {
			return service.ChangeVacation(ctx, domain, vacation.Mailbox, typed, restore.watch(whatModifiesVacation))
		},
		func() error {
			_, err := service.CreateVacation(ctx, domain, typed, restore.watch(whatCreatesVacation))
			return err
		})
}

// EmailSettings sets the catch-all and the adult filter and adds each block the domain does not
// have; a block the domain has and the backup does not stays.
func (restore restoreSettings) EmailSettings(ctx context.Context, name string, settings backupfile.EmailSettings) error {
	domain, err := restore.domain(ctx, name)
	if err != nil {
		return err
	}
	service := restore.site.mail
	catchAll := mail.CatchAll{Kind: settings.CatchAllKind, Address: settings.CatchAllAddress}
	if err := service.SetCatchAll(ctx, domain, catchAll, restore.watch(whatSetsCatchAll)); err != nil {
		return asRefusal(err)
	}
	filters, err := service.SpamFilters(ctx, domain)
	if err != nil {
		return err
	}
	for _, block := range settings.Blocks {
		isThere := slices.ContainsFunc(filters.Blocks, func(have mail.Block) bool {
			return string(have.Kind) == block.Kind && have.Value == block.Value
		})
		if isThere {
			continue
		}
		if err := service.AddBlock(ctx, domain, block.Kind, block.Value, restore.watch(whatAddsBlock)); err != nil {
			return asRefusal(err)
		}
	}
	return asRefusal(service.SetAdultFilter(ctx, domain, settings.IsAdultFiltered, restore.watch(whatSetsAdultFilter)))
}

// FTPAccount gives an FTP account that is there the backup's access; the page takes a password
// with it, so an account whose access changes gets the new one until the sealed part puts its
// hash back.
func (restore restoreSettings) FTPAccount(ctx context.Context, name string, account backupfile.FTPAccount, password string) (bool, error) {
	domain, err := restore.domain(ctx, name)
	if err != nil {
		return false, err
	}
	service := restore.site.ftp
	typed := ftp.Typed{Local: account.Local, Password: password, Access: account.Access}
	var current ftp.Account
	return changeOrCreate(
		func() error { var err error; current, err = service.Account(ctx, domain, account.Local); return err },
		func() error {
			if string(current.Access) == account.Access {
				return nil
			}
			return service.Modify(ctx, restore.actor, domain, account.Local, typed, restore.watch(whatModifiesFTPAccount))
		},
		func() error {
			return service.Create(ctx, restore.actor, domain, typed, restore.watch(whatCreatesFTPAccount))
		})
}

func (restore restoreSettings) FTPSettings(ctx context.Context, name string, settings backupfile.FTPSettings) error {
	domain, err := restore.domain(ctx, name)
	if err != nil {
		return err
	}
	typed := ftp.TypedAnonymous{IsOn: settings.IsOn, Upload: settings.Upload, Welcome: settings.Welcome}
	return asRefusal(restore.site.ftp.SaveAnonymous(ctx, domain, typed, restore.watch(whatSavesAnonymousFTP)))
}

func (restore restoreSettings) Database(ctx context.Context, database, firstUser, password string) (bool, error) {
	_, err := restore.site.databases.Named(ctx, restore.actor, []string{database})
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, accounts.ErrNotAllowed) {
		return false, err
	}
	name, nameErr := restore.withoutPrefix(database)
	user, userErr := restore.withoutPrefix(firstUser)
	if err := errors.Join(nameErr, userErr); err != nil {
		return false, errNameOfAnotherAccount
	}
	typed := databases.Typed{Name: name, User: user, Password: password}
	_, err = restore.site.databases.Create(ctx, restore.actor, typed, restore.watch(whatCreatesDatabase))
	return true, asRefusal(err)
}

func (restore restoreSettings) DatabaseUser(ctx context.Context, database, user, password string) (bool, error) {
	users, err := restore.site.databases.UsersOf(ctx, restore.actor, database)
	if err != nil {
		return false, asRefusal(err)
	}
	if slices.ContainsFunc(users, func(have databases.User) bool { return have.Name == user }) {
		return false, nil
	}
	name, err := restore.withoutPrefix(user)
	if err != nil {
		return false, err
	}
	typed := databases.TypedUser{User: name, Password: password}
	_, err = restore.site.databases.CreateUser(ctx, restore.actor, database, typed, restore.watch(whatCreatesDatabaseUser))
	return true, asRefusal(err)
}

// withoutPrefix is a database or user name of the backup as the page's form takes it.
func (restore restoreSettings) withoutPrefix(name string) (string, error) {
	prefix, err := dbrules.Prefix(restore.actor.Username)
	if err != nil {
		return "", err
	}
	typed, hasPrefix := strings.CutPrefix(name, prefix)
	if !hasPrefix {
		return "", errNameOfAnotherAccount
	}
	return typed, nil
}

func (restore restoreSettings) Certificate(ctx context.Context, restored rootapi.RestoredCertificate) error {
	return restore.site.certificates.KeepRestored(ctx, restore.actor, restored.Domain, restored, restore.watch(whatStoresCertificate))
}
