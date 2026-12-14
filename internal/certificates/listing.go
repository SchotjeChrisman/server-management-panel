package certificates

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"serverpanel/internal/rootapi"
)

// This file holds the one list of Certificates (057): every pair a domain serves of its own, and
// the hostname's two pairs as one row, the first to end on top.

// Listed is one row of Certificates.
type Listed struct {
	// Name is the domain, or the hostname for the panel's row.
	Name string
	// Username is the domain's account; empty for the panel's row.
	Username string
	// Source is where the pair came from; the panel's row has SourceLetsEncrypt or, for a pair
	// the root service signed itself, SourceSelfSigned.
	Source string
	Facts  rootapi.CertificateFacts
	// Status is one of the five statuses of SSL certificates.
	Status string
	// HasRenewalFailed says the pair is from Let's Encrypt and the last try to renew it failed.
	HasRenewalFailed bool
}

// IsPanels says whether the row is the hostname's, which the panel itself keeps.
func (listed Listed) IsPanels() bool {
	return listed.Username == ""
}

// Ends is the end of the pair's validity.
func (listed Listed) Ends() time.Time {
	return time.Unix(listed.Facts.ValidUntilUnix, 0)
}

// RenewsByItself says whether the hourly look renews the pair: one from Let's Encrypt.
func (listed Listed) RenewsByItself() bool {
	return listed.Source == SourceLetsEncrypt
}

// statusesWorstFirst are the five statuses in the order statusOf tries them.
var statusesWorstFirst = []string{StatusExpired, StatusRenewalFailed, StatusWrongName, StatusSelfSigned, StatusValid}

// List returns every row of Certificates, the first to end on top.
func (service *Service) List(ctx context.Context) ([]Listed, error) {
	listed, err := service.domainsListed(ctx)
	if err != nil {
		return nil, err
	}
	panels, hasPanels, err := service.panelsListed(ctx)
	if err != nil {
		return nil, err
	}
	if hasPanels {
		listed = append(listed, panels)
	}
	slices.SortFunc(listed, func(a, b Listed) int {
		return cmp.Or(cmp.Compare(a.Facts.ValidUntilUnix, b.Facts.ValidUntilUnix), cmp.Compare(a.Name, b.Name))
	})
	return listed, nil
}

// domainsListed are the pairs the domains serve of their own; a stored pair of a domain that
// serves the server's pair is not served and not listed.
func (service *Service) domainsListed(ctx context.Context) ([]Listed, error) {
	rows, err := service.database.QueryContext(ctx, `SELECT domain, (SELECT username FROM domains WHERE domains.name = certificates.domain),
			source, `+factColumns+`, try_failed
		FROM certificates WHERE source <> '' AND domain IN (SELECT name FROM domains WHERE certificate = 'own')`)
	if err != nil {
		return nil, err
	}
	now := service.now()
	var listed []Listed
	for rows.Next() {
		var each Listed
		var names string
		var hasTryFailed bool
		if err := rows.Scan(&each.Name, &each.Username, &each.Source, &each.Facts.Fingerprint, &each.Facts.IssuedBy, &names,
			&each.Facts.ValidFromUnix, &each.Facts.ValidUntilUnix, &each.Facts.IsSelfSigned, &each.Facts.AuthorityCount, &hasTryFailed); err != nil {
			rows.Close()
			return nil, err
		}
		each.Facts.Names = namesOfColumn(names)
		each.HasRenewalFailed = each.Source == SourceLetsEncrypt && hasTryFailed
		each.Status = statusOf(each.Name, each.Facts, each.HasRenewalFailed, now)
		listed = append(listed, each)
	}
	return listed, errors.Join(rows.Err(), rows.Close())
}

// panelsListed is the hostname's row: of its two pairs the one in the worse state, of two in the
// same state the one that ends first. There is none while no hostname is set or before the root
// service first kept the pairs.
func (service *Service) panelsListed(ctx context.Context) (Listed, bool, error) {
	certificate, err := service.ServerCertificate(ctx)
	if err != nil || certificate.Hostname == "" || !certificate.IsKnown {
		return Listed{}, false, err
	}
	server := pairListed(certificate.Hostname, certificate.Server, service.now())
	panel := pairListed(certificate.Hostname, certificate.Panel, service.now())
	rank := func(listed Listed) int { return slices.Index(statusesWorstFirst, listed.Status) }
	if cmp.Or(cmp.Compare(rank(panel), rank(server)), cmp.Compare(panel.Facts.ValidUntilUnix, server.Facts.ValidUntilUnix)) < 0 {
		return panel, true, nil
	}
	return server, true, nil
}

func pairListed(hostname string, pair ServerPair, now time.Time) Listed {
	listed := Listed{Name: hostname, Source: SourceSelfSigned, Facts: pair.Facts}
	if pair.IsFromLetsEncrypt() {
		listed.Source = SourceLetsEncrypt
		listed.HasRenewalFailed = pair.Try.HasFailed
	}
	listed.Status = statusOf(hostname, pair.Facts, listed.HasRenewalFailed, now)
	return listed
}
