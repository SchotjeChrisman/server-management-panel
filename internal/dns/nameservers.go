package dns

import (
	"context"
	"database/sql"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/dnsrules"
	"serverpanel/internal/ips"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds the pairs of name servers: ns1.<domain> on one address and ns2.<domain> on
// another. Name servers of Reseller level makes and deletes them on the account's addresses, and
// a new reseller's package has one made with its first domain (see giveDefaultZone). A pair
// sets two A records when it is made and touches no record when it is deleted.

// nameServerName is the name of the first or second name server of a pair for a domain.
func nameServerName(position int, domain string) string {
	return fmt.Sprintf("ns%d.%s", position, domain)
}

// pairOn is the pair of a domain on two addresses: ns1 on the lower, ns2 on the higher.
func pairOn(domain, first, second string) [2]nameServer {
	if addressNumber(second).Less(addressNumber(first)) {
		first, second = second, first
	}
	return [2]nameServer{{nameServerName(1, domain), first}, {nameServerName(2, domain), second}}
}

// addressNumber reads an address of the IP manager, which passed the address rule when it was added.
func addressNumber(address string) netip.Addr {
	parsed, _ := netip.ParseAddr(address)
	return parsed
}

// insertPair stores a pair of name servers for a domain under a number never given before.
func insertPair(ctx context.Context, transaction *sql.Tx, domain string, pair [2]nameServer) error {
	result, err := transaction.ExecContext(ctx, "INSERT INTO name_server_pairs DEFAULT VALUES")
	if err != nil {
		return fmt.Errorf("number the name servers of %s: %w", domain, err)
	}
	number, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("number the name servers of %s: %w", domain, err)
	}
	const statement = "INSERT INTO name_servers (address, pair, domain, position) VALUES (?, ?, ?, ?)"
	for position, server := range pair {
		if _, err := transaction.ExecContext(ctx, statement, server.address, number, domain, position+1); err != nil {
			return fmt.Errorf("store the name server %s: %w", server.name, err)
		}
	}
	return nil
}

func deletePairOf(ctx context.Context, transaction *sql.Tx, domain string) error {
	if _, err := transaction.ExecContext(ctx, "DELETE FROM name_servers WHERE domain = ?", domain); err != nil {
		return fmt.Errorf("delete the name servers of %s: %w", domain, err)
	}
	return nil
}

// NamesByAddress returns the name of the name server each address carries, such as
// ns1.example.com, by address. It is a function on the database so that the address list can
// ask it without knowing this package.
func NamesByAddress(ctx context.Context, database *sql.DB) (map[string]string, error) {
	rows, err := database.QueryContext(ctx, "SELECT address, domain, position FROM name_servers")
	if err != nil {
		return nil, fmt.Errorf("read the name servers: %w", err)
	}
	defer rows.Close()

	names := map[string]string{}
	for rows.Next() {
		var address, domain string
		var position int
		if err := rows.Scan(&address, &domain, &position); err != nil {
			return nil, fmt.Errorf("read a name server: %w", err)
		}
		names[address] = nameServerName(position, domain)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the name servers: %w", err)
	}
	return names, nil
}

// HasPair says whether a domain has a pair of name servers, which goes with it when it is deleted.
func (service *Service) HasPair(ctx context.Context, domain string) (bool, error) {
	var count int
	if err := service.database.QueryRowContext(ctx, "SELECT COUNT(*) FROM name_servers WHERE domain = ?", domain).Scan(&count); err != nil {
		return false, fmt.Errorf("read the name servers of %s: %w", domain, err)
	}
	return count > 0, nil
}

