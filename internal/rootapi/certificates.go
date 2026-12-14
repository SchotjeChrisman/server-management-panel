package rootapi

import "context"

// The certificate operations keep the store of pairs, which only root reads, and the copies the
// services read. One of them that is not done answers with a code alone in Error and the reason
// in Output, as a mail operation does. No answer holds a private key or any part of one.

// PanelCopyFolder holds the copy of the panel's own pair, which panel-root writes and panel-web
// reads through its group.
const PanelCopyFolder = "/etc/server-panel/panel-tls"

// PanelPairFile is that copy: the key, the certificate and its CA certificates in one file.
const PanelPairFile = PanelCopyFolder + "/pair.pem"

// ServerCertificateFields are the fields of keep_server_certificate. Hostname is empty while the
// server has none.
type ServerCertificateFields struct {
	Hostname string `json:"hostname"`
}

// ServerCertificates is the result of keep_server_certificate: the server's pair, which Apache's
// default sites, the mail servers and FTP serve, and the panel's pair, which panel-web serves.
type ServerCertificates struct {
	Server KeptPair `json:"server"`
	Panel  KeptPair `json:"panel"`
}

// KeptPair is one pair keep_server_certificate looked at.
type KeptPair struct {
	Facts CertificateFacts `json:"facts"`
	// IsNew says whether the pair was made anew, self-signed.
	IsNew bool `json:"is_new"`
}

// CertificateFacts are what a page calls a certificate by, as package certrules works them out.
type CertificateFacts struct {
	// Fingerprint is the SHA-256 of the certificate as 64 hex digits.
	Fingerprint string   `json:"fingerprint"`
	IssuedBy    string   `json:"issued_by"`
	Names       []string `json:"names"`
	// The two moments of its validity, in seconds since 1970.
	ValidFromUnix  int64 `json:"valid_from_unix"`
	ValidUntilUnix int64 `json:"valid_until_unix"`
	IsSelfSigned   bool  `json:"is_self_signed"`
	// AuthorityCount is how many CA certificates lie with it.
	AuthorityCount int `json:"authority_count"`
}

// KeepServerCertificate sees to it that the server's pair and the panel's pair are for the
// hostname, or for default.invalid while there is none: a pair that covers it and has not ended
// is kept, unless it signed itself and ends within 30 days, and every other is made anew,
// self-signed. It then copies the panel's pair for panel-web and the server's pair for the mail
// servers and FTP, and reloads those whose files changed. It waits for a run of certbot that is
// under way, so its client waits as long as for one.
func (client Client) KeepServerCertificate(ctx context.Context, fields ServerCertificateFields) (ServerCertificates, []string, error) {
	return changeAndRead[ServerCertificates](ctx, client.waitingForCertbot(), KeepServerCertificate, fields)
}

// SubjectFields are the fields of make_self_signed_certificate and make_certificate_request: the
// domain, and the subject of the certificate or request as "Create a certificate" has it.
type SubjectFields struct {
	Username   string `json:"username"`
	Domain     string `json:"domain"`
	Country    string `json:"country"`
	State      string `json:"state"`
	City       string `json:"city"`
	Company    string `json:"company"`
	Division   string `json:"division"`
	CommonName string `json:"common_name"`
	Email      string `json:"email"`
}

// CertificateTextFields are the fields of store_certificate, whose Text is a pasted key and
// certificate, and of store_ca_certificates, whose Text is the pasted CA certificates or empty to
// remove them. No log line holds Text.
type CertificateTextFields struct {
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Text     string `json:"text"`
}

// RemoveCertificateFields are the fields of remove_certificate. WithRequest also removes a waiting
// request with its key: the last step of deleting a domain.
type RemoveCertificateFields struct {
	Username    string `json:"username"`
	Domain      string `json:"domain"`
	WithRequest bool   `json:"with_request"`
}

// StoredCertificate is the result of store_certificate.
type StoredCertificate struct {
	Facts CertificateFacts `json:"facts"`
	// IsForRequest says the certificate came alone, for the key of the waiting request, which is
	// gone from the store since.
	IsForRequest bool `json:"is_for_request"`
}

// CertificateRequest is the result of make_certificate_request: the request's text, which is public.
type CertificateRequest struct {
	Text string `json:"text"`
}

// SiteCertificate is the result of read_certificate: what the store holds of a domain. It never
// holds a key.
type SiteCertificate struct {
	HasPair bool             `json:"has_pair"`
	Facts   CertificateFacts `json:"facts"`
	// Authorities are the pair's CA certificates as PEM text; empty: none.
	Authorities string `json:"authorities"`
	// Request is the text of the waiting request; empty: none waits.
	Request string `json:"request"`
}

