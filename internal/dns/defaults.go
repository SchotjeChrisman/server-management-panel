package dns

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/dnsrules"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
)

// nameServer is a name server a new zone names, with the address its A record gets when the
// name lies under the zone's domain.
type nameServer struct {
	name    string
	address string
}

// spfText says that only the domain's own address and its mail server send its mail.
const spfText = "v=spf1 a mx -all"

// defaultRecords are the records of a new zone, in their order: the eight every zone starts with,
// and an A record for each name server that lies under the domain and has none of the eight.
func defaultRecords(domain, address string, nameServers [2]nameServer) []dnsrules.Record {
	records := []dnsrules.Record{
		{Type: dnsrules.A, Value: address},
		{Name: "www", Type: dnsrules.CNAME, Value: domain},
		{Name: "ftp", Type: dnsrules.A, Value: address},
		// The MX record below names it, and a mail server without an address receives nothing.
		{Name: "mail", Type: dnsrules.A, Value: address},
		{Type: dnsrules.NS, Value: nameServers[0].name},
		{Type: dnsrules.NS, Value: nameServers[1].name},
		{Type: dnsrules.MX, Value: "mail." + domain, Priority: 10},
		{Type: dnsrules.TXT, Value: spfText},
	}
	startingRecords := len(records)
	for _, server := range nameServers {
		name, isUnderDomain := strings.CutSuffix(server.name, "."+domain)
		hasRecord := slices.ContainsFunc(records[:startingRecords], func(record dnsrules.Record) bool { return record.Name == name })
		if isUnderDomain && !hasRecord {
			records = append(records, dnsrules.Record{Name: name, Type: dnsrules.A, Value: server.address})
		}
	}
	return records
}

// giveDefaultZone writes the zone of a domain that has none, with the default records and the
// time of now as its serial. With two pairAddresses the domain gets a pair of name servers on
// them in the same transaction, and its zone names that pair; nil: none.
func (service *Service) giveDefaultZone(ctx context.Context, domain sites.Domain, pairAddresses []string) (zoneRows, error) {
	owner, address, err := service.ownerWithAddress(ctx, domain)
	if err != nil {
		return zoneRows{}, err
	}
	var storePair func(transaction *sql.Tx) error
	var nameServers [2]nameServer
	switch len(pairAddresses) {
	case 0:
		nameServers, err = service.nameServersOfNewZone(ctx, owner, domain.Name, address)
		if err != nil {
			return zoneRows{}, err
		}
	case len(nameServers):
		nameServers = pairOn(domain.Name, pairAddresses[0], pairAddresses[1])
		storePair = func(transaction *sql.Tx) error { return insertPair(ctx, transaction, domain.Name, nameServers) }
	default:
		return zoneRows{}, fmt.Errorf("a pair of name servers for %s takes two addresses, not %d", domain.Name, len(pairAddresses))
	}
	rows := zoneRows{serial: service.now().Unix()}
	for _, record := range defaultRecords(domain.Name, address, nameServers) {
		rows.records = append(rows.records, storedRecord{Record: record})
	}
	if err := service.writeZoneWith(ctx, domain.Name, rows, storePair); err != nil {
		return zoneRows{}, err
	}
	// Read back, so that the records carry their numbers.
	rows.records, err = service.readRecords(ctx, domain.Name)
	return rows, err
}

// ownerWithAddress returns the account that has the domain, and its address.
func (service *Service) ownerWithAddress(ctx context.Context, domain sites.Domain) (owner accounts.Account, address string, err error) {
	owner, found, err := service.accounts.Account(ctx, domain.Username)
	if err != nil {
		return accounts.Account{}, "", err
	}
	if !found {
		return accounts.Account{}, "", fmt.Errorf("the domain %s has no account %s", domain.Name, domain.Username)
	}
	address, hasAddress, err := service.addresses.AddressOf(ctx, owner)
	if err != nil {
		return accounts.Account{}, "", err
	}
	if !hasAddress {
		return accounts.Account{}, "", fmt.Errorf("the account %s of the domain %s has no IP address", owner.Username, domain.Name)
	}
	return owner, address, nil
}

