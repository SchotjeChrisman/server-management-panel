package certificates

import (
	"context"
	"database/sql"
	"errors"
	"log"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/steps"
)

// keepPhrase is the one step of the job that keeps the server's two pairs.
const keepPhrase = "Keep the certificates of the server and the panel"

// The rows of server_certificate, named as the root service names the two pairs.
const (
	serversPairRow = rootapi.PairServer
	panelsPairRow  = rootapi.PairPanel
)

// KeepServerCertificate has the root service keep the two pairs for the saved hostname and hand
// them to the services, as one job about the whole server, notes their facts, and then has
// panel-web read its pair again. Call it when the panel starts, when the hostname is saved and
// once a day.
func (service *Service) KeepServerCertificate(ctx context.Context, watcher steps.Watcher) error {
	fields := rootapi.ServerCertificateFields{Hostname: service.settings.Current().Text(settings.Hostname)}
	keep := steps.Step{Phrase: keepPhrase, Run: func(ctx context.Context) ([]string, error) {
		kept, output, err := service.rootService.KeepServerCertificate(ctx, fields)
		if err != nil {
			return output, err
		}
		return output, errors.Join(service.noteKeptPair(ctx, serversPairRow, kept.Server), service.noteKeptPair(ctx, panelsPairRow, kept.Panel))
	}}
	return steps.Run(ctx, watcher, "", []steps.Step{keep}, func(context.Context) error {
		return service.readPanelPair()
	})
}

// noteKeptPair notes a pair keep_server_certificate looked at. The last try of Let's Encrypt is
// forgotten with a pair made anew, which is for another name or replaces one that ended, so that
// the try for it is not held back by the 24 hours of the one before.
func (service *Service) noteKeptPair(ctx context.Context, pair string, kept rootapi.KeptPair) error {
	if err := service.noteServerPair(ctx, pair, kept.Facts); err != nil {
		return err
	}
	if !kept.IsNew {
		return nil
	}
	return service.noteServerTry(ctx, pair, Try{})
}

func (service *Service) noteServerPair(ctx context.Context, pair string, facts rootapi.CertificateFacts) error {
	_, err := service.database.ExecContext(ctx, `INSERT INTO server_certificate (pair, `+factColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (pair) DO UPDATE SET fingerprint = excluded.fingerprint, issued_by = excluded.issued_by, names = excluded.names,
			valid_from = excluded.valid_from, valid_until = excluded.valid_until, self_signed = excluded.self_signed,
			authority_count = excluded.authority_count`,
		pair, facts.Fingerprint, facts.IssuedBy, joinNames(facts.Names), facts.ValidFromUnix, facts.ValidUntilUnix, facts.IsSelfSigned, facts.AuthorityCount)
	return err
}

// serversPair returns the facts of the server's pair, which the sites that chose it serve. Before
// the root service first kept it, isKnown is false.
func (service *Service) serversPair(ctx context.Context) (facts rootapi.CertificateFacts, isKnown bool, err error) {
	var names string
	err = service.database.QueryRowContext(ctx, "SELECT "+factColumns+" FROM server_certificate WHERE pair = ?", serversPairRow).Scan(
		&facts.Fingerprint, &facts.IssuedBy, &names, &facts.ValidFromUnix, &facts.ValidUntilUnix, &facts.IsSelfSigned, &facts.AuthorityCount)
	if errors.Is(err, sql.ErrNoRows) {
		return rootapi.CertificateFacts{}, false, nil
	}
	if err != nil {
		return rootapi.CertificateFacts{}, false, err
	}
	facts.Names = namesOfColumn(names)
	return facts, true, nil
}

// BringInStep is what the panel does for the certificates when it starts: the server's two pairs
// are kept, and each domain's row is made to describe the store again, since the panel may have
// stopped between a store and its note. A domain whose pair is gone serves the server's pair
// again, which the sites write right after.
func (service *Service) BringInStep(ctx context.Context, watcher steps.Watcher) error {
	if err := service.KeepServerCertificate(ctx, watcher); err != nil {
		return err
	}
	owners, err := service.domainsWithRows(ctx)
	if err != nil {
		return err
	}
	for domain, username := range owners {
		if err := service.bringRowInStep(ctx, domain, username); err != nil {
			return err
		}
	}
	return nil
}

// domainsWithRows returns each domain that has a row, with its account.
func (service *Service) domainsWithRows(ctx context.Context) (map[string]string, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT certificates.domain, domains.username FROM certificates JOIN domains ON domains.name = certificates.domain")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	owners := map[string]string{}
	for rows.Next() {
		var domain, username string
		if err := rows.Scan(&domain, &username); err != nil {
			return nil, err
		}
		owners[domain] = username
	}
	return owners, rows.Err()
}

// bringRowInStep has a domain's row say what the store holds for it. A domain the root service
// cannot be asked about is left as it is, which the log says.
func (service *Service) bringRowInStep(ctx context.Context, domain, username string) error {
	row, err := service.RowOf(ctx, domain)
	if err != nil {
		return err
	}
	stored, err := service.rootService.ReadCertificate(ctx, rootapi.DomainFields{Username: username, Domain: domain})
	if err != nil {
		log.Printf("the certificates of %s were not read: %v", domain, err)
		return nil
	}
	switch {
	case row.HasPair() && !stored.HasPair:
		log.Printf("the pair of %s is gone from the store; the domain serves the server's certificate again", domain)
		if err := service.domains.ForgetOwnPair(ctx, domain); err != nil {
			return err
		}
		if err := service.notePair(ctx, domain, SourceNone, rootapi.CertificateFacts{}); err != nil {
			return err
		}
	case row.HasPair() && stored.Facts.Fingerprint != row.Facts.Fingerprint:
		if err := service.notePair(ctx, domain, row.Source, stored.Facts); err != nil {
			return err
		}
	}
	if stored.Request != row.RequestText {
		return service.noteRequest(ctx, domain, stored.Request, service.now())
	}
	return nil
}
