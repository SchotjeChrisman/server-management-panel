package certificates

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds the job of Let's Encrypt for a domain: as people start it, with "Save" with
// Let's Encrypt and "Renew now" on SSL certificates and the tick of Add another domain, and as
// the hourly look renews a certificate (look.go). One such job runs at a time, under a lock of
// this package; the lock of sites is held only for the writing of the site and the reload, so a
// slow answer from Let's Encrypt does not hold up the other changes of the server.

const (
	checkNamesPhrase = "Check which names point at this server"
	requestPhrase    = "Request certificate from Let's Encrypt"
)

var (
	// ErrNotIssued is the refusal of a try Let's Encrypt did not issue a certificate for; the
	// row's try says why.
	ErrNotIssued           = &accounts.FieldError{Message: "Let's Encrypt did not issue the certificate."}
	errNotSetUp            = &accounts.FieldError{Message: "Let's Encrypt is not set up on this server."}
	errServerAskedTooOften = &accounts.FieldError{Message: "Let's Encrypt was asked too often from this server in the last hour. Try again later."}
)

// letsEncryptTry is what one job of Let's Encrypt found out as it ran.
type letsEncryptTry struct {
	domain sites.Domain
	// asked are the names sent to Let's Encrypt, leftOut the names of the domain that were not.
	asked, leftOut []string
	// notPointing is why the job ended at its first step: the domain does not point here.
	notPointing string
	// isSent says request_certificate was sent.
	isSent  bool
	refused refusal
	output  []string
	// isIssued says the store holds the certificate Let's Encrypt issued.
	isIssued bool
}

// RequestLetsEncrypt runs the job of Let's Encrypt for a domain of the account that a person
// started: the names of the domain that point at this server are asked for, and the pair the
// root service stores is served once the site is written and the web server reloaded. A try that
// fails changes nothing the domain serves. Beside the errors of every job it answers an
// *accounts.FieldError when Let's Encrypt was not asked or did not issue the certificate, and
// ErrBusy when another job of Let's Encrypt held the lock for the whole wait.
func (service *Service) RequestLetsEncrypt(ctx context.Context, owner accounts.Account, name string, watcher steps.Watcher) error {
	ctx, end, err := service.beginLetsEncrypt(ctx)
	if err != nil {
		return err
	}
	defer end()
	domain, err := service.domains.Finished(ctx, owner, name)
	if err != nil {
		return err
	}
	if err := service.checkPersonBrakes(ctx, domain); err != nil {
		return err
	}
	return service.runLetsEncrypt(ctx, owner, domain, watcher, true)
}

// runLetsEncrypt runs the job of Let's Encrypt for a domain under the lock of this package, and
// notes how it went; byPerson says a person started it.
func (service *Service) runLetsEncrypt(ctx context.Context, owner accounts.Account, domain sites.Domain, watcher steps.Watcher, byPerson bool) error {
	names, err := service.domains.NamesOf(ctx, domain)
	if err != nil {
		return err
	}
	before, err := service.RowOf(ctx, domain.Name)
	if err != nil {
		return err
	}
	try := &letsEncryptTry{domain: domain}
	jobErr := service.domains.ServeOwnPairAfter(ctx, watcher, owner, domain.Name, []steps.Step{
		service.checkNamesStep(owner, names, try), service.requestStep(before, try),
	})
	return service.noteOutcome(ctx, try, jobErr, byPerson)
}

// beginLetsEncrypt waits for the job of Let's Encrypt that runs, at most lockWait, and then holds
// the lock until end is called. The context it returns does not end with the browser's request.
func (service *Service) beginLetsEncrypt(ctx context.Context) (job context.Context, end func(), err error) {
	wait := time.NewTimer(service.lockWait)
	defer wait.Stop()
	select {
	case service.letsEncryptRunning <- struct{}{}:
		return context.WithoutCancel(ctx), func() { <-service.letsEncryptRunning }, nil
	case <-wait.C:
		return nil, nil, sites.ErrBusy
	}
}

