// Package ips holds the IP manager: the server's addresses, the account with Reseller level each
// is assigned to, and the one address every reseller and user has. The panel never changes the
// network: an address is listed here after the server carries it.
//
// Where what is:
//
//	ips.go             the tables, an address and its status, the service
//	store.go           reading and writing the two tables
//	rules.go           what each button of the two pages asks of one address
//	manager.go         the IP manager of Admin level: add, assign, take back, delete
//	assignment.go      IP assignment of Reseller level: share and free
//	accountaddress.go  the address of an account: the choices of the create forms, giving, letting go
//	defaultsites.go    the default sites, written again when the list changes, as a job a watcher follows
package ips

import (
	"context"
	"database/sql"
	"net"
	"net/netip"
	"slices"
	"sync"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

// Schema holds the tables of this package, for accounts.UpgradeSchemaTo.
//
// An address that no account with Reseller level has is the server's or free. account_ips has the
// one address of a reseller or a user; an admin has no row, its sites answer on the server's
// address. Neither table goes with an account by itself: Release lets go of what an account has
// before its row is removed.
const Schema = `
CREATE TABLE ips (
	address  TEXT PRIMARY KEY,
	netmask  TEXT NOT NULL,
	status   TEXT NOT NULL CHECK (status IN ('server', 'free', 'shared', 'owned')),
	reseller TEXT REFERENCES accounts (username),
	CHECK (reseller IS NOT NULL OR status IN ('server', 'free')),
	CHECK (reseller IS NULL OR status != 'server')
) STRICT;
CREATE UNIQUE INDEX ips_one_server_address ON ips (status) WHERE status = 'server';
CREATE INDEX ips_by_reseller ON ips (reseller);

CREATE TABLE account_ips (
	username TEXT PRIMARY KEY REFERENCES accounts (username),
	address  TEXT NOT NULL REFERENCES ips (address)
) STRICT;
CREATE INDEX account_ips_by_address ON account_ips (address);
`

// Status says who may use an address.
type Status string

const (
	// Server is the first address that was added. The sites of the admins answer on it, and
	// those of the accounts that share it.
	Server Status = "server"
	// Free is an address nobody uses yet, whether or not a reseller has it.
	Free Status = "free"
	// Shared is an address of a reseller that any number of its accounts use.
	Shared Status = "shared"
	// Owned is an address of a reseller that one of its users has for itself.
	Owned Status = "owned"
)

// Address is one address of the IP manager.
type Address struct {
	Address string
	Netmask string
	Status  Status
	// Reseller is the account with Reseller level, a reseller or an admin, the address is
	// assigned to; empty: none.
	Reseller string
	// Accounts are the resellers and users whose address it is, by name.
	Accounts []string
	// NameServer is the name of the name server the address carries, such as
	// ns1.example.com; empty: none.
	NameServer string
}

// Compare orders addresses by their number, so that 203.0.113.9 stands before 203.0.113.10.
func (address Address) Compare(other Address) int {
	return number(address.Address).Compare(number(other.Address))
}

// number reads an address of the list. Every one passed the address rule when it was added.
func number(address string) netip.Addr {
	parsed, _ := netip.ParseAddr(address)
	return parsed
}

// MaxAddresses is how many addresses the list takes: what one request to the root service holds.
const MaxAddresses = 256

// Names of form fields, as accounts.FieldError.Field carries them.
const (
	FieldAddress  = "address"
	FieldNetmask  = "netmask"
	FieldReseller = "reseller"
	// FieldDomainIP is "Domain IP" of the Create reseller form and FieldIP "IP" of Create account.
	FieldDomainIP = "domain_ip"
	FieldIP       = "ip"
)

// WebServer is the part of the root service the address list needs. Its errors are those of
// rootapi.Client, and so is the output beside them.
type WebServer interface {
	WriteDefaultSites(ctx context.Context, fields rootapi.DefaultSitesFields) ([]string, error)
	ReloadWebServer(ctx context.Context) ([]string, error)
}

// Service is what the pages and the create forms call. It answers with one of three kinds of
// error, as the account service does: an *accounts.FieldError to show on the page,
// accounts.ErrNotAllowed (also for an address that is not on the actor's page), or anything else,
// which is a failure of the panel or of the root service.
type Service struct {
	database  *sql.DB
	accounts  *accounts.Store
	webServer WebServer
	// interfaceAddresses is net.InterfaceAddrs: what the server's network interfaces carry.
	interfaceAddresses func() ([]net.Addr, error)
	// hasDomains says whether any domain exists, an admin's included.
	hasDomains func(ctx context.Context) (bool, error)
	// nameServers returns the name of the name server each address carries, by address.
	nameServers func(ctx context.Context) (map[string]string, error)

	// changes is held by every method that changes something, so two requests cannot race each other.
	changes sync.Mutex
	// newAccount is held by a create form from the check of its address until the new account
	// has it (HoldForNewAccount), and, before changes, by every change that takes an address away
	// or changes how it may be used. The two methods that give a new account its addresses run
	// while the form holds it, and Release may run inside a create that failed, so none of them
	// takes it.
	newAccount sync.Mutex
}

// HoldForNewAccount keeps every change that takes an address away or changes how it may be used
// out until release is called. A create form holds it from the check of its address until the
// new account has it, so the address it checked is still there to give.
func (service *Service) HoldForNewAccount() (release func()) {
	service.newAccount.Lock()
	return service.newAccount.Unlock
}

// lockForChange is taken by a change that takes an address away or changes how it may be used:
// it waits for a create form that holds its address, then for any other change.
func (service *Service) lockForChange() (unlock func()) {
	service.newAccount.Lock()
	service.changes.Lock()
	return func() {
		service.changes.Unlock()
		service.newAccount.Unlock()
	}
}

// New works on a database that holds the tables of Schema. nameServers returns the name of the
// name server each address carries, which the DNS keeps.
func New(database *sql.DB, accountStore *accounts.Store, webServer WebServer, interfaceAddresses func() ([]net.Addr, error), hasDomains func(ctx context.Context) (bool, error), nameServers func(ctx context.Context) (map[string]string, error)) *Service {
	return &Service{
		database: database, accounts: accountStore, webServer: webServer,
		interfaceAddresses: interfaceAddresses, hasDomains: hasDomains, nameServers: nameServers,
	}
}

// listedWithNames returns every address of the list as listed does, each with the name server
// it carries.
func (service *Service) listedWithNames(ctx context.Context) ([]Address, error) {
	all, err := listed(ctx, service.database)
	if err != nil {
		return nil, err
	}
	names, err := service.nameServers(ctx)
	if err != nil {
		return nil, err
	}
	for position := range all {
		all[position].NameServer = names[all[position].Address]
	}
	return all, nil
}

// Addresses returns every address of the list, lowest first: what the default sites are written for.
func (service *Service) Addresses(ctx context.Context) ([]string, error) {
	listed, err := listed(ctx, service.database)
	if err != nil {
		return nil, err
	}
	addresses := make([]string, len(listed))
	for position, address := range listed {
		addresses[position] = address.Address
	}
	return addresses, nil
}

// ServerAddress returns the address of the list that is the server's own; isListed is false
// while the list has none.
func (service *Service) ServerAddress(ctx context.Context) (address string, isListed bool, err error) {
	listed, err := listed(ctx, service.database)
	if err != nil {
		return "", false, err
	}
	position := slices.IndexFunc(listed, func(address Address) bool { return address.Status == Server })
	if position < 0 {
		return "", false, nil
	}
	return listed[position].Address, true, nil
}
