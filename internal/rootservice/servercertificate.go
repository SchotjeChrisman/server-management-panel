package rootservice

import (
	"crypto/tls"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"time"

	"serverpanel/internal/certrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

const (
	// hostnameWhileNone is the name the two pairs are for while the server has no hostname. The
	// top-level name .invalid is kept for names that can never exist.
	hostnameWhileNone = "default.invalid"
	// selfSignedRenewBefore is how long before its end a self-signed pair is made again.
	selfSignedRenewBefore = 30 * 24 * time.Hour
)

var errNoServerHostname = errors.New("the hostname breaks the hostname rule")

// keepServerCertificate keeps the server's pair and the panel's pair for the hostname, after the
// sweep of the store, and hands them to the services.
func (job *job) keepServerCertificate(fields rootapi.ServerCertificateFields) (jsontext.Value, error) {
	name := fields.Hostname
	if name == "" {
		name = hostnameWhileNone
	} else if !siterules.IsHostname(name) {
		return nil, withCode(rootapi.CodeInvalid, errNoServerHostname)
	} else if err := job.checkHostnameHasNoSite(name); err != nil {
		return nil, withCode(rootapi.CodeInvalid, err)
	}
	certificates, err := job.keepServerPairs(name, time.Now())
	if err != nil {
		return nil, failedUnlessCoded(err)
	}
	return json.Marshal(certificates)
}

func (job *job) keepServerPairs(name string, now time.Time) (rootapi.ServerCertificates, error) {
	if err := job.makeStore(); err != nil {
		return rootapi.ServerCertificates{}, err
	}
	if err := job.sweepStore(); err != nil {
		return rootapi.ServerCertificates{}, err
	}
	server, serverPair, err := job.keepPair(serverPairFile, name, now)
	if err != nil {
		return rootapi.ServerCertificates{}, err
	}
	panel, panelPair, err := job.keepPair(panelPairFile, name, now)
	if err != nil {
		return rootapi.ServerCertificates{}, err
	}
	if err := job.handOverServerPair(serverPair); err != nil {
		return rootapi.ServerCertificates{}, err
	}
	if err := job.handOverPanelPair(panelPair); err != nil {
		return rootapi.ServerCertificates{}, err
	}
	return rootapi.ServerCertificates{Server: server, Panel: panel}, nil
}

// keepPair leaves a pair of the store as it is when it is one to keep for the name, and makes it
// anew, self-signed, in every other case: also when it is missing or does not load.
func (job *job) keepPair(file, name string, now time.Time) (rootapi.KeptPair, tls.Certificate, error) {
	pair, err := job.loadPair(file)
	if err == nil {
		facts, err := factsOf(pair)
		if err == nil && isPairToKeep(pair, facts, name, now) {
			return rootapi.KeptPair{Facts: facts}, pair, nil
		}
	}
	content, err := newSelfSignedPair(name, now)
	if err != nil {
		return rootapi.KeptPair{}, tls.Certificate{}, err
	}
	if err := job.storeFile(file, content); err != nil {
		return rootapi.KeptPair{}, tls.Certificate{}, err
	}
	job.say("made a self-signed certificate for %s", name)
	pair, err = tls.X509KeyPair(content, content)
	if err != nil {
		return rootapi.KeptPair{}, tls.Certificate{}, err
	}
	facts, err := factsOf(pair)
	return rootapi.KeptPair{Facts: facts, IsNew: true}, pair, err
}

// isPairToKeep says whether a pair covers the name and has not ended, and, when it signed
// itself, is more than 30 days from its end.
func isPairToKeep(pair tls.Certificate, facts rootapi.CertificateFacts, name string, now time.Time) bool {
	leaf := pair.Leaf
	if !certrules.Covers(leaf, name) || !now.Before(leaf.NotAfter) {
		return false
	}
	return !facts.IsSelfSigned || now.Before(leaf.NotAfter.Add(-selfSignedRenewBefore))
}
