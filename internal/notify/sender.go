package notify

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"serverpanel/internal/publicaddress"
)

const (
	// sendWait is the longest one notification takes, from the connection to the answer.
	sendWait = 10 * time.Second
	// maxAnswerBytes is how much of the receiver's answer is read. Only its status matters.
	maxAnswerBytes = 4 << 10
)

// Sender sends a notification as one POST: the line as the body and the title in a Title
// header, which is what ntfy takes as a message with a title.
type Sender struct {
	client *http.Client
}

// NewSender sends over the transport given: PublicTransport for the panel. It waits at most ten
// seconds and follows no redirect, so the answer of the address itself is what counts.
func NewSender(transport http.RoundTripper) *Sender {
	return &Sender{client: &http.Client{
		Transport: transport,
		Timeout:   sendWait,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

// PublicTransport connects to public addresses only and uses no proxy.
func PublicTransport() http.RoundTripper {
	return newTransport(publicaddress.IsPublicAddress)
}

// ErrNotPublic is why a connection was refused: the name pointed to an address that is not public.
var ErrNotPublic = errors.New("the name points to an address that is not public")

// newTransport makes connections to the addresses mayDial lets through. The check runs on the
// address that is actually dialled, after the name was looked up, so a name that points
// somewhere else by the time of the connection is judged by where it points then.
func newTransport(mayDial func(netip.Addr) bool) *http.Transport {
	dialer := &net.Dialer{
		Timeout: sendWait,
		ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
			dialled, err := netip.ParseAddrPort(address)
			if err != nil {
				return fmt.Errorf("the webhook would connect to %q, which is no address: %w", address, err)
			}
			if !mayDial(dialled.Addr().Unmap()) {
				return fmt.Errorf("%w: %s", ErrNotPublic, dialled.Addr())
			}
			return nil
		},
	}
	// Proxy stays unset: a proxy would make the connection in the panel's place, to an address
	// nobody checked. Notifications are rare, so no connection is kept for the next one.
	return &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true}
}

// withoutAddress returns why a request failed without the address it went to, which the client
// puts in front of the reason. The reason goes to the log, and the address of a topic can be
// all that guards it.
func withoutAddress(err error) error {
	var withAddress *url.Error
	if errors.As(err, &withAddress) {
		return withAddress.Err
	}
	return err
}

// IsDelivered says whether a receiver's answer means it took the notification.
func IsDelivered(status int) bool {
	return status >= 200 && status <= 299
}

// heartbeatUserAgent is what the heartbeat's GET calls itself.
const heartbeatUserAgent = "ServerPanel-Heartbeat"

// get asks an address once and returns the status of the answer, for the heartbeat.
func (sender *Sender) get(ctx context.Context, address string) (status int, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, err
	}
	request.Header.Set("User-Agent", heartbeatUserAgent)
	answer, err := sender.client.Do(request)
	if err != nil {
		return 0, err
	}
	defer answer.Body.Close()
	io.Copy(io.Discard, io.LimitReader(answer.Body, maxAnswerBytes))
	return answer.StatusCode, nil
}

// send posts one notification and returns the status of the answer. Without an answer the error
// is ErrNotReached, with the reason for the log.
func (sender *Sender) send(ctx context.Context, address string, sent notification) (status int, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(sent.line))
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrNotReached, withoutAddress(err))
	}
	request.Header.Set("Content-Type", "text/plain; charset=utf-8")
	request.Header.Set("Title", sent.title)
	answer, err := sender.client.Do(request)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrNotReached, withoutAddress(err))
	}
	defer answer.Body.Close()
	// The status is the answer. A short body is read so that the receiver sees its answer taken;
	// whether that reading ends well changes nothing.
	io.Copy(io.Discard, io.LimitReader(answer.Body, maxAnswerBytes))
	return answer.StatusCode, nil
}
