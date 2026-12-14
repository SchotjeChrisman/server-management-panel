package checks

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/publicaddress"
)

// What a Web page check sends and reads.
const (
	userAgent      = "ServerPanel-Check"
	maxHeaderBytes = 65536
	maxPageBytes   = 1048576
)

// sitePorts are the ports a site of this server is asked on, by scheme, and no other.
var sitePorts = map[string]uint16{"http": 80, "https": 443}

type dialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// ask runs a check once under the reach rule, for at most its seconds. A Web page check of a
// name a site of this server answers on is asked at the address the panel holds for the site;
// every other connection goes only to a public address, tested on the address dialled.
func (service *Service) ask(ctx context.Context, check Check, sites map[string]Site) Result {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(check.Seconds)*time.Second)
	defer cancel()
	started := service.now()
	var result Result
	var err error
	switch check.Kind {
	case monitorrules.KindWeb:
		result, err = service.askWebPage(ctx, check, sites)
	case monitorrules.KindPort:
		err = service.askPort(ctx, check)
	case monitorrules.KindPing:
		err = service.askPing(ctx, check)
	case monitorrules.KindDNS:
		result.Failure, err = service.askRecord(ctx, check)
	}
	if err != nil {
		return Result{Failure: failureOf(err, check.Seconds)}
	}
	result.Milliseconds = service.now().Sub(started).Milliseconds()
	return result
}

// askWebPage asks for the page once: no cookie, no header but its User-Agent, no redirect
// followed, no proxy, at most maxHeaderBytes of headers and maxPageBytes of the page read, the
// certificate checked against the authorities and the host. A wrong status or a missing text
// is the result's failure; the error is one of the connection.
func (service *Service) askWebPage(ctx context.Context, check Check, sites map[string]Site) (Result, error) {
	dial, failure := service.webPageDial(check, sites)
	if failure.Reason != "" {
		return Result{Failure: failure}, nil
	}
	// Keep-alives stay on so that no Connection header goes along; the transport lives for this
	// one request, and its connection is closed after it.
	transport := &http.Transport{
		DialContext:            dial,
		TLSClientConfig:        &tls.Config{RootCAs: service.reach.Authorities},
		MaxResponseHeaderBytes: maxHeaderBytes,
		DisableCompression:     true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, check.Address.String(), nil)
	if err != nil {
		return Result{}, err
	}
	request.Header.Set("User-Agent", userAgent)
	answer, err := client.Do(request)
	if err != nil {
		return Result{}, err
	}
	defer answer.Body.Close()
	page, err := io.ReadAll(io.LimitReader(answer.Body, maxPageBytes))
	if err != nil {
		return Result{}, err
	}
	var result Result
	if answer.TLS != nil && len(answer.TLS.PeerCertificates) > 0 {
		result.CertificateEnds = answer.TLS.PeerCertificates[0].NotAfter.Unix()
	}
	switch {
	case answer.StatusCode != check.ExpectedStatus:
		result.Failure = Failure{Reason: ReasonStatus, First: answer.StatusCode, Second: check.ExpectedStatus}
	case !bytes.Contains(page, []byte(check.PageText)):
		result.Failure = Failure{Reason: ReasonText}
	}
	return result, nil
}

// webPageDial is how a Web page check connects. A user's check asks its own site and nothing
// else; a name that is no longer one of its site's reads as not found. The address must read the
// same to net/url, so the request goes to the host and port this package took apart.
func (service *Service) webPageDial(check Check, sites map[string]Site) (dialFunc, Failure) {
	site, isSite := sites[check.Address.Host]
	switch {
	case check.Owner.IsUser() && (!isSite || site.Domain != check.Owner.Domain):
		return nil, Failure{Reason: ReasonName}
	case !check.Address.IsReadAlikeByURLParser(), isSite && check.Address.Port != 0:
		return nil, Failure{Reason: ReasonConnection}
	case isSite:
		return service.siteDial(netip.AddrPortFrom(site.Address, sitePorts[check.Address.Scheme])), Failure{}
	}
	return service.dialPublic, Failure{}
}

// siteDial connects to the address of a site, whatever the request names: it is never looked up.
func (service *Service) siteDial(site netip.AddrPort) dialFunc {
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		return service.reach.Dial(ctx, network, site.String())
	}
}

