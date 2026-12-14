package rootservice

import (
	"crypto/tls"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/certrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// This file holds request_server_certificate: a certificate from Let's Encrypt for the hostname,
// as the server's pair or the panel's. Each pair is asked for in a run of certbot of its own and
// with a key of its own, and only while it is due, so the hostname costs two certificates per
// renewal whoever starts the try.

// renewBefore is how long before its end a pair from Let's Encrypt is due (057's sentence).
const renewBefore = 30 * 24 * time.Hour

var (
	errNoSuchPair   = errors.New("the pair is server or panel")
	errPairNotDue   = errors.New("the pair covers the hostname, is from an authority and is more than 30 days from its end")
	errHostnameSite = errors.New("a site answers on the hostname")
)

// orderServerCertificate checks a request for one of the two pairs for the hostname and returns
// its order.
func (job *job) orderServerCertificate(fields rootapi.RequestServerCertificateFields) (certbotOrder, error) {
	file, handOver, err := job.serverPairNamed(fields.Pair)
	if err != nil {
		return certbotOrder{}, err
	}
	if !siterules.IsHostname(fields.Hostname) {
		return certbotOrder{}, errNoServerHostname
	}
	if err := job.checkHostnameHasNoSite(fields.Hostname); err != nil {
		return certbotOrder{}, err
	}
	if !job.isPairDue(file, fields.Hostname, time.Now()) {
		return certbotOrder{}, withCode(rootapi.CodeExists, errPairNotDue)
	}
	store := func(pairFile []byte) (jsontext.Value, error) {
		if err := job.checkHostnameHasNoSite(fields.Hostname); err != nil {
			return nil, err
		}
		pair, err := tls.X509KeyPair(pairFile, pairFile)
		if err != nil {
			return nil, err
		}
		if err := job.storeFile(file, pairFile); err != nil {
			return nil, err
		}
		if err := handOver(pair); err != nil {
			return nil, err
		}
		facts, err := factsOf(pair)
		if err != nil {
			return nil, err
		}
		return json.Marshal(facts)
	}
	return certbotOrder{names: []string{fields.Hostname}, starts: job.hostnameCertbotStarts, store: store}, nil
}

// serverPairNamed returns the store's file of the pair a request names, and how it is handed to
// the services that serve it.
func (job *job) serverPairNamed(pair string) (file string, handOver func(tls.Certificate) error, err error) {
	switch pair {
	case rootapi.PairServer:
		return serverPairFile, job.handOverServerPair, nil
	case rootapi.PairPanel:
		return panelPairFile, job.handOverPanelPair, nil
	}
	return "", nil, errNoSuchPair
}

// checkHostnameHasNoSite refuses a hostname that a site file of the panel answers on: a
// certificate for it would be one for an account's site.
func (job *job) checkHostnameHasNoSite(hostname string) error {
	err := job.checkNamesAreFree("", []string{hostname})
	if errors.Is(err, errNameAnswered) {
		return fmt.Errorf("%w: %w", errHostnameSite, err)
	}
	return err
}

// isPairDue says whether a pair of the store is to be asked for: it is missing or does not load,
// does not cover the hostname, signed itself, or is within 30 days of its end.
func (job *job) isPairDue(file, hostname string, now time.Time) bool {
	pair, err := job.loadPair(file)
	if err != nil {
		return true
	}
	facts, err := factsOf(pair)
	if err != nil {
		return true
	}
	return !certrules.Covers(pair.Leaf, hostname) || facts.IsSelfSigned || !now.Before(pair.Leaf.NotAfter.Add(-renewBefore))
}