// PairDomains lists the domains an account with Reseller level can make name servers for: the
// finished domains of its own and of the users it created, by name.
func (service *Service) PairDomains(ctx context.Context, actor accounts.Account) ([]sites.Domain, error) {
	if !accounts.HasLevel(actor.Role, accounts.LevelReseller) {
		return nil, accounts.ErrNotAllowed
	}
	users, err := service.accounts.UsersOf(ctx, actor.Username)
	if err != nil {
		return nil, err
	}
	var domains []sites.Domain
	for _, owner := range append([]accounts.Account{actor}, users...) {
		own, err := service.sites.Of(ctx, owner.Username)
		if err != nil {
			return nil, err
		}
		domains = append(domains, slices.DeleteFunc(own, func(domain sites.Domain) bool { return domain.NotFinished })...)
	}
	slices.SortFunc(domains, func(a, b sites.Domain) int { return strings.Compare(a.Name, b.Name) })
	return domains, nil
}

// refused is a refusal of Name servers: it belongs to no field and is shown above the list.
func refused(format string, values ...any) error {
	return &accounts.FieldError{Message: fmt.Sprintf(format, values...)}
}

// CreatePair handles "Create nameservers for": a pair for the chosen domain on the two ticked
// addresses, as a job of its own. Every A record named ns1 or ns2 in the domain's zone is
// replaced by one with the pair's address, and the zones are sent and loaded; when the name
// server does not take them, the pair, the rows and the serial go back. One thing wrong refuses
// the request and changes nothing.
func (service *Service) CreatePair(ctx context.Context, actor accounts.Account, ticked []string, domainName string, watcher steps.Watcher) error {
	if !accounts.HasLevel(actor.Role, accounts.LevelReseller) {
		return accounts.ErrNotAllowed
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		picked, err := service.pickOwnAddresses(ctx, actor, ticked)
		if err != nil {
			return err
		}
		if len(picked) != len([2]nameServer{}) {
			return refused("Tick exactly two addresses: ns1 goes on the lower one and ns2 on the higher.")
		}
		for _, address := range picked {
			if address.NameServer != "" {
				return refused("%s carries the name server %s already.", address.Address, address.NameServer)
			}
		}
		domain, err := service.pairDomain(ctx, actor, domainName)
		if err != nil {
			return err
		}
		pair := pairOn(domain.Name, picked[0].Address, picked[1].Address)
		before, err := service.zoneOf(ctx, domain)
		if err != nil {
			return err
		}
		records, err := withPairRecords(slices.Clone(before.records), domain.Name, pair)
		if err != nil {
			return err
		}
		changed := before.changedRecords(records, service.now())
		if err := service.checkChanged(ctx, domain, changed); err != nil {
			return refused("%s", err.Error())
		}
		storePair := func(transaction *sql.Tx) error { return insertPair(ctx, transaction, domain.Name, pair) }
		if err := service.writeZoneWith(ctx, domain.Name, changed, storePair); err != nil {
			return err
		}
		change := service.sent(domain)
		change.PutBack = func(ctx context.Context) error {
			return service.writeZoneWith(ctx, domain.Name, before, func(transaction *sql.Tx) error { return deletePairOf(ctx, transaction, domain.Name) })
		}
		return sites.FollowZones(ctx, watcher, domain, change)
	})
}

// pairDomain returns the chosen domain when it is one of PairDomains and has no pair yet.
func (service *Service) pairDomain(ctx context.Context, actor accounts.Account, name string) (sites.Domain, error) {
	domains, err := service.PairDomains(ctx, actor)
	if err != nil {
		return sites.Domain{}, err
	}
	position := slices.IndexFunc(domains, func(domain sites.Domain) bool { return domain.Name == name })
	if position < 0 {
		return sites.Domain{}, refused("Choose a domain from the list.")
	}
	hasPair, err := service.HasPair(ctx, name)
	if err != nil {
		return sites.Domain{}, err
	}
	if hasPair {
		return sites.Domain{}, refused("%s has name servers already. Delete them first.", name)
	}
	return domains[position], nil
}

