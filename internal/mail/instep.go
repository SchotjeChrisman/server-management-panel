package mail

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds what keeps the mail servers in step with what changes elsewhere: the events of
// a domain (sites.Mail), the suspension or the limits of an account, a change of a domain's
// records, a new hostname, and the start of the panel. Every step here takes the answer that the
// mail server is not installed as done, so that a server without it creates, suspends and
// deletes domains and accounts as before.

// DomainChanged is for sites: the step that writes a domain's mail again as the rows, its
// pointers and its account stand when the step runs. It follows the add of the domain, the turn
// of its suspended mark and the add or delete of a pointer; domain carries the mark as it is to
// be written.
func (service *Service) DomainChanged(domain sites.Domain) []steps.Step {
	return []steps.Step{service.rewriteDomainStep(domain)}
}

// DomainRemoving is for sites: the step that takes the mail of a domain and its pointers off the
// mail servers, before the domain's site and folder go. The domain's mailboxes are marked not
// finished first, as the domain is: a delete cut off after this step leaves the domain not
// finished, to be deleted again, and its mailboxes no longer stand as finished without their
// lines, which no start-up run writes back.
func (service *Service) DomainRemoving(domain sites.Domain) []steps.Step {
	fields := rootapi.DomainFields{Username: domain.Username, Domain: domain.Name}
	return []steps.Step{unreachableIsDone(steps.Step{Phrase: "Remove mail of " + domain.Name, Run: func(ctx context.Context) ([]string, error) {
		if err := service.change(ctx, markMailboxesOfDomainNotFinished(domain.Name)); err != nil {
			return nil, err
		}
		return service.rootService.RemoveMailDomain(ctx, fields)
	}})}
}

// FollowAccount brings the mail in step with an account whose suspended mark or limits changed,
// and with the users it created, which are kept out with it, as one job nobody watches: each has
// its own mailbox locked or opened, and then every finished domain of it written again, which
// suspends its mail or takes the suspension back.
func (service *Service) FollowAccount(ctx context.Context, username string) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		account, found, err := service.accounts.Account(ctx, username)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("there is no account %s whose mail could follow it", username)
		}
		users, err := service.accounts.UsersOf(ctx, username)
		if err != nil {
			return err
		}
		var list []steps.Step
		for _, concerned := range append([]accounts.Account{account}, users...) {
			isKeptOut, err := service.isKeptOut(ctx, concerned)
			if err != nil {
				return err
			}
			if !concerned.NotFinished {
				list = append(list, service.lockMainMailboxStep(concerned.Username, isKeptOut))
			}
			domains, err := service.finishedDomains(ctx, concerned.Username)
			if err != nil {
				return err
			}
			for _, domain := range domains {
				list = append(list, service.rewriteDomainStep(domain))
			}
		}
		return sites.RunSteps(ctx, nil, "", list...)
	})
}

// RecordsChanged is for dns, once the changed records of a domain are stored: mailServersBefore
// are the targets of its MX records before the change. When the answer to whose mail this server
// takes changed with it, the step that writes the domain's mail again comes once the name server
// has loaded the zones; otherwise there is none.
func (service *Service) RecordsChanged(ctx context.Context, domain sites.Domain, mailServersBefore []string) ([]sites.ZoneStep, error) {
	wasTakenHere := takesMailOf(domain.Name, service.settings.Current().Text(settings.Hostname), mailServersBefore)
	isTakenHere, err := service.isTakenHere(ctx, domain.Name)
	if err != nil || isTakenHere == wasTakenHere {
		return nil, err
	}
	return []sites.ZoneStep{{Step: service.rewriteDomainStep(domain), RefusalMeans: sites.MailRefused}}, nil
}

// WriteServer has the mail servers follow a new hostname, as one job about the whole server.
// Without a hostname nothing is asked: the mail servers stay as they are.
func (service *Service) WriteServer(ctx context.Context, watcher steps.Watcher) error {
	if !service.HasHostname() {
		return nil
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		return sites.RunSteps(ctx, watcher, "", service.writeServerStep())
	})
}

