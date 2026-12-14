// Package dns holds the zones of the domains: their records and serials, the default records of
// a new zone, and the pairs of name servers, in SQLite, and the steps that have the root service
// write the zone files and reload the name server. It answers sites.Zones, so that every event of
// a domain changes its zone, and brings the name server in step when the panel starts.
//
// Where what is:
//
//	dns.go        the tables, the service and the part of the root service it needs
//	store.go      reading and writing the rows of a zone
//	defaults.go   the records of a new zone and the name servers it names
//	steps.go      what the root service is told, and the check of a zone before it is told
//	events.go     what each event of a domain does to its zone (sites.Zones)
//	records.go    the records the zone pages list, add and delete
//	nameservers.go  the pairs of name servers, which Name servers makes and deletes
//	servernames.go  whether a zone here answers for one of the server's own names without an address
//	summaries.go  the zones as DNS administration lists them
//	startup.go    bringing the name server in step when the panel starts
//
// Every job runs under the one lock of sites.
package dns

import (
	"context"
	"database/sql"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/ips"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
)

// Schema holds the tables of this package, for accounts.UpgradeSchemaTo. A zone, its records and
// a pair of name servers go with their domain's row. name_server_pairs keeps every number a pair
// was given, so that none is given twice. Every column is NOT NULL, because SQLite
// takes two NULLs as different in a unique key: the name of a record at the domain itself is the
// empty text and the priority of a record that is not MX is 0.
const Schema = `
CREATE TABLE dns_zones (
	domain TEXT PRIMARY KEY REFERENCES domains (name) ON DELETE CASCADE,
	serial INTEGER NOT NULL
) STRICT;
CREATE TABLE dns_records (
	number    INTEGER PRIMARY KEY AUTOINCREMENT,
	domain    TEXT NOT NULL REFERENCES dns_zones (domain) ON DELETE CASCADE,
	name      TEXT NOT NULL,
	type      TEXT NOT NULL,
	value     TEXT NOT NULL,
	priority  INTEGER NOT NULL,
	subdomain INTEGER NOT NULL,
	UNIQUE (domain, name, type, value, priority)
) STRICT;
CREATE TABLE name_server_pairs (
	number INTEGER PRIMARY KEY AUTOINCREMENT
) STRICT;
CREATE TABLE name_servers (
	address  TEXT PRIMARY KEY REFERENCES ips (address),
	pair     INTEGER NOT NULL REFERENCES name_server_pairs (number),
	domain   TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	position INTEGER NOT NULL CHECK (position IN (1, 2)),
	UNIQUE (domain, position)
) STRICT;
`

// RootService is the part of the root service the zones need. Its errors are those of
// rootapi.Client: a *rootapi.RefusedError when the root service answered that it will not do
// this, anything else when no answer came.
type RootService interface {
	WriteZones(ctx context.Context, fields rootapi.ZonesFields) ([]string, error)
	RemoveZones(ctx context.Context, fields rootapi.DomainFields) ([]string, error)
	ReloadNameServer(ctx context.Context) ([]string, error)
}

// Service keeps the zones. It reads the domains, their pointers and the lock from sites, the
// account's address from ips and NS1 and NS2 from settings.
type Service struct {
	database    *sql.DB
	accounts    *accounts.Store
	addresses   *ips.Service
	settings    *settings.Store
	sites       *sites.Service
	rootService RootService
	now         func() time.Time
	// followRecords is what CallToFollowRecords was given; nil: nothing.
	followRecords FollowRecords
}

// FollowRecords returns the steps that follow a change of a domain's records once the name server
// has loaded them, in the same job; none when nothing is to follow. It is called once the rows
// are written as changed. mailServersBefore are the targets of the domain's MX records before the
// change, each a full name without its period.
type FollowRecords func(ctx context.Context, domain sites.Domain, mailServersBefore []string) ([]sites.ZoneStep, error)

// CallToFollowRecords has the service ask a function at every change of a domain's records. The
// program hands it what has the mail follow the MX records; that package reads the zones, so the
// zones cannot call it by name. It is set once, before the service is used.
func (service *Service) CallToFollowRecords(follow FollowRecords) {
	service.followRecords = follow
}

// New works on a database that holds the tables of Schema beside those of sites and ips. now is
// the clock a serial is read from.
func New(database *sql.DB, accountStore *accounts.Store, addresses *ips.Service, settingsStore *settings.Store, domains *sites.Service, rootService RootService, now func() time.Time) *Service {
	return &Service{
		database: database, accounts: accountStore, addresses: addresses, settings: settingsStore,
		sites: domains, rootService: rootService, now: now,
	}
}
