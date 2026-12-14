package certificates

import (
	"context"
	"crypto"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/certrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// errNoAuthoritiesPasted refuses "Use a CA cert." ticked with an empty box.
var errNoAuthoritiesPasted = &accounts.FieldError{Field: FieldText, Message: "Paste the CA certificate, or untick Use a CA cert."}

// StorePasted handles "Paste a certificate and key": the text is checked by the rules of the
// paste, the root service checks it again and stores the pair, and the domain serves that pair
// from the web server's reload on. A refusal is a sentence at the box that quotes nothing of the
// text. authoritiesDropped says the old pair's CA certificates did not sign the new one and are
// gone.
func (service *Service) StorePasted(ctx context.Context, owner accounts.Account, name, text string, watcher steps.Watcher) (authoritiesDropped bool, err error) {
	err = service.domains.RunAlone(ctx, func(ctx context.Context) error {
		domain, names, err := service.domainWithNames(ctx, owner, name)
		if err != nil {
			return err
		}
		before, err := service.RowOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		requestKey, err := requestKeyOf(before)
		if err != nil {
			return err
		}
		if _, err := certrules.ReadPasted(text, requestKey, names, service.now()); err != nil {
			return &accounts.FieldError{Field: FieldText, Message: err.Error()}
		}
		var refused refusal
		store := service.storeStep("Store the certificate", domain, &refused, func(ctx context.Context) ([]string, error) {
			stored, output, err := service.rootService.StoreCertificate(ctx, rootapi.CertificateTextFields{Username: domain.Username, Domain: domain.Name, Text: text})
			if err != nil {
				return output, err
			}
			authoritiesDropped = before.Facts.AuthorityCount > 0 && stored.Facts.AuthorityCount == 0
			if stored.IsForRequest {
				if err := service.noteRequest(ctx, domain.Name, "", service.now()); err != nil {
					return output, err
				}
			}
			return output, service.notePair(ctx, domain.Name, SourcePasted, stored.Facts)
		}, service.pairReadBack(domain.Name, before, SourcePasted))
		err = service.domains.ChangePair(ctx, watcher, domain, rootapi.CertificateOwn, []steps.Step{store}, nil)
		return refused.forForm(FieldText, err)
	})
	return authoritiesDropped, err
}

// requestKeyOf returns the public key of the request a row notes, or nil while none waits.
func requestKeyOf(row Row) (crypto.PublicKey, error) {
	if !row.HasRequest() {
		return nil, nil
	}
	return certrules.RequestKey(row.RequestText)
}

// StoreAuthorities handles "CA root certificate": ticked, the text is the CA certificates of the
// domain's pasted pair, which the root service checks and puts behind it; unticked, they are
// removed and the text is ignored. Either way the web server is reloaded. A domain whose pair
// was not pasted is refused.
func (service *Service) StoreAuthorities(ctx context.Context, owner accounts.Account, name string, isUsed bool, text string, watcher steps.Watcher) error {
	if !isUsed {
		text = ""
	} else if strings.TrimSpace(text) == "" {
		return errNoAuthoritiesPasted
	}
	return service.domains.RunAlone(ctx, func(ctx context.Context) error {
		domain, err := service.domains.Finished(ctx, owner, name)
		if err != nil {
			return err
		}
		row, err := service.RowOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		if row.Source != SourcePasted {
			return ErrAuthoritiesWithoutPaste
		}
		var refused refusal
		store := service.storeStep("Store the CA certificates", domain, &refused, func(ctx context.Context) ([]string, error) {
			facts, output, err := service.rootService.StoreCACertificates(ctx, rootapi.CertificateTextFields{Username: domain.Username, Domain: domain.Name, Text: text})
			if err != nil {
				return output, err
			}
			return output, service.notePair(ctx, domain.Name, SourcePasted, facts)
		}, nil)
		err = service.domains.ChangePair(ctx, watcher, domain, domain.Certificate, []steps.Step{store}, nil)
		return refused.forForm(FieldText, err)
	})
}

// Authorities returns what "CA root certificate" shows for a domain of the account: whether its
// pair was pasted, and then the CA certificates in use as text, which are public.
func (service *Service) Authorities(ctx context.Context, owner accounts.Account, name string) (isPasted bool, text string, err error) {
	domain, err := service.domains.Finished(ctx, owner, name)
	if err != nil {
		return false, "", err
	}
	row, err := service.RowOf(ctx, domain.Name)
	if err != nil || row.Source != SourcePasted {
		return false, "", err
	}
	stored, err := service.rootService.ReadCertificate(ctx, domainFields(domain))
	if err != nil {
		return false, "", err
	}
	return true, stored.Authorities, nil
}

// KeepRestored is what follows a restore that stored a domain's pair or request from a backup, as
// what follows a paste: the row notes the request and the pair, the site is written to serve the
// domain's own pair and the web server reloaded.
func (service *Service) KeepRestored(ctx context.Context, owner accounts.Account, name string, restored rootapi.RestoredCertificate, watcher steps.Watcher) error {
	return service.domains.RunAlone(ctx, func(ctx context.Context) error {
		domain, err := service.domains.Finished(ctx, owner, name)
		if err != nil {
			return err
		}
		if restored.Request != "" {
			if err := service.noteRequest(ctx, domain.Name, restored.Request, service.now()); err != nil {
				return err
			}
		}
		if !restored.HasPair {
			return nil
		}
		note := steps.Step{Phrase: "Note the restored certificate", Run: func(ctx context.Context) ([]string, error) {
			return nil, service.notePair(ctx, domain.Name, SourcePasted, restored.Facts)
		}}
		return service.domains.ChangePair(ctx, watcher, domain, rootapi.CertificateOwn, []steps.Step{note}, nil)
	})
}
