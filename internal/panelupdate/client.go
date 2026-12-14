package panelupdate

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// Every request to GitHub goes through one client: HTTPS only, no proxy, no compression, so that
// every size read is the real one, at most 3 redirects and each of them to https://, and a
// connection only to an address that may be dialled, checked on the address actually dialled.
// The integrity of a release rests on its signature, not on the host that served it.

const (
	maxRedirects = 3
	dialWait     = 10 * time.Second
)

var (
	errRedirectRefused = errors.New("a redirect was refused")
	errAddressRefused  = errors.New("the address is not public")
)

// NewClient makes the client for GitHub Releases. mayDial says whether an address may be
// connected to: a public one, or in a try-out build the stand-in (releasesource.MayDial).
func NewClient(mayDial func(netip.AddrPort) bool) *http.Client {
	dialer := &net.Dialer{
		Timeout: dialWait,
		ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
			dialled, err := netip.ParseAddrPort(address)
			if err != nil || !mayDial(netip.AddrPortFrom(dialled.Addr().Unmap(), dialled.Port())) {
				return errAddressRefused
			}
			return nil
		},
	}
	// Proxy stays unset: a proxy would make the connection in the panel's place, to an address
	// nobody checked.
	transport := &http.Transport{DialContext: dialer.DialContext, DisableCompression: true, TLSHandshakeTimeout: dialWait}
	return &http.Client{Transport: transport, CheckRedirect: checkRedirect}
}

// checkRedirect follows a redirect only to https:// and only the first three; GitHub answers a
// release's file with a redirect to its storage.
func checkRedirect(request *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects || request.URL.Scheme != "https" {
		return errRedirectRefused
	}
	return nil
}
