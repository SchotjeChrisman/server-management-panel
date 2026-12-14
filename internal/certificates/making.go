package certificates

import (
	"context"

	"serverpanel/internal/accounts"
	"serverpanel/internal/certrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// CreateSelfSigned handles "Create a certificate" with "Your own self-signed certificate": the
// root service makes a key and a certificate with the subject for every name of the domain and
// stores them, and the domain serves that pair from the web server's reload on.
func (service *Service) CreateSelfSigned(ctx context.Context, owner accounts.Account, name string, typed certrules.Subject, watcher steps.Watcher) error {
	return service.domains.RunAlone(ctx, func(ctx context.Context) error {
		domain, subject, err := service.domainWithSubject(ctx, owner, name, typed)
		if err != nil {
			return err
		}
		before, err := service.RowOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		var refused refusal
		store := service.storeStep("Create a self-signed certificate", domain, &refused, func(ctx context.Context) ([]string, error) {
			facts, output, err := service.rootService.MakeSelfSignedCertificate(ctx, subjectFields(domain, subject))
			if err != nil {
				return output, err
			}
			return output, service.notePair(ctx, domain.Name, SourceSelfSigned, facts)
		}, service.pairReadBack(domain.Name, before, SourceSelfSigned))
		err = service.domains.ChangePair(ctx, watcher, domain, rootapi.CertificateOwn, []steps.Step{store}, nil)
		return refused.forForm("", err)
	})
}

// CreateRequest handles "Create a certificate" with "A certificate request": the root service
// makes a key and a request with the subject in place of a request that waited, and the panel
// notes the request's text, which is public. What the domain serves does not change.
func (service *Service) CreateRequest(ctx context.Context, owner accounts.Account, name string, typed certrules.Subject, watcher steps.Watcher) error {
	return service.domains.RunAlone(ctx, func(ctx context.Context) error {
		domain, subject, err := service.domainWithSubject(ctx, owner, name, typed)
		if err != nil {
			return err
		}
		before, err := service.RowOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		var refused refusal
		store := service.storeStep("Create a certificate request", domain, &refused, func(ctx context.Context) ([]string, error) {
			request, output, err := service.rootService.MakeCertificateRequest(ctx, subjectFields(domain, subject))
			if err != nil {
				return output, err
			}
			return output, service.noteRequest(ctx, domain.Name, request.Text, service.now())
		}, func(ctx context.Context, stored rootapi.SiteCertificate) (bool, error) {
			if stored.Request == "" || stored.Request == before.RequestText {
				return false, nil
			}
			return true, service.noteRequest(ctx, domain.Name, stored.Request, service.now())
		})
		err = sites.RunSteps(ctx, watcher, domain.Name, store)
		return refused.forForm("", err)
	})
}

// domainWithSubject returns a finished domain of the account as it stands once the job holds the
// server, and the subject checked against its names.
func (service *Service) domainWithSubject(ctx context.Context, owner accounts.Account, name string, typed certrules.Subject) (sites.Domain, certrules.Subject, error) {
	domain, names, err := service.domainWithNames(ctx, owner, name)
	if err != nil {
		return sites.Domain{}, certrules.Subject{}, err
	}
	subject, err := checkedSubject(typed, names)
	return domain, subject, err
}

// domainWithNames returns a finished domain of the account with the names its site answers on.
func (service *Service) domainWithNames(ctx context.Context, owner accounts.Account, name string) (sites.Domain, []string, error) {
	domain, err := service.domains.Finished(ctx, owner, name)
	if err != nil {
		return sites.Domain{}, nil, err
	}
	names, err := service.domains.NamesOf(ctx, domain)
	return domain, names, err
}