// MakeSelfSignedCertificate makes a key and a certificate it signs itself for every name of the
// domain's site file, with the subject, and stores them as the domain's pair.
func (client Client) MakeSelfSignedCertificate(ctx context.Context, fields SubjectFields) (CertificateFacts, []string, error) {
	return changeAndRead[CertificateFacts](ctx, client, MakeSelfSignedCertificate, fields)
}

// MakeCertificateRequest makes a key and a request for the common name with the subject, in place
// of a request that waited. Nothing the domain serves changes.
func (client Client) MakeCertificateRequest(ctx context.Context, fields SubjectFields) (CertificateRequest, []string, error) {
	return changeAndRead[CertificateRequest](ctx, client, MakeCertificateRequest, fields)
}

// StoreCertificate checks a pasted key and certificate, or a certificate alone for the waiting
// request, and stores them as the domain's pair.
func (client Client) StoreCertificate(ctx context.Context, fields CertificateTextFields) (StoredCertificate, []string, error) {
	return changeAndRead[StoredCertificate](ctx, client, StoreCertificate, fields)
}

// StoreCACertificates writes the domain's pair anew with the pasted CA certificates, or with none
// when Text is empty.
func (client Client) StoreCACertificates(ctx context.Context, fields CertificateTextFields) (CertificateFacts, []string, error) {
	return changeAndRead[CertificateFacts](ctx, client, StoreCACertificates, fields)
}

// RemoveCertificate removes the domain's pair, and with WithRequest everything the store holds of
// the domain. It is refused while the domain's site file names the pair.
func (client Client) RemoveCertificate(ctx context.Context, fields RemoveCertificateFields) ([]string, error) {
	return client.change(ctx, RemoveCertificate, fields)
}

// ReadCertificate says what the store holds of a domain: its pair's facts and CA certificates and
// the text of a waiting request.
func (client Client) ReadCertificate(ctx context.Context, fields DomainFields) (SiteCertificate, error) {
	return read[SiteCertificate](ctx, client, ReadCertificate, fields)
}

// MaxRequestedNames is the most names one certificate from Let's Encrypt may have: its own bound.
const MaxRequestedNames = 100

// RequestCertificateFields are the fields of request_certificate: the names to ask Let's Encrypt
// for, the domain first, each of them a name the domain's site file answers on.
type RequestCertificateFields struct {
	Username string   `json:"username"`
	Domain   string   `json:"domain"`
	Names    []string `json:"names"`
}

// RequestCertificate has certbot ask Let's Encrypt for a certificate for the names, for a new key
// the root service makes, and stores the pair as the domain's own. Its output is the last lines
// of what certbot wrote. It answers CodeUnreachable when Let's Encrypt is not installed on the
// server and CodeTooMany when certbot was started too often in the last hour; then nothing was
// sent to Let's Encrypt.
func (client Client) RequestCertificate(ctx context.Context, fields RequestCertificateFields) (CertificateFacts, []string, error) {
	return changeAndRead[CertificateFacts](ctx, client.waitingForCertbot(), RequestCertificate, fields)
}

// The two pairs for the hostname, as request_server_certificate names them.
const (
	PairServer = "server"
	PairPanel  = "panel"
)

// RequestServerCertificateFields are the fields of request_server_certificate: the hostname, and
// which of the two pairs for it is asked for, PairServer or PairPanel.
type RequestServerCertificateFields struct {
	Hostname string `json:"hostname"`
	Pair     string `json:"pair"`
}

// RequestServerCertificate has certbot ask Let's Encrypt for a certificate for the hostname alone,
// for a new key the root service makes, stores the pair as the server's or the panel's, and hands
// it to the services that serve that pair. It answers CodeExists when that pair is not due:
// covering the hostname, from an authority and more than 30 days from its end. Its other codes are
// those of RequestCertificate; the hostname's starts of certbot are counted apart from the sites'.
func (client Client) RequestServerCertificate(ctx context.Context, fields RequestServerCertificateFields) (CertificateFacts, []string, error) {
	return changeAndRead[CertificateFacts](ctx, client.waitingForCertbot(), RequestServerCertificate, fields)
}

// waitingForCertbot is the client for an operation that starts certbot, which waits longer.
func (client Client) waitingForCertbot() Client {
	if client.answerWait == 0 {
		client.answerWait = CertbotAnswerWait
	}
	return client
}
