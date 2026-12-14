package mail

import (
	"context"
	"errors"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/filerules"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// The two sentences every page of the mail says while it can change nothing.
const (
	NotInstalledText = "The mail server is not installed on this server."
	NoHostnameText   = "The server has no hostname yet. An admin sets it in Administrator settings."
)

var (
	errNotInstalled = &accounts.FieldError{Message: NotInstalledText}
	errNoHostname   = &accounts.FieldError{Message: NoHostnameText}
)

// HasHostname says whether the server has the hostname the mail servers need. Without it no
// change of the mail is made.
func (service *Service) HasHostname() bool {
	return service.settings.Current().Text(settings.Hostname) != ""
}

func (service *Service) checkHasHostname() error {
	if !service.HasHostname() {
		return errNoHostname
	}
	return nil
}

// run runs the steps of one job under subject as sites runs its own. A step the root service
// refused gets the page's sentence for its code: the root service's output can name files of
// other accounts, so it goes to Activity and the log alone. A refusal because the mail server is
// not installed changed nothing, and is the refusal the page shows in its place.
func run(ctx context.Context, watcher steps.Watcher, subject string, list ...steps.Step) error {
	err := sites.RunSteps(ctx, watcher, subject, list...)
	code := refusalCode(err)
	if code == rootapi.CodeUnreachable {
		return errNotInstalled
	}
	var failed *sites.FailedError
	if code != "" && errors.As(err, &failed) {
		failed.Reason = sentenceFor(code)
	}
	return err
}

// refusalCode returns the code the root service refused with; empty when it gave no answer,
// when the job was stopped, or when nothing failed.
func refusalCode(err error) string {
	var refused *rootapi.RefusedError
	if !errors.As(err, &refused) {
		return ""
	}
	return refused.Reason
}

// sentenceFor is what the page says about a step the root service refused with this code. A code
// the panel does not know is read as rootapi.CodeFailed, the one that does not promise that
// nothing was changed.
func sentenceFor(code string) string {
	switch code {
	case rootapi.CodeInvalid:
		return "The mail server did not accept a name, a size or the password."
	case rootapi.CodeExists:
		return "The mail server holds this domain or a name of it for another account."
	case rootapi.CodeMissing:
		return "The mail server lacks a file this change needs."
	case rootapi.CodeTooMany:
		return "The mail server holds as many of these as the panel allows."
	}
	return "The mail server did not finish the change; see Activity."
}

// writeDomainStep has the root service write the whole mail of a domain as these fields describe
// it. isWritten is set once the root service has answered that it did.
func (service *Service) writeDomainStep(fields rootapi.MailDomainFields, isWritten *bool) steps.Step {
	return steps.Step{Phrase: writeMailPhrase(fields.Domain), Run: func(ctx context.Context) ([]string, error) {
		output, err := service.rootService.WriteMailDomain(ctx, fields)
		*isWritten = err == nil
		return output, err
	}}
}

func writeMailPhrase(domain string) string {
	return "Write mail of " + domain
}

// writeChange stores a change of a domain's rows and has the root service write the domain's
// mail as the rows then stand, after the steps before. When the mail is not written, because a
// step was refused or failed or the mail no longer fits in a request, undo puts the rows back.
func (service *Service) writeChange(ctx context.Context, watcher steps.Watcher, subject string, domain sites.Domain, change, undo []statement, before ...steps.Step) error {
	if err := service.change(ctx, change...); err != nil {
		return err
	}
	fields, err := service.domainFields(ctx, domain)
	if err == nil {
		err = checkFits(fields)
	}
	if err != nil {
		return errors.Join(err, service.change(ctx, undo...))
	}
	var isWritten bool
	err = run(ctx, watcher, subject, append(before, service.writeDomainStep(fields, &isWritten))...)
	if err != nil && !isWritten {
		return errors.Join(err, service.change(ctx, undo...))
	}
	return err
}

// setTextStep has the root service write the text of an autoresponder or vacation message, of
// the kind rootapi names, for the address of name.
func (service *Service) setTextStep(domain sites.Domain, kind, name, text string) steps.Step {
	fields := rootapi.MailTextFields{Username: domain.Username, Domain: domain.Name, Kind: kind, Name: name, Text: text}
	return steps.Step{Phrase: "Write text of " + mailrules.SignInName(name, domain.Name), Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.SetMailText(ctx, fields)
	}}
}

// setPasswordStep has the root service give a mailbox a password. mailbox is the username for the
// account's own mailbox, else the mailbox's sign-in name.
func (service *Service) setPasswordStep(username, mailbox, password string) steps.Step {
	fields := rootapi.MailPasswordFields{Username: username, Mailbox: mailbox, Password: password}
	return steps.Step{Phrase: "Set password of " + mailbox, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.SetMailPassword(ctx, fields)
	}}
}

// stillFinished returns, once the job holds the server, the domain a page checked as it stands
// now; in between it may have been deleted, or deleted and added again by another account.
func (service *Service) stillFinished(ctx context.Context, domain sites.Domain) (sites.Domain, error) {
	own, err := service.sites.Of(ctx, domain.Username)
	if err != nil {
		return sites.Domain{}, err
	}
	position := slices.IndexFunc(own, func(stored sites.Domain) bool {
		return stored.Name == domain.Name && !stored.NotFinished
	})
	if position < 0 {
		return sites.Domain{}, accounts.ErrNotAllowed
	}
	return own[position], nil
}

func refusedAt(field string, err error) error {
	return &accounts.FieldError{Field: field, Message: err.Error()}
}

// named returns the ticked rows of a list, each named by its name and each once, by name. More
// than filerules.MaxTickedNames is refused with the reason; a name that is not one of the rows
// refuses them all, like a domain of another account.
func named[T any](ticked []string, rows []T, nameOf func(row T) string) ([]T, error) {
	if len(ticked) > filerules.MaxTickedNames {
		return nil, errTooManyTicked
	}
	var found []T
	for _, name := range slices.Compact(slices.Sorted(slices.Values(ticked))) {
		position := slices.IndexFunc(rows, func(row T) bool { return nameOf(row) == name })
		if position < 0 {
			return nil, accounts.ErrNotAllowed
		}
		found = append(found, rows[position])
	}
	return found, nil
}