// checkNamesStep is the step that chooses the names to ask for: of the domain's names those that
// point at this server at this moment, in the order domain, its www. name, subdomains, pointers,
// and of them the first 100. One name that fails at Let's Encrypt fails the whole request, so
// the others are left out beforehand; the domain itself must be among them.
func (service *Service) checkNamesStep(owner accounts.Account, names []string, try *letsEncryptTry) steps.Step {
	return steps.Step{Phrase: checkNamesPhrase, Run: func(ctx context.Context) ([]string, error) {
		here, address, err := service.domains.NamesPointingHere(ctx, owner, inRequestOrder(try.domain.Name, names))
		if err != nil {
			return nil, err
		}
		if !slices.Contains(here, try.domain.Name) {
			try.notPointing = notPointingSentence(try.domain.Name, address)
			return nil, errors.New(try.notPointing)
		}
		try.asked = here[:min(len(here), rootapi.MaxRequestedNames)]
		for _, name := range names {
			if !slices.Contains(try.asked, name) {
				try.leftOut = append(try.leftOut, name)
			}
		}
		output := []string{"asking for " + strings.Join(try.asked, ", ")}
		if len(try.leftOut) > 0 {
			output = append(output, "left out: "+strings.Join(try.leftOut, ", "))
		}
		return output, nil
	}}
}

// notPointingSentence says why Let's Encrypt is not asked for a domain that does not point at the
// account's address.
func notPointingSentence(domain, address string) string {
	return fmt.Sprintf("%s does not point at %s, so Let's Encrypt cannot check it.", domain, address)
}

// inRequestOrder puts the names of a domain in the order they are asked for: the domain and the
// names under it, its www. name and subdomains, before the pointers, each part in its own order.
func inRequestOrder(domain string, names []string) []string {
	ordered := slices.Clone(names)
	isPointerName := func(name string) bool { return name != domain && !strings.HasSuffix(name, "."+domain) }
	slices.SortStableFunc(ordered, func(a, b string) int {
		switch {
		case isPointerName(a) == isPointerName(b):
			return 0
		case isPointerName(a):
			return 1
		}
		return -1
	})
	return ordered
}

// requestStep is the step that has the root service ask Let's Encrypt and store the pair. When
// no answer came, the store is read once and a pair other than the one noted before counts as
// issued.
func (service *Service) requestStep(before Row, try *letsEncryptTry) steps.Step {
	domain := try.domain
	request := func(ctx context.Context) ([]string, error) {
		try.isSent = true
		facts, output, err := service.rootService.RequestCertificate(ctx, rootapi.RequestCertificateFields{Username: domain.Username, Domain: domain.Name, Names: try.asked})
		try.output = output
		if err != nil {
			return output, err
		}
		try.isIssued = true
		return output, service.notePair(ctx, domain.Name, SourceLetsEncrypt, facts)
	}
	readBack := func(ctx context.Context, stored rootapi.SiteCertificate) (bool, error) {
		isDone, err := service.pairReadBack(domain.Name, before, SourceLetsEncrypt)(ctx, stored)
		try.isIssued = isDone && err == nil
		return isDone, err
	}
	return service.storeStep(requestPhrase, domain, &try.refused, request, readBack)
}

// noteOutcome notes on the domain's row how the try went and counts it when certbot could start,
// byPerson saying a person started it, and returns what the page is to say. A try the root
// service answered too_many or unreachable is not noted, since nothing was sent.
func (service *Service) noteOutcome(ctx context.Context, try *letsEncryptTry, jobErr error, byPerson bool) error {
	moment := service.now()
	switch {
	case try.notPointing != "":
		if err := service.noteTry(ctx, try.domain.Name, Try{Moment: moment, HasFailed: true, Output: []string{try.notPointing}}); err != nil {
			return err
		}
		return &accounts.FieldError{Message: try.notPointing}
	case !try.isSent:
		return jobErr
	case try.refused.code == rootapi.CodeUnreachable:
		return errNotSetUp
	case try.refused.code == rootapi.CodeTooMany:
		return errServerAskedTooOften
	}
	if err := service.noteSentTry(ctx, try.domain, byPerson); err != nil {
		return err
	}
	if !try.isIssued {
		if err := service.noteTry(ctx, try.domain.Name, Try{Moment: moment, HasFailed: true, Output: try.output}); err != nil {
			return err
		}
		if try.refused.code != "" {
			return ErrNotIssued
		}
		return jobErr
	}
	if err := service.noteTry(ctx, try.domain.Name, Try{Moment: moment, LeftOut: try.leftOut}); err != nil {
		return err
	}
	return jobErr
}
