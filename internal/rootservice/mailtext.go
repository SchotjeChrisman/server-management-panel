package rootservice

import (
	"errors"
	"fmt"
	"slices"

	"serverpanel/internal/mailrules"
	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
)

var errNoMailTextKind = errors.New("the kind of text is autoresponder or vacation")

// setMailText writes the text of an autoresponder or vacation message, which Exim sends as it is.
// The domain's folder is write_mail_domain's to make.
func (job *job) setMailText(fields rootapi.MailTextFields) error {
	if fields.Kind != rootapi.MailTextAutoresponder && fields.Kind != rootapi.MailTextVacation {
		return errNoMailTextKind
	}
	if err := mailrules.CheckName(fields.Name); err != nil {
		return err
	}
	text, err := mailrules.CheckReplyText(fields.Text)
	if err != nil {
		return err
	}
	if _, err := job.accountOwningDomain(fields.Username, fields.Domain); err != nil {
		return err
	}
	if err := job.checkMailServerIsInstalled(); err != nil {
		return err
	}
	hasFolder, err := exists(job.path(mailDomainFolder(fields.Domain)))
	if err != nil {
		return err
	}
	if !hasFolder {
		return withCode(rootapi.CodeMissing, errNoMailDomainFolder)
	}
	if fields.Kind == rootapi.MailTextVacation {
		if err := job.checkIsMailboxOf(fields.Username, fields.Domain, fields.Name); err != nil {
			return err
		}
	}
	return failedUnlessCoded(job.writeMailText(fields.Domain, fields.Kind, fields.Name, text))
}

// checkIsMailboxOf refuses a vacation message for a name that is neither the account's own mailbox
// nor in the domain's mailboxes file. A vacation is only made for a mailbox there already. An
// autoresponder gets no such check: its text is written before write_mail_domain lists it, and
// write_mail_domain refuses one without its text.
func (job *job) checkIsMailboxOf(username, domain, name string) error {
	if name == username {
		return nil
	}
	mailboxes, _, err := job.readMailboxes(username, domain)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(mailboxes, func(listed mailserver.Mailbox) bool { return listed.Name == name }) {
		return withCode(rootapi.CodeMissing, fmt.Errorf("the domain has no mailbox %s", name))
	}
	return nil
}

func (job *job) writeMailText(domain, kind, name, text string) error {
	if err := job.makeGroupFolder(mailTextFolder(domain, kind), eximGroup); err != nil {
		return err
	}
	return job.replaceGroupFile(mailTextFile(domain, kind, name), mailserver.TextFile(text), groupFileMode, eximGroup)
}
