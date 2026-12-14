package checks

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"strconv"
	"syscall"
)

// Reason is why a run failed, as stored. No text a remote server sent is kept or shown: a
// failure is one of these with numbers of the panel's own.
type Reason string

const (
	// ReasonTimeout: no answer within First seconds.
	ReasonTimeout Reason = "timeout"
	// ReasonStatus: the status First instead of the expected Second.
	ReasonStatus      Reason = "status"
	ReasonText        Reason = "text"
	ReasonCertificate Reason = "certificate"
	ReasonName        Reason = "name"
	ReasonRefused     Reason = "refused"
	ReasonNotPublic   Reason = "not_public"
	// ReasonAnswer: a DNS record check got answers, none of them the one expected.
	ReasonAnswer Reason = "answer"
	// ReasonNoPing: the server no longer lets the panel ping.
	ReasonNoPing Reason = "no_ping"
	// ReasonConnection: the connection broke off for any other reason.
	ReasonConnection Reason = "connection"
)

// Failure is why a run failed; the zero Failure: it passed.
type Failure struct {
	Reason Reason
	First  int
	Second int
}

// Text is the failure in words; host is the check's host.
func (failure Failure) Text(host string) string {
	switch failure.Reason {
	case ReasonTimeout:
		return "No answer within " + strconv.Itoa(failure.First) + " seconds"
	case ReasonStatus:
		return "Status " + strconv.Itoa(failure.First) + " instead of " + strconv.Itoa(failure.Second)
	case ReasonText:
		return "The page does not hold the text"
	case ReasonCertificate:
		return "The certificate is not valid"
	case ReasonName:
		return "The name was not found"
	case ReasonRefused:
		return "The connection was refused"
	case ReasonNotPublic:
		return host + " points to an address that is not public"
	case ReasonAnswer:
		return "The answer is not the one expected"
	case ReasonNoPing:
		return pingRefusal
	}
	return "The connection broke off"
}

// pingRefusal is said where the server lets the panel open no socket for pings.
const pingRefusal = "This server does not let the panel ping."

// Result is what one run found: the milliseconds it took, or why it failed, and the end of the
// certificate an https run was given (zero for none).
type Result struct {
	Milliseconds    int64
	Failure         Failure
	CertificateEnds int64
}

// HasPassed says the run passed.
func (result Result) HasPassed() bool {
	return result.Failure.Reason == ""
}

// ErrNoPing is what Reach.Ping answers when the server lets the panel open no socket for pings.
var ErrNoPing = errors.New("the server lets the panel ping no address")

// The errors of a run that are the panel's own.
var (
	errNotPublic   = errors.New("the name points to no public address")
	errNameMissing = errors.New("the name was not found")
)

// failureOf sorts the error of a run into its fixed phrase. Its text, which can hold what a
// remote server sent, goes nowhere.
func failureOf(err error, seconds int) Failure {
	var dnsError *net.DNSError
	var unknownAuthority x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var hostname x509.HostnameError
	var verification *tls.CertificateVerificationError
	switch {
	case errors.Is(err, errNotPublic):
		return Failure{Reason: ReasonNotPublic}
	case errors.Is(err, ErrNoPing):
		return Failure{Reason: ReasonNoPing}
	case errors.Is(err, context.DeadlineExceeded), isTimeout(err):
		return Failure{Reason: ReasonTimeout, First: seconds}
	case errors.Is(err, errNameMissing), errors.As(err, &dnsError):
		return Failure{Reason: ReasonName}
	case errors.Is(err, syscall.ECONNREFUSED):
		return Failure{Reason: ReasonRefused}
	case errors.As(err, &unknownAuthority), errors.As(err, &invalid), errors.As(err, &hostname), errors.As(err, &verification):
		return Failure{Reason: ReasonCertificate}
	}
	return Failure{Reason: ReasonConnection}
}

func isTimeout(err error) bool {
	var timeout net.Error
	return errors.As(err, &timeout) && timeout.Timeout()
}