// dialPublic looks the host up and connects to the first of its addresses that answers among
// those that are public; the others are never dialled.
func (service *Service) dialPublic(ctx context.Context, network, hostAndPort string) (net.Conn, error) {
	host, portText, err := net.SplitHostPort(hostAndPort)
	if err != nil {
		return nil, err
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil {
		return nil, err
	}
	addresses, err := service.lookUp(ctx, host)
	if err != nil {
		return nil, err
	}
	failure := errNotPublic
	for _, address := range addresses {
		if !publicaddress.IsPublicAddress(address) {
			continue
		}
		connection, err := service.reach.Dial(ctx, network, netip.AddrPortFrom(address, uint16(port)).String())
		if err == nil {
			return connection, nil
		}
		failure = err
	}
	return nil, failure
}

// lookUp returns a host's addresses, each without an IPv4 address mapped into IPv6.
func (service *Service) lookUp(ctx context.Context, host string) ([]netip.Addr, error) {
	addresses, err := service.reach.Resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(addresses) == 0 {
		return nil, errNameMissing
	}
	for index := range addresses {
		addresses[index] = addresses[index].Unmap()
	}
	return addresses, nil
}

// askPort makes one TCP connection and closes it at once.
func (service *Service) askPort(ctx context.Context, check Check) error {
	connection, err := service.dialPublic(ctx, "tcp", net.JoinHostPort(check.Address.Host, strconv.Itoa(check.Address.Port)))
	if err != nil {
		return err
	}
	return connection.Close()
}

// askPing looks the host up once and pings its first IPv4 address when that is public.
func (service *Service) askPing(ctx context.Context, check Check) error {
	addresses, err := service.lookUp(ctx, check.Address.Host)
	if err != nil {
		return err
	}
	first := slices.IndexFunc(addresses, netip.Addr.Is4)
	if first < 0 {
		return errNameMissing
	}
	if !publicaddress.IsPublicAddress(addresses[first]) {
		return errNotPublic
	}
	return service.reach.Ping(ctx, addresses[first])
}

// askRecord asks the server's own resolvers for a record and compares the answers with the one
// expected; it connects to no answer.
func (service *Service) askRecord(ctx context.Context, check Check) (Failure, error) {
	answers, err := service.answersOf(ctx, check.RecordType, check.Address.Host)
	if err != nil {
		return Failure{}, err
	}
	switch {
	case len(answers) == 0:
		return Failure{Reason: ReasonName}, nil
	case check.ExpectedAnswer != "" && !slices.Contains(answers, check.ExpectedAnswer):
		return Failure{Reason: ReasonAnswer}, nil
	}
	return Failure{}, nil
}

// answersOf are a record's answers as text: an address as netip writes it, a name without its
// last dot, an MX as its name, a TXT record as its strings joined.
func (service *Service) answersOf(ctx context.Context, recordType, name string) ([]string, error) {
	resolver := service.reach.Resolver
	switch recordType {
	case "A", "AAAA":
		network := map[string]string{"A": "ip4", "AAAA": "ip6"}[recordType]
		addresses, err := resolver.LookupNetIP(ctx, network, name)
		return textsOf(addresses, func(address netip.Addr) string { return address.Unmap().String() }), err
	case "CNAME":
		canonical, err := resolver.LookupCNAME(ctx, name)
		if err != nil {
			return nil, err
		}
		return []string{withoutLastDot(canonical)}, nil
	case "MX":
		exchanges, err := resolver.LookupMX(ctx, name)
		return textsOf(exchanges, func(exchange *net.MX) string { return withoutLastDot(exchange.Host) }), err
	case "NS":
		servers, err := resolver.LookupNS(ctx, name)
		return textsOf(servers, func(server *net.NS) string { return withoutLastDot(server.Host) }), err
	}
	return resolver.LookupTXT(ctx, name)
}

func textsOf[Answer any](answers []Answer, text func(Answer) string) []string {
	texts := make([]string, len(answers))
	for index, answer := range answers {
		texts[index] = text(answer)
	}
	return texts
}

func withoutLastDot(name string) string {
	return strings.TrimSuffix(name, ".")
}
