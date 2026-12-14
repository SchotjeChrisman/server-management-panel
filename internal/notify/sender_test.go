package notify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"serverpanel/internal/publicaddress"
)

var testNotification = notification{title: "Test from the panel", line: "This is a test."}

// senderToAnyAddress is a sender with the address check swapped for one that lets the local
// listener of a test through.
func senderToAnyAddress() *Sender {
	return NewSender(newTransport(func(netip.Addr) bool { return true }))
}

func TestSendIsOnePostWithTitleAndLine(t *testing.T) {
	var got struct {
		method, contentType, title, body string
		headerCount                      int
	}
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got.method, got.contentType, got.title, got.body = r.Method, r.Header.Get("Content-Type"), r.Header.Get("Title"), string(body)
		got.headerCount = len(r.Header.Values("Title"))
		w.WriteHeader(http.StatusOK)
	}))
	defer receiver.Close()

	status, err := senderToAnyAddress().send(context.Background(), receiver.URL+"/server-panel", testNotification)
	if err != nil || status != http.StatusOK || !IsDelivered(status) {
		t.Fatalf("status %d, %v, want 200 delivered", status, err)
	}
	if got.method != http.MethodPost || got.contentType != "text/plain; charset=utf-8" || got.title != testNotification.title || got.headerCount != 1 || got.body != testNotification.line {
		t.Errorf("the receiver got %+v", got)
	}
}

func TestOnlyTwoHundredsCountAsDelivered(t *testing.T) {
	for status, want := range map[int]bool{199: false, 200: true, 204: true, 299: true, 300: false, 302: false, 403: false, 500: false} {
		if IsDelivered(status) != want {
			t.Errorf("IsDelivered(%d) = %v, want %v", status, !want, want)
		}
	}
}

func TestSendFollowsNoRedirect(t *testing.T) {
	var followed atomic.Bool
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			followed.Store(true)
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	}))
	defer receiver.Close()

	status, err := senderToAnyAddress().send(context.Background(), receiver.URL, testNotification)
	if err != nil || status != http.StatusTemporaryRedirect || IsDelivered(status) {
		t.Errorf("status %d, %v, want the 307 itself, which is not delivered", status, err)
	}
	if followed.Load() {
		t.Error("the sender followed the redirect")
	}
}

func TestSendGivesUpOnASlowReceiver(t *testing.T) {
	release := make(chan struct{})
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer receiver.Close()
	defer close(release)

	sender := senderToAnyAddress()
	if sender.client.Timeout != 10*time.Second {
		t.Errorf("the sender waits %v, want 10 seconds", sender.client.Timeout)
	}
	sender.client.Timeout = 50 * time.Millisecond
	started := time.Now()
	_, err := sender.send(context.Background(), receiver.URL+"/a-topic-nobody-may-read", testNotification)
	if !errors.Is(err, ErrNotReached) {
		t.Fatalf("a receiver that never answers: %v, want ErrNotReached", err)
	}
	if waited := time.Since(started); waited > 5*time.Second {
		t.Errorf("the sender waited %v", waited)
	}
	if strings.Contains(err.Error(), "a-topic-nobody-may-read") {
		t.Errorf("the reason for the log holds the address: %v", err)
	}
}

func TestSendReadsLittleOfALongAnswer(t *testing.T) {
	var written atomic.Int64
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		block := []byte(strings.Repeat("a", 1024))
		// The answer never ends by itself: it stops when the sender hangs up.
		for r.Context().Err() == nil {
			count, err := w.Write(block)
			written.Add(int64(count))
			if err != nil {
				return
			}
		}
	}))
	defer receiver.Close()

	sender := senderToAnyAddress()
	sender.client.Timeout = 30 * time.Second
	started := time.Now()
	status, err := sender.send(context.Background(), receiver.URL, testNotification)
	if err != nil || status != http.StatusOK {
		t.Fatalf("status %d, %v, want 200", status, err)
	}
	if waited := time.Since(started); waited > 10*time.Second {
		t.Errorf("the sender read the answer for %v, want it to stop after 4 KiB", waited)
	}
}

func TestPublicTransportRefusesAnAddressThatIsNotPublic(t *testing.T) {
	var reached atomic.Bool
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
	defer receiver.Close()

	_, err := NewSender(PublicTransport()).send(context.Background(), receiver.URL, testNotification)
	if !errors.Is(err, ErrNotReached) || !strings.Contains(err.Error(), ErrNotPublic.Error()) {
		t.Errorf("a receiver on 127.0.0.1: %v, want ErrNotReached because the address is not public", err)
	}
	if reached.Load() {
		t.Error("the sender connected to 127.0.0.1")
	}
}

func TestTransportJudgesTheAddressThatIsDialled(t *testing.T) {
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer receiver.Close()
	want := netip.MustParseAddrPort(receiver.Listener.Addr().String()).Addr()

	var judged []netip.Addr
	sender := NewSender(newTransport(func(address netip.Addr) bool {
		judged = append(judged, address)
		return true
	}))
	if _, err := sender.send(context.Background(), receiver.URL, testNotification); err != nil {
		t.Fatal(err)
	}
	if len(judged) != 1 || judged[0] != want {
		t.Errorf("the check saw %v, want the one address dialled, %v", judged, want)
	}
}

func TestTransportUsesNoProxy(t *testing.T) {
	if newTransport(publicaddress.IsPublicAddress).Proxy != nil {
		t.Error("the transport of the webhook has a proxy")
	}
}
