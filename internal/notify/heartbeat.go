package notify

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log"
	"net"
	"strconv"
	"sync"
	"syscall"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/settings"
)

// The form fields of the heartbeat, as accounts.FieldError.Field carries them.
const (
	FieldHeartbeatAddress = "heartbeat_address"
	FieldHeartbeatEvery   = "heartbeat_every"
)

// HeartbeatCall is how the last call of the heartbeat went: when, and the status of the answer or
// why none came, as one of fixed phrases. It is kept in memory only.
type HeartbeatCall struct {
	HasCalled bool
	Moment    time.Time
	Status    int
	// Failure is empty when an answer came.
	Failure string
}

type heartbeatState struct {
	lock sync.Mutex
	last HeartbeatCall
}

// Heartbeat returns how the last call of the heartbeat went.
func (service *Service) Heartbeat() HeartbeatCall {
	service.heartbeat.lock.Lock()
	defer service.heartbeat.lock.Unlock()
	return service.heartbeat.last
}

// SaveHeartbeat checks and stores the heartbeat's address and its "Every". An empty address stops
// the calls; anything else follows the rule of a webhook's address. A refused field comes back as
// a *accounts.FieldError.
func (service *Service) SaveHeartbeat(ctx context.Context, address, everyText string) error {
	if address != "" {
		if err := CheckWebhookAddress(address, service.settings.Current().Hostnames()); err != nil {
			return &accounts.FieldError{Field: FieldHeartbeatAddress, Message: err.Error()}
		}
	}
	every, err := monitorrules.ParseHeartbeatEverySeconds(everyText)
	if err != nil {
		return &accounts.FieldError{Field: FieldHeartbeatEvery, Message: err.Error()}
	}
	return service.settings.SetHeartbeat(ctx, address, every)
}

// RunHeartbeat calls the heartbeat's address at its pace while one is stored, until ctx ends. The
// program starts it once, as a goroutine; a change of the settings counts from the next wait.
func (service *Service) RunHeartbeat(ctx context.Context) {
	for {
		current := service.settings.Current()
		if address := current.Text(settings.HeartbeatAddress); address != "" {
			service.callHeartbeat(ctx, address)
		}
		every := time.Duration(current.Number(settings.HeartbeatEvery)) * time.Second
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// callHeartbeat calls the address once and keeps how it went. The server's log gets the fixed
// phrase of a failure and never the address: the address can be all that guards it.
func (service *Service) callHeartbeat(ctx context.Context, address string) {
	call := HeartbeatCall{HasCalled: true, Moment: service.now()}
	status, err := service.sender.get(ctx, address)
	switch {
	case err != nil:
		call.Failure = HeartbeatFailureOf(err)
	case !IsDelivered(status):
		call.Status = status
		call.Failure = "answered " + strconv.Itoa(status)
	default:
		call.Status = status
	}
	if call.Failure != "" {
		log.Printf("the heartbeat did not get through: %s", call.Failure)
	}
	service.heartbeat.lock.Lock()
	service.heartbeat.last = call
	service.heartbeat.lock.Unlock()
}

// HeartbeatFailureOf is why a call got no answer, as one of fixed phrases: the error Go returns
// for a request holds the whole address, so its text is never kept or shown.
func HeartbeatFailureOf(err error) string {
	var dnsError *net.DNSError
	var verification *tls.CertificateVerificationError
	var unknownAuthority x509.UnknownAuthorityError
	var wrongHost x509.HostnameError
	var invalid x509.CertificateInvalidError
	var networkError net.Error
	switch {
	case errors.Is(err, ErrNotPublic):
		return "points to an address that is not public"
	case errors.As(err, &dnsError):
		return "the name was not found"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "the connection was refused"
	case errors.As(err, &verification), errors.As(err, &unknownAuthority), errors.As(err, &wrongHost), errors.As(err, &invalid):
		return "the certificate is not valid"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &networkError) && networkError.Timeout():
		return "did not answer within " + strconv.Itoa(int(sendWait/time.Second)) + " seconds"
	}
	return "could not be reached"
}
