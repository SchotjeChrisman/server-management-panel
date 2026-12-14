package certificates

import (
	"context"
	"time"

	"serverpanel/internal/certrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

// The statuses of the pair a domain serves, as "SSL certificates" shows them.
const (
	StatusExpired       = "Expired"
	StatusRenewalFailed = "Renewal failed"
	StatusWrongName     = "Wrong name"
	StatusSelfSigned    = "Self-signed"
	StatusValid         = "Valid"
)

// Choices are the five choices of "SSL certificates"; the one marked is the one in use.
const (
	ChoiceServers     = "server"
	ChoiceLetsEncrypt = "lets_encrypt"
	ChoiceSelfSigned  = "self_signed"
	ChoiceRequest     = "request"
	ChoicePasted      = "pasted"
)

// Current is what "SSL certificates" says of a domain: the pair it serves on port 443 and what
// the panel notes of its own.
type Current struct {
	// Served are the facts of the pair the domain serves; IsKnown is false only for the server's
	// pair before the root service first kept it, and Status is empty then.
	Served  rootapi.CertificateFacts
	IsKnown bool
	// IsByThisServer says whether the panel signed it: a self-signed pair of the domain, or the
	// server's pair while it signed itself.
	IsByThisServer bool
	Status         string
	// Choice is the choice in use.
	Choice string
	// NotCovered are the domain's names the served pair does not cover.
	NotCovered []string
	Row        Row
}

// CurrentOf returns what "SSL certificates" says of a domain at the moment now.
func (service *Service) CurrentOf(ctx context.Context, domain sites.Domain) (Current, error) {
	row, err := service.RowOf(ctx, domain.Name)
	if err != nil {
		return Current{}, err
	}
	names, err := service.domains.NamesOf(ctx, domain)
	if err != nil {
		return Current{}, err
	}
	current := Current{Row: row, Choice: choiceOf(domain, row)}
	if current.Choice == ChoiceServers {
		current.Served, current.IsKnown, err = service.serversPair(ctx)
		if err != nil {
			return Current{}, err
		}
		current.IsByThisServer = current.Served.IsSelfSigned
	} else {
		current.Served, current.IsKnown = row.Facts, true
		current.IsByThisServer = row.Source == SourceSelfSigned
	}
	if current.IsKnown {
		isRenewalFailed := current.Choice == ChoiceLetsEncrypt && row.Try.HasFailed
		current.Status = statusOf(domain.Name, current.Served, isRenewalFailed, service.now())
	}
	for _, name := range names {
		if !certrules.NamesCover(current.Served.Names, name) {
			current.NotCovered = append(current.NotCovered, name)
		}
	}
	return current, nil
}

// choiceOf is the choice in use: the server's pair for a domain that serves it, else where the
// domain's own pair came from. A pair that came from a request was pasted.
func choiceOf(domain sites.Domain, row Row) string {
	if domain.Certificate != rootapi.CertificateOwn || !row.HasPair() {
		return ChoiceServers
	}
	switch row.Source {
	case SourceLetsEncrypt:
		return ChoiceLetsEncrypt
	case SourceSelfSigned:
		return ChoiceSelfSigned
	}
	return ChoicePasted
}

// statusOf is the first status that holds for a pair a domain serves at the moment now;
// isRenewalFailed says it is from Let's Encrypt and the last try failed.
func statusOf(domain string, facts rootapi.CertificateFacts, isRenewalFailed bool, now time.Time) string {
	switch {
	case !now.Before(time.Unix(facts.ValidUntilUnix, 0)):
		return StatusExpired
	case isRenewalFailed:
		return StatusRenewalFailed
	case !certrules.NamesCover(facts.Names, domain):
		return StatusWrongName
	case facts.IsSelfSigned:
		return StatusSelfSigned
	}
	return StatusValid
}
