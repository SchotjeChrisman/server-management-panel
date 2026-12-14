package certificates

import (
	"context"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// ErrHTTPSRedirectFirst refuses the server's certificate for a domain that sends its site to
// https: the server's certificate is for another name.
var ErrHTTPSRedirectFirst = &accounts.FieldError{Message: "Remove the redirect from http to https first."}

// UseServersCertificate handles "Save" with "Use the server's certificate": the site is written
// with the server's pair and the web server reloaded, and then the domain's own pair and its key
// leave the store. A waiting request stays. It is refused while the domain sends its site to
// https.
func (service *Service) UseServersCertificate(ctx context.Context, owner accounts.Account, name string, watcher steps.Watcher) error {
	return service.domains.RunAlone(ctx, func(ctx context.Context) error {
		domain, err := service.domains.Finished(ctx, owner, name)
		if err != nil {
			return err
		}
		if domain.HTTPSRedirect != 0 {
			return ErrHTTPSRedirectFirst
		}
		remove := steps.Step{Phrase: "Remove the certificate of " + domain.Name, Run: func(ctx context.Context) ([]string, error) {
			output, err := service.rootService.RemoveCertificate(ctx, rootapi.RemoveCertificateFields{Username: domain.Username, Domain: domain.Name})
			if err != nil {
				return output, err
			}
			return output, service.notePair(ctx, domain.Name, SourceNone, rootapi.CertificateFacts{})
		}}
		return service.domains.ChangePair(ctx, watcher, domain, rootapi.CertificateServer, nil, []steps.Step{remove})
	})
}