// BringInStep is for the start of the panel, as one job about the whole server: the two
// configuration files are written, which also starts the mail servers, then the mail of every
// finished domain, and then the own mailbox of every account is locked or opened by whether it
// is kept out. Without a hostname the configuration files are left out, so the mail servers stay
// stopped; the files of the domains need none.
func (service *Service) BringInStep(ctx context.Context, watcher steps.Watcher) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		var list []steps.Step
		if service.HasHostname() {
			list = append(list, service.writeServerStep())
		}
		domains, err := service.sites.All(ctx)
		if err != nil {
			return err
		}
		for _, domain := range domains {
			if !domain.NotFinished {
				list = append(list, service.rewriteDomainStep(domain))
			}
		}
		all, err := service.accounts.All(ctx)
		if err != nil {
			return err
		}
		for _, account := range all {
			if account.NotFinished {
				continue
			}
			isKeptOut, err := service.isKeptOut(ctx, account)
			if err != nil {
				return err
			}
			list = append(list, service.lockMainMailboxStep(account.Username, isKeptOut))
		}
		return sites.RunSteps(ctx, watcher, "", list...)
	})
}

func (service *Service) isKeptOut(ctx context.Context, account accounts.Account) (bool, error) {
	creator, err := service.accounts.Creator(ctx, account)
	if err != nil {
		return false, err
	}
	return accounts.KeptOut(account, creator), nil
}

// finishedDomains lists the finished domains of an account. A domain that is not finished is
// left alone: its delete may have taken its mail off already.
func (service *Service) finishedDomains(ctx context.Context, username string) ([]sites.Domain, error) {
	own, err := service.sites.Of(ctx, username)
	if err != nil {
		return nil, err
	}
	var finished []sites.Domain
	for _, domain := range own {
		if !domain.NotFinished {
			finished = append(finished, domain)
		}
	}
	return finished, nil
}

// rewriteDomainStep writes the mail of a domain from the description it has when the step runs,
// so that a step made before a change of the rows writes them as changed.
func (service *Service) rewriteDomainStep(domain sites.Domain) steps.Step {
	return unreachableIsDone(steps.Step{Phrase: writeMailPhrase(domain.Name), Run: func(ctx context.Context) ([]string, error) {
		fields, err := service.domainFields(ctx, domain)
		if err != nil {
			return nil, err
		}
		return service.rootService.WriteMailDomain(ctx, fields)
	}})
}

// lockMainMailboxStep locks or opens the own mailbox of an account, and with it Exim's door for its
// scripts. It is not for an account that is not finished, which may have no system user yet: the
// root service refuses a username that is no panel account.
func (service *Service) lockMainMailboxStep(username string, isLocked bool) steps.Step {
	phrase := "Unlock the mailbox of " + username
	if isLocked {
		phrase = "Lock the mailbox of " + username
	}
	fields := rootapi.LockMainMailboxFields{Username: username, Locked: isLocked}
	return unreachableIsDone(steps.Step{Phrase: phrase, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.LockMainMailbox(ctx, fields)
	}})
}

func (service *Service) writeServerStep() steps.Step {
	fields := rootapi.MailServerFields{Hostname: service.settings.Current().Text(settings.Hostname)}
	return unreachableIsDone(steps.Step{Phrase: "Write mail server configuration", Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.WriteMailServer(ctx, fields)
	}})
}

// unreachableIsDone returns the step that is also done when the root service answers that the
// mail server is not installed, which changed nothing.
func unreachableIsDone(step steps.Step) steps.Step {
	ask := step.Run
	step.Run = func(ctx context.Context) ([]string, error) {
		output, err := ask(ctx)
		if refusalCode(err) == rootapi.CodeUnreachable {
			return output, nil
		}
		return output, err
	}
	return step
}