// zoneOf returns the rows of a domain's zone. A domain that has none, made before the panel kept
// zones, gets the default zone first.
func (service *Service) zoneOf(ctx context.Context, domain sites.Domain) (zoneRows, error) {
	rows, hasZone, err := service.readZone(ctx, domain.Name)
	if err != nil || hasZone {
		return rows, err
	}
	return service.giveDefaultZone(ctx, domain, nil)
}

// nameServersOfNewZone are the two name servers a new zone of this owner names, the first that
// applies: the own pair of the account above the domain, NS1 and NS2 of Administrator settings,
// or ns1 and ns2 under the domain itself. address is the owner's, for names that are not a pair's.
func (service *Service) nameServersOfNewZone(ctx context.Context, owner accounts.Account, domain, address string) ([2]nameServer, error) {
	pair, hasPair, err := service.firstPairOf(ctx, accountAbove(owner))
	if err != nil || hasPair {
		return pair, err
	}
	if names, isSet := service.settingsNameServers(); isSet {
		return [2]nameServer{{names[0], address}, {names[1], address}}, nil
	}
	return [2]nameServer{{"ns1." + domain, address}, {"ns2." + domain, address}}, nil
}

// settingsNameServers returns NS1 and NS2 of Administrator settings; isSet is false unless both
// are given and differ.
func (service *Service) settingsNameServers() (names [2]string, isSet bool) {
	current := service.settings.Current()
	first, second := current.Text(settings.NameServer1), current.Text(settings.NameServer2)
	return [2]string{first, second}, first != "" && second != "" && first != second
}

// NameServersOfUsers returns the two names every new zone of the users of a reseller names: the
// reseller's own pair, else NS1 and NS2 of Administrator settings. isFixed is false when neither
// is there, and each zone names ns1 and ns2 under its own domain.
func (service *Service) NameServersOfUsers(ctx context.Context, reseller accounts.Account) (names [2]string, isFixed bool, err error) {
	pair, hasPair, err := service.firstPairOf(ctx, reseller.Username)
	if err != nil {
		return names, false, err
	}
	if hasPair {
		return [2]string{pair[0].name, pair[1].name}, true, nil
	}
	names, isFixed = service.settingsNameServers()
	return names, isFixed, nil
}

// accountAbove is the username whose own name servers a domain's zone names: the owner's own
// when it is an admin or a reseller, otherwise that of the account that created it.
func accountAbove(owner accounts.Account) string {
	if owner.Role == accounts.RoleUser {
		return owner.Creator
	}
	return owner.Username
}

// firstPairOf returns the pair of name servers made first for one of the account's own domains.
func (service *Service) firstPairOf(ctx context.Context, username string) (pair [2]nameServer, hasPair bool, err error) {
	const query = `SELECT name_servers.domain, name_servers.position, name_servers.address FROM name_servers
		WHERE pair = (SELECT MIN(pair) FROM name_servers JOIN domains ON domains.name = name_servers.domain WHERE domains.username = ?)`
	rows, err := service.database.QueryContext(ctx, query, username)
	if err != nil {
		return pair, false, fmt.Errorf("read the name servers of %s: %w", username, err)
	}
	defer rows.Close()

	found := 0
	for rows.Next() {
		var domain, address string
		var position int
		if err := rows.Scan(&domain, &position, &address); err != nil {
			return pair, false, fmt.Errorf("read a name server of %s: %w", username, err)
		}
		pair[position-1] = nameServer{name: nameServerName(position, domain), address: address}
		found++
	}
	if err := rows.Err(); err != nil {
		return pair, false, fmt.Errorf("read the name servers of %s: %w", username, err)
	}
	return pair, found == len(pair), nil
}
