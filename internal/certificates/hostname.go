package certificates

import (
	"context"
	"errors"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/certrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds the server's two pairs for the hostname from Let's Encrypt: when a try is due,
// the try itself as one job about the whole server, and what Administrator settings says of the
// pairs. A try asks for each pair that is due, the server's first, each in a request of its own,
// and never for a pair that is not; so the hostname costs two certificates per renewal, whoever
// starts the try. When one request fails the other pair stays as stored.

const (
	checkHostnamePhrase = "Check that the name points at this server"
	reloadPhrase        = "Reload web server"
	// renewBefore is how long before its end a certificate from Let's Encrypt is renewed
	// (057's sentence).
	renewBefore = 30 * 24 * time.Hour
	// panelTryInterval is how long the panel waits by itself after a try of a certificate.
	panelTryInterval = 24 * time.Hour
)

var (
	errNoHostname  = &accounts.FieldError{Message: "Set the server's hostname first."}
	errNotDue      = &accounts.FieldError{Message: "The certificate is from Let's Encrypt and not due for renewal yet."}
	errNotReloaded = &accounts.FieldError{Message: "The certificate was stored, but the web server did not reload; see Activity."}
)

// requestPhrases name the request of each pair as Activity shows it.
var requestPhrases = map[string]string{
	serversPairRow: requestPhrase + " for mail, FTP and the default site",
	panelsPairRow:  requestPhrase + " for the panel",
}

// ServerPair is what the panel notes of one of the two pairs for the hostname.
type ServerPair struct {
	Facts rootapi.CertificateFacts
	// Try is the last try of Let's Encrypt for the pair; zero while there was none.
	Try Try
}

// IsFromLetsEncrypt says whether the pair came from Let's Encrypt; every other pair for the
// hostname is one the root service signed itself.
func (pair ServerPair) IsFromLetsEncrypt() bool {
	return !pair.Facts.IsSelfSigned
}

// ServerCertificate is what Administrator settings says of the two pairs for the hostname.
type ServerCertificate struct {
	// Hostname is empty while none is set.
	Hostname      string
	Panel, Server ServerPair
	// IsKnown is false until the root service first kept the pairs.
	IsKnown bool
}

// LastTry is the later of the last tries of the two pairs; of two in the same second, a failed
// one, since one try notes both pairs.
func (certificate ServerCertificate) LastTry() Try {
	server, panel := certificate.Server.Try, certificate.Panel.Try
	if server.Moment.After(panel.Moment) || (server.Moment.Equal(panel.Moment) && server.HasFailed) {
		return server
	}
	return panel
}

// ServerCertificate returns what the panel notes of the two pairs for the hostname.
func (service *Service) ServerCertificate(ctx context.Context) (ServerCertificate, error) {
	noted, err := service.notedServerPairs(ctx)
	if err != nil {
		return ServerCertificate{}, err
	}
	server, isServerNoted := noted[serversPairRow]
	panel, isPanelNoted := noted[panelsPairRow]
	return ServerCertificate{
		Hostname: service.settings.Current().Text(settings.Hostname),
		Server:   server, Panel: panel, IsKnown: isServerNoted && isPanelNoted,
	}, nil
}

// ServerTry is one try of Let's Encrypt for the hostname.
type ServerTry struct {
	hostname string
	// pairs are the rows of the pairs that are due, the server's first.
	pairs []string
	// isRenewal says a pair from Let's Encrypt is among them.
	isRenewal bool
}

// What names the try's Activity entry.
func (try ServerTry) What() string {
	if try.isRenewal {
		return "Renew certificate for " + try.hostname
	}
	return "Request certificate for " + try.hostname
}

// ServerTryNow returns the try "Request a certificate now" asks for, at once and under the brake
// of 5 in 7 days. It is refused while no hostname is set, while the hostname does not point at
// this server, while neither pair is due, and at the brake.
func (service *Service) ServerTryNow(ctx context.Context) (ServerTry, error) {
	try, err := service.serverTryAsked(ctx)
	if err != nil {
		return ServerTry{}, err
	}
	return try, service.checkWeekBrake(ctx, serverTries, try.hostname)
}

// serverTryAsked is ServerTryNow without the brake, which RequestServerCertificate checks again
// for a try a person starts.
func (service *Service) serverTryAsked(ctx context.Context) (ServerTry, error) {
	hostname := service.settings.Current().Text(settings.Hostname)
	if hostname == "" {
		return ServerTry{}, errNoHostname
	}
	isHere, err := service.domains.PointsAtServer(ctx, hostname)
	if err != nil {
		return ServerTry{}, err
	}
	if !isHere {
		return ServerTry{}, &accounts.FieldError{Message: notPointingAtServer(hostname)}
	}
	try, err := service.serverTryFor(ctx, hostname, true)
	if err != nil {
		return ServerTry{}, err
	}
	if len(try.pairs) == 0 {
		return ServerTry{}, errNotDue
	}
	return try, nil
}

// DueServerTry returns the try the panel makes by itself, after the save of a new hostname and in
// the hourly look, and isDue false when there is none: no hostname is set, no pair is due that the
// panel did not try in the last 24 hours, or the hostname does not point at this server.
func (service *Service) DueServerTry(ctx context.Context) (try ServerTry, isDue bool, err error) {
	hostname := service.settings.Current().Text(settings.Hostname)
	if hostname == "" {
		return ServerTry{}, false, nil
	}
	try, err = service.serverTryFor(ctx, hostname, false)
	if err != nil || len(try.pairs) == 0 {
		return ServerTry{}, false, err
	}
	isHere, err := service.domains.PointsAtServer(ctx, hostname)
	if err != nil || !isHere {
		return ServerTry{}, false, err
	}
	return try, true, nil
}

// serverTryFor returns the try of the pairs for the hostname that are due. A pair the panel tried
// within the last 24 hours is left out unless a person asks.
func (service *Service) serverTryFor(ctx context.Context, hostname string, byPerson bool) (ServerTry, error) {
	noted, err := service.notedServerPairs(ctx)
	if err != nil {
		return ServerTry{}, err
	}
	now := service.now()
	try := ServerTry{hostname: hostname}
	for _, row := range []string{serversPairRow, panelsPairRow} {
		pair, isNoted := noted[row]
		if isNoted && !isDue(pair.Facts, hostname, now) {
			continue
		}
		if !byPerson && now.Sub(pair.Try.Moment) < panelTryInterval {
			continue
		}
		try.pairs = append(try.pairs, row)
		try.isRenewal = try.isRenewal || (isNoted && pair.IsFromLetsEncrypt())
	}
	return try, nil
}

// isDue says whether a pair for the hostname is to be asked for at the moment now: it does not
// cover the hostname, signed itself, or is within 30 days of its end.
func isDue(facts rootapi.CertificateFacts, hostname string, now time.Time) bool {
	return !certrules.NamesCover(facts.Names, hostname) || facts.IsSelfSigned || !now.Before(time.Unix(facts.ValidUntilUnix, 0).Add(-renewBefore))
}

func notPointingAtServer(hostname string) string {
	return hostname + " does not point at this server."
}

// serverOutcome is what a try for the hostname found out as it ran.
type serverOutcome struct {
	isNotPointing bool
	// asked are the requests that were started, in their order.
	asked []*pairRequest
}

// pairRequest is how the request of one pair went.
type pairRequest struct {
	row string
	// code is the root service's refusal; empty when it did not refuse.
	code     string
	output   []string
	isIssued bool
}

// RequestServerCertificate runs a try for the hostname as one job about the whole server: the
// hostname is checked, each pair that is due is asked for, and the web server is reloaded, the
// root service having reloaded the other services. byPerson says a person started it. A try that
// fails answers an *accounts.FieldError that says why, and ErrBusy when another job of Let's
// Encrypt held the lock for the whole wait.
func (service *Service) RequestServerCertificate(ctx context.Context, watcher steps.Watcher, try ServerTry, byPerson bool) error {
	ctx, end, err := service.beginLetsEncrypt(ctx)
	if err != nil {
		return err
	}
	defer end()
	if byPerson {
		// Checked again under the lock: presses at the same time all passed ServerTryNow.
		if err := service.checkWeekBrake(ctx, serverTries, try.hostname); err != nil {
			return err
		}
	}
	noted, err := service.notedServerPairs(ctx)
	if err != nil {
		return err
	}
	outcome := &serverOutcome{}
	list := []steps.Step{service.checkHostnameStep(try.hostname, outcome)}
	for _, row := range try.pairs {
		list = append(list, service.pairRequestStep(try.hostname, row, noted[row], outcome))
	}
	list = append(list, service.reloadStep())
	jobErr := steps.Run(ctx, watcher, "", list, nil)
	return service.noteServerOutcome(ctx, try, outcome, jobErr, byPerson)
}

// checkHostnameStep is the step that checks again that the hostname points at this server.
func (service *Service) checkHostnameStep(hostname string, outcome *serverOutcome) steps.Step {
	return steps.Step{Phrase: checkHostnamePhrase, Run: func(ctx context.Context) ([]string, error) {
		isHere, err := service.domains.PointsAtServer(ctx, hostname)
		if err != nil {
			return nil, err
		}
		if !isHere {
			outcome.isNotPointing = true
			return nil, errors.New(notPointingAtServer(hostname))
		}
		return []string{hostname + " points at this server"}, nil
	}}
}

// pairRequestStep is the step that has the root service ask Let's Encrypt for one pair, store it
// and hand it to its services. When no answer came, the pairs are looked at once, and a pair
// other than the one noted before that is from Let's Encrypt counts as issued.
func (service *Service) pairRequestStep(hostname, row string, before ServerPair, outcome *serverOutcome) steps.Step {
	return steps.Step{Phrase: requestPhrases[row], Run: func(ctx context.Context) ([]string, error) {
		asked := &pairRequest{row: row}
		outcome.asked = append(outcome.asked, asked)
		facts, output, err := service.rootService.RequestServerCertificate(ctx, rootapi.RequestServerCertificateFields{Hostname: hostname, Pair: row})
		asked.output = output
		var refused *rootapi.RefusedError
		if errors.As(err, &refused) {
			asked.code = refused.Reason
			return output, err
		}
		if err != nil {
			isStored, readErr := service.serverPairReadBack(ctx, hostname, row, before)
			if readErr != nil || !isStored {
				return output, errors.Join(err, readErr)
			}
			output = append(output, "the answer did not come; the store holds a new certificate")
		} else if err := service.noteServerPair(ctx, row, facts); err != nil {
			return output, err
		}
		asked.isIssued = true
		if row == panelsPairRow {
			return output, service.readPanelPair()
		}
		return output, nil
	}}
}

// serverPairReadBack notes the two pairs as the root service keeps them, and says whether the
// pair of row is from Let's Encrypt and other than the one noted before.
func (service *Service) serverPairReadBack(ctx context.Context, hostname, row string, before ServerPair) (bool, error) {
	kept, _, err := service.rootService.KeepServerCertificate(ctx, rootapi.ServerCertificateFields{Hostname: hostname})
	if err != nil {
		return false, err
	}
	if err := errors.Join(service.noteKeptPair(ctx, serversPairRow, kept.Server), service.noteKeptPair(ctx, panelsPairRow, kept.Panel)); err != nil {
		return false, err
	}
	stored := kept.Server.Facts
	if row == panelsPairRow {
		stored = kept.Panel.Facts
	}
	return stored.Fingerprint != before.Facts.Fingerprint && !stored.IsSelfSigned, nil
}

// reloadStep is the step that has the web server load the server's pair, under the lock of sites.
func (service *Service) reloadStep() steps.Step {
	return steps.Step{Phrase: reloadPhrase, Run: func(ctx context.Context) ([]string, error) {
		var output []string
		err := service.domains.RunAlone(ctx, func(ctx context.Context) error {
			var err error
			output, err = service.rootService.ReloadWebServer(ctx)
			return err
		})
		return output, err
	}}
}

// noteServerOutcome notes on the row of each pair that was asked for how its request went, counts
// the try when certbot could start, and returns what the page is to say. A request the root
// service answered too_many or exists sent nothing, and is not noted, so the next look takes it
// up again.
func (service *Service) noteServerOutcome(ctx context.Context, try ServerTry, outcome *serverOutcome, jobErr error, byPerson bool) error {
	isCounted := false
	for _, asked := range outcome.asked {
		if asked.code == rootapi.CodeTooMany || asked.code == rootapi.CodeExists {
			continue
		}
		noted := Try{Moment: service.now()}
		if !asked.isIssued {
			noted.HasFailed, noted.Output = true, asked.output
		}
		if err := service.noteServerTry(ctx, asked.row, noted); err != nil {
			return err
		}
		isCounted = isCounted || asked.code != rootapi.CodeUnreachable
	}
	if isCounted {
		if err := service.noteSentTry(ctx, sites.Domain{Name: serverTries}, byPerson); err != nil {
			return err
		}
	}
	if jobErr == nil {
		return nil
	}
	return serverRefusal(try, outcome)
}

// serverRefusal is what the page says of a try for the hostname that failed.
func serverRefusal(try ServerTry, outcome *serverOutcome) error {
	if outcome.isNotPointing {
		return &accounts.FieldError{Message: notPointingAtServer(try.hostname)}
	}
	if len(outcome.asked) == 0 {
		return ErrNotIssued
	}
	last := outcome.asked[len(outcome.asked)-1]
	switch {
	case last.isIssued:
		return errNotReloaded
	case last.code == rootapi.CodeUnreachable:
		return errNotSetUp
	case last.code == rootapi.CodeTooMany:
		return errServerAskedTooOften
	case last.code == rootapi.CodeExists:
		return errNotDue
	}
	return ErrNotIssued
}

// notedServerPairs returns what the panel notes of the pairs for the hostname, by row. A pair the
// root service has not kept yet has no row.
func (service *Service) notedServerPairs(ctx context.Context) (map[string]ServerPair, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT pair, "+factColumns+", tried, try_failed, try_output FROM server_certificate")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	noted := map[string]ServerPair{}
	for rows.Next() {
		var row, names, output string
		var tried int64
		var pair ServerPair
		if err := rows.Scan(&row, &pair.Facts.Fingerprint, &pair.Facts.IssuedBy, &names, &pair.Facts.ValidFromUnix, &pair.Facts.ValidUntilUnix,
			&pair.Facts.IsSelfSigned, &pair.Facts.AuthorityCount, &tried, &pair.Try.HasFailed, &output); err != nil {
			return nil, err
		}
		pair.Facts.Names, pair.Try.Output = namesOfColumn(names), namesOfColumn(output)
		if tried != 0 {
			pair.Try.Moment = time.Unix(tried, 0)
		}
		noted[row] = pair
	}
	return noted, rows.Err()
}

// noteServerTry writes the last try of Let's Encrypt for one of the pairs for the hostname; a
// zero try says there was none.
func (service *Service) noteServerTry(ctx context.Context, pair string, try Try) error {
	var tried int64
	if !try.Moment.IsZero() {
		tried = try.Moment.Unix()
	}
	_, err := service.database.ExecContext(ctx, "UPDATE server_certificate SET tried = ?, try_failed = ?, try_output = ? WHERE pair = ?",
		tried, try.HasFailed, joinNames(try.Output), pair)
	return err
}
