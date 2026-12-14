package sites

import "serverpanel/internal/steps"

// This file holds what the domains ask of the mail. Package mail answers it; the program hands
// it over with UseMail, so that this package does not know mail.

// Mail gives the steps that keep the mail servers in step with a domain. The steps read the rows
// when they run, so they may be made before the rows they write are.
type Mail interface {
	// DomainChanged returns the steps that write the domain's mail as it then stands: after the
	// domain was added, after its suspended mark turned, after a pointer was added or deleted.
	DomainChanged(domain Domain) []steps.Step
	// DomainRemoving returns the steps that take the domain's mail off the mail servers. They
	// run in the delete of the domain and in that of its account, before its site goes.
	DomainRemoving(domain Domain) []steps.Step
}

// MailRefused is what the page says when the root service refuses a step of the mail: its own
// words can be about the mail of every account.
const MailRefused = "The mail server did not accept the change."

// mailDidNotFollow is what the page says when the mail server did not follow a change of a
// domain that is made all the same: the mail keeps what it had until the next change of the
// domain's mail or the next start of the panel.
const mailDidNotFollow = "The domain is changed, but the mail server did not take the change; see Activity."

// UseMail hands over what keeps the mail. It is called once, before the first job.
func (service *Service) UseMail(mail Mail) {
	service.mail = mail
}

// mailSteps returns steps of the mail as steps of a job of this package.
func mailSteps(list []steps.Step) []step {
	return withRefusal(list, MailRefused)
}
