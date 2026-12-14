package certificates

import (
	"context"
	"errors"
	"log"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// This file holds the panel's hourly look at the certificates from Let's Encrypt. A renewal asks
// for the names as they are at that moment, so a subdomain added since comes in and a pointer
// that left drops out.

// maxRenewalsPerLook bounds how often one look reloads the web server.
const maxRenewalsPerLook = 20

// WatcherFor makes the watcher of a job the look starts: what its Activity entry says, and the
// account it is for, empty for a job about the whole server.
type WatcherFor func(what, username string) steps.Watcher

// Look is what the panel does once an hour: the pairs for the hostname are asked for when a try
// is due, and then the domains' certificates from Let's Encrypt that near their end are renewed,
// soonest end first, at most 20, one after the other, each under the lock of this package. Call
// it again only once it has returned. What fails is logged; the next look takes it up again.
func (service *Service) Look(ctx context.Context, watcherFor WatcherFor) {
	try, isDue, err := service.DueServerTry(ctx)
	if err != nil {
		log.Printf("the hostname's certificates were not looked at: %v", err)
	} else if isDue {
		if err := service.RequestServerCertificate(ctx, watcherFor(try.What(), ""), try, false); err != nil {
			log.Printf("%s failed: %v", try.What(), err)
		}
	}
	renewals, err := service.renewalsDue(ctx)
	if err != nil {
		log.Printf("the certificates to renew were not looked at: %v", err)
		return
	}
	for _, renewal := range renewals {
		what := "Renew certificate for " + renewal.domain
		if err := service.renew(ctx, renewal.owner, renewal.domain, watcherFor(what, renewal.owner.Username)); err != nil {
			log.Printf("%s failed: %v", what, err)
		}
	}
}

// renewal is a domain whose certificate the look renews, with its account.
type renewal struct {
	domain string
	owner  accounts.Account
}

// renewalsDue returns the domains whose certificate from Let's Encrypt the look renews: one that
// is served, of a finished domain that is not served as suspended, of an account with the SSL
// limit, with 30 days or less to its end, that the panel did not try in the last 24 hours. The
// soonest end comes first, and there are at most 20.
func (service *Service) renewalsDue(ctx context.Context) ([]renewal, error) {
	now := service.now()
	rows, err := service.database.QueryContext(ctx, `SELECT certificates.domain, domains.username FROM certificates
		JOIN domains ON domains.name = certificates.domain
		WHERE certificates.source = ? AND domains.certificate = 'own' AND domains.suspended = 0 AND domains.not_finished = 0
			AND certificates.valid_until <= ? AND certificates.tried <= ?
		ORDER BY certificates.valid_until, certificates.domain`,
		SourceLetsEncrypt, now.Add(renewBefore).Unix(), now.Add(-panelTryInterval).Unix())
	if err != nil {
		return nil, err
	}
	type candidate struct{ domain, username string }
	var candidates []candidate
	for rows.Next() {
		var each candidate
		if err := rows.Scan(&each.domain, &each.username); err != nil {
			rows.Close()
			return nil, err
		}
		candidates = append(candidates, each)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	var due []renewal
	for _, each := range candidates {
		owner, isServed, err := service.domains.HTTPSOwner(ctx, each.username)
		if err != nil {
			return nil, err
		}
		if isServed {
			due = append(due, renewal{domain: each.domain, owner: owner})
		}
		if len(due) == maxRenewalsPerLook {
			break
		}
	}
	return due, nil
}

// renew runs the job of Let's Encrypt for a domain the look renews. A domain that, since the look
// chose it, got a pair of its own making or the server's certificate is left alone. When the domain itself no
// longer points here nothing is sent and no Activity entry written: the try and why are noted on
// the row, which "SSL certificates" then shows as a failed renewal, and the next day's look tries
// again.
func (service *Service) renew(ctx context.Context, owner accounts.Account, name string, watcher steps.Watcher) error {
	ctx, end, err := service.beginLetsEncrypt(ctx)
	if err != nil {
		return err
	}
	defer end()
	domain, err := service.domains.Finished(ctx, owner, name)
	if err != nil {
		return err
	}
	row, err := service.RowOf(ctx, domain.Name)
	if err != nil {
		return err
	}
	if row.Source != SourceLetsEncrypt || domain.Certificate != rootapi.CertificateOwn {
		return nil
	}
	here, address, err := service.domains.NamesPointingHere(ctx, owner, []string{domain.Name})
	if err != nil {
		return err
	}
	if len(here) == 0 {
		return service.noteTry(ctx, domain.Name, Try{Moment: service.now(), HasFailed: true, Output: []string{notPointingSentence(domain.Name, address)}})
	}
	return service.runLetsEncrypt(ctx, owner, domain, watcher, false)
}
