package certificates

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/steps"
)

// This file holds "Renew selected" of Certificates: the ticked rows are checked all at once, and
// then renewed one after the other in the background, each as the try of a person with milestone
// 8's brakes, a domain's counted for its account and the hostname's for the server.

// Renewal is a ticked row that may be renewed.
type Renewal struct {
	name string
	// owner is the domain's account; zero for the hostname, whose try is serverTry.
	owner     accounts.Account
	serverTry ServerTry
}

func (renewal Renewal) isServers() bool {
	return renewal.owner.Username == ""
}

// what names the renewal's Activity entry.
func (renewal Renewal) what() string {
	if renewal.isServers() {
		return renewal.serverTry.What()
	}
	return renewalWhat(renewal.name)
}

// renewalWhat names the Activity entry of the renewal of a domain's certificate.
func renewalWhat(domain string) string {
	return "Renew certificate for " + domain
}

// RenewalsAsked checks the rows ticked for "Renew selected": at most MaxTickedRows names, each
// once, each the hostname or a domain, else none is allowed. A domain is taken as the hourly look
// takes it, and the hostname while a pair of it is due and it points here; any other refuses all
// with why, as an *accounts.FieldError.
func (service *Service) RenewalsAsked(ctx context.Context, names []string) ([]Renewal, error) {
	if len(names) > monitorrules.MaxTickedRows || len(slices.Compact(slices.Sorted(slices.Values(names)))) != len(names) {
		return nil, accounts.ErrNotAllowed
	}
	hostname := service.settings.Current().Text(settings.Hostname)
	renewals := make([]Renewal, 0, len(names))
	for _, name := range names {
		renewal, err := service.renewalAsked(ctx, name, hostname)
		if err != nil {
			return nil, err
		}
		renewals = append(renewals, renewal)
	}
	return renewals, nil
}

func (service *Service) renewalAsked(ctx context.Context, name, hostname string) (Renewal, error) {
	if hostname != "" && name == hostname {
		try, err := service.serverTryAsked(ctx)
		return Renewal{name: name, serverTry: try}, err
	}
	return service.domainRenewalAsked(ctx, name)
}

// domainRenewalAsked takes a domain whose own pair is from Let's Encrypt, that is finished and not
// served as suspended, of an account with the SSL limit that is not kept out.
func (service *Service) domainRenewalAsked(ctx context.Context, name string) (Renewal, error) {
	var username, served, source string
	var isSuspended bool
	err := service.database.QueryRowContext(ctx, `SELECT domains.username, domains.certificate, domains.suspended, coalesce(certificates.source, '')
		FROM domains LEFT JOIN certificates ON certificates.domain = domains.name WHERE domains.name = ?`, name).Scan(&username, &served, &isSuspended, &source)
	if errors.Is(err, sql.ErrNoRows) {
		return Renewal{}, accounts.ErrNotAllowed
	}
	if err != nil {
		return Renewal{}, err
	}
	switch {
	case served != rootapi.CertificateOwn || source == SourceNone:
		return Renewal{}, &accounts.FieldError{Message: name + " serves the server's certificate."}
	case source == SourcePasted:
		return Renewal{}, &accounts.FieldError{Message: name + " has a pasted certificate. Its owner replaces it on SSL certificates."}
	case source == SourceSelfSigned:
		return Renewal{}, &accounts.FieldError{Message: name + " has a self-signed certificate. Its owner replaces it on SSL certificates."}
	case isSuspended:
		return Renewal{}, errSuspended(name)
	}
	owner, isServed, err := service.domains.HTTPSOwner(ctx, username)
	if err != nil {
		return Renewal{}, err
	}
	if !isServed {
		// HTTPSOwner answers the account only when it has the SSL limit; such an account that is
		// not served is kept out, so its sites are served as suspended.
		if owner.Limits.SSL {
			return Renewal{}, errSuspended(name)
		}
		return Renewal{}, &accounts.FieldError{Message: name + "'s account has no SSL."}
	}
	if _, err := service.domains.Finished(ctx, owner, name); err != nil {
		return Renewal{}, err
	}
	return Renewal{name: name, owner: owner}, nil
}

func errSuspended(name string) error {
	return &accounts.FieldError{Message: name + " is suspended."}
}

// StartRenewals renews in the background, one after the other in the order given, and returns at
// once. watcherFor makes the watcher of each renewal's job.
func (service *Service) StartRenewals(ctx context.Context, renewals []Renewal, watcherFor WatcherFor) {
	ctx = context.WithoutCancel(ctx)
	service.renewing.Add(1)
	go func() {
		defer service.renewing.Done()
		for _, renewal := range renewals {
			service.renewAsked(ctx, renewal, watcherFor)
		}
	}()
}

// renewAsked runs one renewal as a person's try. One refused before its job began, at a brake or
// because another job of Let's Encrypt held the lock for the whole wait, gets an entry of its own
// that says why, so that each ticked row has one.
func (service *Service) renewAsked(ctx context.Context, renewal Renewal, watcherFor WatcherFor) {
	what := renewal.what()
	watcher := &beginNoted{Watcher: watcherFor(what, renewal.owner.Username)}
	var err error
	if renewal.isServers() {
		err = service.RequestServerCertificate(ctx, watcher, renewal.serverTry, true)
	} else {
		err = service.RequestLetsEncrypt(ctx, renewal.owner, renewal.name, watcher)
	}
	if err == nil {
		return
	}
	log.Printf("%s failed: %v", what, err)
	if watcher.hasBegun {
		return
	}
	refused := steps.Step{Phrase: requestPhrase, Run: func(context.Context) ([]string, error) { return nil, err }}
	// The job fails with err, which is logged above.
	_ = steps.Run(ctx, watcher, renewal.name, []steps.Step{refused}, nil)
}

// beginNoted is a watcher that says whether a job was begun.
type beginNoted struct {
	steps.Watcher
	hasBegun bool
}

func (watcher *beginNoted) Begin(ctx context.Context, subject string, phrases []string) {
	watcher.hasBegun = true
	watcher.Watcher.Begin(ctx, subject, phrases)
}

// Wait returns when every renewal StartRenewals started has ended.
func (service *Service) Wait() {
	service.renewing.Wait()
}