// withPairRecords returns the records of a zone with the A records of a pair: every A record
// named ns1 or ns2 goes, and one for each name server with its address comes at the end. A
// record of another type under one of the names refuses, because the A record cannot stand
// beside a CNAME and the name server would not be what the zone answers.
func withPairRecords(records []storedRecord, domain string, pair [2]nameServer) ([]storedRecord, error) {
	for _, server := range pair {
		name := strings.TrimSuffix(server.name, "."+domain)
		if slices.ContainsFunc(records, func(record storedRecord) bool { return record.Name == name && record.Type != dnsrules.A }) {
			return nil, refused("%s has other records. Delete them on DNS records first.", server.name)
		}
		records = slices.DeleteFunc(records, func(record storedRecord) bool { return record.Name == name })
	}
	for _, server := range pair {
		name := strings.TrimSuffix(server.name, "."+domain)
		records = append(records, storedRecord{Record: dnsrules.Record{Name: name, Type: dnsrules.A, Value: server.address}})
	}
	return records, nil
}

// DeletePairs handles "Delete nameservers": the pair of every ticked address goes as a whole,
// also when only one of its two addresses is ticked. No record is touched. It returns the
// domains whose pairs went, by name.
func (service *Service) DeletePairs(ctx context.Context, actor accounts.Account, ticked []string) ([]string, error) {
	if !accounts.HasLevel(actor.Role, accounts.LevelReseller) {
		return nil, accounts.ErrNotAllowed
	}
	var domains []string
	err := service.sites.RunAlone(ctx, func(ctx context.Context) error {
		picked, err := service.pickOwnAddresses(ctx, actor, ticked)
		if err != nil {
			return err
		}
		for _, address := range picked {
			if address.NameServer == "" {
				return refused("%s carries no name server.", address.Address)
			}
			// The name is ns1. or ns2. before the domain.
			_, domain, _ := strings.Cut(address.NameServer, ".")
			domains = append(domains, domain)
		}
		domains = slices.Compact(slices.Sorted(slices.Values(domains)))
		return service.deletePairs(ctx, domains)
	})
	return domains, err
}

func (service *Service) deletePairs(ctx context.Context, domains []string) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("delete name servers: %w", err)
	}
	// Does nothing once the transaction is committed.
	defer transaction.Rollback()
	for _, domain := range domains {
		if err := deletePairOf(ctx, transaction, domain); err != nil {
			return err
		}
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("delete name servers: %w", err)
	}
	return nil
}

// pickOwnAddresses returns the ticked addresses, each once, out of those Name servers lists to
// the actor, which are those of IP assignment. An address that is not listed is answered like
// one that does not exist; a listed one that is not the actor's own, the server's address of an
// account that is not an admin, refuses.
func (service *Service) pickOwnAddresses(ctx context.Context, actor accounts.Account, ticked []string) ([]ips.Address, error) {
	listed, err := service.addresses.Of(ctx, actor)
	if err != nil {
		return nil, err
	}
	var picked []ips.Address
	for _, address := range slices.Compact(slices.Sorted(slices.Values(ticked))) {
		position := slices.IndexFunc(listed, func(row ips.Address) bool { return row.Address == address })
		if position < 0 {
			return nil, accounts.ErrNotAllowed
		}
		if !isOwnAddress(actor, listed[position]) {
			return nil, refused("%s is the server's address and not one of yours.", address)
		}
		picked = append(picked, listed[position])
	}
	return picked, nil
}

// isOwnAddress says whether an address is the actor's to carry its name servers: one assigned to
// it, whatever its status and whoever's sites use it, and for an admin the server's address.
func isOwnAddress(actor accounts.Account, address ips.Address) bool {
	isAdminsServerAddress := actor.Role == accounts.RoleAdmin && address.Status == ips.Server
	return isAdminsServerAddress || address.Reseller == actor.Username
}

// NameServersOf returns the targets of the NS records of a domain's zone, without their period,
// in the order they were added.
func (service *Service) NameServersOf(ctx context.Context, domain string) ([]string, error) {
	records, err := service.readRecords(ctx, domain)
	if err != nil {
		return nil, err
	}
	var targets []string
	for _, record := range records {
		if record.Type == dnsrules.NS {
			targets = append(targets, record.Value)
		}
	}
	return targets, nil
}
