package main

import (
	"context"
	"crypto/x509"
	"database/sql"
	"fmt"
	"log"
	"net"
	"net/netip"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/checks"
	"serverpanel/internal/ips"
	"serverpanel/internal/mail"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
)

// newChecks returns the site checks. They find names with Go's own resolver and the server's
// /etc/resolv.conf, connect with a plain dialer to the addresses the package chose, trust the
// system's authorities, ping through a datagram ICMP socket, and mail an account at its own
// address through the mail server.
func newChecks(database *sql.DB, store *accounts.Store, domains *sites.Service, addresses *ips.Service, settingsStore *settings.Store, mailService *mail.Service) *checks.Service {
	authorities, err := x509.SystemCertPool()
	if err != nil {
		// Without the system's authorities no certificate is valid, which the checks then say.
		log.Printf("the site checks read no authorities: %v", err)
		authorities = x509.NewCertPool()
	}
	return checks.New(database, checks.Reach{
		OwnNames:    func() []string { return settingsStore.Current().Hostnames() },
		Sites:       checkSitesOf(store, domains, addresses),
		Resolver:    &net.Resolver{PreferGo: true},
		Dial:        (&net.Dialer{}).DialContext,
		Authorities: authorities,
		Ping:        ping,
		MayPing:     mayPing,
		SendMail:    checkMailOf(store, mailService),
		After:       time.After,
	}, time.Now)
}

// checkSitesOf hands the checks every name a finished site answers on, with the address the
// panel holds for it and whether it is served as suspended.
func checkSitesOf(store *accounts.Store, domains *sites.Service, addresses *ips.Service) func(ctx context.Context) (map[string]checks.Site, error) {
	return func(ctx context.Context) (map[string]checks.Site, error) {
		all, err := domains.All(ctx)
		if err != nil {
			return nil, err
		}
		byName := map[string]checks.Site{}
		for _, domain := range all {
			if domain.NotFinished {
				continue
			}
			site, err := checkSiteOf(ctx, store, addresses, domain)
			if err != nil {
				return nil, err
			}
			names, err := domains.NamesOf(ctx, domain)
			if err != nil {
				return nil, err
			}
			for _, name := range names {
				byName[name] = site
			}
		}
		return byName, nil
	}
}

func checkSiteOf(ctx context.Context, store *accounts.Store, addresses *ips.Service, domain sites.Domain) (checks.Site, error) {
	owner, isFound, err := store.Account(ctx, domain.Username)
	if err != nil {
		return checks.Site{}, err
	}
	if !isFound {
		return checks.Site{}, fmt.Errorf("the domain %s has no account %s", domain.Name, domain.Username)
	}
	creator, err := store.Creator(ctx, owner)
	if err != nil {
		return checks.Site{}, err
	}
	written, hasAddress, err := addresses.AddressOf(ctx, owner)
	if err != nil {
		return checks.Site{}, err
	}
	if !hasAddress {
		return checks.Site{}, fmt.Errorf("the account %s of the domain %s has no IP address", owner.Username, domain.Name)
	}
	address, err := netip.ParseAddr(written)
	if err != nil {
		return checks.Site{}, fmt.Errorf("the address of %s: %w", domain.Name, err)
	}
	return checks.Site{
		Domain: domain.Name, Username: domain.Username, Address: address,
		IsSuspended: domain.Suspended || accounts.KeptOut(owner, creator),
	}, nil
}

// checkMailOf mails an account at its own address; an account without one gets nothing.
func checkMailOf(store *accounts.Store, mailService *mail.Service) func(ctx context.Context, username, subject, text string) error {
	send := mailWhenServerSends(mailService)
	return func(ctx context.Context, username, subject, text string) error {
		account, isFound, err := store.Account(ctx, username)
		if err != nil || !isFound || account.Email == "" {
			return err
		}
		return send(ctx, account.Email, subject, text)
	}
}
