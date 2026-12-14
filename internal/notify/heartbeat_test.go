package notify

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/publicaddress"
	"serverpanel/internal/settings"
)

const heartbeatAddress = "https://hc.example.net/ping/3f9a61c2"

// secretOfTheAddress is the part of the address that may be all that guards it.
const secretOfTheAddress = "3f9a61c2"

// dialledTo is a transport that sends every connection to one address.
func dialledTo(base *http.Transport, address string) *http.Transport {
	transport := base.Clone()
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	return transport
}

// failingDial is a transport whose every connection fails with err.
func failingDial(err error) *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = func(context.Context, string, string) (net.Conn, error) { return nil, err }
	return transport
}

// Rule: a call that gets no answer, or an answer that is not a success, keeps one of the fixed
// phrases and writes it to the server's log, never a byte of the address's path.
func TestAHeartbeatThatFailsKeepsAFixedPhrase(t *testing.T) {
	refusing, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refusedAddress := refusing.Addr().String()
	refusing.Close()
	untrusted := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	// The refused handshake is logged by the server's own goroutine; kept off the global log the test reads.
	untrusted.Config.ErrorLog = log.New(io.Discard, "", 0)
	untrusted.StartTLS()
	defer untrusted.Close()
	unavailable := newTestReceiver(t)
	unavailable.status = http.StatusServiceUnavailable
	pointsInward := newTransport(publicaddress.IsPublicAddress)
	dial := pointsInward.DialContext
	pointsInward.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return dial(ctx, network, unavailable.server.Listener.Addr().String())
	}
	tests := []struct {
		why       string
		transport http.RoundTripper
		want      string
	}{
		{"a name that does not exist", failingDial(&net.DNSError{Err: "no such host", Name: "hc.example.net", IsNotFound: true}), "the name was not found"},
		{"a port nobody listens on", dialledTo(http.DefaultTransport.(*http.Transport), refusedAddress), "the connection was refused"},
		{"a certificate of nobody known", dialledTo(http.DefaultTransport.(*http.Transport), untrusted.Listener.Addr().String()), "the certificate is not valid"},
		{"a name that points to 127.0.0.1", pointsInward, "points to an address that is not public"},
		{"a receiver that never answers", failingDial(context.DeadlineExceeded), "did not answer within 10 seconds"},
		{"a receiver that answers 503", unavailable.transport(), "answered 503"},
	}
	var logged bytes.Buffer
	writerOfTheLog := log.Writer()
	log.SetOutput(&logged)
	defer log.SetOutput(writerOfTheLog)
	for _, test := range tests {
		fixture := newFixture(t, test.transport)
		logged.Reset()

		fixture.service.callHeartbeat(context.Background(), heartbeatAddress)

		call := fixture.service.Heartbeat()
		if !call.HasCalled || call.Failure != test.want {
			t.Errorf("%s: the call kept %+v, want the phrase %q", test.why, call, test.want)
		}
		if line := logged.String(); !strings.Contains(line, test.want) || strings.Contains(line, secretOfTheAddress) {
			t.Errorf("%s: the log got %q, want the phrase and no part of the path", test.why, line)
		}
	}
}

// Rule: a call is one GET that says it is the heartbeat; the answer's status is kept.
func TestAHeartbeatIsOneGetThatSaysWhatItIs(t *testing.T) {
	var method, userAgent, path string
	receiver := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, userAgent, path = r.Method, r.UserAgent(), r.URL.Path
	}))
	defer receiver.Close()
	transport := receiver.Client().Transport.(*http.Transport)
	fixture := newFixture(t, dialledTo(transport, receiver.Listener.Addr().String()))
	fixture.service.callHeartbeat(context.Background(), "https://example.com/ping/"+secretOfTheAddress)

	if method != http.MethodGet || userAgent != "ServerPanel-Heartbeat" || path != "/ping/"+secretOfTheAddress {
		t.Errorf("the receiver got %s %s from %q", method, path, userAgent)
	}
	if call := fixture.service.Heartbeat(); call.Status != http.StatusOK || call.Failure != "" {
		t.Errorf("the call kept %+v, want 200", call)
	}
}

// Rule: the heartbeat's address follows the rule of a webhook's address or is empty, and "Every"
// is one of the three choices; what passes is stored.
func TestSaveHeartbeatChecksBothFields(t *testing.T) {
	fixture := newFixture(t, http.DefaultTransport)
	ctx := context.Background()
	tests := []struct {
		address, every string
		wantField      string
	}{
		{"http://hc.example.net/ping", "60", FieldHeartbeatAddress},
		{"https://panel.example.com/ping", "60", FieldHeartbeatAddress},
		{heartbeatAddress, "120", FieldHeartbeatEvery},
		{heartbeatAddress, "", FieldHeartbeatEvery},
	}
	for _, test := range tests {
		var refused *accounts.FieldError
		if err := fixture.service.SaveHeartbeat(ctx, test.address, test.every); !errors.As(err, &refused) || refused.Field != test.wantField {
			t.Errorf("%q every %q: %v, want a refusal of %s", test.address, test.every, err, test.wantField)
		}
	}
	if err := fixture.service.SaveHeartbeat(ctx, heartbeatAddress, "900"); err != nil {
		t.Fatal(err)
	}
	current := fixture.service.settings.Current()
	if current.Text(settings.HeartbeatAddress) != heartbeatAddress || current.Number(settings.HeartbeatEvery) != 900 {
		t.Errorf("stored %q every %d", current.Text(settings.HeartbeatAddress), current.Number(settings.HeartbeatEvery))
	}
	if err := fixture.service.SaveHeartbeat(ctx, "", "60"); err != nil || fixture.service.settings.Current().Text(settings.HeartbeatAddress) != "" {
		t.Errorf("an empty address: %v, stored %q", err, fixture.service.settings.Current().Text(settings.HeartbeatAddress))
	}
}
